-- T145: partea unei lucrări din fiecare alimentare. Aceeași împărțire ca în 000075, mutată aici ca
-- rapoartele să poată grupa motorina și pe resursă; operation_fuel rămâne suma ei.
CREATE OR REPLACE FUNCTION operation_refuel_shares(p_op BIGINT, p_machine BIGINT DEFAULT NULL)
RETURNS TABLE (resource_id BIGINT, liters DOUBLE PRECISION, cost DOUBLE PRECISION, provisional BOOLEAN)
LANGUAGE sql STABLE AS $$
    WITH span AS (
        SELECT MIN(ws.started_at) AS first_at, MAX(COALESCE(ws.ended_at, NOW())) AS last_at
        FROM field_operation_sessions ws
        WHERE ws.field_operation_id = p_op
    ),
    refuels AS (
        -- alimentările care pot acoperi zilele lucrării: ultima de dinaintea primei zile și cele de după
        SELECT mr.id, mr.machine_id, mr.resource_id, mr.liters::float8 AS liters, COALESCE(sm.total_cost, 0)::float8 AS cost,
               mr.refueled_at AS from_at, refuel_next_at(mr.machine_id, mr.refueled_at, mr.id) AS to_at
        FROM span
        JOIN field_operation_crews c ON c.field_operation_id = p_op AND c.machine_id IS NOT NULL
        JOIN machine_refuels mr ON mr.machine_id = c.machine_id AND mr.cancelled_at IS NULL
        LEFT JOIN stock_movements sm ON sm.id = mr.stock_movement_id
        WHERE (p_machine IS NULL OR c.machine_id = p_machine)
          AND mr.refueled_at < span.last_at
          AND mr.refueled_at >= COALESCE((
                SELECT MAX(p.refueled_at) FROM machine_refuels p
                WHERE p.machine_id = c.machine_id AND p.cancelled_at IS NULL AND p.refueled_at <= span.first_at
              ), '-infinity'::timestamptz)
    ),
    shares AS (
        SELECT r.resource_id, r.liters, r.cost, r.to_at IS NULL AS provisional,
               machine_work_seconds(r.machine_id, r.from_at, r.to_at, p_op) AS mine,
               machine_work_seconds(r.machine_id, r.from_at, r.to_at) AS total
        FROM refuels r
    )
    SELECT resource_id, liters * mine / total, cost * mine / total, provisional
    FROM shares
    WHERE mine > 0 AND total > 0
$$;

-- operation_fuel: litrii (și costul) atribuiți unei lucrări din alimentările utilajelor ei; cu
-- p_machine, doar din alimentările acelui utilaj. provisional_liters vin din ultima alimentare.
-- Întoarce un rând cu NULL când lucrarea nu are nimic atribuit.
CREATE OR REPLACE FUNCTION operation_fuel(p_op BIGINT, p_machine BIGINT DEFAULT NULL)
RETURNS TABLE (liters DOUBLE PRECISION, provisional_liters DOUBLE PRECISION, cost DOUBLE PRECISION)
LANGUAGE sql STABLE AS $$
    SELECT SUM(s.liters), SUM(s.liters) FILTER (WHERE s.provisional), SUM(s.cost)
    FROM operation_refuel_shares(p_op, p_machine) s
$$;
