DROP TABLE referral_bonus_monthly;
ALTER TABLE users DROP COLUMN referral_code;
DROP FUNCTION new_referral_code();
