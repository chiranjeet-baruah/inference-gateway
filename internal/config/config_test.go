package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	for _, tc := range []struct {
		name, addr, timeout string
		want                Config
	}{
		{"defaults", "", "", Config{Addr: "127.0.0.1:8080", ShutdownTimeout: 10 * time.Second}},
		{"overrides", ":9000", "500ms", Config{Addr: ":9000", ShutdownTimeout: 500 * time.Millisecond}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GATEWAY_ADDR", tc.addr)
			t.Setenv("SHUTDOWN_TIMEOUT", tc.timeout)
			got, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("Load() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestInvalidShutdownTimeout(t *testing.T) {
	for _, value := range []string{"10", "0s", "-1s"} {
		t.Setenv("SHUTDOWN_TIMEOUT", value)
		if _, err := Load(); err == nil {
			t.Errorf("Load() accepted SHUTDOWN_TIMEOUT=%q", value)
		}
	}
}
