-- T55: o lucrare poate avea mai multe echipaje (utilaj + echipament + operator). Echipajul
-- principal (role = 'main') face lucrarea propriu-zisă; cele de transport și aprovizionare îl
-- ajută (ex. recoltarea: combina + tractoarele cu remorcă). Lucrarea are un singur status.
CREATE TABLE field_operation_crews (
    id                 BIGSERIAL PRIMARY KEY,
    field_operation_id BIGINT      NOT NULL REFERENCES field_operations(id) ON DELETE CASCADE,
    role               VARCHAR(20) NOT NULL CHECK (role IN ('main', 'transport', 'supply')),
    machine_id         BIGINT      REFERENCES machines(id),
    implement_id       BIGINT      REFERENCES implements(id),
    operator_id        BIGINT      REFERENCES users(id),
    -- orele de lucru ale utilajului, corectate de manager; NULL = orele lucrării
    machine_hours      DOUBLE PRECISION CHECK (machine_hours IS NULL OR machine_hours >= 0),
    -- ordinea echipajelor în lucrare (principalul e mereu 0)
    position           SMALLINT    NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT field_operation_crews_not_empty
        CHECK (machine_id IS NOT NULL OR implement_id IS NOT NULL OR operator_id IS NOT NULL),
    -- orele proprii au sens doar pentru echipajele de sprijin: principalul are orele lucrării
    CONSTRAINT field_operation_crews_main_hours CHECK (role <> 'main' OR machine_hours IS NULL)
);

-- un singur echipaj principal; nimeni (om sau utilaj) nu apare de două ori în aceeași lucrare
CREATE UNIQUE INDEX uq_field_operation_crews_main
    ON field_operation_crews (field_operation_id) WHERE role = 'main';
CREATE UNIQUE INDEX uq_field_operation_crews_machine
    ON field_operation_crews (field_operation_id, machine_id) WHERE machine_id IS NOT NULL;
CREATE UNIQUE INDEX uq_field_operation_crews_implement
    ON field_operation_crews (field_operation_id, implement_id) WHERE implement_id IS NOT NULL;
CREATE UNIQUE INDEX uq_field_operation_crews_operator
    ON field_operation_crews (field_operation_id, operator_id) WHERE operator_id IS NOT NULL;

CREATE INDEX idx_field_operation_crews_machine   ON field_operation_crews (machine_id);
CREATE INDEX idx_field_operation_crews_implement ON field_operation_crews (implement_id);
CREATE INDEX idx_field_operation_crews_operator  ON field_operation_crews (operator_id);

-- utilajul, echipamentul și operatorul de până acum devin echipajul principal
INSERT INTO field_operation_crews (field_operation_id, role, machine_id, implement_id, operator_id, created_at)
SELECT id, 'main', machine_id, implement_id, operator_id, created_at
FROM field_operations
WHERE machine_id IS NOT NULL OR implement_id IS NOT NULL OR operator_id IS NOT NULL;

ALTER TABLE field_operations
    DROP COLUMN machine_id,
    DROP COLUMN implement_id,
    DROP COLUMN operator_id;
