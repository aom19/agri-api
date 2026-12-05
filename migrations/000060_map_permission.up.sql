-- T23: harta (/map) are o permisiune proprie, separată de rapoarte, pe care o primește doar
-- administratorul. Rolurile sunt fixe (migrația 054), deci o permisiune nouă se adaugă și se
-- acordă într-o migrație nouă, care se poate rula din nou.
INSERT INTO permissions (name, description)
VALUES ('map:read', 'Vizualizare hartă: terenuri colorate după cultură și după starea lucrărilor')
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.code = 'admin' AND p.name = 'map:read'
ON CONFLICT DO NOTHING;
