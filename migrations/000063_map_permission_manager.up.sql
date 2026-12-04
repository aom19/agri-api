-- T76: managerul vede și el Harta fermă. map:read (migrația 060) era doar al adminului.
-- Permisiunile Analizei AI (062) rămân doar ale adminului: fiecare analiză costă bani.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.code = 'manager' AND p.name = 'map:read'
ON CONFLICT DO NOTHING;
