package diagnostics

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDashboardCheckRequiresAnAtlasHealthResponse(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		ok     bool
	}{
		{name: "ready", status: 200, body: `{"service":"atlas","revision":0}`, ok: true},
		{name: "missing revision", status: 200, body: `{"service":"atlas"}`},
		{name: "other service", status: 200, body: `{"service":"example","revision":0}`},
		{name: "redirect", status: 302},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ready" {
					_, _ = w.Write([]byte(`{"service":"atlas","revision":0}`))
					return
				}
				if r.URL.Path != HealthPath {
					http.NotFound(w, r)
					return
				}
				if test.status == http.StatusFound {
					w.Header().Set("Location", "/ready")
				}
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			port := server.Listener.Addr().(*net.TCPAddr).Port
			status, err := InspectDashboard(ctx, port)
			if (err == nil) != test.ok {
				t.Fatalf("dashboard status = %+v, error = %v", status, err)
			}
		})
	}
}
