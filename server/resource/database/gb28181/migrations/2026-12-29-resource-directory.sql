CREATE TABLE IF NOT EXISTS gb_resource_node (
 id BIGINT PRIMARY KEY, owner_dept_id BIGINT NOT NULL, parent_id BIGINT NOT NULL,
 tree_kind VARCHAR(16) NOT NULL, node_code VARCHAR(32) NOT NULL, name VARCHAR(255) NOT NULL,
 created_by BIGINT NOT NULL, created_at DATETIME(3) NOT NULL, updated_at DATETIME(3) NOT NULL,
 INDEX idx_res_tree (owner_dept_id,tree_kind,parent_id),
 INDEX idx_res_code (owner_dept_id,tree_kind,node_code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_resource_path (
 node_id BIGINT NOT NULL, ancestor_id BIGINT NOT NULL, PRIMARY KEY(node_id,ancestor_id),
 INDEX idx_res_ancestor (ancestor_id,node_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_resource_member (
 node_id BIGINT NOT NULL, owner_dept_id BIGINT NOT NULL, dimension VARCHAR(32) NOT NULL,
 target_kind VARCHAR(16) NOT NULL, target_id BIGINT NOT NULL, created_by BIGINT NOT NULL, created_at DATETIME(3) NOT NULL,
 PRIMARY KEY(owner_dept_id,dimension,target_kind,target_id),
 INDEX idx_res_member (node_id,target_kind,target_id),
 INDEX idx_res_target (target_kind,target_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_resource_grant (
 id BIGINT PRIMARY KEY, owner_dept_id BIGINT NOT NULL, source_kind VARCHAR(16) NOT NULL, source_id BIGINT NOT NULL,
 target_type VARCHAR(16) NOT NULL, target_id BIGINT NOT NULL,
 allow_live BOOLEAN NOT NULL, allow_record BOOLEAN NOT NULL, allow_ptz BOOLEAN NOT NULL,
 created_by BIGINT NOT NULL, created_at DATETIME(3) NOT NULL, updated_at DATETIME(3) NOT NULL,
 UNIQUE(owner_dept_id,source_kind,source_id,target_type,target_id),
 INDEX idx_res_recipient (target_type,target_id,source_kind,source_id),
 INDEX idx_res_source (source_kind,source_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_resource_import (
 source_name VARCHAR(64) PRIMARY KEY, completed_at DATETIME(3) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;

-- Copy legacy device groups once. Preserve the original table and bindings.
INSERT INTO gb_resource_node (id,owner_dept_id,parent_id,tree_kind,node_code,name,created_by,created_at,updated_at)
SELECT g.id,g.owner_dept_id,g.parent_id,'area','',g.name,g.created_by,g.created_at,g.updated_at
FROM gb_custom_group g WHERE NOT EXISTS (SELECT 1 FROM gb_resource_node n WHERE n.id=g.id)
AND NOT EXISTS (SELECT 1 FROM gb_resource_import WHERE source_name='gb_custom_group');

INSERT INTO gb_resource_path (node_id,ancestor_id)
SELECT g.id,a.id FROM gb_custom_group g JOIN gb_custom_group a ON g.owner_dept_id=a.owner_dept_id AND g.path LIKE CONCAT(a.path,'%')
WHERE NOT EXISTS (SELECT 1 FROM gb_resource_path p WHERE p.node_id=g.id AND p.ancestor_id=a.id)
AND NOT EXISTS (SELECT 1 FROM gb_resource_import WHERE source_name='gb_custom_group');

INSERT INTO gb_resource_member (node_id,owner_dept_id,dimension,target_kind,target_id,created_by,created_at)
SELECT g.id,g.owner_dept_id,'area','device',b.device_id,b.created_by,b.created_at
FROM gb_custom_group_device b JOIN gb_custom_group g ON b.group_id=g.id
JOIN gb_device d ON d.id=b.device_id AND d.owner_dept_id=g.owner_dept_id AND d.deleted_at IS NULL
WHERE b.id=(SELECT MIN(z.id) FROM gb_custom_group_device z JOIN gb_custom_group x ON z.group_id=x.id
 WHERE x.owner_dept_id=g.owner_dept_id AND z.device_id=b.device_id)
AND NOT EXISTS (SELECT 1 FROM gb_resource_member m WHERE m.owner_dept_id=g.owner_dept_id AND m.dimension='area' AND m.target_kind='device' AND m.target_id=b.device_id)
AND NOT EXISTS (SELECT 1 FROM gb_resource_import WHERE source_name='gb_custom_group');

-- A later rollback restores the menu only. Never resurrect moved or deleted folders.
INSERT INTO gb_resource_import (source_name,completed_at)
SELECT 'gb_custom_group',CURRENT_TIMESTAMP
WHERE NOT EXISTS (SELECT 1 FROM gb_resource_import WHERE source_name='gb_custom_group');

-- Keep the menu id, existing role assignments and the two workbench permissions.
UPDATE sys_menu SET path='/gb28181/resources',name='gb28181-resources',component='gb28181/resources/index',title='资源目录',
 icon='lucide:FolderTree',sort=21,updated_at=CURRENT_TIMESTAMP
WHERE path='/gb28181/device-assignment' AND parent_id=0 AND deleted_at IS NULL;

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT 0,'/gb28181/resources','gb28181-resources','','gb28181/resources/index','资源目录',2,'',0,0,'lucide:FolderTree',21,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM (SELECT 1 AS seed) v WHERE NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/gb28181/resources' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,component,title,type,permission,sort,created_at,updated_at,created_by)
SELECT m.id,'','resource-manage','','维护目录及分配资源',3,'gb28181:resource:manage',3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/gb28181/resources' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE permission='gb28181:resource:manage' AND deleted_at IS NULL);

INSERT INTO sys_api (title,path,method,api_group,created_at,updated_at,created_by)
SELECT v.title,v.path,v.method,'资源目录',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1 FROM (
SELECT '查看资源目录' title,'/api/gb28181/device-mgmt/resources' path,'GET' method
 UNION ALL SELECT '维护目录及分配资源' title,'/api/gb28181/device-mgmt/resources' path,'POST' method
 UNION ALL SELECT '查询资源授权' title,'/api/gb28181/device-mgmt/resources/grants' path,'GET' method
 UNION ALL SELECT '管理资源授权' title,'/api/gb28181/device-mgmt/resources/grants' path,'POST' method
 UNION ALL SELECT '查看目录级联预览' title,'/api/gb28181/device-mgmt/resources/cascade-preview' path,'GET' method
) v WHERE NOT EXISTS (SELECT 1 FROM sys_api a WHERE CONVERT(a.path USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(v.path USING utf8mb4) COLLATE utf8mb4_general_ci AND CONVERT(a.method USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(v.method USING utf8mb4) COLLATE utf8mb4_general_ci AND a.deleted_at IS NULL);

INSERT INTO sys_menu_api (menu_id,api_id)
SELECT m.id,a.id FROM sys_menu m CROSS JOIN sys_api a
WHERE m.deleted_at IS NULL AND a.deleted_at IS NULL AND (
 (m.path='/gb28181/resources' AND a.path='/api/gb28181/device-mgmt/resources' AND a.method='GET')
 OR (m.permission='gb28181:resource:manage' AND a.path='/api/gb28181/device-mgmt/resources' AND a.method='POST')
 OR (m.permission='gb28181:device:share' AND a.path='/api/gb28181/device-mgmt/resources/grants')
 OR (m.permission='gb28181:cascade:view' AND a.path='/api/gb28181/device-mgmt/resources/cascade-preview'))
AND NOT EXISTS (SELECT 1 FROM sys_menu_api ma WHERE ma.menu_id=m.id AND ma.api_id=a.id);

INSERT INTO sys_role_menu (role_id,menu_id)
SELECT 1,m.id FROM sys_menu m
WHERE (m.path='/gb28181/resources' OR m.permission='gb28181:resource:manage') AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_role_menu rm WHERE rm.role_id=1 AND rm.menu_id=m.id);

INSERT INTO sys_casbin_rule (ptype,v0,v1,v2,v3,v4,v5)
SELECT DISTINCT 'p',CONCAT('role_',rm.role_id),a.path,a.method,'*','',''
FROM sys_api a JOIN sys_menu_api ma ON ma.api_id=a.id JOIN sys_role_menu rm ON rm.menu_id=ma.menu_id
WHERE a.path IN ('/api/gb28181/device-mgmt/resources','/api/gb28181/device-mgmt/resources/grants','/api/gb28181/device-mgmt/resources/cascade-preview') AND a.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_casbin_rule r WHERE r.ptype='p' AND CONVERT(r.v0 USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(CONCAT('role_',rm.role_id) USING utf8mb4) COLLATE utf8mb4_general_ci AND CONVERT(r.v1 USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(a.path USING utf8mb4) COLLATE utf8mb4_general_ci AND CONVERT(r.v2 USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(a.method USING utf8mb4) COLLATE utf8mb4_general_ci);
