package integrationtest

import (
	"context"
	"testing"
	"time"

	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/postgres"
)

func TestPaymentPlanOnlyAppliesDuringPurchasedPeriod(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	users := postgres.NewUserRepository(db)
	payments := postgres.NewPaymentRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	account := user.NewUser("period-buyer", "periods@example.test", "mock", now)
	if err := users.Create(ctx, account); err != nil {
		t.Fatal(err)
	}
	credit := func(id, plan string, days int) {
		t.Helper()
		if err := payments.Create(ctx, &subscription.Payment{
			ID: id, UserID: string(account.ID), ProviderID: id, AmountRUB: 300, PeriodDays: days,
			Status: subscription.PaymentPending, Tariff: plan, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := payments.Credit(ctx, id, "", nil, now); err != nil || !ok {
			t.Fatalf("credit %s: %v", id, err)
		}
	}
	credit("basic-year", subscription.PlanPersonalBasic, 365)
	credit("pro-month", subscription.PlanPersonalPro, 30)

	got, err := users.FindByID(ctx, account.ID)
	wantExpiry := now.Add(395 * 24 * time.Hour)
	if err != nil || got.SubscriptionActiveUntil == nil || !got.SubscriptionActiveUntil.Equal(wantExpiry) ||
		got.PlanCode != subscription.PlanPersonalBasic {
		t.Fatalf("new Pro payment changed the existing Basic period: %+v, %v", got, err)
	}
	var starts, ends time.Time
	if err := db.QueryRowContext(ctx, `SELECT starts_at, ends_at FROM subscription_periods WHERE payment_id = 'pro-month'`).
		Scan(&starts, &ends); err != nil || !starts.Equal(now.Add(365*24*time.Hour)) || !ends.Equal(wantExpiry) {
		t.Fatalf("incorrect Pro schedule: %v to %v, %v", starts, ends, err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE subscription_periods
		SET starts_at = starts_at - interval '366 days', ends_at = ends_at - interval '366 days'`); err != nil {
		t.Fatal(err)
	}
	got, err = users.FindByID(ctx, account.ID)
	if err != nil || got.PlanCode != subscription.PlanPersonalPro {
		t.Fatalf("plan did not switch when next period began: %+v, %v", got, err)
	}
	if err := users.ClearSubscription(ctx, account.ID, now); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM subscription_periods WHERE revoked_at IS NULL").
		Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("revoked account retains scheduled paid periods: %d, %v", remaining, err)
	}
}
