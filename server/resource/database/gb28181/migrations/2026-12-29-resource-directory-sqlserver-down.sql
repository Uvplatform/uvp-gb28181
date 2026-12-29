-- Preserve directory, membership and grant data across a rollback.
DELETE FROM sys_casbin_rule WHERE ptype='p' AND v1 IN ('/api/gb28181/device-mgmt/resources','/api/gb28181/device-mgmt/resources/grants','/api/gb28181/device-mgmt/resources/cascade-preview');
DELETE FROM sys_menu_api WHERE api_id IN (SELECT id FROM sys_api WHERE path IN ('/api/gb28181/device-mgmt/resources','/api/gb28181/device-mgmt/resources/grants','/api/gb28181/device-mgmt/resources/cascade-preview'));
DELETE FROM sys_api WHERE path IN ('/api/gb28181/device-mgmt/resources','/api/gb28181/device-mgmt/resources/grants','/api/gb28181/device-mgmt/resources/cascade-preview');
DELETE FROM sys_role_menu WHERE menu_id IN (SELECT id FROM sys_menu WHERE permission='gb28181:resource:manage');
DELETE FROM sys_menu WHERE permission='gb28181:resource:manage';
UPDATE sys_menu SET path='/gb28181/device-assignment',name='device-assignment',component='gb28181/device-assignment/index',
 title=N'设备权限工作台',icon='lucide:ShieldCheck',sort=130,updated_at=CURRENT_TIMESTAMP
WHERE path='/gb28181/resources' AND deleted_at IS NULL;
