-- Accounts removed since the up migration cannot be relinked. SET NOT NULL fails safely if any exist.
ALTER TABLE payments DROP CONSTRAINT payments_user_id_fkey, ALTER COLUMN user_id SET NOT NULL,
    ADD CONSTRAINT payments_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);
ALTER TABLE orders DROP CONSTRAINT orders_user_id_fkey, ALTER COLUMN user_id SET NOT NULL,
    ADD CONSTRAINT orders_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE telemetry_events DROP CONSTRAINT telemetry_user_id_fkey;
ALTER TABLE diag_events DROP CONSTRAINT diag_user_id_fkey;
