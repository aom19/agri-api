-- role_permissions se curăță prin ON DELETE CASCADE
DELETE FROM permissions WHERE name = 'refuels:write';
