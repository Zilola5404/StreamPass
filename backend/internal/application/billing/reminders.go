package billing

import (
	"context"
	"log/slog"
	"time"

	"streampass/backend/internal/domain/user"
	apperrors "streampass/shared/errors"
	"streampass/shared/logger"
)

type SubscriptionReminder struct {
	UserID    user.ID
	Email     string
	ExpiresAt time.Time
	Trial     bool
}

type ReminderStore interface {
	EmailReminderEnabled(context.Context, user.ID) (bool, error)
	SetEmailReminderEnabled(context.Context, user.ID, bool) error
	ClaimSubscriptionReminders(context.Context) ([]SubscriptionReminder, error)
	CanSendSubscriptionReminder(context.Context, SubscriptionReminder) (bool, error)
}

type ReminderSender interface {
	SendSubscriptionReminder(context.Context, string, time.Time, bool) error
}

type Reminders struct {
	store  ReminderStore
	sender ReminderSender
	log    *logger.Logger
}

func NewReminders(store ReminderStore, sender ReminderSender, log *logger.Logger) *Reminders {
	return &Reminders{store: store, sender: sender, log: log.With("subscription_reminders")}
}

func (s *Reminders) Available() bool { return s.sender != nil }

func (s *Reminders) Enabled(ctx context.Context, id user.ID) (bool, error) {
	return s.store.EmailReminderEnabled(ctx, id)
}

func (s *Reminders) SetEnabled(ctx context.Context, id user.ID, enabled bool) error {
	if enabled && !s.Available() {
		return apperrors.New(apperrors.CodeUnavailable, "Напоминания по почте пока недоступны")
	}
	return s.store.SetEmailReminderEnabled(ctx, id, enabled)
}

func (s *Reminders) Run(ctx context.Context) {
	if !s.Available() {
		return
	}
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.SendDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Reminders) SendDue(ctx context.Context) {
	if !s.Available() {
		return
	}
	checks, cancelChecks := context.WithTimeout(ctx, 10*time.Second)
	reminders, err := s.store.ClaimSubscriptionReminders(checks)
	cancelChecks()
	if err != nil {
		s.log.Error(ctx, err)
		return
	}
	for _, reminder := range reminders {
		if ctx.Err() != nil {
			return
		}
		attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
		allowed, err := s.store.CanSendSubscriptionReminder(attempt, reminder)
		if err == nil && allowed {
			err = s.sender.SendSubscriptionReminder(attempt, reminder.Email, reminder.ExpiresAt, reminder.Trial)
		}
		cancel()
		if err != nil {
			s.log.Error(ctx, err, slog.String("user_id", string(reminder.UserID)))
		}
	}
}
