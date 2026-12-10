CREATE TABLE subscription_periods (
    payment_id TEXT PRIMARY KEY REFERENCES payments(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    plan_code TEXT NOT NULL,
    revoked_at TIMESTAMPTZ,
    CHECK (ends_at > starts_at)
);

CREATE INDEX subscription_periods_active_user_idx ON subscription_periods (user_id, starts_at DESC)
    WHERE revoked_at IS NULL;
