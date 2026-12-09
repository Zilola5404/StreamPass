DROP INDEX users_referred_by_idx;
ALTER TABLE users DROP CONSTRAINT users_referral_not_self,
    DROP COLUMN referral_rewarded_at, DROP COLUMN referred_by;
