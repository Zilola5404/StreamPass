// Package router wires every backend module's HTTP handler onto routes,
// using the standard library's http.ServeMux (Go 1.22+ supports method and
// wildcard patterns natively, e.g. "POST /rules"), so no third-party
// router was vendored (KISS/YAGNI — see the project's other
// dependency-free infrastructure for the same rationale).
package router

import (
	"context"
	"net/http"
	"strings"
	"time"

	"streampass/backend/internal/infrastructure/http/handler"
	"streampass/backend/internal/infrastructure/http/middleware"
	"streampass/backend/internal/infrastructure/metrics"
	"streampass/shared/logger"
)

// apiV1Prefix versions every business endpoint per ТЗ §13 ("Все API
// должны иметь версионирование (/api/v1/...)").
const apiV1Prefix = "/api/v1"

// v1 rewrites a ServeMux pattern like "GET /rules" into
// "GET /api/v1/rules" — every route below states its path once, and this
// keeps the prefix change in exactly one place instead of hand-editing
// every literal string.
func v1(pattern string) string {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return apiV1Prefix + pattern
	}
	return method + " " + apiV1Prefix + path
}

// Deps carries every handler and cross-cutting dependency the router needs
// to wire up. A single struct keeps main.go's construction call readable
// (Dependency Injection: composition root pattern).
type Deps struct {
	Auth      *handler.AuthHandler
	Rule      *handler.RuleHandler
	Relay     *handler.RelayHandler
	Telemetry *handler.TelemetryHandler
	Config    *handler.ConfigHandler
	Billing   *handler.BillingHandler
	Payments  *handler.PaymentsHandler
	Exclusion *handler.ExclusionHandler
	Health    *handler.HealthHandler
	Admin     *handler.AdminHandler
	Diag      *handler.DiagHandler

	TokenVerifier  middleware.TokenVerifier
	AdminKey       string
	AdminOperators []middleware.AdminCredential
	Log            *logger.Logger
	PurchaseFunnel func(context.Context) ([3]int64, error)

	// PublicRateLimit / AuthRateLimit let stricter limits apply to
	// unauthenticated, credential-guessing-prone endpoints (login,
	// register) than to normal authenticated traffic.
	PublicRateLimit int
	PublicWindow    time.Duration
}

// New builds the fully-wired root http.Handler.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()

	authMW := middleware.RequireAuth(d.TokenVerifier)
	adminLimit := middleware.NewRateLimiter(120, time.Minute)
	adminMW := middleware.Chain(middleware.RequireAdminKey(d.AdminKey, d.AdminOperators...), adminLimit.AdminMiddleware())
	strictLimiter := middleware.NewRateLimiter(d.PublicRateLimit, d.PublicWindow)

	// --- Public, unauthenticated endpoints ---
	// /health is intentionally available both bare (for load balancer /
	// orchestrator probes, which conventionally expect an unversioned
	// path) and under /api/v1 (for spec-literal compliance) — the two
	// share one handler, so there's nothing to keep in sync.
	mux.HandleFunc("GET /health", d.Health.Check)
	mux.HandleFunc(v1("GET /health"), d.Health.Check)
	mux.HandleFunc("GET /ready", d.Health.Ready)
	mux.HandleFunc(v1("GET /ready"), d.Health.Ready)
	metricsHandler := func(w http.ResponseWriter, r *http.Request) {
		metrics.Handler(w, r)
		d.Health.WriteReadinessMetric(w, r)
		if d.PurchaseFunnel != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			counts, err := d.PurchaseFunnel(ctx)
			if err == nil {
				metrics.WritePurchaseFunnel(w, counts)
			} else {
				d.Log.Error(ctx, err)
			}
		}
	}
	mux.HandleFunc("GET /metrics", metricsHandler)
	mux.HandleFunc(v1("GET /metrics"), metricsHandler)
	mux.HandleFunc(v1("GET /rules"), d.Rule.GetLatest)
	mux.HandleFunc(v1("GET /config"), d.Config.GetLatest)
	mux.HandleFunc(v1("GET /regions"), d.Relay.ListRegions)
	mux.Handle(v1("POST /payments/webhook"), strictLimiter.Middleware()(http.HandlerFunc(d.Billing.HandleWebhook)))
	mux.Handle(v1("POST /payments/platega/webhook"), strictLimiter.Middleware()(http.HandlerFunc(d.Billing.HandlePlategaWebhook)))
	if d.Payments != nil {
		mux.Handle(v1("POST /payments/telegram/webhook"), strictLimiter.Middleware()(http.HandlerFunc(d.Payments.HandleTelegramWebhook)))
	}

	// --- Auth endpoints (stricter rate limit: brute-force resistance) ---
	mux.Handle(v1("POST /register"), strictLimiter.Middleware()(http.HandlerFunc(d.Auth.Register)))
	mux.Handle(v1("POST /login"), strictLimiter.Middleware()(http.HandlerFunc(d.Auth.Login)))
	mux.Handle(v1("POST /logout"), strictLimiter.Middleware()(http.HandlerFunc(d.Auth.Logout)))
	mux.Handle(v1("POST /refresh"), strictLimiter.Middleware()(http.HandlerFunc(d.Auth.Refresh)))
	mux.Handle(v1("POST /password/forgot"), strictLimiter.Middleware()(http.HandlerFunc(d.Auth.ForgotPassword)))
	mux.Handle(v1("POST /password/reset"), strictLimiter.Middleware()(http.HandlerFunc(d.Auth.ResetPassword)))

	// --- Authenticated client endpoints ---
	// GET /servers now returns each relay's ConnectionConfig (a real VPN
	// connection secret), so — unlike the other GET endpoints above — it
	// must never be reachable without a valid access token.
	mux.Handle(v1("GET /me"), authMW(http.HandlerFunc(d.Auth.GetProfile)))
	mux.Handle(v1("PUT /me/password"), authMW(http.HandlerFunc(d.Auth.ChangePassword)))
	mux.Handle(v1("DELETE /me"), strictLimiter.Middleware()(authMW(http.HandlerFunc(d.Auth.DeleteAccount))))
	mux.Handle(v1("GET /me/devices"), authMW(http.HandlerFunc(d.Auth.ListDevices)))
	mux.Handle(v1("DELETE /me/devices/{id}"), authMW(http.HandlerFunc(d.Auth.RevokeDevice)))
	mux.Handle(v1("GET /servers"), authMW(http.HandlerFunc(d.Relay.ListAvailable)))
	mux.Handle(v1("POST /telemetry"), authMW(http.HandlerFunc(d.Telemetry.Record)))
	mux.Handle(v1("GET /plans"), authMW(http.HandlerFunc(d.Billing.ListPlans)))
	mux.Handle(v1("GET /payments"), authMW(http.HandlerFunc(d.Billing.ListPayments)))
	mux.Handle(v1("POST /orders"), authMW(http.HandlerFunc(d.Billing.CreateOrder)))
	mux.Handle(v1("POST /payments"), authMW(http.HandlerFunc(d.Billing.CreatePayment)))
	if d.Payments != nil {
		mux.Handle(v1("POST /payments/telegram/create"), authMW(http.HandlerFunc(d.Payments.CreateTelegramPayment)))
	}
	mux.Handle(v1("GET /subscription"), authMW(http.HandlerFunc(d.Billing.GetSubscription)))
	mux.Handle(v1("GET /subscription/reminders"), authMW(http.HandlerFunc(d.Billing.GetReminders)))
	mux.Handle(v1("PUT /subscription/reminders"), authMW(http.HandlerFunc(d.Billing.UpdateReminders)))
	mux.Handle(v1("POST /subscription/referral/rotate"), authMW(http.HandlerFunc(d.Billing.RotateReferralCode)))
	mux.Handle(v1("POST /subscription/cancel"), authMW(http.HandlerFunc(d.Billing.CancelSubscription)))
	mux.Handle(v1("GET /exclusions"), authMW(http.HandlerFunc(d.Exclusion.List)))
	mux.Handle(v1("PUT /exclusions"), authMW(http.HandlerFunc(d.Exclusion.Replace)))
	mux.Handle(v1("POST /diag"), authMW(http.HandlerFunc(d.Diag.RecordBatch)))

	// --- Admin / operator-only endpoints ---
	mux.Handle(v1("POST /rules"), adminMW(http.HandlerFunc(d.Rule.Publish)))
	mux.Handle(v1("POST /config"), adminMW(http.HandlerFunc(d.Config.Publish)))
	mux.Handle(v1("GET /servers/all"), adminMW(http.HandlerFunc(d.Relay.ListAll)))
	mux.Handle(v1("POST /servers"), adminMW(http.HandlerFunc(d.Relay.Register)))
	mux.Handle(v1("DELETE /servers/{id}"), adminMW(http.HandlerFunc(d.Relay.Delete)))
	mux.Handle(v1("POST /servers/health"), adminMW(http.HandlerFunc(d.Relay.RecordHealthCheck)))
	mux.Handle(v1("GET /users"), adminMW(http.HandlerFunc(d.Admin.ListUsers)))
	mux.Handle(v1("POST /users/{id}/subscription"), adminMW(http.HandlerFunc(d.Admin.GrantPremium)))
	mux.Handle(v1("DELETE /users/{id}/subscription"), adminMW(http.HandlerFunc(d.Admin.RevokePremium)))
	mux.Handle(v1("POST /users/{id}/ban"), adminMW(http.HandlerFunc(d.Admin.BanUser)))
	mux.Handle(v1("DELETE /users/{id}/ban"), adminMW(http.HandlerFunc(d.Admin.UnbanUser)))
	mux.Handle(v1("GET /admin/audit"), adminMW(http.HandlerFunc(d.Admin.ListAudit)))
	mux.Handle(v1("GET /admin/diag"), adminMW(http.HandlerFunc(d.Diag.ListAdmin)))

	return middleware.Chain(
		metrics.Middleware,
		middleware.Recover(d.Log),
		middleware.Logging(d.Log),
		middleware.LimitBody(1<<20),
	)(mux)
}
