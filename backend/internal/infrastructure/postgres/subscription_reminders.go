package postgres

import (
	"context"

	"streampass/backend/internal/application/billing"
	"streampass/backend/internal/domain/user"
)

func (r *UserRepository) EmailReminderEnabled(ctx context.Context, id user.ID) (bool, error) {
	var enabled bool
	err := r.db.QueryRowContext(ctx, `SELECT subscription_email_reminders FROM users WHERE id = $1`, id).Scan(&enabled)
	return enabled, err
}

func (r *UserRepository) SetEmailReminderEnabled(ctx context.Context, id user.ID, enabled bool) error {
	result, err := r.db.ExecContext(ctx, `UPDATE users SET subscription_email_reminders = $2 WHERE id = $1`, id, enabled)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return user.ErrNotFound(string(id))
	}
	return err
}

func (r *UserRepository) ClaimSubscriptionReminders(ctx context.Context) ([]billing.SubscriptionReminder, error) {
	rows, err := r.db.QueryContext(ctx, `WITH due AS (
		SELECT id FROM users WHERE subscription_email_reminders AND banned_at IS NULL
			AND subscription_active_until > now() AND subscription_active_until <= now() + interval '24 hours'
			AND subscription_reminder_for IS DISTINCT FROM subscription_active_until
			ORDER BY subscription_active_until, id LIMIT 32 FOR UPDATE SKIP LOCKED
	)
	UPDATE users SET subscription_reminder_for = subscription_active_until FROM due WHERE users.id = due.id
	RETURNING users.id, email, subscription_active_until, COALESCE(entitlement_source = 'trial', false)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reminders []billing.SubscriptionReminder
	for rows.Next() {
		var candidate billing.SubscriptionReminder
		if err := rows.Scan(&candidate.UserID, &candidate.Email, &candidate.ExpiresAt, &candidate.Trial); err != nil {
			return nil, err
		}
		reminders = append(reminders, candidate)
	}
	return reminders, rows.Err()
}

func (r *UserRepository) CanSendSubscriptionReminder(ctx context.Context, reminder billing.SubscriptionReminder) (bool, error) {
	var eligible bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND email = $2
		AND subscription_email_reminders AND banned_at IS NULL AND subscription_active_until = $3
		AND subscription_active_until > now())`, reminder.UserID, reminder.Email, reminder.ExpiresAt).Scan(&eligible)
	return eligible, err
}
