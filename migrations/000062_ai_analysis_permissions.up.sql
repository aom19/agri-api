-- T24: generarea unei analize AI costă bani (cerere către model), deci e separată de citire.
-- Ambele permisiuni sunt doar pentru admin.
INSERT INTO permissions (name, description) VALUES
    ('ai_analysis:read',  'Vizualizare analize AI salvate ale consumurilor și costurilor'),
    ('ai_analysis:write', 'Generare analize AI (cerere plătită către modelul AI)')
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.code = 'admin' AND p.name IN ('ai_analysis:read', 'ai_analysis:write')
ON CONFLICT DO NOTHING;
