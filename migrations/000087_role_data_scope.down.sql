-- Rolurile create din aplicație dispar; conturile lor devin operatori dacă vedeau doar lucrările
-- lor, altfel viewer.
UPDATE users SET role_id = (SELECT id FROM roles WHERE code = 'operator')
WHERE role_id IN (SELECT id FROM roles WHERE code NOT IN ('admin', 'manager', 'operator', 'viewer') AND data_scope = 'own');
UPDATE users SET role_id = (SELECT id FROM roles WHERE code = 'viewer')
WHERE role_id IN (SELECT id FROM roles WHERE code NOT IN ('admin', 'manager', 'operator', 'viewer'));
DELETE FROM roles WHERE code NOT IN ('admin', 'manager', 'operator', 'viewer');

DELETE FROM permissions WHERE name = 'roles:write';
ALTER TABLE roles DROP COLUMN IF EXISTS data_scope;
