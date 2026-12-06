-- T58: pachete de lucrări. Un pachet e o listă ordonată de template-uri („Lucernă, o coasă” =
-- Cosit → Greblat → Balotat → Transport baloți), fiecare cu ziua în care începe față de prima
-- lucrare. Din pachet, managerul planifică toate lucrările unui teren dintr-un singur formular.
CREATE TABLE IF NOT EXISTS operation_packages (
    id          BIGSERIAL PRIMARY KEY,
    name        VARCHAR(120) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at  TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS operation_packages_name_unique
    ON operation_packages (LOWER(name)) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS operation_package_steps (
    id          BIGSERIAL PRIMARY KEY,
    package_id  BIGINT NOT NULL REFERENCES operation_packages(id) ON DELETE CASCADE,
    position    INT NOT NULL CHECK (position >= 0),
    template_id BIGINT NOT NULL REFERENCES operation_templates(id),
    -- ziua în care începe lucrarea, față de prima lucrare a pachetului (0 = aceeași zi)
    offset_days INT NOT NULL DEFAULT 0 CHECK (offset_days BETWEEN 0 AND 365),
    UNIQUE (package_id, position)
);

CREATE INDEX IF NOT EXISTS idx_operation_package_steps_template ON operation_package_steps (template_id);
