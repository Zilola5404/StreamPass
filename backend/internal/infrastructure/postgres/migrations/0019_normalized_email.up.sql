-- Refuse the migration on a collision without selecting one of the accounts.
LOCK TABLE users IN SHARE MODE;

DO $$
DECLARE
    collision_groups integer;
BEGIN
    SELECT count(*) INTO collision_groups FROM (
        SELECT lower(btrim(email))
        FROM users
        GROUP BY 1
        HAVING count(*) > 1
    ) AS duplicates;

    IF collision_groups > 0 THEN
        RAISE EXCEPTION 'resolve % duplicate email groups before applying normalized email uniqueness', collision_groups;
    END IF;
END $$;

CREATE UNIQUE INDEX users_normalized_email_uidx ON users (lower(btrim(email)));
