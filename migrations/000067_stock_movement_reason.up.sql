-- T50: motivul mișcării, datele documentului și prețul mediu ponderat.
-- movement_type rămâne direcția (in / out / adjustment); reason spune de ce s-a mișcat stocul.
ALTER TABLE stock_movements
    ADD COLUMN reason VARCHAR(20),
    ADD COLUMN operation_date DATE,
    ADD COLUMN counterparty VARCHAR(200) NOT NULL DEFAULT '',
    ADD COLUMN document_number VARCHAR(100) NOT NULL DEFAULT '',
    -- prețul din document: de cumpărare la achiziție, de vânzare la vânzare
    ADD COLUMN document_unit_price NUMERIC(14, 4),
    ADD COLUMN document_total NUMERIC(16, 2),
    -- prețul mediu al resursei după mișcare (NULL pentru mișcările de dinainte de T50)
    ADD COLUMN resulting_average_price NUMERIC(14, 4),
    -- o achiziție sau o vânzare greșită se anulează printr-o mișcare inversă, nu se editează
    ADD COLUMN reversal_of_id BIGINT REFERENCES stock_movements(id);

-- motivul dedus pentru mișcările existente
UPDATE stock_movements SET reason = CASE
    WHEN movement_type = 'adjustment' THEN 'inventory'
    WHEN field_operation_id IS NOT NULL THEN 'consumption'
    WHEN field_crop_id IS NOT NULL THEN 'harvest'
    WHEN movement_type = 'in' THEN 'purchase'
    WHEN notes ILIKE '%vânzare%' OR notes ILIKE '%vanzare%' THEN 'sale'
    ELSE 'consumption'
END;
UPDATE stock_movements SET operation_date = (created_at AT TIME ZONE 'Europe/Chisinau')::date;
-- la achizițiile vechi, prețul din document e costul salvat pe mișcare
UPDATE stock_movements
SET document_unit_price = unit_cost, document_total = total_cost
WHERE reason = 'purchase';

ALTER TABLE stock_movements
    ALTER COLUMN reason SET NOT NULL,
    ALTER COLUMN operation_date SET NOT NULL,
    ALTER COLUMN operation_date SET DEFAULT CURRENT_DATE,
    ADD CONSTRAINT stock_movements_reason_check CHECK (reason IN (
        'purchase', 'sale', 'consumption', 'return', 'refuel', 'harvest', 'inventory'
    )),
    -- inventarul e singurul care fixează nivelul stocului
    ADD CONSTRAINT stock_movements_reason_type_check CHECK ((reason = 'inventory') = (movement_type = 'adjustment')),
    ADD CONSTRAINT stock_movements_document_price_check CHECK (document_unit_price IS NULL OR document_unit_price >= 0);

CREATE UNIQUE INDEX stock_movements_reversal_of_idx ON stock_movements (reversal_of_id) WHERE reversal_of_id IS NOT NULL;
CREATE INDEX stock_movements_reason_date_idx ON stock_movements (reason, operation_date);

COMMENT ON COLUMN resources.price_per_unit IS 'Prețul mediu ponderat, recalculat la fiecare achiziție (T50); nu se editează.';
