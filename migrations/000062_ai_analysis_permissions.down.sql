-- role_permissions se curăță prin ON DELETE CASCADE
DELETE FROM permissions WHERE name IN ('ai_analysis:read', 'ai_analysis:write');
