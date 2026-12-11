package integrationtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	relaysvc "streampass/backend/internal/application/relay"
	"streampass/backend/internal/infrastructure/http/handler"
	"streampass/backend/internal/infrastructure/postgres"
)

func TestPersonalRelayAccessFollowsEntitlementAndPassword(t *testing.T) {
	db := StartPostgres(t)
	users := postgres.NewUserRepository(db)
	access, err := relaysvc.NewAccess(users, strings.Repeat("x", 32), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := newTestHandler(t, db, access)
	srv := httptest.NewServer(root)
	t.Cleanup(srv.Close)
	callback := httptest.NewServer(http.HandlerFunc(handler.NewRelayHandler(nil, nil, access).Authenticate))
	t.Cleanup(callback.Close)

	email := "relay-access@example.test"
	status, body, raw := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": email, "password": "oldPassword123",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register: %d %s", status, raw)
	}
	account, err := users.FindByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	admin := map[string]string{"X-Admin-Key": testAdminKey}
	auth := map[string]string{"Authorization": "Bearer " + decodeTokens(t, body).AccessToken}
	if status, _, raw := postJSON(t, srv, "/api/v1/servers", map[string]any{
		"id": "relay-personal", "region": "nl", "host": "203.0.113.10", "port": 443,
		"connection_config": "hysteria2://old-shared-value@203.0.113.10:443/",
	}, admin); status != http.StatusCreated {
		t.Fatalf("register relay: %d %s", status, raw)
	}
	if status, _, raw := postJSON(t, srv, "/api/v1/servers/health", map[string]any{
		"id": "relay-personal", "healthy": true,
	}, admin); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("relay health: %d %s", status, raw)
	}
	if status, _, _ := postJSON(t, srv, "/auth", map[string]string{"auth": "old-shared-value"}, nil); status != http.StatusNotFound {
		t.Fatalf("private auth is routed on the public server: %d", status)
	}

	status, raw = getJSON(t, srv, "/api/v1/servers", auth)
	var catalog []struct {
		ConnectionConfig string `json:"connection_config"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &catalog) != nil || len(catalog) != 1 || strings.Contains(string(raw), "old-shared-value") {
		t.Fatalf("invalid personal relay catalog, status %d", status)
	}
	uri, err := url.Parse(catalog[0].ConnectionConfig)
	if err != nil || uri.User == nil || uri.User.Username() != string(account.ID) {
		t.Fatal("account-specific credentials were not issued")
	}
	password, _ := uri.User.Password()
	authenticate := func(credential string, want bool) string {
		t.Helper()
		status, body, _ := postJSON(t, callback, "/auth", map[string]string{"auth": credential}, nil)
		if status != http.StatusOK || body["ok"] != want {
			t.Fatalf("relay auth = %d, %v; want OK=%v", status, body["ok"], want)
		}
		id, _ := body["id"].(string)
		return id
	}
	oldCredential := string(account.ID) + ":" + password
	session := authenticate(oldCredential, true)
	secondSession := authenticate(oldCredential, true)
	if session == "" || secondSession == "" || session == secondSession {
		t.Fatal("each connection must have a distinct Traffic Stats ID")
	}
	authenticate("old-shared-value", false)

	ctx := context.Background()
	if allowed, err := access.SessionAllowed(ctx, secondSession); err != nil || !allowed {
		t.Fatalf("valid second session was rejected: %v, %v", allowed, err)
	}
	if allowed, err := access.SessionAllowed(ctx, secondSession+"modified"); err != nil || allowed {
		t.Fatalf("session nonce modification was accepted: %v, %v", allowed, err)
	}
	if err := users.UpdatePasswordHash(ctx, account.ID, "changed", time.Now()); err != nil {
		t.Fatal(err)
	}
	authenticate(oldCredential, false)
	if allowed, err := access.SessionAllowed(ctx, session); err != nil || allowed {
		t.Fatalf("session survived password change: %v, %v", allowed, err)
	}
	if allowed, err := access.SessionAllowed(ctx, secondSession); err != nil || allowed {
		t.Fatalf("second session survived password change: %v, %v", allowed, err)
	}
	current, err := access.Credential(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	credential := string(account.ID) + ":" + current
	session = authenticate(credential, true)
	now := time.Now()
	if err := users.SetBanned(ctx, account.ID, &now, now); err != nil {
		t.Fatal(err)
	}
	authenticate(credential, false)
	if allowed, err := access.SessionAllowed(ctx, session); err != nil || allowed {
		t.Fatalf("session survived account ban: %v, %v", allowed, err)
	}
	if err := users.SetBanned(ctx, account.ID, nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET subscription_active_until = now() - interval '1 minute' WHERE id = $1`, account.ID); err != nil {
		t.Fatal(err)
	}
	authenticate(credential, false)
}
