-- Readuce tipurile: câte unul pe fiecare pereche (categorie, unitate) folosită.
CREATE TABLE resource_types (
    id           BIGSERIAL    PRIMARY KEY,
    name         VARCHAR(255) NOT NULL,
    category     VARCHAR(50)  NOT NULL,
    default_unit VARCHAR(50)  NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT resource_types_category_check
        CHECK (category IN ('fuel', 'fertilizer', 'seed', 'pesticide', 'water', 'harvest', 'other'))
);

INSERT INTO resource_types (name, category, default_unit)
SELECT CASE category
           WHEN 'fuel' THEN 'Combustibil'
           WHEN 'fertilizer' THEN 'Fertilizant'
           WHEN 'seed' THEN 'Seminte'
           WHEN 'pesticide' THEN 'Pesticid'
           WHEN 'water' THEN 'Apa'
           WHEN 'harvest' THEN 'Recoltă'
           ELSE 'Alte resurse'
       END || CASE WHEN COUNT(*) OVER (PARTITION BY category) > 1 THEN ' (' || unit || ')' ELSE '' END,
       category, unit
FROM (SELECT DISTINCT category, unit FROM resources) pairs
ORDER BY category, unit;

ALTER TABLE resources ADD COLUMN resource_type_id BIGINT;
UPDATE resources r SET resource_type_id = rt.id
FROM resource_types rt
WHERE rt.category = r.category AND rt.default_unit = r.unit;
ALTER TABLE resources
    ALTER COLUMN resource_type_id SET NOT NULL,
    ADD CONSTRAINT resources_resource_type_id_fkey
        FOREIGN KEY (resource_type_id) REFERENCES resource_types(id) ON DELETE RESTRICT;
CREATE INDEX resources_resource_type_id_idx ON resources (resource_type_id);

DROP INDEX IF EXISTS resources_category_idx;
ALTER TABLE resources DROP COLUMN category, DROP COLUMN unit;
