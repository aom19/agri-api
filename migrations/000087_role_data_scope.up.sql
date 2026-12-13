-- T148: adminul creează și editează roluri. Un rol = permisiuni + ce date vede: doar ale lui
-- ('own': lucrările în care e în echipaj) sau toate ('all'). Codul se uită la data_scope, nu la
-- numele rolului. Excepții: admin (nu se schimbă), viewer (rolul conturilor noi) și operator
-- (rolul dat din pagina Operatori).
ALTER TABLE roles ADD COLUMN IF NOT EXISTS data_scope VARCHAR(10) NOT NULL DEFAULT 'all'
    CHECK (data_scope IN ('own', 'all'));
UPDATE roles SET data_scope = 'own' WHERE code = 'operator';
-- un rol adăugat fără să se spună ce date vede primește varianta restrânsă
ALTER TABLE roles ALTER COLUMN data_scope SET DEFAULT 'own';

INSERT INTO permissions (name, description) VALUES
    ('roles:write', 'Creare, editare și ștergere roluri')
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.code = 'admin' AND p.name = 'roles:write'
ON CONFLICT DO NOTHING;
