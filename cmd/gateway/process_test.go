package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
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
	}{
		{name: "missing provider", diagnostic: "GATEWAY_PROVIDER_ORIGIN is required"},
		{name: "credentials in origin", origin: "http://alice:" + sentinel + "@provider.invalid", diagnostic: "GATEWAY_PROVIDER_ORIGIN must be an HTTP or HTTPS origin"},
		{name: "missing secret", origin: "http://provider.invalid", keyEnv: "G01_TEST_UNSET_KEY", diagnostic: "GATEWAY_PROVIDER_KEY_ENV must name a nonempty environment variable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := gatewayProcess(t, listener.Addr().String(), tc.origin, tc.keyEnv)
			output, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit status 1, got %v", err)
			}
			log := string(output)
			if strings.Contains(log, sentinel) {
				t.Fatal("configuration error exposed a secret")
			}
			if !strings.Contains(log, tc.diagnostic) || strings.Contains(log, "gateway listening") {
				t.Fatalf("expected %q before listen, got %q", tc.diagnostic, log)
			}
		})
	}
}
