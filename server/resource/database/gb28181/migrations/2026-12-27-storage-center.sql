CREATE TABLE IF NOT EXISTS gb_storage_pool (
 id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(100) NOT NULL UNIQUE, kind INT NOT NULL,
 path VARCHAR(512) NOT NULL, endpoint VARCHAR(512) NOT NULL, region VARCHAR(100) NOT NULL,
 bucket VARCHAR(100) NOT NULL, address VARCHAR(32) NOT NULL, capacity DECIMAL(18,6) NOT NULL,
 threshold INT NOT NULL, volume_id VARCHAR(40) NOT NULL, credentials VARCHAR(3000) NOT NULL, acknowledged INT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_storage_policy (
 id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(100) NOT NULL UNIQUE, storage_mode INT NOT NULL,
 local_id BIGINT NOT NULL, remote_id BIGINT NOT NULL, local_days INT NOT NULL, remote_days INT NOT NULL, delay_days INT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_storage_binding (
 plan_id BIGINT PRIMARY KEY, policy_id BIGINT NOT NULL, slice_minutes INT NOT NULL, updated_at DATETIME(3) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_storage_job (
 file_id BIGINT PRIMARY KEY, object_name VARCHAR(240) NOT NULL, channel VARCHAR(255) NOT NULL,
 policy_name VARCHAR(100) NOT NULL, local_id BIGINT NOT NULL, remote_id BIGINT NOT NULL,
 local_days INT NOT NULL, remote_days INT NOT NULL, state VARCHAR(24) NOT NULL, size_bytes BIGINT NOT NULL,
 digest VARCHAR(64) NOT NULL, local_ready INT NOT NULL, remote_ready INT NOT NULL, released INT NOT NULL, purge_pending INT NOT NULL,
 attempts INT NOT NULL, acknowledged INT NOT NULL, reason VARCHAR(512) NOT NULL,
 end_at DATETIME(3) NOT NULL, transfer_at DATETIME(3) NOT NULL, next_at DATETIME(3) NOT NULL, created_at DATETIME(3) NOT NULL, updated_at DATETIME(3) NOT NULL,
 INDEX idx_storage_due (next_at,state), INDEX idx_storage_status (state,updated_at), INDEX idx_storage_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
CREATE TABLE IF NOT EXISTS gb_storage_day (
 day_key VARCHAR(10) PRIMARY KEY, used_bytes BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT 0,'/storage-center','StorageCenter','/storage-center/overview','','存储管理',1,'',0,0,'lucide:HardDrive',45,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM (SELECT 1 AS seed) v
WHERE NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/overview','storage-overview','','gb28181/storage/overview','存储概览',2,'',0,0,'lucide:LayoutDashboard',10,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/overview' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/pools','storage-pools','','gb28181/storage/pools','存储资源',2,'',0,0,'lucide:Database',20,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/pools' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/policies','storage-policies','','gb28181/storage/policies','存储策略',2,'',0,0,'lucide:Layers',30,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/policies' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/jobs','storage-jobs','','gb28181/storage/jobs','迁移任务',2,'',0,0,'lucide:ArrowLeftRight',40,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/jobs' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/alerts','storage-alerts','','gb28181/storage/alerts','存储告警',2,'',0,0,'lucide:Bell',50,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/alerts' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,component,title,type,permission,created_at,updated_at,created_by)
SELECT m.id,'','','','管理存储与副本',3,'gb28181:storage:manage',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center/overview' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE permission='gb28181:storage:manage' AND deleted_at IS NULL);

INSERT INTO sys_api (title,path,method,api_group,created_at,updated_at,created_by)
SELECT v.title,v.path,v.method,'存储管理',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1 FROM (
SELECT '存储概览' title,'/api/gb28181/storage/overview' path,'GET' method
 UNION ALL SELECT '迁移任务' title,'/api/gb28181/storage/jobs' path,'GET' method
 UNION ALL SELECT '测试存储连接' title,'/api/gb28181/storage/test' path,'POST' method
 UNION ALL SELECT '保存存储资源' title,'/api/gb28181/storage/pools' path,'POST' method
 UNION ALL SELECT '保存策略' title,'/api/gb28181/storage/policies' path,'POST' method
 UNION ALL SELECT '关联录像计划' title,'/api/gb28181/storage/bindings' path,'POST' method
 UNION ALL SELECT '管理迁移与告警' title,'/api/gb28181/storage/actions' path,'POST' method
) v WHERE NOT EXISTS (SELECT 1 FROM sys_api a WHERE CONVERT(a.path USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(v.path USING utf8mb4) COLLATE utf8mb4_general_ci AND CONVERT(a.method USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(v.method USING utf8mb4) COLLATE utf8mb4_general_ci);

INSERT INTO sys_menu_api (menu_id,api_id)
SELECT m.id,a.id FROM sys_menu m CROSS JOIN sys_api a
WHERE m.permission='gb28181:storage:manage' AND m.deleted_at IS NULL AND a.path LIKE '/api/gb28181/storage/%'
AND NOT EXISTS (SELECT 1 FROM sys_menu_api ma WHERE ma.menu_id=m.id AND ma.api_id=a.id);

INSERT INTO sys_role_menu (role_id,menu_id)
SELECT 1,m.id FROM sys_menu m
WHERE (m.path='/storage-center' OR m.path LIKE '/storage-center/%' OR m.permission='gb28181:storage:manage') AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_role_menu rm WHERE rm.role_id=1 AND rm.menu_id=m.id);

INSERT INTO sys_casbin_rule (ptype,v0,v1,v2,v3,v4,v5)
SELECT 'p','role_1',a.path,a.method,'*','',''
FROM sys_api a WHERE a.path LIKE '/api/gb28181/storage/%'
AND NOT EXISTS (SELECT 1 FROM sys_casbin_rule r WHERE r.ptype='p' AND r.v0='role_1' AND CONVERT(r.v1 USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(a.path USING utf8mb4) COLLATE utf8mb4_general_ci AND CONVERT(r.v2 USING utf8mb4) COLLATE utf8mb4_general_ci=CONVERT(a.method USING utf8mb4) COLLATE utf8mb4_general_ci);
