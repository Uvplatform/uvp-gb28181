IF OBJECT_ID('gb_storage_pool','U') IS NULL CREATE TABLE gb_storage_pool (
 id BIGINT IDENTITY(1,1) PRIMARY KEY, name NVARCHAR(100) NOT NULL UNIQUE, kind INT NOT NULL,
 path NVARCHAR(512) NOT NULL, endpoint NVARCHAR(512) NOT NULL, region NVARCHAR(100) NOT NULL,
 bucket NVARCHAR(100) NOT NULL, address NVARCHAR(32) NOT NULL, capacity DECIMAL(18,6) NOT NULL,
 threshold INT NOT NULL, volume_id VARCHAR(40) NOT NULL, credentials NVARCHAR(3000) NOT NULL, acknowledged INT NOT NULL
);
IF OBJECT_ID('gb_storage_policy','U') IS NULL CREATE TABLE gb_storage_policy (
 id BIGINT IDENTITY(1,1) PRIMARY KEY, name NVARCHAR(100) NOT NULL UNIQUE, storage_mode INT NOT NULL,
 local_id BIGINT NOT NULL, remote_id BIGINT NOT NULL, local_days INT NOT NULL, remote_days INT NOT NULL, delay_days INT NOT NULL
);
IF OBJECT_ID('gb_storage_binding','U') IS NULL CREATE TABLE gb_storage_binding (
 plan_id BIGINT PRIMARY KEY, policy_id BIGINT NOT NULL, slice_minutes INT NOT NULL, updated_at DATETIME2 NOT NULL
);
IF OBJECT_ID('gb_storage_job','U') IS NULL CREATE TABLE gb_storage_job (
 file_id BIGINT PRIMARY KEY, object_name NVARCHAR(240) NOT NULL, channel NVARCHAR(255) NOT NULL,
 policy_name NVARCHAR(100) NOT NULL, local_id BIGINT NOT NULL, remote_id BIGINT NOT NULL,
 local_days INT NOT NULL, remote_days INT NOT NULL, state NVARCHAR(24) NOT NULL, size_bytes BIGINT NOT NULL,
 digest NVARCHAR(64) NOT NULL, local_ready INT NOT NULL, remote_ready INT NOT NULL, released INT NOT NULL, purge_pending INT NOT NULL,
 attempts INT NOT NULL, acknowledged INT NOT NULL, reason NVARCHAR(512) NOT NULL,
 end_at DATETIME2 NOT NULL, transfer_at DATETIME2 NOT NULL, next_at DATETIME2 NOT NULL, created_at DATETIME2 NOT NULL, updated_at DATETIME2 NOT NULL
);
IF OBJECT_ID('gb_storage_day','U') IS NULL CREATE TABLE gb_storage_day (
 day_key NVARCHAR(10) PRIMARY KEY, used_bytes BIGINT NOT NULL
);
IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name='idx_storage_due' AND object_id=OBJECT_ID('gb_storage_job')) CREATE INDEX idx_storage_due ON gb_storage_job (next_at,state);
IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name='idx_storage_status' AND object_id=OBJECT_ID('gb_storage_job')) CREATE INDEX idx_storage_status ON gb_storage_job (state,updated_at);
IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name='idx_storage_created' AND object_id=OBJECT_ID('gb_storage_job')) CREATE INDEX idx_storage_created ON gb_storage_job (created_at);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT 0,'/storage-center','StorageCenter','/storage-center/overview','',N'存储管理',1,'',0,0,'lucide:HardDrive',45,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM (SELECT 1 AS seed) v
WHERE NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/overview','storage-overview','','gb28181/storage/overview',N'存储概览',2,'',0,0,'lucide:LayoutDashboard',10,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/overview' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/pools','storage-pools','','gb28181/storage/pools',N'存储资源',2,'',0,0,'lucide:Database',20,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/pools' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/policies','storage-policies','','gb28181/storage/policies',N'存储策略',2,'',0,0,'lucide:Layers',30,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/policies' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/jobs','storage-jobs','','gb28181/storage/jobs',N'迁移任务',2,'',0,0,'lucide:ArrowLeftRight',40,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/jobs' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,redirect,component,title,type,permission,hide,disable,icon,sort,created_at,updated_at,created_by)
SELECT m.id,'/storage-center/alerts','storage-alerts','','gb28181/storage/alerts',N'存储告警',2,'',0,0,'lucide:Bell',50,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE path='/storage-center/alerts' AND deleted_at IS NULL);

INSERT INTO sys_menu (parent_id,path,name,component,title,type,permission,created_at,updated_at,created_by)
SELECT m.id,'','','',N'管理存储与副本',3,'gb28181:storage:manage',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1
FROM sys_menu m WHERE m.path='/storage-center/overview' AND m.deleted_at IS NULL
AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE permission='gb28181:storage:manage' AND deleted_at IS NULL);

INSERT INTO sys_api (title,path,method,api_group,created_at,updated_at,created_by)
SELECT v.title,v.path,v.method,N'存储管理',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,1 FROM (
SELECT N'存储概览' title,'/api/gb28181/storage/overview' path,'GET' method
 UNION ALL SELECT N'迁移任务' title,'/api/gb28181/storage/jobs' path,'GET' method
 UNION ALL SELECT N'测试存储连接' title,'/api/gb28181/storage/test' path,'POST' method
 UNION ALL SELECT N'保存存储资源' title,'/api/gb28181/storage/pools' path,'POST' method
 UNION ALL SELECT N'保存策略' title,'/api/gb28181/storage/policies' path,'POST' method
 UNION ALL SELECT N'关联录像计划' title,'/api/gb28181/storage/bindings' path,'POST' method
 UNION ALL SELECT N'管理迁移与告警' title,'/api/gb28181/storage/actions' path,'POST' method
) v WHERE NOT EXISTS (SELECT 1 FROM sys_api a WHERE a.path=v.path AND a.method=v.method);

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
AND NOT EXISTS (SELECT 1 FROM sys_casbin_rule r WHERE r.ptype='p' AND r.v0='role_1' AND r.v1=a.path AND r.v2=a.method);
