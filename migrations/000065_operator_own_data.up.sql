-- T70 (T42): operatorul vede doar lucrările lui. dashboard:read îi dădea cifrele întregii ferme
-- și jurnalul de activitate, iar crops:read toate culturile de pe toate terenurile. Tabloul lui
-- de bord e construit doar din lucrările proprii (field_operations:read, filtrat după cont),
-- iar cultura unei lucrări vine odată cu lucrarea, deci nu-i mai trebuie niciuna.
DELETE FROM role_permissions
WHERE role_id = (SELECT id FROM roles WHERE code = 'operator')
  AND permission_id IN (SELECT id FROM permissions WHERE name IN ('dashboard:read', 'crops:read'));
