DROP INDEX users_due_subscription_reminder_idx;
ALTER TABLE users DROP COLUMN subscription_email_reminders, DROP COLUMN subscription_reminder_for;
