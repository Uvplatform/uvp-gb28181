DELETE FROM sys_casbin_rule WHERE ptype='p' AND v1='/api/gb28181/cascade/platforms/:id/business-group/preview' AND v2='POST';
DELETE FROM sys_menu_api WHERE api_id IN (SELECT id FROM sys_api WHERE path='/api/gb28181/cascade/platforms/:id/business-group/preview' AND method='POST');
DELETE FROM sys_api WHERE path='/api/gb28181/cascade/platforms/:id/business-group/preview' AND method='POST';
