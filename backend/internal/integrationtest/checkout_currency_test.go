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
}
