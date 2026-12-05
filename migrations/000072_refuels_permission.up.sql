-- T59: înregistrarea și anularea alimentărilor; le văd toți cei cu machines:read.
INSERT INTO permissions (name, description) VALUES
    ('refuels:write', 'Înregistrare și anulare alimentări pe utilaj (scad din stocul de combustibil)')
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.code IN ('admin', 'manager') AND p.name = 'refuels:write'
ON CONFLICT DO NOTHING;
