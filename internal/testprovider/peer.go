// Package testprovider supplies a local HTTP server for gateway tests.
// Each request takes the next response script in handler arrival order.
package testprovider

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

// Step is one action in a scripted response.
type Step struct {
	action string
	run    func(context.Context, http.ResponseWriter) error
}

// Status sets the final response status. A chunk flush or normal completion sends it.
func Status(code int) Step {
	return Step{"status", func(_ context.Context, w http.ResponseWriter) error {
		w.WriteHeader(code)
		return nil
	}}
}

// Chunk writes raw response bytes and flushes them to the client.
func Chunk(body string) Step {
	return Step{"chunk", func(_ context.Context, w http.ResponseWriter) error {
		if _, err := io.WriteString(w, body); err != nil {
			return err
		}
		return http.NewResponseController(w).Flush()
	}}
}

// Wait closes reached (if non-nil) and blocks until release closes or the request ends.
// With a nil release, only ending the request unblocks the step.
// Use a fresh reached channel each time a Wait step runs.
func Wait(reached chan<- struct{}, release <-chan struct{}) Step {
	return Step{"wait", func(ctx context.Context, _ http.ResponseWriter) error {
		if reached != nil {
			close(reached)
		}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

// Delay pauses the script for d or until the request ends.
func Delay(d time.Duration) Step {
	return Step{"delay", func(ctx context.Context, _ http.ResponseWriter) error {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

// Disconnect aborts the HTTP response without its normal end-of-body framing.
// Use a fresh connection to observe a pre-header abort without transport replay.
func Disconnect() Step {
	return Step{"disconnect", func(context.Context, http.ResponseWriter) error {
		// net/http closes the connection without logging a handler panic.
		panic(http.ErrAbortHandler)
	}}
}

// Event records a handler arrival, a step starting, or a handler finishing.
// Request is the one-based arrival number.
type Event struct {
	Request int
	Action  string
}

// Transcript contains peer observations without request headers or bodies.
type Transcript struct {
	Arrivals int
	Events   []Event
}

// Peer serves one response script per incoming request, in handler arrival order.
// Requests beyond the supplied scripts are still counted and receive HTTP 500.
type Peer struct {
	server  *httptest.Server
	scripts [][]Step

	mu         sync.Mutex
	transcript Transcript
}

// New starts a peer and registers cleanup that interrupts blocked requests.
func New(t testing.TB, scripts ...[]Step) *Peer {
	t.Helper()
	p := &Peer{scripts: make([][]Step, len(scripts))}
	for i, steps := range scripts {
		p.scripts[i] = slices.Clone(steps)
	}

	server := httptest.NewUnstartedServer(http.HandlerFunc(p.serveHTTP))
	server.Config.BaseContext = func(net.Listener) context.Context { return t.Context() }
	server.Start()
	p.server = server

	t.Cleanup(func() {
		// Stop accepting and interrupt socket I/O before waiting for handlers.
		_ = server.Config.Close()
		server.Close()
	})
	return p
}

// URL returns the peer's loopback HTTP origin.
func (p *Peer) URL() string { return p.server.URL }

// Transcript returns a snapshot that the caller may inspect while requests run.
func (p *Peer) Transcript() Transcript {
	p.mu.Lock()
	defer p.mu.Unlock()
	return Transcript{
		Arrivals: p.transcript.Arrivals,
		Events:   slices.Clone(p.transcript.Events),
	}
}

func (p *Peer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	requestNumber := p.recordArrival()
	defer p.record(requestNumber, "finished")

	if requestNumber > len(p.scripts) {
		http.Error(w, "unexpected request: script exhausted", http.StatusInternalServerError)
		return
	}
	// net/http monitors disconnects while the script waits once the body is consumed.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		panic(http.ErrAbortHandler)
	}
	ctx := r.Context()
	for _, step := range p.scripts[requestNumber-1] {
		if ctx.Err() != nil {
			return
		}
		p.record(requestNumber, step.action)
		if err := step.run(ctx, w); err != nil {
			return
		}
	}
}

func (p *Peer) recordArrival() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.transcript.Arrivals++
	requestNumber := p.transcript.Arrivals
	p.transcript.Events = append(p.transcript.Events, Event{requestNumber, "arrival"})
	return requestNumber
}

func (p *Peer) record(requestNumber int, action string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.transcript.Events = append(p.transcript.Events, Event{requestNumber, action})
}
