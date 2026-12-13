-- T143: două resurse nu pot avea același nume (fără diferențe de majuscule sau spații la capete);
-- în liste și formulare nu s-ar putea deosebi. Dacă există deja dubluri, migrația se oprește și le
-- arată: numele lor se schimbă din pagina Stocuri.
DO $$
DECLARE duplicates TEXT;
BEGIN
    SELECT string_agg(names, '; ') INTO duplicates
    FROM (SELECT string_agg(name || ' (#' || id || ')', ', ' ORDER BY id) AS names
          FROM resources GROUP BY LOWER(BTRIM(name)) HAVING COUNT(*) > 1) d;
    IF duplicates IS NOT NULL THEN
        RAISE EXCEPTION 'Resurse cu același nume: %', duplicates;
    END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS idx_resources_name_unique ON resources (LOWER(BTRIM(name)));
