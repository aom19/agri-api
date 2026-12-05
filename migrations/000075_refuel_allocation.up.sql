-- T62: combustibilul lucrărilor vine din alimentări. Litrii unei alimentări se împart pe lucrările
-- făcute de acel utilaj până la alimentarea următoare, proporțional cu timpul din zilele de lucru
-- (T60). Ultima alimentare a unui utilaj e provizorie: rezervorul nu e gol.

-- refuel_next_at: momentul alimentării următoare a aceluiași utilaj (fără anulate); NULL la ultima.
CREATE OR REPLACE FUNCTION refuel_next_at(p_machine BIGINT, p_at TIMESTAMPTZ, p_id BIGINT)
RETURNS TIMESTAMPTZ
LANGUAGE sql STABLE AS $$
    SELECT n.refueled_at
    FROM machine_refuels n
    WHERE n.machine_id = p_machine AND n.cancelled_at IS NULL AND (n.refueled_at, n.id) > (p_at, p_id)
    ORDER BY n.refueled_at, n.id
    LIMIT 1
$$;

-- machine_work_seconds: secundele lucrate de utilaj între p_from și p_to (NULL = până acum), din
-- zilele de lucru ale lucrărilor în care e în oricare echipaj; cu p_op, doar pe acea lucrare.
CREATE OR REPLACE FUNCTION machine_work_seconds(p_machine BIGINT, p_from TIMESTAMPTZ, p_to TIMESTAMPTZ, p_op BIGINT DEFAULT NULL)
RETURNS DOUBLE PRECISION
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(SUM(EXTRACT(EPOCH FROM
               LEAST(COALESCE(ws.ended_at, NOW()), COALESCE(p_to, 'infinity'::timestamptz))
               - GREATEST(ws.started_at, p_from))), 0)::float8
    FROM field_operation_crews c
    JOIN field_operations fo ON fo.id = c.field_operation_id AND fo.deleted_at IS NULL
    JOIN field_operation_sessions ws ON ws.field_operation_id = c.field_operation_id
    WHERE c.machine_id = p_machine
      AND (p_op IS NULL OR c.field_operation_id = p_op)
      AND ws.started_at < COALESCE(p_to, 'infinity'::timestamptz)
      AND COALESCE(ws.ended_at, NOW()) > p_from
$$;

-- operation_fuel: litrii (și costul) atribuiți unei lucrări din alimentările utilajelor ei; cu
-- p_machine, doar din alimentările acelui utilaj. provisional_liters vin din ultima alimentare.
-- Întoarce un rând cu NULL când lucrarea nu are nimic atribuit.
CREATE OR REPLACE FUNCTION operation_fuel(p_op BIGINT, p_machine BIGINT DEFAULT NULL)
RETURNS TABLE (liters DOUBLE PRECISION, provisional_liters DOUBLE PRECISION, cost DOUBLE PRECISION)
LANGUAGE sql STABLE AS $$
    WITH span AS (
        SELECT MIN(ws.started_at) AS first_at, MAX(COALESCE(ws.ended_at, NOW())) AS last_at
        FROM field_operation_sessions ws
        WHERE ws.field_operation_id = p_op
    ),
    refuels AS (
        -- alimentările care pot acoperi zilele lucrării: ultima de dinaintea primei zile și cele de după
        SELECT mr.id, mr.machine_id, mr.liters::float8 AS liters, COALESCE(sm.total_cost, 0)::float8 AS cost,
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
        SELECT r.liters, r.cost, r.to_at IS NULL AS provisional,
               machine_work_seconds(r.machine_id, r.from_at, r.to_at, p_op) AS mine,
               machine_work_seconds(r.machine_id, r.from_at, r.to_at) AS total
        FROM refuels r
    )
    SELECT SUM(liters * mine / total),
           SUM(liters * mine / total) FILTER (WHERE provisional),
           SUM(cost * mine / total)
    FROM shares
    WHERE mine > 0 AND total > 0
$$;
