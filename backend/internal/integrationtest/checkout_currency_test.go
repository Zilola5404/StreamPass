package integrationtest

import (
	"context"
	"testing"
	"time"

	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/postgres"
)

func TestResumeCheckoutUsesOrderCurrency(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	now := time.Now().UTC()
	users := postgres.NewUserRepository(db)
	orders := postgres.NewOrderRepository(db)
	account := user.NewUser("currency-customer", "currency@example.test", "test-hash", now)
	if err := users.Create(ctx, account); err != nil {
		t.Fatal(err)
	}
	create := func(id, currency string, amount int64) *subscription.Order {
		t.Helper()
		order := &subscription.Order{ID: id, UserID: string(account.ID), PlanCode: subscription.PlanPersonalBasic, AmountRUB: amount, Currency: currency, PeriodDays: 30, CreatedAt: now}
		if err := orders.ResumeOrCreate(ctx, order); err != nil {
			t.Fatal(err)
		}
		return order
	}
	old := create("old-order", "RUB", 300)
	current := create("stars-order", "XTR", 499)
	retry := create("retry-order", "XTR", 599)
	if old.ID == current.ID || current.Currency != "XTR" || current.AmountRUB != 499 || retry.ID != current.ID || retry.AmountRUB != current.AmountRUB {
		t.Fatalf("unexpected checkout reuse: old=%+v current=%+v retry=%+v", old, current, retry)
	}
	if _, claimed, err := orders.ClaimCheckout(ctx, current.ID); err != nil || !claimed {
		t.Fatalf("claim checkout: %v, %v", claimed, err)
	}
	payments := postgres.NewPaymentRepository(db)
	if err := payments.Create(ctx, &subscription.Payment{
		ID: "draft", ProviderID: "draft", UserID: string(account.ID), OrderID: current.ID,
		AmountRUB: current.AmountRUB, PeriodDays: 30, Status: subscription.PaymentPending,
		Provider: "telegram", Currency: "XTR", Tariff: current.PlanCode, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := orders.ReleaseCheckout(ctx, current.ID); err != nil {
		t.Fatal(err)
	}
	draft, err := payments.FindByID(ctx, "draft")
	if err != nil || draft.Status != subscription.PaymentFailed {
		t.Fatalf("unpublished invoice was not canceled: %+v, %v", draft, err)
	}
	if _, claimed, err := orders.ClaimCheckout(ctx, current.ID); err != nil || !claimed {
		t.Fatalf("retry checkout: %v, %v", claimed, err)
	}
	const published = "https://example.test/checkout"
	if err := orders.SaveCheckoutURL(ctx, current.ID, published); err != nil {
		t.Fatal(err)
	}
	if err := orders.ReleaseCheckout(ctx, current.ID); err != nil {
		t.Fatal(err)
	}
	if url, claimed, err := orders.ClaimCheckout(ctx, current.ID); err != nil || claimed || url != published {
		t.Fatalf("published checkout changed: %q, %v, %v", url, claimed, err)
	}
}
