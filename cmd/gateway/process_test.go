package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestG01Child(t *testing.T) {
	if os.Getenv("GATEWAY_G01_TEST_CHILD") == "1" {
		main()
		os.Exit(0)
	}
}

func gatewayProcess(t *testing.T, addr, origin, keyEnv string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestG01Child$")
	cmd.Env = append(os.Environ(),
		"GATEWAY_G01_TEST_CHILD=1",
		"GATEWAY_ADDR="+addr,
		"SHUTDOWN_TIMEOUT=2s",
		"GATEWAY_PROVIDER_ORIGIN="+origin,
		"GATEWAY_PROVIDER_KEY_ENV="+keyEnv,
		"G01_TEST_UNSET_KEY=",
	)
	return cmd
}

func TestG01_A(t *testing.T) {
	cmd := gatewayProcess(t, "127.0.0.1:0", "http://provider.invalid", "")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	scanner := bufio.NewScanner(stderr)
	addr := gatewayAddress(t, scanner)
	client := &http.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	for _, path := range []string{"/healthz", "/readyz"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || string(body) != "ok\n" {
			t.Fatalf("GET %s = %d %q (%v), want 200 ok", path, res.StatusCode, body, err)
		}
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for scanner.Scan() {
		t.Log(scanner.Text())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("gateway did not exit cleanly after SIGTERM: %v", err)
	}
}

func gatewayAddress(t *testing.T, scanner *bufio.Scanner) string {
	t.Helper()
	for scanner.Scan() {
		line := scanner.Text()
		if _, addr, ok := strings.Cut(line, "gateway listening addr="); ok {
			return addr
		}
		t.Log(line)
	}
	t.Fatalf("gateway did not log its listening address: %v", scanner.Err())
	return ""
}

func TestG01_B(t *testing.T) {
	// Keep the port occupied: a bind attempt would mask the configuration error.
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	const sentinel = "synthetic-private-value"
	for _, tc := range []struct {
		name, origin, keyEnv, diagnostic string
		addr                             string
	}{
		{name: "missing provider", diagnostic: "GATEWAY_PROVIDER_ORIGIN is required"},
		{name: "credentials in origin", origin: "http://alice:" + sentinel + "@provider.invalid", diagnostic: "GATEWAY_PROVIDER_ORIGIN must be an HTTP or HTTPS origin"},
		{name: "missing secret", origin: "http://provider.invalid", keyEnv: "G01_TEST_UNSET_KEY", diagnostic: "GATEWAY_PROVIDER_KEY_ENV must name a nonempty environment variable"},
		{name: "invalid listen address", origin: "http://provider.invalid", addr: sentinel, diagnostic: "unable to bind GATEWAY_ADDR: invalid address"},
		{name: "occupied listen address", origin: "http://provider.invalid", diagnostic: "unable to bind GATEWAY_ADDR: address already in use"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := tc.addr
			if addr == "" {
				addr = listener.Addr().String()
			}
			cmd := gatewayProcess(t, addr, tc.origin, tc.keyEnv)
			output, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit status 1, got %v", err)
			}
			log := string(output)
			if strings.Contains(log, sentinel) || strings.Contains(log, addr) {
				t.Fatal("startup diagnostic exposed a secret or listen address")
			}
			if !strings.Contains(log, tc.diagnostic) || strings.Contains(log, "gateway listening") {
				t.Fatalf("expected %q before listen, got %q", tc.diagnostic, log)
			}
		})
	}
}
