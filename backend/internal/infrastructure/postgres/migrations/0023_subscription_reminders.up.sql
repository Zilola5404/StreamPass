ALTER TABLE users ADD COLUMN subscription_email_reminders BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN subscription_reminder_for TIMESTAMPTZ;

CREATE INDEX users_due_subscription_reminder_idx ON users (subscription_active_until)
    WHERE subscription_email_reminders AND banned_at IS NULL;
