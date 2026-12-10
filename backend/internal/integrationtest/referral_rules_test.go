package integrationtest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/postgres"
)

func TestReferralCodeRotatesAndDoesNotExposeAccountID(t *testing.T) {
	db := StartPostgres(t)
	handler, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	status, body, raw := postJSON(t, srv, "/api/v1/register",
		map[string]string{"email": "inviter@example.test", "password": "password123"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register: %d %s", status, raw)
	}
	headers := map[string]string{"Authorization": "Bearer " + decodeTokens(t, body).AccessToken}
	status, raw = getJSON(t, srv, "/api/v1/subscription", headers)
	var info struct {
		Code string `json:"referral_code"`
	}
	valid := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{8}$`)
	if status != http.StatusOK || json.Unmarshal(raw, &info) != nil || !valid.MatchString(info.Code) {
		t.Fatalf("subscription did not return a short code: %d %s", status, raw)
	}

	status, body, raw = postJSON(t, srv, "/api/v1/subscription/referral/rotate", nil, headers)
	newCode, _ := body["referral_code"].(string)
	if status != http.StatusOK || !valid.MatchString(newCode) || newCode == info.Code {
		t.Fatalf("referral was not rotated: %d %s", status, raw)
	}
	request := map[string]string{"email": "friend@example.test", "password": "password123", "referral_code": info.Code}
	if status, _, _ := postJSON(t, srv, "/api/v1/register", request, nil); status != http.StatusBadRequest {
		t.Fatalf("old referral code still accepted: %d", status)
	}
	request["referral_code"] = strings.ToLower(newCode)
	if status, _, raw := postJSON(t, srv, "/api/v1/register", request, nil); status != http.StatusCreated {
		t.Fatalf("new referral code rejected: %d %s", status, raw)
	}
	var linked bool
	if err := db.QueryRow(`SELECT friend.referred_by = inviter.id
		FROM users friend, users inviter WHERE friend.email = $1 AND inviter.email = $2`,
		request["email"], "inviter@example.test").Scan(&linked); err != nil || !linked {
		t.Fatalf("friend was not linked to the inviter: %v", err)
	}
}

func TestReferralCreditEnforcesPeriodIdentityAndMonthlyLimit(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	users := postgres.NewUserRepository(db)
	payments := postgres.NewPaymentRepository(db)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	createAccount := func(id string, inviter *user.ID) {
		t.Helper()
		u := user.NewUser(user.ID(id), id+"@example.test", "test-hash", now)
		u.ReferredBy = inviter
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	createPayment := func(buyer string, days int) {
		t.Helper()
		if err := payments.Create(ctx, &subscription.Payment{
			ID: buyer, ProviderID: "referral-" + buyer, UserID: buyer, AmountRUB: 100,
			PeriodDays: days, Status: subscription.PaymentPending, Tariff: subscription.PlanPersonalBasic, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	inviter := user.ID("inviter")
	createAccount(string(inviter), nil)
	createPayment(string(inviter), 30)
	tgID := int64(12345)
	if _, _, err := payments.Credit(ctx, string(inviter), "telegram-owner", &tgID, now); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"day", "shared-device", "shared-payment"} {
		createAccount(id, &inviter)
		period := 30
		if id == "day" {
			period = 1
		}
		createPayment(id, period)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO user_devices (id, user_id, device_id, created_at, last_seen_at) VALUES
		('d1', 'inviter', 'same-device', $1, $1), ('d2', 'shared-device', 'same-device', $1, $1)`, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		id string
		tg *int64
	}{{"day", nil}, {"shared-device", nil}, {"shared-payment", &tgID}} {
		if _, ok, err := payments.Credit(ctx, p.id, "charge-"+p.id, p.tg, now); err != nil || !ok {
			t.Fatalf("valid payment did not settle: %s, %v", p.id, err)
		}
	}

	results := make(chan error, 6)
	for i := range 6 {
		id := fmt.Sprintf("friend-%d", i)
		createAccount(id, &inviter)
		createPayment(id, 30)
		go func() {
			_, ok, err := payments.Credit(ctx, id, "", nil, now)
			if err == nil && !ok {
				err = fmt.Errorf("payment %s was not credited", id)
			}
			results <- err
		}()
	}
	for range 6 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var monthly, rejected int
	if err := db.QueryRowContext(ctx, `SELECT awarded FROM referral_bonus_monthly WHERE inviter_id = $1`, inviter).Scan(&monthly); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM users
		WHERE id IN ('day', 'shared-device', 'shared-payment') AND referral_rewarded_at IS NOT NULL`).Scan(&rejected); err != nil {
		t.Fatal(err)
	}
	if monthly != 5 || rejected != 0 {
		t.Fatalf("expected five qualifying rewards and no rejected rewards, got %d and %d", monthly, rejected)
	}
	rewarded, err := users.FindByID(ctx, inviter)
	want := now.Add((30*24 + 5*72) * time.Hour)
	if err != nil || rewarded.SubscriptionActiveUntil == nil || !rewarded.SubscriptionActiveUntil.Equal(want) {
		t.Fatalf("inviter expiry did not reflect the exact monthly bonus: %+v, %v", rewarded, err)
	}
}
