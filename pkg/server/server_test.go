package server

import (
	"net/http/httptest"
	"testing"
)

func TestRoutes(t *testing.T) {
	handler := NewHandler()
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/livez", 200},
		{"POST", "/livez", 405},
		{"GET", "/unknown", 404},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.status == 200 && w.Body.String() != "ok\n" {
				t.Errorf("unexpected body %q", w.Body.String())
			}
		})
	}
}
