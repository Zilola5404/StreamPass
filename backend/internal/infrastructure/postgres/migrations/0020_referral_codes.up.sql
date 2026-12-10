CREATE FUNCTION new_referral_code() RETURNS text
LANGUAGE sql VOLATILE AS $$
    WITH entropy AS (SELECT uuid_send(gen_random_uuid()) AS bytes)
    SELECT string_agg(
        substr('0123456789ABCDEFGHJKMNPQRSTVWXYZ', 1 + (get_byte(bytes, i) & 31), 1),
        '' ORDER BY i
    )
    FROM entropy CROSS JOIN generate_series(8, 15) AS byte_index(i);
$$;

ALTER TABLE users ADD COLUMN referral_code text;
ALTER TABLE users ADD CONSTRAINT users_referral_code_key UNIQUE (referral_code);

DO $$
DECLARE
    account_id text;
BEGIN
    FOR account_id IN SELECT id FROM users LOOP
        LOOP
            BEGIN
                UPDATE users SET referral_code = new_referral_code() WHERE id = account_id;
                EXIT;
            EXCEPTION WHEN unique_violation THEN
                NULL; -- Generate a different code on collision.
            END;
        END LOOP;
    END LOOP;
END $$;

ALTER TABLE users ALTER COLUMN referral_code SET DEFAULT new_referral_code();
ALTER TABLE users ALTER COLUMN referral_code SET NOT NULL;
CREATE TABLE referral_bonus_monthly (
    inviter_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    month_start date NOT NULL,
    awarded integer NOT NULL CHECK (awarded BETWEEN 1 AND 5),
    PRIMARY KEY (inviter_id, month_start)
);

INSERT INTO referral_bonus_monthly (inviter_id, month_start, awarded)
SELECT referred_by, date_trunc('month', referral_rewarded_at AT TIME ZONE 'UTC')::date, LEAST(count(*), 5)
FROM users
WHERE referred_by IS NOT NULL AND referral_rewarded_at IS NOT NULL
GROUP BY 1, 2;
