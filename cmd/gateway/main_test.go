package main

import (
	"io"
	"net"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIncompleteBodyClosesConnection(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = newServer()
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
