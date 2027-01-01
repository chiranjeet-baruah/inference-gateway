package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestListenError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"process descriptor limit", os.NewSyscallError("socket", syscall.EMFILE), "unable to bind gateway listener: process file descriptor limit reached"},
		{"system descriptor limit", os.NewSyscallError("socket", syscall.ENFILE), "unable to bind gateway listener: system-wide file descriptor limit reached"},
		{"permission denied", os.NewSyscallError("bind", syscall.EACCES), "unable to bind GATEWAY_ADDR: permission denied"},
		{"address unavailable", os.NewSyscallError("bind", syscall.EADDRNOTAVAIL), "unable to bind GATEWAY_ADDR: address not available on this host"},
		{"resolution failure", &net.DNSError{Name: "synthetic-private-value", Err: "no such host"}, "unable to resolve GATEWAY_ADDR"},
		{"unknown failure", errors.New("synthetic-private-value"), "unable to bind gateway listener"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 8080}
			err := &net.OpError{Op: "listen", Net: "tcp", Addr: addr, Err: tc.err}
			if got := listenError(err).Error(); got != tc.want {
				t.Errorf("listenError = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadinessFollowsLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := newServer(ctx).Handler
	check := func(path string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != status {
			t.Errorf("GET %s = %d, want %d", path, w.Code, status)
		}
	}
	check("/readyz", http.StatusOK)
	cancel()
	check("/readyz", http.StatusServiceUnavailable)
	check("/healthz", http.StatusOK)
}

func TestDrainActiveRequest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		force   bool
	}{
		{"graceful completion", 2 * time.Second, false},
		{"forced close at deadline", 50 * time.Millisecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			lifecycle, cancel := context.WithCancel(ctx)
			defer cancel()

			server := newServer(lifecycle)
			probe := server.Handler
			entered, release, draining := make(chan struct{}), make(chan struct{}), make(chan struct{})
			server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				select {
				case <-release:
					probe.ServeHTTP(w, r)
				case <-r.Context().Done():
				}
			})
			server.RegisterOnShutdown(func() { close(draining) })
			var lc net.ListenConfig
			listener, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = server.Close() }()
			serveDone := make(chan error, 1)
			go func() { serveDone <- serve(lifecycle, server, listener, tc.timeout) }()

			conn := sendProbe(t, ctx, listener.Addr().String())
			awaitDrainEvent(t, ctx, entered, "handler entry")
			cancel()
			awaitDrainEvent(t, ctx, draining, "server shutdown")
			// New probes cannot reach the handler once shutdown closes the listener.
			var dialer net.Dialer
			probeConn, err := dialer.DialContext(ctx, "tcp", listener.Addr().String())
			if err == nil {
				_ = probeConn.Close()
			}
			if !errors.Is(err, syscall.ECONNREFUSED) {
				t.Fatalf("new connection during shutdown: got %v, want connection refused", err)
			}
			if !tc.force {
				close(release)
			}
			checkDrainedProbe(t, conn, tc.force)
			select {
			case err := <-serveDone:
				if (tc.force && !errors.Is(err, context.DeadlineExceeded)) || (!tc.force && err != nil) {
					t.Fatalf("serve returned %v (forced close = %v)", err, tc.force)
				}
			case <-ctx.Done():
				t.Fatal("server did not return after drain")
			}
		})
	}
}

func sendProbe(t *testing.T, ctx context.Context, addr string) net.Conn {
	t.Helper()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET /readyz HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	return conn
}

func awaitDrainEvent(t *testing.T, ctx context.Context, event <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-event:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s", name)
	}
}

func checkDrainedProbe(t *testing.T, conn net.Conn, force bool) {
	t.Helper()
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil && force && errors.Is(err, io.ErrUnexpectedEOF) {
		return
	}
	if err != nil {
		t.Fatalf("read probe response: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if force || err != nil || res.StatusCode != http.StatusServiceUnavailable || string(body) != "not ready\n" {
		t.Fatalf("probe returned %d %q (%v) (forced close = %v)", res.StatusCode, body, err, force)
	}
}

func TestIncompleteBodyClosesConnection(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = newServer(t.Context())
	// Shorten the production deadline for this test, preserving a disabled timeout.
	ts.Config.ReadTimeout = min(ts.Config.ReadTimeout, 100*time.Millisecond)
	ts.Start()
	defer ts.Close()

	var dialer net.Dialer
	conn, err := dialer.DialContext(t.Context(), "tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}

	// Leave one byte outstanding so net/http has to drain the body.
	_, err = io.WriteString(conn, "GET /healthz HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n\r\nx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("expected server to close the incomplete request: %v", err)
	}
}
