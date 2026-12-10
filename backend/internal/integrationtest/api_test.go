package integrationtest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"streampass/backend/internal/application/billing"
	"streampass/backend/internal/infrastructure/postgres"
)

type tokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func postJSON(t *testing.T, srv *httptest.Server, path string, body any, headers map[string]string) (int, map[string]any, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var decoded map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return res.StatusCode, decoded, raw
}

func getJSON(t *testing.T, srv *httptest.Server, path string, headers map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

func putJSON(t *testing.T, srv *httptest.Server, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPut, srv.URL+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

func decodeTokens(t *testing.T, body map[string]any) tokenPair {
	t.Helper()
	access, _ := body["access_token"].(string)
	refresh, _ := body["refresh_token"].(string)
	if access == "" || refresh == "" {
		t.Fatalf("missing tokens in %#v", body)
	}
	return tokenPair{AccessToken: access, RefreshToken: refresh}
}

func TestAuth_registerLoginRefreshLogout(t *testing.T) {
	db := StartPostgres(t)
	h, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	email := "user1@example.com"
	pass := "password123"

	status, body, _ := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": " User1@EXAMPLE.COM ", "password": pass,
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register status=%d body=%v", status, body)
	}
	tokens := decodeTokens(t, body)

	status, _, raw := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": email, "password": pass,
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("case-insensitive duplicate registration: %d %s", status, raw)
	}

	status, _, raw = postJSON(t, srv, "/api/v1/login", map[string]string{
		"email": " USER1@example.com ", "password": pass,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("case-insensitive login: %d %s", status, raw)
	}

	status, raw = getJSON(t, srv, "/api/v1/servers", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("servers without auth: %d %s", status, raw)
	}

	status, raw = getJSON(t, srv, "/api/v1/servers", map[string]string{
		"Authorization": "Bearer " + tokens.AccessToken,
	})
	if status != http.StatusOK {
		t.Fatalf("servers with auth: %d %s", status, raw)
	}

	status, refreshBody, _ := postJSON(t, srv, "/api/v1/refresh", map[string]string{
		"refresh_token": tokens.RefreshToken,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("refresh status=%d body=%v", status, refreshBody)
	}
	if refreshBody["access_token"] == "" {
		t.Fatalf("refresh missing access_token: %#v", refreshBody)
	}

	status, _, _ = postJSON(t, srv, "/api/v1/logout", map[string]string{
		"refresh_token": tokens.RefreshToken,
	}, nil)
	if status != http.StatusNoContent && status != http.StatusOK {
		t.Fatalf("logout status=%d", status)
	}

	status, refreshBody, _ = postJSON(t, srv, "/api/v1/refresh", map[string]string{
		"refresh_token": tokens.RefreshToken,
	}, nil)
	if status == http.StatusOK {
		t.Fatalf("refresh after logout should fail, got %#v", refreshBody)
	}
}

func TestAdminMutationRecordsAuthenticatedActor(t *testing.T) {
	db := StartPostgres(t)
	h, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	const email = "admin-target@example.test"
	code, registration, _ := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": email, "password": "password123",
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("register status: %d", code)
	}
	account, err := postgres.NewUserRepository(db).FindByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ = postJSON(t, srv, "/api/v1/users/"+string(account.ID)+"/subscription", map[string]int{"days": 7},
		map[string]string{"X-Admin-Key": testAdminKey, "X-Admin-Actor": "forged-name"})
	if code != http.StatusOK {
		t.Fatalf("grant status: %d", code)
	}
	entries, err := postgres.NewAuditRepository(db).List(context.Background(), 1)
	if err != nil || len(entries) != 1 || !strings.HasPrefix(entries[0].Actor, "key-") ||
		entries[0].TargetID != string(account.ID) || entries[0].Action != "grant_premium" {
		t.Fatalf("verified actor was not recorded: %v", err)
	}
	if err := postgres.NewUserRepository(db).SetBanned(context.Background(), account.ID, &entries[0].CreatedAt, entries[0].CreatedAt); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := postJSON(t, srv, "/api/v1/refresh", map[string]string{
		"refresh_token": decodeTokens(t, registration).RefreshToken,
	}, nil); code != http.StatusForbidden {
		t.Fatalf("refresh accepted a banned account with an active session: %d", code)
	}
}

func TestRelay_adminRegisterHealthAndList(t *testing.T) {
	db := StartPostgres(t)
	h, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	status, body, _ := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": "relay-user@example.com", "password": "password123",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register: %d %#v", status, body)
	}
	tokens := decodeTokens(t, body)

	admin := map[string]string{"X-Admin-Key": testAdminKey}
	status, regBody, raw := postJSON(t, srv, "/api/v1/servers", map[string]any{
		"id":                "nl-test-1",
		"region":            "nl",
		"host":              "203.0.113.10",
		"port":              443,
		"connection_config": "hysteria2://secret@203.0.113.10:443/",
	}, admin)
	if status != http.StatusCreated {
		t.Fatalf("register server: %d %s %#v", status, raw, regBody)
	}

	status, _, raw = postJSON(t, srv, "/api/v1/servers/health", map[string]any{
		"id": "nl-test-1", "healthy": true, "load_ratio": 0.1, "rtt_ms": 42,
	}, admin)
	if status != http.StatusNoContent && status != http.StatusOK {
		t.Fatalf("health: %d %s", status, raw)
	}
	status, raw = getJSON(t, srv, "/api/v1/regions", nil)
	var regions []map[string]any
	if status != http.StatusOK || json.Unmarshal(raw, &regions) != nil || len(regions) != 1 || regions[0]["code"] != "nl" {
		t.Fatalf("public regions must reflect the accessible relay catalog: %d %s", status, raw)
	}

	status, listRaw := getJSON(t, srv, "/api/v1/servers", map[string]string{
		"Authorization": "Bearer " + tokens.AccessToken,
	})
	if status != http.StatusOK {
		t.Fatalf("list servers: %d %s", status, listRaw)
	}
	var servers []map[string]any
	if err := json.Unmarshal(listRaw, &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0]["id"] != "nl-test-1" {
		t.Fatalf("servers=%#v", servers)
	}
	if servers[0]["healthy"] != true {
		t.Fatalf("expected healthy server: %#v", servers[0])
	}
	if servers[0]["connection_config"] == "" {
		t.Fatal("trial account did not receive relay settings")
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE users
		SET subscription_active_until = NOW() - INTERVAL '1 day', trial_ends_at = NOW() - INTERVAL '1 day'
		WHERE email = $1`, "relay-user@example.com"); err != nil {
		t.Fatal(err)
	}
	status, listRaw = getJSON(t, srv, "/api/v1/servers", map[string]string{
		"Authorization": "Bearer " + tokens.AccessToken,
	})
	servers = nil
	if err := json.Unmarshal(listRaw, &servers); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || len(servers) != 1 || servers[0]["connection_config"] != "" {
		t.Fatalf("expired trial should see the catalog without relay settings: status=%d", status)
	}
}

func TestExclusions_putAndGet(t *testing.T) {
	db := StartPostgres(t)
	h, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	status, body, _ := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": "excl@example.com", "password": "password123",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register: %d %#v", status, body)
	}
	tokens := decodeTokens(t, body)
	auth := map[string]string{"Authorization": "Bearer " + tokens.AccessToken}

	status, raw := putJSON(t, srv, "/api/v1/exclusions", map[string]any{
		"domains": []string{"*.bank.ru", "mail.ru"},
	}, auth)
	if status != http.StatusOK {
		t.Fatalf("put exclusions: %d %s", status, raw)
	}

	status, raw = getJSON(t, srv, "/api/v1/exclusions", auth)
	if status != http.StatusOK {
		t.Fatalf("get exclusions: %d %s", status, raw)
	}
	var got struct {
		Domains []string `json:"domains"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Domains) != 2 {
		t.Fatalf("domains=%#v", got.Domains)
	}
}

func TestBilling_createPayment(t *testing.T) {
	db := StartPostgres(t)
	h, provider := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	status, body, _ := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": "bill@example.com", "password": "password123",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register: %d %#v", status, body)
	}
	tokens := decodeTokens(t, body)

	headers := map[string]string{"Authorization": "Bearer " + tokens.AccessToken}
	status, raw := getJSON(t, srv, "/api/v1/plans", headers)
	var plans []map[string]any
	if status != http.StatusOK || json.Unmarshal(raw, &plans) != nil || len(plans) == 0 {
		t.Fatalf("plans: %d %s", status, raw)
	}
	for _, plan := range plans {
		if plan["max_users"] != float64(1) {
			t.Fatalf("plan advertises unsupported team seats: %v", plan)
		}
	}

	status, payBody, raw := postJSON(t, srv, "/api/v1/payments", map[string]any{}, headers)
	if status != http.StatusCreated {
		t.Fatalf("create payment: %d %s %#v", status, raw, payBody)
	}
	url, _ := payBody["confirmation_url"].(string)
	if url == "" {
		t.Fatalf("missing confirmation_url: %#v", payBody)
	}

	orderRequest := map[string]any{"plan_code": "personal_basic", "resume_checkout": true}
	status, order, _ := postJSON(t, srv, "/api/v1/orders", orderRequest, headers)
	if status != http.StatusCreated || order["order_id"] == nil {
		t.Fatalf("create resumable order: %d %#v", status, order)
	}
	status, resumed, _ := postJSON(t, srv, "/api/v1/orders", orderRequest, headers)
	if status != http.StatusCreated || resumed["order_id"] != order["order_id"] {
		t.Fatalf("resume checkout: %d %#v", status, resumed)
	}
	paymentRequest := map[string]any{"order_id": order["order_id"]}
	status, first, _ := postJSON(t, srv, "/api/v1/payments", paymentRequest, headers)
	if status != http.StatusCreated || first["confirmation_url"] == nil {
		t.Fatalf("start checkout: %d %#v", status, first)
	}
	status, retry, _ := postJSON(t, srv, "/api/v1/payments", paymentRequest, headers)
	if status != http.StatusCreated || retry["confirmation_url"] != first["confirmation_url"] {
		t.Fatalf("repeat checkout: %d %#v", status, retry)
	}
	provider.mu.Lock()
	for id := range provider.payments {
		if first["confirmation_url"] == "https://example.test/pay/"+id {
			provider.payments[id] = billing.PaymentStatusCanceled
		}
	}
	provider.mu.Unlock()
	const prefix = "https://example.test/pay/"
	providerID := first["confirmation_url"].(string)[len(prefix):]
	status, body, _ = postJSON(t, srv, "/api/v1/payments/webhook", map[string]any{"provider_payment_id": providerID}, nil)
	if status != http.StatusNoContent {
		t.Fatalf("cancel checkout: %d %#v", status, body)
	}
	status, replacement, _ := postJSON(t, srv, "/api/v1/orders", orderRequest, headers)
	if status != http.StatusCreated || replacement["order_id"] == nil || replacement["order_id"] == order["order_id"] {
		t.Fatalf("replace canceled order: %d %#v", status, replacement)
	}
}
