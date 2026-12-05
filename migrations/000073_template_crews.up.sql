-- T56: echipajele de sprijin propuse de template (transport, aprovizionare). Echipajul principal
-- rămâne definit de template_machine_types și template_implement_types.
CREATE TABLE IF NOT EXISTS template_crews (
    id              BIGSERIAL PRIMARY KEY,
    template_id     BIGINT NOT NULL REFERENCES operation_templates(id) ON DELETE CASCADE,
    role            VARCHAR(20) NOT NULL CHECK (role IN ('transport', 'supply')),
    machine_types   TEXT[] NOT NULL DEFAULT '{}',
    implement_types TEXT[] NOT NULL DEFAULT '{}',
    min_count       SMALLINT NOT NULL DEFAULT 1 CHECK (min_count >= 0),
    max_count       SMALLINT NOT NULL DEFAULT 1 CHECK (max_count >= 1 AND max_count <= 10),
    position        SMALLINT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (min_count <= max_count)
);

CREATE INDEX IF NOT EXISTS idx_template_crews_template ON template_crews (template_id, position);

-- La recoltarea cerealelor, combina e urmată de 1–2 transporturi (tractor cu remorcă sau camion).
INSERT INTO template_crews (template_id, role, machine_types, implement_types, min_count, max_count)
SELECT t.id, 'transport', ARRAY['tractor', 'small_truck'], ARRAY['trailer'], 1, 2
FROM operation_templates t
WHERE t.operation_type = 'harvesting' AND t.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM template_machine_types tm WHERE tm.template_id = t.id AND tm.machine_type = 'combine')
  AND NOT EXISTS (SELECT 1 FROM template_crews tc WHERE tc.template_id = t.id);
