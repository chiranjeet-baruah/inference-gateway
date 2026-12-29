package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	const origin = "http://127.0.0.1:11434"
	t.Setenv("GATEWAY_PROVIDER_ORIGIN", origin)
	t.Setenv("G01_TEST_PROVIDER_KEY", "synthetic-key-value")
	for _, tc := range []struct {
		name, addr, timeout, keyEnv string
		want                        Config
	}{
		{"defaults", "", "", "", Config{Addr: "127.0.0.1:8080", ShutdownTimeout: 10 * time.Second, ProviderOrigin: origin}},
		{"overrides", ":9000", "500ms", "G01_TEST_PROVIDER_KEY", Config{Addr: ":9000", ShutdownTimeout: 500 * time.Millisecond, ProviderOrigin: origin, ProviderKeyEnv: "G01_TEST_PROVIDER_KEY"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GATEWAY_ADDR", tc.addr)
			t.Setenv("SHUTDOWN_TIMEOUT", tc.timeout)
			t.Setenv("GATEWAY_PROVIDER_KEY_ENV", tc.keyEnv)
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
	t.Setenv("GATEWAY_PROVIDER_ORIGIN", "http://provider.invalid")
	t.Setenv("GATEWAY_PROVIDER_KEY_ENV", "")
	for _, value := range []string{"10", "0s", "-1s"} {
		t.Setenv("SHUTDOWN_TIMEOUT", value)
		if _, err := Load(); err == nil {
			t.Errorf("Load() accepted SHUTDOWN_TIMEOUT=%q", value)
		}
	}
}

func TestProviderOrigin(t *testing.T) {
	t.Setenv("GODEBUG", "urlstrictcolons=0")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	t.Setenv("GATEWAY_PROVIDER_KEY_ENV", "")
	for _, tc := range []struct {
		origin string
		valid  bool
	}{
		{"https://provider.invalid/", true},
		{"http://[::1]:11434", true},
		{"http://[fe80::1%25eth0]", true},
		{"provider.invalid", false},
		{"https:///", false},
		{"ftp://provider.invalid", false},
		{"http://provider.invalid/v1", false},
		{"http://provider.invalid/%2F", false},
		{"http://provider.invalid/?", false},
		{"http://provider.invalid/#", false},
		{"http://provider.invalid:bad", false},
		{"http://provider.invalid:", false},
		{"http://provider.invalid:65536", false},
		{"http://::1", false},
		{"http://[provider.invalid]", false},
		{"http://provider.invalid]", false},
		{"http://bad<host>.invalid", false},
		{"http://[fe80::1%25eth]0]", false},
		{"http://provi[der.invalid", false},
		{"http://[127.0.0.1]", false},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			t.Setenv("GATEWAY_PROVIDER_ORIGIN", tc.origin)
			_, err := Load()
			if (err == nil) != tc.valid {
				t.Fatalf("Load() error = %v, want valid = %v", err, tc.valid)
			}
		})
	}
}
