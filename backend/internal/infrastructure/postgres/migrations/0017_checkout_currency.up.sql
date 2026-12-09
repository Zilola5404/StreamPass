CREATE UNIQUE INDEX idx_orders_resumable_pending_currency
    ON orders (user_id, plan_code, currency) WHERE resumable AND status = 'PENDING';
DROP INDEX idx_orders_resumable_pending;
