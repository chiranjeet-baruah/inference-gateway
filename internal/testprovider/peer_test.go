package testprovider

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestG02_A(t *testing.T) {
	t.Run("read first frame before release", func(t *testing.T) {
		reached := make(chan struct{})
		release := make(chan struct{})
		p := New(t, []Step{
			Status(http.StatusAccepted),
			Chunk("first\n"),
			Wait(reached, release),
			Chunk("second\n"),
		})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		resp := get(t, ctx, p.URL())
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusAccepted)
		}
		waitForBarrier(t, ctx, reached)
		first := make([]byte, len("first\n"))
		if _, err := io.ReadFull(resp.Body, first); err != nil || string(first) != "first\n" {
			t.Fatalf("first frame = %q, error = %v", first, err)
		}
		close(release)
		rest, err := io.ReadAll(resp.Body)
		if err != nil || string(rest) != "second\n" {
			t.Fatalf("remaining body = %q, error = %v", rest, err)
		}
		if got := p.Transcript().Arrivals; got != 1 {
			t.Fatalf("arrivals = %d, want 1", got)
		}
	})

	t.Run("cancel while blocked", func(t *testing.T) {
		reached := make(chan struct{})
		p := New(t, []Step{
			Chunk("first\n"),
			Wait(reached, nil),
			Chunk("second\n"),
		})
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		defer stop()
		requestCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, p.URL(), strings.NewReader("fixture"))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		waitForBarrier(t, ctx, reached)
		cancel()
		waitForEvent(t, ctx, p, Event{1, "finished"})

		want := []Event{{1, "arrival"}, {1, "chunk"}, {1, "wait"}, {1, "finished"}}
		if got := p.Transcript(); got.Arrivals != 1 || !slices.Equal(got.Events, want) {
			t.Fatalf("transcript = %+v, want 1 arrival and %v", got, want)
		}
	})
}

func TestG02_B(t *testing.T) {
	want := []Event{
		{1, "arrival"}, {1, "disconnect"}, {1, "finished"},
		{2, "arrival"}, {2, "status"}, {2, "chunk"}, {2, "disconnect"}, {2, "finished"},
	}
	for _, run := range []string{"first run", "replay"} {
		t.Run(run, func(t *testing.T) {
			p := New(t,
				[]Step{Disconnect()},
				[]Step{Status(http.StatusOK), Chunk("partial\n"), Disconnect()},
			)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL(), nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if resp != nil || !errors.Is(err, io.EOF) {
				t.Fatalf("disconnect before headers: response = %v, error = %v", resp, err)
			}

			resp = get(t, ctx, p.URL())
			defer func() { _ = resp.Body.Close() }()
			body, err := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || !errors.Is(err, io.ErrUnexpectedEOF) || string(body) != "partial\n" {
				t.Fatalf("disconnect after headers: status = %d, body = %q, error = %v", resp.StatusCode, body, err)
			}
			got := p.Transcript()
			if got.Arrivals != 2 || !slices.Equal(got.Events, want) {
				t.Fatalf("transcript = %+v, want 2 arrivals and %v", got, want)
			}
		})
	}
}

func TestDelay(t *testing.T) {
	t.Run("delays headers", func(t *testing.T) {
		const delay = 10 * time.Millisecond
		p := New(t, []Step{Delay(delay), Status(http.StatusTooManyRequests)})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		start := time.Now()
		resp := get(t, ctx, p.URL())
		defer func() { _ = resp.Body.Close() }()
		if elapsed := time.Since(start); elapsed < delay || resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("response status = %d after %s, want 429 after at least %s", resp.StatusCode, elapsed, delay)
		}
	})

	t.Run("interrupts delay", func(t *testing.T) {
		p := New(t, []Step{
			Chunk("first\n"),
			Delay(time.Hour),
			Chunk("second\n"),
		})
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		defer stop()
		requestCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		resp := get(t, requestCtx, p.URL())
		defer func() { _ = resp.Body.Close() }()
		waitForEvent(t, ctx, p, Event{1, "delay"})
		cancel()
		waitForEvent(t, ctx, p, Event{1, "finished"})

		want := []Event{{1, "arrival"}, {1, "chunk"}, {1, "delay"}, {1, "finished"}}
		if got := p.Transcript(); got.Arrivals != 1 || !slices.Equal(got.Events, want) {
			t.Fatalf("transcript = %+v, want 1 arrival and %v", got, want)
		}
	})
}

func TestPeerCleanup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var p *Peer
	t.Run("leave a script and an upload blocked", func(child *testing.T) {
		reached := make(chan struct{})
		p = New(child,
			[]Step{Chunk("first\n"), Wait(reached, nil), Chunk("second\n")},
			[]Step{Chunk("unexpected\n")},
		)
		resp := get(child, ctx, p.URL())
		// Register client cleanup on the parent so the peer shuts down first.
		t.Cleanup(func() { _ = resp.Body.Close() })
		waitForBarrier(child, ctx, reached)

		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, "tcp", strings.TrimPrefix(p.URL(), "http://"))
		if err != nil {
			child.Fatal(err)
		}
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		t.Cleanup(func() { stop(); _ = conn.Close() })
		// Send only one of the two bytes so the peer waits for the rest.
		const incompleteUpload = "POST / HTTP/1.1\r\n" +
			"Host: localhost\r\n" +
			"Content-Length: 2\r\n\r\n" +
			"x"
		if _, err := io.WriteString(conn, incompleteUpload); err != nil {
			child.Fatal(err)
		}
		waitForEvent(child, ctx, p, Event{2, "arrival"})
	})
	got := p.Transcript()
	if ctx.Err() != nil || got.Arrivals != 2 || len(got.Events) != 6 ||
		!slices.Contains(got.Events, Event{1, "finished"}) || !slices.Contains(got.Events, Event{2, "finished"}) {
		t.Fatalf("cleanup transcript = %+v, context error = %v; want both requests finished without more steps before deadline", got, ctx.Err())
	}
}

func TestPeerTranscript(t *testing.T) {
	reached := make(chan struct{})
	p := New(t, []Step{Chunk("first\n"), Wait(reached, nil)})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	first := get(t, ctx, p.URL())
	defer func() { _ = first.Body.Close() }()
	waitForBarrier(t, ctx, reached)
	snapshot := p.Transcript()
	snapshot.Events[0] = Event{}

	extra := get(t, ctx, p.URL())
	defer func() { _ = extra.Body.Close() }()
	if _, err := io.Copy(io.Discard, extra.Body); err != nil || extra.StatusCode != http.StatusInternalServerError {
		t.Fatalf("unexpected request got %d, body error = %v", extra.StatusCode, err)
	}
	want := []Event{{1, "arrival"}, {1, "chunk"}, {1, "wait"}, {2, "arrival"}, {2, "finished"}}
	if got := p.Transcript(); got.Arrivals != 2 || !slices.Equal(got.Events, want) {
		t.Fatalf("transcript = %+v, want 2 arrivals and %v", got, want)
	}
}

func waitForEvent(t *testing.T, ctx context.Context, p *Peer, want Event) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		got := p.Transcript()
		if slices.Contains(got.Events, want) {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("waiting for %+v: %v (transcript: %+v)", want, ctx.Err(), got)
		}
	}
}

func get(t *testing.T, ctx context.Context, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func waitForBarrier(t *testing.T, ctx context.Context, reached <-chan struct{}) {
	t.Helper()
	select {
	case <-reached:
	case <-ctx.Done():
		t.Fatalf("waiting for barrier: %v", ctx.Err())
	}
}
