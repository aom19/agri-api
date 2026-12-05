COMMENT ON COLUMN resources.price_per_unit IS NULL;
DROP INDEX IF EXISTS stock_movements_reason_date_idx;
DROP INDEX IF EXISTS stock_movements_reversal_of_idx;
ALTER TABLE stock_movements
    DROP CONSTRAINT IF EXISTS stock_movements_document_price_check,
    DROP CONSTRAINT IF EXISTS stock_movements_reason_type_check,
    DROP CONSTRAINT IF EXISTS stock_movements_reason_check,
    DROP COLUMN IF EXISTS reversal_of_id,
    DROP COLUMN IF EXISTS resulting_average_price,
    DROP COLUMN IF EXISTS document_total,
    DROP COLUMN IF EXISTS document_unit_price,
    DROP COLUMN IF EXISTS document_number,
    DROP COLUMN IF EXISTS counterparty,
    DROP COLUMN IF EXISTS operation_date,
    DROP COLUMN IF EXISTS reason;
