package integrationtest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	billing "streampass/backend/internal/application/billing"
	paymentsvc "streampass/backend/internal/application/payments"
	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/http/handler"
	"streampass/backend/internal/infrastructure/postgres"
	"streampass/shared/logger"
)

func TestTelegramWebhookCreditsInvoiceOnce(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	now := time.Now().UTC()
	users := postgres.NewUserRepository(db)
	payments := postgres.NewPaymentRepository(db)
	account := user.NewUser("telegram-customer", "telegram@example.test", "test-hash", now)
	if err := users.Create(ctx, account); err != nil {
		t.Fatal(err)
	}
	invoice := &subscription.Payment{
		ID: "stars-invoice", ProviderID: "stars-invoice", UserID: string(account.ID),
		Provider: "telegram", Currency: "XTR", AmountRUB: 499, PeriodDays: 30,
		Tariff: "month", Status: subscription.PaymentPending, CreatedAt: now,
	}
	if err := payments.Create(ctx, invoice); err != nil {
		t.Fatal(err)
	}

	log := logger.New("telegram-test", "error")
	service := billing.NewService(users, payments, nil, nil, nil, billing.SystemClock{}, log)
	webhook := handler.NewPaymentsHandler(paymentsvc.NewService(service, nil, nil, users, payments, "", nil, log), "test-webhook")
	send := func(secret string, amount int) int {
		payload := fmt.Sprintf(`{"message":{"successful_payment":{"currency":"XTR","total_amount":%d,"invoice_payload":"stars-invoice","telegram_payment_charge_id":"stars-charge"}}}`, amount)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/payments/telegram/webhook", strings.NewReader(payload))
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		response := httptest.NewRecorder()
		webhook.HandleTelegramWebhook(response, req)
		return response.Code
	}
	if code := send("wrong-secret", 499); code != http.StatusForbidden {
		t.Fatalf("wrong secret: HTTP %d", code)
	}
	if code := send("test-webhook", 498); code != http.StatusBadRequest {
		t.Fatalf("wrong amount: HTTP %d", code)
	}
	pending, err := payments.FindByID(ctx, invoice.ID)
	if err != nil || pending.Status != subscription.PaymentPending {
		t.Fatalf("invalid webhook changed payment: %v", err)
	}
	for range 2 {
		if code := send("test-webhook", 499); code != http.StatusOK {
			t.Fatalf("valid webhook: HTTP %d", code)
		}
	}
	credited, err := users.FindByID(ctx, account.ID)
	expected := now.AddDate(0, 0, 30)
	if err != nil || credited.SubscriptionActiveUntil == nil || credited.SubscriptionActiveUntil.Sub(expected).Abs() > time.Minute {
		t.Fatalf("expected one 30-day credit: %+v, %v", credited.SubscriptionActiveUntil, err)
	}
}
