package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWritePrometheusContainsCoreSeries(t *testing.T) {
	c := New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /api/v1/users/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) })
	handler := c.wrap(mux)
	for _, path := range []string{"/api/v1/health", "/api/v1/users/test-a", "/api/v1/users/test-b"} {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("CUSTOM_A", "/unknown-a", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("CUSTOM_B", "/unknown-b/metrics", nil))

	rec := httptest.NewRecorder()
	c.WritePrometheus(rec)
	body := rec.Body.String()
	for _, needle := range []string{
		"streampass_up 1",
		"streampass_http_requests_total",
		`path="/api/v1/health"`,
		`path="/api/v1/users/{id}",status="401"} 2`,
		`method="other",path="other",status="404"} 2`,
		`status="200"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("metrics body missing %q\n%s", needle, body)
		}
	}
}

func TestHandlerOK(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("content-type=%q", ct)
	}
}
