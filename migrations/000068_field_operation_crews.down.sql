-- Înapoi la un singur echipaj pe lucrare: rămâne doar cel principal; echipajele de sprijin se pierd.
ALTER TABLE field_operations
    ADD COLUMN machine_id   BIGINT REFERENCES machines(id),
    ADD COLUMN implement_id BIGINT REFERENCES implements(id),
    ADD COLUMN operator_id  BIGINT REFERENCES users(id);

UPDATE field_operations fo
SET machine_id = c.machine_id, implement_id = c.implement_id, operator_id = c.operator_id
FROM field_operation_crews c
WHERE c.field_operation_id = fo.id AND c.role = 'main';

CREATE INDEX IF NOT EXISTS idx_field_operations_machine_id  ON field_operations(machine_id);
CREATE INDEX IF NOT EXISTS idx_field_operations_operator_id ON field_operations(operator_id);

DROP TABLE field_operation_crews;
