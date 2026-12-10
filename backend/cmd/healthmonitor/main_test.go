package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestRunOnceReportsEveryFailedHandshake(t *testing.T) {
	results := make(chan healthCheckRequest, 2)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/servers/all":
			_ = json.NewEncoder(w).Encode([]serverDTO{
				{ID: "udp-region", ConnectionConfig: "hysteria2://qa@127.0.0.1:24443", LoadRatio: 0.3},
				{ID: "legacy", LoadRatio: 0.1},
			})
		case "POST /api/v1/servers/health":
			var check healthCheckRequest
			_ = json.NewDecoder(r.Body).Decode(&check)
			results <- check
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	cfg := config{
		backendURL: api.URL, adminKey: "test-key", checkTimeout: time.Second,
		probeBinary: filepath.Join(t.TempDir(), "missing-probe"),
	}
	runOnce(api.Client(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	close(results)
	got := map[string]healthCheckRequest{}
	for check := range results {
		got[check.ID] = check
	}
	if len(got) != 2 || got["udp-region"].Healthy || got["legacy"].Healthy || got["udp-region"].LoadRatio != 0.3 {
		t.Fatalf("unexpected health results: %+v", got)
	}
}
