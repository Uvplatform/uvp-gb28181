# 菜单初始化与升级

默认菜单的层级、标题、图标和排序来自 `server/resource/database/baseline/seeds/sys_menu.jsonl`。前端使用服务端按角色过滤、排序后的树，个人置顶只影响当前账号的侧栏。后台调整顺序后，重新加载路由即可看到变化。

## 系统管理员的默认菜单

| 顺序 | 一级入口 | 主要内容 |
| --- | --- | --- |
| 1–6 | 仪表盘、设备列表、资源目录、多屏播放、告警管理、OpenAPI 客户端 | 直接打开页面 |
| 7 | 录像与图像 | 设备录像、云端录像、录像缓存、录像计划、图像库 |
| 8 | 国标接入 | 国标平台接入信息、国标服务配置、国标级联、国标接入安全 |
| 9 | 流媒体管理 | 推拉流管理、运行总览、节点管理、流与会话 |
| 10 | 存储管理 | 存储概览、存储资源、存储策略、迁移任务、存储告警 |
| 11 | 运维与日志 | 固件仓库、服务升级、任务管理及各类日志 |
| 12 | 系统管理 | 账号、角色、菜单、部门、字典、在线用户、系统配置、接口管理 |

## 发布与升级

新安装使用随包的数据库基线。已有数据的实例应同时更新后端和前端，正常启动时由后端按版本记录执行增量迁移。不要在已有库上重导全量建库脚本。

`2026-12-29-unified-menu` 在存储管理和资源目录迁移之后执行。它按路径查找现有目录，保留页面 ID 和按钮绑定，只为已有页面授权补齐父目录。旧任务调度目录仍有自定义子项时会保留。默认入口的排序会在迁移时统一，完成后可在菜单管理中调整。迁移不提供自动还原旧布局的脚本，升级前如需保留原布局，应备份数据库。

## 维护与校验

新增或移动入口时，同步维护菜单种子、角色关联和增量迁移。涉及按钮或接口时，检查 `sys_menu_api`、`sys_api` 与 `sys_casbin_rule`。前端分组标题使用 `web/src/lang/modules` 中的翻译键。

在仓库根目录先生成四套数据库脚本，再从 MySQL 脚本生成 SQLite 基线。

```sh
python3 server/resource/database/baseline/generate_sql.py
python3 server/resource/database/sqlitebaseline/generate.py
python3 server/resource/database/sqlitebaseline/verify_baseline.py
(cd server && go test ./app/gb28181/migration ./resource/database ./cmd/uvp-setup)
(cd web && pnpm exec vitest run src/layout/components/Menu src/router/menuComponentContract.test.ts)
```
