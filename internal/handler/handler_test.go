package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, method, path string
		ready              bool
		status             int
	}{
		{"live", "GET", "/healthz", true, http.StatusOK},
		{"ready", "GET", "/readyz", true, http.StatusOK},
		{"live while draining", "GET", "/healthz", false, http.StatusOK},
		{"not ready while draining", "GET", "/readyz", false, http.StatusServiceUnavailable},
		{"method not allowed", "POST", "/healthz", true, http.StatusMethodNotAllowed},
		{"not found", "GET", "/unknown", true, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := New(func() bool { return tc.ready })
			w := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
			h.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.status == http.StatusOK && w.Body.String() != "ok\n" {
				t.Errorf("unexpected probe response %q", w.Body.String())
			}
		})
	}
}
