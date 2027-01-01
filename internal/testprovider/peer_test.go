package testprovider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestG02_A(t *testing.T) {
	t.Run("read first frame before release", func(t *testing.T) {
		reached, release := make(chan struct{}), make(chan struct{})
		p := New(t, []Step{Status(http.StatusAccepted), Chunk("first\n"), Wait(reached, release), Chunk("second\n")})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		resp := request(t, ctx, p.URL())
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusAccepted)
		}
		await(t, ctx, reached, "barrier")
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
}

func TestG02_B(t *testing.T) {
	want := []Event{
		{1, "arrival"}, {1, "disconnect"}, {1, "finished"},
		{2, "arrival"}, {2, "status"}, {2, "chunk"}, {2, "disconnect"}, {2, "finished"},
	}
	for range 2 {
		p := New(t,
			[]Step{Disconnect()},
			[]Step{Status(http.StatusOK), Chunk("partial\n"), Disconnect()},
		)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL(), nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if resp != nil || !errors.Is(err, io.EOF) {
			cancel()
			t.Fatalf("disconnect before headers: response = %v, error = %v", resp, err)
		}

		resp = request(t, ctx, p.URL())
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		if resp.StatusCode != http.StatusOK || !errors.Is(err, io.ErrUnexpectedEOF) || string(body) != "partial\n" {
			t.Fatalf("disconnect after headers: status = %d, body = %q, error = %v", resp.StatusCode, body, err)
		}
		got := p.Transcript()
		if got.Arrivals != 2 || !slices.Equal(got.Events, want) {
			t.Fatalf("transcript = %+v, want 2 arrivals and %v", got, want)
		}
	}
}

func request(t *testing.T, ctx context.Context, url string) *http.Response {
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

func await(t *testing.T, ctx context.Context, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatalf("waiting for %s: %v", what, ctx.Err())
	}
}
