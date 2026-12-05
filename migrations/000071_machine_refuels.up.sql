-- T59: alimentări pe utilaj, înregistrate de manager din stocul fermei.
-- Fiecare alimentare are mișcarea ei de stoc (motiv „refuel”), care scade imediat stocul la
-- prețul mediu. O alimentare greșită se anulează cu o mișcare inversă, nu se editează.
ALTER TABLE stock_movements
    ADD COLUMN machine_id BIGINT REFERENCES machines (id);

COMMENT ON COLUMN stock_movements.machine_id IS 'Utilajul alimentat (T59); la consumurile lucrărilor, utilajul vine din echipaj.';

CREATE INDEX stock_movements_machine_idx ON stock_movements (machine_id) WHERE machine_id IS NOT NULL;

CREATE TABLE machine_refuels (
    id                  BIGSERIAL PRIMARY KEY,
    machine_id          BIGINT         NOT NULL REFERENCES machines (id),
    resource_id         BIGINT         NOT NULL REFERENCES resources (id),
    liters              NUMERIC(12, 3) NOT NULL CHECK (liters > 0),
    refueled_at         TIMESTAMPTZ    NOT NULL,
    -- orele de pe bord la alimentare, opțional (T61)
    hour_meter          NUMERIC(10, 1) CHECK (hour_meter >= 0),
    notes               TEXT           NOT NULL DEFAULT '',
    stock_movement_id   BIGINT         NOT NULL UNIQUE REFERENCES stock_movements (id),
    cancel_movement_id  BIGINT         UNIQUE REFERENCES stock_movements (id),
    cancelled_at        TIMESTAMPTZ,
    cancelled_by        BIGINT         REFERENCES users (id) ON DELETE SET NULL,
    created_by          BIGINT         REFERENCES users (id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    CHECK ((cancelled_at IS NULL) = (cancel_movement_id IS NULL))
);

CREATE INDEX machine_refuels_machine_time_idx ON machine_refuels (machine_id, refueled_at DESC);
CREATE INDEX machine_refuels_time_idx ON machine_refuels (refueled_at DESC);
