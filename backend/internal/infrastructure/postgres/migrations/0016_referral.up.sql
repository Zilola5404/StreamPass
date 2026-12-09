ALTER TABLE users
    ADD COLUMN referred_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN referral_rewarded_at TIMESTAMPTZ,
    ADD CONSTRAINT users_referral_not_self CHECK (referred_by IS DISTINCT FROM id);
CREATE INDEX users_referred_by_idx ON users(referred_by) WHERE referred_by IS NOT NULL;
