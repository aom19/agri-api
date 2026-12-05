-- T74: oricine e autentificat citește setările (antetul, hărțile); le schimbă adminul și managerul.
INSERT INTO permissions (name, description) VALUES
    ('settings:write', 'Modificare setări fermă: nume, localitate pentru vreme, centrul hărții, program de lucru')
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.code IN ('admin', 'manager') AND p.name = 'settings:write'
ON CONFLICT DO NOTHING;
