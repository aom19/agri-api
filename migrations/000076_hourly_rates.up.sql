-- T77: tarife pe oră pentru costul complet al lucrărilor. Manopera = orele lucrării × tariful
-- operatorului; utilajul = orele lui × costul pe oră (amortizare, întreținere, fără motorină).
-- Lipsă = 0, deci rapoartele rămân ca înainte până se completează tarifele.
ALTER TABLE user_profiles ADD COLUMN hourly_rate NUMERIC(10, 2) CHECK (hourly_rate >= 0);
ALTER TABLE machines ADD COLUMN hourly_rate NUMERIC(10, 2) CHECK (hourly_rate >= 0);
