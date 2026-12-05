-- role_permissions se curăță prin ON DELETE CASCADE
DELETE FROM permissions WHERE name = 'settings:write';
