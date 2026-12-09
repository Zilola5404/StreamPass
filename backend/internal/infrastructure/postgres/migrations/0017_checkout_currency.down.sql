WITH ranked AS (
    SELECT id, row_number() OVER (PARTITION BY user_id, plan_code ORDER BY created_at DESC, id DESC) AS position
    FROM orders WHERE resumable AND status = 'PENDING'
)
UPDATE orders SET resumable = FALSE FROM ranked
WHERE orders.id = ranked.id AND ranked.position > 1;
CREATE UNIQUE INDEX idx_orders_resumable_pending
    ON orders (user_id, plan_code) WHERE resumable AND status = 'PENDING';
DROP INDEX idx_orders_resumable_pending_currency;
