-- T136: la prima citire de pe bord a unui utilaj se rețin orele lui fără lucrările finalizate.
-- Dacă citirile se anulează toate, contorul revine la aceste ore plus cele lucrate.
ALTER TABLE machine_refuels ADD COLUMN IF NOT EXISTS meter_base NUMERIC(12, 2);
