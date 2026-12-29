-- Run after menu consolidation. Keep every live menu, including custom IDs.
DELETE FROM sys_role_menu
WHERE NOT EXISTS (SELECT 1 FROM sys_menu m WHERE m.id = sys_role_menu.menu_id AND m.deleted_at IS NULL);
