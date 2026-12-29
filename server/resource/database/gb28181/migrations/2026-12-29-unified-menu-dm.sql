-- Reuse live directory IDs. Never assume that an upgrade has the seed IDs.
INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT 0,'/gb-access','GBAccess','','','gb-access',1,'',0,0,'lucide:Network',80,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM (SELECT 1 AS seed FROM DUAL) v
WHERE NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/gb-access' AND deleted_at IS NULL)
AND EXISTS (SELECT 1 FROM sys_menu WHERE type=2 AND parent_id=0 AND deleted_at IS NULL
  AND path IN ('/gb28181/sip/platform','/gb28181/sip/config','/gb28181/cascade','/security-preview'));

-- Only move stock pages from their old parents. Leave custom branches and flags intact.
UPDATE sys_menu SET parent_id=(SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu
  WHERE path='/gb-access' AND name='GBAccess' AND type=1 AND parent_id=0 AND deleted_at IS NULL) p),
  sort=CASE path WHEN '/gb28181/sip/platform' THEN 10 WHEN '/gb28181/sip/config' THEN 20
    WHEN '/gb28181/cascade' THEN 30 ELSE 40 END
WHERE type=2 AND parent_id=0 AND deleted_at IS NULL
  AND path IN ('/gb28181/sip/platform','/gb28181/sip/config','/gb28181/cascade','/security-preview')
  AND (SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu WHERE path='/gb-access' AND name='GBAccess'
    AND type=1 AND parent_id=0 AND deleted_at IS NULL) p) IS NOT NULL;

UPDATE sys_menu SET parent_id=COALESCE((SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu
  WHERE path='/recording-center' AND type=1 AND parent_id=0 AND deleted_at IS NULL) p),parent_id), sort=50
WHERE type=2 AND parent_id=0 AND path='/gb28181/snapshot-library' AND deleted_at IS NULL;

UPDATE sys_menu SET parent_id=COALESCE((SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu
  WHERE path='/media' AND type=1 AND parent_id=0 AND deleted_at IS NULL) p),parent_id), sort=10
WHERE type=2 AND parent_id=0 AND path='/media/ingress' AND deleted_at IS NULL;

UPDATE sys_menu SET sort=CASE path WHEN '/media/overview' THEN 20 WHEN '/media/nodes' THEN 30 ELSE 40 END
WHERE type=2 AND deleted_at IS NULL AND path IN ('/media/overview','/media/nodes','/media/monitoring')
  AND parent_id=(SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu WHERE path='/media' AND type=1 AND parent_id=0 AND deleted_at IS NULL) p);

UPDATE sys_menu SET parent_id=COALESCE((SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu
  WHERE path='/log-center' AND type=1 AND parent_id=0 AND deleted_at IS NULL) p),parent_id),
  sort=CASE path WHEN '/gb28181/firmware-repo/index' THEN 10 WHEN '/system/service-upgrade/index' THEN 20 ELSE 30 END
WHERE type=2 AND deleted_at IS NULL AND (
  (path='/gb28181/firmware-repo/index' AND parent_id=0) OR
  (path='/system/service-upgrade/index' AND parent_id=(SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu WHERE path='/system' AND type=1 AND deleted_at IS NULL) p)) OR
  (path='/system/sysjobslist' AND parent_id=(SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu WHERE path='/sysjobs' AND type=1 AND deleted_at IS NULL) p)));

UPDATE sys_menu SET sort=CASE path
  WHEN '/gb28181/sip-traces' THEN 40 WHEN '/system/realtime-log' THEN 50 WHEN '/system/login-log' THEN 60
  WHEN '/system/log' THEN 70 WHEN '/system/joblog' THEN 80 WHEN '/gb28181/playback-log' THEN 90 ELSE 100 END
WHERE type=2 AND deleted_at IS NULL AND path IN ('/gb28181/sip-traces','/system/realtime-log','/system/login-log',
  '/system/log','/system/joblog','/gb28181/playback-log','/media/scheduling')
  AND parent_id=(SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu WHERE path='/log-center' AND type=1 AND parent_id=0 AND deleted_at IS NULL) p);

-- Retire the old scheduler folder only if it has no remaining children.
UPDATE sys_menu SET deleted_at=CURRENT_TIMESTAMP
WHERE type=1 AND parent_id=0 AND path='/sysjobs' AND title='sysjobs' AND deleted_at IS NULL
  AND id NOT IN (SELECT parent_id FROM (SELECT DISTINCT parent_id FROM sys_menu WHERE deleted_at IS NULL AND parent_id IS NOT NULL) children);

-- The original parameter page was removed. Keep the button IDs and existing API bindings.
UPDATE sys_menu SET parent_id=COALESCE((SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu
  WHERE path='/system/sysconfig' AND type=2 AND deleted_at IS NULL) p),parent_id)
WHERE type=3 AND parent_id=140436 AND deleted_at IS NULL AND permission IN ('system:param:add','system:param:delete','system:param:edit')
  AND (SELECT id FROM (SELECT MIN(id) AS id FROM sys_menu WHERE id=140436 AND deleted_at IS NULL) p) IS NULL;

UPDATE sys_menu SET sort=CASE path
  WHEN '/home' THEN 10 WHEN '/gb28181/device-mgmt/index' THEN 20 WHEN '/gb28181/resources' THEN 30
  WHEN '/gb28181/multi-screen-playback' THEN 40 WHEN '/gb28181/alarm-management' THEN 50
  WHEN '/gb28181/openapi-client' THEN 60 WHEN '/recording-center' THEN 70
  WHEN '/media' THEN 90 WHEN '/storage-center' THEN 100 WHEN '/log-center' THEN 110 WHEN '/system' THEN 120 END
WHERE deleted_at IS NULL AND parent_id=0 AND type IN (1,2) AND path IN ('/home','/gb28181/device-mgmt/index',
  '/gb28181/resources','/gb28181/multi-screen-playback','/gb28181/alarm-management','/gb28181/openapi-client',
  '/recording-center','/media','/storage-center','/log-center','/system');

UPDATE sys_menu SET title='recordings-images' WHERE type=1 AND path='/recording-center' AND title='录像中心' AND deleted_at IS NULL;
UPDATE sys_menu SET title='media-management' WHERE type=1 AND path='/media' AND title='流媒体管理' AND deleted_at IS NULL;
UPDATE sys_menu SET title='storage-management' WHERE type=1 AND path='/storage-center' AND title='存储管理' AND deleted_at IS NULL;
UPDATE sys_menu SET title='operations-logs',icon=CASE WHEN icon='lucide:FileClock' THEN 'lucide:Activity' ELSE icon END
WHERE type=1 AND path='/log-center' AND title='日志中心' AND deleted_at IS NULL;

-- Menu permissions are explicit. Grant ancestors only, never siblings, actions or APIs.
INSERT INTO sys_role_menu (role_id,menu_id)
SELECT DISTINCT rm.role_id,p.id FROM sys_role_menu rm
JOIN sys_menu c ON c.id=rm.menu_id AND c.type=2 AND c.deleted_at IS NULL
JOIN sys_menu p ON p.id=c.parent_id AND p.type=1 AND p.parent_id=0 AND p.deleted_at IS NULL
WHERE p.path IN ('/recording-center','/gb-access','/media','/storage-center','/log-center')
  AND NOT EXISTS (SELECT 1 FROM sys_role_menu x WHERE x.role_id=rm.role_id AND x.menu_id=p.id);
