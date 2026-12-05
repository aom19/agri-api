-- T49: o singură „categorie”, cu unitatea pe resursă. Tabelul resource_types spunea de două ori
-- același lucru (numele tipului era numele categoriei); categoriile devin o listă fixă (CHECK),
-- iar unitatea în care se ține stocul trece pe resursă.
ALTER TABLE resources
    ADD COLUMN category VARCHAR(20),
    ADD COLUMN unit     VARCHAR(20);

UPDATE resources r
SET category = rt.category,
    unit     = CASE LOWER(rt.default_unit) WHEN 'l' THEN 'L' WHEN 'm³' THEN 'm3' ELSE rt.default_unit END
FROM resource_types rt
WHERE rt.id = r.resource_type_id;

ALTER TABLE resources
    ALTER COLUMN category SET NOT NULL,
    ALTER COLUMN unit SET NOT NULL,
    ADD CONSTRAINT resources_category_check
        CHECK (category IN ('fuel', 'fertilizer', 'pesticide', 'seed', 'water', 'harvest', 'other')),
    ADD CONSTRAINT resources_unit_check CHECK (BTRIM(unit) <> '');

DROP INDEX IF EXISTS resources_resource_type_id_idx;
ALTER TABLE resources DROP COLUMN resource_type_id;
CREATE INDEX resources_category_idx ON resources (category);

DROP TABLE resource_types;
