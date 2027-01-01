// Package testprovider supplies a loopback HTTP peer for gateway tests.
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

// Wait closes reached (if non-nil) and waits for release to close or the request to end.
// Each Wait that signals arrival must use its own reached channel.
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
	server *httptest.Server
	script [][]Step

	mu         sync.Mutex
	transcript Transcript
}

// New starts a peer and registers cleanup that interrupts blocked requests.
func New(t testing.TB, script ...[]Step) *Peer {
	t.Helper()
	p := &Peer{script: make([][]Step, len(script))}
	for i, steps := range script {
		p.script[i] = slices.Clone(steps)
	}
	p.server = httptest.NewUnstartedServer(http.HandlerFunc(p.serveHTTP))
	p.server.Config.BaseContext = func(net.Listener) context.Context { return t.Context() }
	p.server.Start()
	t.Cleanup(func() {
		// Stop accepting and interrupt socket I/O before waiting for handlers.
		_ = p.server.Config.Close()
		p.server.Close()
	})
	return p
}

// URL returns the peer's loopback HTTP origin.
func (p *Peer) URL() string { return p.server.URL }

// Transcript returns a snapshot that the caller may inspect while requests run.
func (p *Peer) Transcript() Transcript {
	p.mu.Lock()
	defer p.mu.Unlock()
	return Transcript{p.transcript.Arrivals, slices.Clone(p.transcript.Events)}
}

func (p *Peer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.transcript.Arrivals++
	request := p.transcript.Arrivals
	p.transcript.Events = append(p.transcript.Events, Event{request, "arrival"})
	p.mu.Unlock()
	defer p.record(request, "finished")

	if request > len(p.script) {
		http.Error(w, "unexpected request: script exhausted", http.StatusInternalServerError)
		return
	}
	// net/http monitors disconnects while the script waits once the body is consumed.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		panic(http.ErrAbortHandler)
	}
	for _, step := range p.script[request-1] {
		if r.Context().Err() != nil {
			return
		}
		p.record(request, step.action)
		if err := step.run(r.Context(), w); err != nil {
			return
		}
	}
}

func (p *Peer) record(request int, action string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.transcript.Events = append(p.transcript.Events, Event{request, action})
}
