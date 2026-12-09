ALTER TABLE orders ADD COLUMN resumable BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX idx_orders_resumable_pending
    ON orders (user_id, plan_code) WHERE resumable AND status = 'PENDING';
