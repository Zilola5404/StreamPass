package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/http/handler"
	apperrors "streampass/shared/errors"
	"streampass/shared/logger"
)

func TestV1_PrefixesPathKeepsMethod(t *testing.T) {
	cases := map[string]string{
		"GET /rules":           "GET /api/v1/rules",
		"POST /servers":        "POST /api/v1/servers",
		"DELETE /servers/{id}": "DELETE /api/v1/servers/{id}",
		"GET /health":          "GET /api/v1/health",
	}
	for in, want := range cases {
		if got := v1(in); got != want {
			t.Errorf("v1(%q) = %q, want %q", in, got, want)
		}
	}
}

type routeTestTokens struct{}

func (routeTestTokens) ParseAccessToken(token string) (user.ID, error) {
	if token == "user-session" {
		return "usr_route_test", nil
	}
	return "", apperrors.New(apperrors.CodeUnauthorized, "invalid access token")
}

func TestRouteAuthMatrix(t *testing.T) {
	ready := func(context.Context) error { return nil }
	server := New(Deps{
		Auth: &handler.AuthHandler{}, Rule: &handler.RuleHandler{},
		Relay: &handler.RelayHandler{}, Telemetry: &handler.TelemetryHandler{},
		Config: &handler.ConfigHandler{}, Billing: &handler.BillingHandler{},
		Payments: &handler.PaymentsHandler{}, Exclusion: &handler.ExclusionHandler{},
		Admin: &handler.AdminHandler{}, Diag: &handler.DiagHandler{},
		Health: handler.NewHealthHandler(ready, ready), Log: logger.New("router-test", "error"),
		TokenVerifier: routeTestTokens{}, AdminKey: "test-operator-key",
		PublicRateLimit: 1000, PublicWindow: time.Minute,
	})

	request := func(t *testing.T, pattern, auth, admin string, want int) {
		t.Helper()
		method, path, _ := strings.Cut(pattern, " ")
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Admin-Key", admin)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: status = %d, want %d", pattern, w.Code, want)
		}
	}

	for _, pattern := range []string{
		"GET /health", "GET /ready", "GET /metrics",
		v1("GET /health"), v1("GET /ready"), v1("GET /metrics"),
	} {
		request(t, pattern, "", "", http.StatusOK)
	}

	for _, pattern := range []string{
		"GET /me", "PUT /me/password", "DELETE /me", "GET /me/devices",
		"DELETE /me/devices/example", "GET /servers", "HEAD /servers",
		"POST /telemetry", "GET /plans", "GET /payments", "POST /orders",
		"POST /payments", "POST /payments/telegram/create",
		"GET /subscription", "GET /subscription/reminders", "PUT /subscription/reminders",
		"POST /subscription/referral/rotate", "POST /subscription/cancel",
		"GET /exclusions", "PUT /exclusions", "POST /diag",
	} {
		t.Run(pattern, func(t *testing.T) {
			request(t, v1(pattern), "", "", http.StatusUnauthorized)
			request(t, v1(pattern), "Bearer invalid", "test-operator-key", http.StatusUnauthorized)
		})
	}

	for _, pattern := range []string{
		"POST /rules", "POST /config", "GET /servers/all", "POST /servers",
		"DELETE /servers/example", "POST /servers/health", "GET /users",
		"POST /users/example/subscription", "DELETE /users/example/subscription",
		"POST /users/example/ban", "DELETE /users/example/ban",
		"GET /admin/audit", "GET /admin/diag",
	} {
		t.Run(pattern, func(t *testing.T) {
			request(t, v1(pattern), "", "", http.StatusForbidden)
			request(t, v1(pattern), "Bearer user-session", "wrong-key", http.StatusForbidden)
		})
	}
}
