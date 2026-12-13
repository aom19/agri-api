-- T140: adresa de e-mail nu ține cont de majuscule sau de spații la capete: un singur cont pe
-- adresă. Dacă există deja conturi care diferă doar prin atât, migrația se oprește și le arată;
-- care rămâne decide administratorul.
DO $$
DECLARE duplicates TEXT;
BEGIN
    SELECT string_agg(emails, '; ') INTO duplicates
    FROM (SELECT string_agg(email || ' (#' || id || ')', ', ' ORDER BY id) AS emails
          FROM users GROUP BY LOWER(BTRIM(email)) HAVING COUNT(*) > 1) d;
    IF duplicates IS NOT NULL THEN
        RAISE EXCEPTION 'Conturi cu aceeași adresă de e-mail: %', duplicates;
    END IF;
END $$;

UPDATE users SET email = LOWER(BTRIM(email)) WHERE email <> LOWER(BTRIM(email));

CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_unique ON users (LOWER(email));
