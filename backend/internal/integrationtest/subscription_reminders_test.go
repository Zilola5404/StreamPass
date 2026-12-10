package integrationtest

import (
	"context"
	"testing"
	"time"

	"streampass/backend/internal/application/billing"
	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/postgres"
	"streampass/shared/logger"
)

type reminderRecorder struct{ recipients []string }

func (r *reminderRecorder) SendSubscriptionReminder(_ context.Context, email string, _ time.Time, _ bool) error {
	r.recipients = append(r.recipients, email)
	return nil
}

func TestSubscriptionRemindersAndPurchaseFunnel(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	users := postgres.NewUserRepository(db)
	payments := postgres.NewPaymentRepository(db)
	orders := postgres.NewOrderRepository(db)
	now := time.Now().UTC()
	for _, name := range []string{"opted-in", "opted-out"} {
		account := user.NewUser(user.ID(name), name+"@example.test", "mock", now)
		trialEnd := now.Add(time.Hour)
		account.EntitlementSource = "trial"
		account.TrialEndsAt = &trialEnd
		account.SubscriptionActiveUntil = &trialEnd
		if err := users.Create(ctx, account); err != nil {
			t.Fatal(err)
		}
		if enabled, err := users.EmailReminderEnabled(ctx, account.ID); err != nil || enabled {
			t.Fatalf("email reminders should start disabled: %v", err)
		}
	}
	log := logger.New("reminder-test", "error")
	if err := billing.NewReminders(users, nil, log).SetEnabled(ctx, "opted-in", true); err == nil {
		t.Fatal("email reminders accepted while sender was disabled")
	}
	sender := &reminderRecorder{}
	reminders := billing.NewReminders(users, sender, log)
	if err := reminders.SetEnabled(ctx, "opted-in", true); err != nil {
		t.Fatal(err)
	}
	reminders.SendDue(ctx)
	reminders.SendDue(ctx)
	if len(sender.recipients) != 1 || sender.recipients[0] != "opted-in@example.test" {
		t.Fatal("reminders must respect consent and send once per expiry")
	}
	if err := orders.Create(ctx, &subscription.Order{ID: "checkout", UserID: "opted-in",
		PlanCode: subscription.PlanPersonalBasic, AmountRUB: 300, PeriodDays: 30, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := payments.Create(ctx, &subscription.Payment{ID: "receipt", UserID: "opted-in", ProviderID: "receipt",
		OrderID: "checkout", AmountRUB: 300, PeriodDays: 30, Tariff: subscription.PlanPersonalBasic,
		Status: subscription.PaymentPending, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, credited, err := payments.Credit(ctx, "receipt", "", nil, now); err != nil || !credited {
		t.Fatalf("credit failed: %v", err)
	}
	counts, err := payments.PurchaseFunnel(ctx)
	if err != nil || counts != [3]int64{2, 1, 1} {
		t.Fatalf("registration, checkout and payment totals = %v, %v", counts, err)
	}
}
