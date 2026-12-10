package integrationtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"streampass/backend/internal/domain/diag"
)

func TestDiagnosticsStoreOnlyOptInAggregates(t *testing.T) {
	db := StartPostgres(t)
	h, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	admin := map[string]string{"X-Admin-Key": testAdminKey}
	status, _, raw := postJSON(t, srv, "/api/v1/servers", map[string]any{
		"id": "nl-test-1", "region": "nl", "host": "203.0.113.10", "port": 443,
		"connection_config": "hysteria2://test@203.0.113.10:443/",
	}, admin)
	if status != http.StatusCreated {
		t.Fatalf("register relay: %d %s", status, raw)
	}

	status, body, raw := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": "diagnostics@example.com", "password": "password123",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register user: %d %s", status, raw)
	}
	auth := map[string]string{"Authorization": "Bearer " + decodeTokens(t, body).AccessToken}
	sample := map[string]any{
		"user_id": "private-user", "host": "private.example", "dest_ip": "203.0.113.99",
		"dest_port": 8443, "rule": "private.example", "proto": "tcp", "mode": "RELAY",
		"result": "ok", "latency_ms": 42, "relay_id": "203.0.113.10",
	}
	batch := map[string]any{"events": []any{sample}}
	if status, _, _ := postJSON(t, srv, "/api/v1/diag", batch, auth); status != http.StatusNoContent {
		t.Fatalf("legacy upload: %d", status)
	}
	if status, raw := getJSON(t, srv, "/api/v1/admin/diag", admin); status != http.StatusOK || string(raw) != "[]\n" {
		t.Fatalf("non-consenting upload was stored: %d %s", status, raw)
	}

	batch["consent"] = true
	batch["events"] = []any{sample, sample}
	if status, _, raw := postJSON(t, srv, "/api/v1/diag", batch, auth); status != http.StatusNoContent {
		t.Fatalf("consenting upload: %d %s", status, raw)
	}
	status, raw = getJSON(t, srv, "/api/v1/admin/diag", admin)
	var buckets []diag.Bucket
	if status != http.StatusOK || json.Unmarshal(raw, &buckets) != nil || len(buckets) != 1 {
		t.Fatalf("expected one aggregate, got %d %s", status, raw)
	}
	if b := buckets[0]; b.Count != 2 || b.LatencyMS != 42 || b.Region != "nl" || b.Mode != "RELAY" {
		t.Fatalf("unexpected aggregate: %+v", b)
	}
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), "203.0.113.") {
		t.Fatalf("aggregate exposes user or destination: %s", raw)
	}
	var oldRows int
	if err := db.QueryRowContext(context.Background(), "SELECT count(*) FROM diag_events").Scan(&oldRows); err != nil || oldRows != 0 {
		t.Fatalf("legacy rows = %d, error = %v", oldRows, err)
	}
}
