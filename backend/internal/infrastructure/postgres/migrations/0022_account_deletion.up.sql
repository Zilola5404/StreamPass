ALTER TABLE payments DROP CONSTRAINT payments_user_id_fkey, ALTER COLUMN user_id DROP NOT NULL,
    ADD CONSTRAINT payments_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE orders DROP CONSTRAINT orders_user_id_fkey, ALTER COLUMN user_id DROP NOT NULL,
    ADD CONSTRAINT orders_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL;

DELETE FROM telemetry_events WHERE NOT EXISTS (SELECT 1 FROM users WHERE users.id = telemetry_events.user_id);
DELETE FROM diag_events WHERE NOT EXISTS (SELECT 1 FROM users WHERE users.id = diag_events.user_id);
ALTER TABLE telemetry_events ADD CONSTRAINT telemetry_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE diag_events ADD CONSTRAINT diag_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

UPDATE admin_audit_log SET detail = detail - 'email'
    WHERE target_type = 'user' AND detail ? 'email';
