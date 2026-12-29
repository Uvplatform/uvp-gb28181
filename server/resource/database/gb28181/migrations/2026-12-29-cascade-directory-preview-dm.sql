INSERT INTO sys_api (title,path,method,api_group,created_at,updated_at,deleted_at,created_by)
SELECT '预览级联发布目录','/api/gb28181/cascade/platforms/:id/business-group/preview','POST','国标级联',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,NULL,1 FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM sys_api WHERE path='/api/gb28181/cascade/platforms/:id/business-group/preview' AND method='POST' AND deleted_at IS NULL);
INSERT INTO sys_menu_api (menu_id,api_id)
SELECT m.id,a.id FROM sys_menu m JOIN sys_api a ON a.path='/api/gb28181/cascade/platforms/:id/business-group/preview' AND a.method='POST' AND a.deleted_at IS NULL
WHERE m.permission='gb28181:cascade:view' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu_api ma WHERE ma.menu_id=m.id AND ma.api_id=a.id);
INSERT INTO sys_casbin_rule (ptype,v0,v1,v2,v3,v4,v5)
SELECT DISTINCT 'p','role_' || rm.role_id,a.path,a.method,'*','',''
FROM sys_api a JOIN sys_menu_api ma ON ma.api_id=a.id JOIN sys_role_menu rm ON rm.menu_id=ma.menu_id
WHERE a.path='/api/gb28181/cascade/platforms/:id/business-group/preview' AND a.method='POST' AND a.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_casbin_rule r WHERE r.ptype='p' AND r.v0='role_' || rm.role_id AND r.v1=a.path AND r.v2=a.method);
INSERT INTO sys_casbin_rule (ptype,v0,v1,v2,v3,v4,v5)
SELECT 'p','role_1','/api/gb28181/cascade/platforms/:id/business-group/preview','POST','*','','' FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM sys_casbin_rule WHERE ptype='p' AND v0='role_1' AND v1='/api/gb28181/cascade/platforms/:id/business-group/preview' AND v2='POST');
