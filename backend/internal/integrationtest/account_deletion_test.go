package integrationtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/infrastructure/postgres"
)

func TestDeleteAccountKeepsFinancialRecords(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	h, _ := NewTestHandler(t, db)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	const email, password = "delete@example.test", "example-password"
	status, body, _ := postJSON(t, srv, "/api/v1/register", map[string]string{
		"email": email, "password": password, "device_id": "deletion-test",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("register status: %d", status)
	}
	tokens := decodeTokens(t, body)
	users := postgres.NewUserRepository(db)
	account, err := users.FindByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	orders := postgres.NewOrderRepository(db)
	payments := postgres.NewPaymentRepository(db)
	for _, id := range []string{"settled", "pending"} {
		order := &subscription.Order{ID: id, UserID: string(account.ID), PlanCode: subscription.PlanPersonalBasic,
			AmountRUB: 300, PeriodDays: 30, Currency: "XTR", CreatedAt: time.Now().UTC()}
		if err := orders.Create(ctx, order); err != nil {
			t.Fatal(err)
		}
		if err := payments.Create(ctx, &subscription.Payment{
			ID: id, UserID: order.UserID, OrderID: id, ProviderID: id, AmountRUB: order.AmountRUB,
			PeriodDays: order.PeriodDays, Provider: "telegram", Currency: order.Currency, CreatedAt: order.CreatedAt,
			Tariff: order.PlanCode, Status: subscription.PaymentPending,
		}); err != nil {
			t.Fatal(err)
		}
	}
	tgID := int64(123456)
	if _, credited, err := payments.Credit(ctx, "settled", "settled-charge", &tgID, time.Now()); err != nil || !credited {
		t.Fatalf("settlement: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO telemetry_events (user_id, rtt_millis, packet_loss_pct, relay_id, client_version, os, connect_millis, recorded_at)
		 VALUES ($1, 21, 0, 'test', 'test', 'test', 10, now())`,
		`INSERT INTO diag_events (user_id, host, recorded_at) VALUES ($1, 'test.example', now())`,
		`INSERT INTO admin_audit_log (id, action, target_type, target_id, detail)
		 VALUES ('delete-event', 'grant_premium', 'user', $1, '{"email":"delete@example.test","days":3}')`,
	} {
		if _, err := db.ExecContext(ctx, stmt, account.ID); err != nil {
			t.Fatal(err)
		}
	}
	deleteAccount := func(password string) int {
		t.Helper()
		raw, err := json.Marshal(map[string]string{"current_password": password})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/me", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res.Code
	}
	if code := deleteAccount("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong password returned %d", code)
	}
	if code := deleteAccount(password); code != http.StatusNoContent {
		t.Fatalf("confirmed deletion returned %d", code)
	}
	if _, err := users.FindByID(ctx, account.ID); err == nil {
		t.Fatal("account still exists")
	}
	var personalRows int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM telemetry_events WHERE user_id = $1) +
		(SELECT count(*) FROM diag_events WHERE user_id = $1) + (SELECT count(*) FROM user_devices WHERE user_id = $1) +
		(SELECT count(*) FROM admin_audit_log WHERE target_id = $1 OR detail ? 'email')`, account.ID).Scan(&personalRows); err != nil || personalRows != 0 {
		t.Fatalf("personal rows remaining: %d, %v", personalRows, err)
	}
	if _, credited, err := payments.Credit(ctx, "pending", "late-charge", &tgID, time.Now()); err != nil || credited {
		t.Fatalf("late payment changed access: %v, %v", credited, err)
	}
	for _, id := range []string{"settled", "pending"} {
		payment, err := payments.FindByID(ctx, id)
		if err != nil || payment.UserID != "" || payment.TelegramUserID != nil || payment.OrderID != id ||
			payment.AmountRUB != 300 || payment.Status != subscription.PaymentSucceeded {
			t.Fatalf("financial record not preserved: %s, %v", id, err)
		}
		order, err := orders.FindByID(ctx, id)
		if err != nil || order.UserID != "" || order.Status != subscription.OrderPaid {
			t.Fatalf("order was not anonymized and retained: %s, %v", id, err)
		}
	}
	if code, _, _ := postJSON(t, srv, "/api/v1/refresh", map[string]string{"refresh_token": tokens.RefreshToken}, nil); code != http.StatusUnauthorized {
		t.Fatalf("deleted account could refresh: %d", code)
	}
}
