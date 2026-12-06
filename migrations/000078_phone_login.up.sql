-- T68: autentificare cu numărul de telefon. Telefonul e text liber („+40 722 123 456”, „0722123456”,
-- „+373 69 100 001”); cheia lui e numărul național, fără prefixul de țară (România 40, Moldova 373)
-- și fără 0-ul din față, ca toate formele aceluiași număr să dea aceeași cheie.
CREATE OR REPLACE FUNCTION phone_key(raw TEXT) RETURNS TEXT
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT NULLIF(CASE
        WHEN intl THEN CASE
            WHEN i LIKE '40%' THEN substr(i, 3)
            WHEN i LIKE '373%' THEN substr(i, 4)
            ELSE i
        END
        WHEN d LIKE '0%' THEN substr(d, 2)
        ELSE d
    END, '')
    FROM (
        SELECT d,
               (BTRIM(COALESCE(raw, '')) LIKE '+%' OR d LIKE '00%') AS intl,
               CASE WHEN d LIKE '00%' THEN substr(d, 3) ELSE d END AS i
        FROM (SELECT regexp_replace(COALESCE(raw, ''), '\D', '', 'g') AS d) digits
    ) parts
$$;

-- Dacă două profiluri au deja același număr, doar primul (după id) îl poate folosi la autentificare.
UPDATE user_profiles up SET phone = NULL
WHERE EXISTS (
    SELECT 1 FROM user_profiles other
    WHERE phone_key(other.phone) = phone_key(up.phone) AND other.user_id < up.user_id
);

ALTER TABLE user_profiles
    ADD COLUMN phone_key TEXT GENERATED ALWAYS AS (phone_key(phone)) STORED;

-- Un număr de telefon aparține unui singur cont.
CREATE UNIQUE INDEX user_profiles_phone_key_unique ON user_profiles (phone_key) WHERE phone_key IS NOT NULL;
