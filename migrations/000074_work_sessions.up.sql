-- T60: program de lucru pe operator, zile de lucru (sesiuni) și progres în procente.

-- Programul operatorului, în ore pe zi; lipsă = programul fermei (farm_settings).
ALTER TABLE user_profiles
    ADD COLUMN IF NOT EXISTS work_hours_per_day NUMERIC(4, 2)
        CHECK (work_hours_per_day > 0 AND work_hours_per_day <= 16);

-- Cât e gata din lucrare, din „Opresc pentru azi”; 100 la finalizare.
ALTER TABLE field_operations
    ADD COLUMN IF NOT EXISTS progress_percent SMALLINT NOT NULL DEFAULT 0
        CHECK (progress_percent BETWEEN 0 AND 100);

UPDATE field_operations SET progress_percent = 100 WHERE status = 'completed';

-- O sesiune = o zi de lucru pe o lucrare: început, sfârșit și cât e gata la final.
CREATE TABLE IF NOT EXISTS field_operation_sessions (
    id                 BIGSERIAL PRIMARY KEY,
    field_operation_id BIGINT      NOT NULL REFERENCES field_operations (id) ON DELETE CASCADE,
    started_at         TIMESTAMPTZ NOT NULL,
    ended_at           TIMESTAMPTZ,
    -- progresul lucrării la sfârșitul zilei (cumulat), null cât sesiunea e deschisă
    progress_percent   SMALLINT CHECK (progress_percent BETWEEN 0 AND 100),
    -- închisă singură la sfârșitul programului: orele trebuie verificate de manager
    auto_closed        BOOLEAN     NOT NULL DEFAULT FALSE,
    needs_review       BOOLEAN     NOT NULL DEFAULT FALSE,
    started_by         BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    ended_by           BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);

CREATE INDEX IF NOT EXISTS idx_field_operation_sessions_operation
    ON field_operation_sessions (field_operation_id, started_at);

-- cel mult o zi de lucru deschisă pe lucrare
CREATE UNIQUE INDEX IF NOT EXISTS uq_field_operation_sessions_open
    ON field_operation_sessions (field_operation_id) WHERE ended_at IS NULL;

-- Lucrările finalizate au o sesiune: de la pornire la sfârșitul real.
INSERT INTO field_operation_sessions (field_operation_id, started_at, ended_at, progress_percent)
SELECT id, actual_start_at, actual_end_at, 100
FROM field_operations
WHERE status = 'completed' AND actual_start_at IS NOT NULL AND actual_end_at IS NOT NULL
  AND actual_end_at >= actual_start_at AND deleted_at IS NULL;

-- Lucrările în lucru au o sesiune deschisă de la pornire; dacă a trecut de ziua ei, monitorul o
-- închide la sfârșitul programului și o marchează „de verificat”.
INSERT INTO field_operation_sessions (field_operation_id, started_at)
SELECT id, actual_start_at
FROM field_operations
WHERE status = 'in_progress' AND actual_start_at IS NOT NULL AND deleted_at IS NULL;
