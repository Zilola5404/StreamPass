package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAdminLimitUsesVerifiedOperator(t *testing.T) {
	limit := NewRateLimiter(1, time.Minute)
	auth := RequireAdminKey("primary-test-key", AdminCredential{Actor: "operator", Key: "operator-test-key"})
	h := Chain(auth, limit.AdminMiddleware())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(AdminActorFromContext(r.Context())))
	}))
	call := func(key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Header.Set("X-Admin-Key", key)
		req.Header.Set("X-Admin-Actor", "spoofed")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	if got := call("wrong"); got.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated call: %d", got.Code)
	}
	if got := call("operator-test-key"); got.Code != http.StatusOK || got.Body.String() != "operator" {
		t.Fatalf("operator identity: %d, %q", got.Code, got.Body.String())
	}
	if got := call("operator-test-key"); got.Code != http.StatusTooManyRequests {
		t.Fatalf("operator limit: %d", got.Code)
	}
	if got := call("primary-test-key"); got.Code != http.StatusOK || got.Body.String() == "spoofed" {
		t.Fatalf("primary credential should use its own limit and actor: %d, %q", got.Code, got.Body.String())
	}
}

func TestRateLimiter_AllowsUpToLimitThenBlocks(t *testing.T) {
	rl := NewRateLimiter(3, time.Minute)

	for i := 0; i < 3; i++ {
		if !rl.allow("1.2.3.4") {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	if rl.allow("1.2.3.4") {
		t.Error("4th request should be blocked")
	}
}

func TestRateLimiter_DistinctKeysHaveIndependentBudgets(t *testing.T) {
	rl := NewRateLimiter(1, time.Minute)

	if !rl.allow("1.1.1.1") {
		t.Error("first request for 1.1.1.1 should be allowed")
	}
	if !rl.allow("2.2.2.2") {
		t.Error("first request for 2.2.2.2 should be allowed, independent budget")
	}
	if rl.allow("1.1.1.1") {
		t.Error("second request for 1.1.1.1 should be blocked")
	}
}

func TestRateLimiter_ResetsAfterWindow(t *testing.T) {
	rl := NewRateLimiter(1, 10*time.Millisecond)

	if !rl.allow("3.3.3.3") {
		t.Fatal("first request should be allowed")
	}
	if rl.allow("3.3.3.3") {
		t.Fatal("second request within window should be blocked")
	}
	time.Sleep(20 * time.Millisecond)
	if !rl.allow("3.3.3.3") {
		t.Error("request after window elapses should be allowed again")
	}
}
