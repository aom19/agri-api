DROP TABLE IF EXISTS machine_refuels;
-- mișcările de alimentare rămân în jurnal, fără utilaj
ALTER TABLE stock_movements DROP COLUMN IF EXISTS machine_id;
