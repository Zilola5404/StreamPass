package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	httpx "streampass/backend/internal/infrastructure/http"
)

func TestLimitBody(t *testing.T) {
	const limit = 1 << 20
	for _, tt := range []struct {
		name string
		body string
		size int64
		want int
	}{
		{"advertised oversized body", "", 2 << 30, http.StatusRequestEntityTooLarge},
		{"oversized JSON with unknown length", `{"a":"` + strings.Repeat("x", limit) + `"}`, -1, http.StatusRequestEntityTooLarge},
		{"oversized trailing data", "{}" + strings.Repeat(" ", limit), -1, http.StatusRequestEntityTooLarge},
		{"multiple JSON values", "{}{}", -1, http.StatusBadRequest},
		{"valid JSON", "{} ", -1, http.StatusNoContent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/v1/login", strings.NewReader(tt.body))
			r.ContentLength = tt.size
			w := httptest.NewRecorder()
			LimitBody(limit)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := httpx.DecodeJSON(r, &body); err != nil {
					httpx.WriteError(w, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}
