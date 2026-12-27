# 自建发布站点与在线升级接入

本文面向负责发布和运维的管理员，说明如何把签名升级清单放到自建 HTTPS 站点，并让 UVP 实例从该站点检查和下载更新。运行中的 UVP 不需要访问 GitHub。

## 适用范围

自建站点发布工具 `scripts/publish-upgrade-release.mjs` 默认处理以下六个 Linux 目标。绿色包离线交付使用 `scripts/build-offline-upgrades.mjs`，覆盖 Linux AMD64、Linux ARM64 和 Windows AMD64。两套工具的制品范围不同。

```text
standalone/linux/amd64
systemd/linux/amd64
compose/linux/amd64
standalone/linux/arm64
systemd/linux/arm64
compose/linux/arm64
```

使用上述六目标发布工具正式发布时必须提供完整矩阵，除非在隔离测试中显式传入 `--target` 收窄范围。缺少目标、多出未声明目标、制品大小或 SHA-256 不匹配都会阻止发布。

本文不是 Linux 双架构、systemd、Docker daemon、外置数据库恢复或浏览器端到端验收的替代证据。目前尚未完成真实六目标 Linux 矩阵验收，也没有配置生产发布域名、Registry 或生产签名密钥。

## 站点约定

设发布根地址为 `https://updates.example.com/uvp-gb28181`。静态站点应保留以下结构：

```text
channels/stable/manifest.json
channels/beta/manifest.json
releases/<release_id>/manifest.json
releases/<release_id>/<artifact-file>
```

`releases/<release_id>` 是不可变目录。发现错误时创建新的 `release_id` 和新的签名清单，不能覆盖已发布制品。通道指针在所有制品和 release manifest 均可用后最后更新。

建议对 `channels/*/manifest.json` 设置短缓存或 `Cache-Control: no-store`，对 `releases/<release_id>/*` 使用长期不可变缓存。站点必须使用受实例信任的 HTTPS 证书，不能把通道请求重定向到未登记的域名或 HTTP。

`scripts/publish-upgrade-release.mjs` 只写入本地静态站点目录，不会访问网络或自动上传。发布平台应先把该目录同步到隔离的站点暂存区，验证下载路径后再按“release 目录先到位、通道指针最后切换”的顺序完成站点侧发布。

## 构建身份

每个发行使用一个唯一的 `build_id`。正常发行建议使用完整 Git commit；从非干净工作区构建时必须显式分配独立 ID，不能把本地改动伪装成某个 commit。

同一 `build_id` 会进入以下位置：

- 后端二进制的 Go `-ldflags`；
- 前端 Vite 的 `VITE_BUILD_ID`，并在浏览器根元素上写入非展示型 `data-uvp-build-id`；
- 包内后端和前端 `version.json`；
- 已签名 release manifest 的 `build_id`。

发行脚本会扫描构建后的 `dist/**/*.js`，确认编译产物实际带有该标识。仅修改 `version.json` 不能通过该检查。

## 签名与本地发布

签名私钥只应存在于受控 CI 密钥存储或隔离发布机。不要将 PEM 文件提交到仓库、放进升级包或写入应用配置。

准备 release payload 时，`version` 和 `build_id` 必须与本次全部制品一致，URL 必须指向最终自建站点的不可变 release 目录。使用测试密钥和测试域名验证流程时，可按如下形态生成签名清单：

```bash
node scripts/sign-upgrade-manifest.mjs \
  --payload release.json \
  --key-id release-2026 \
  --private-key /secure/release-2026.pem \
  --artifact 'standalone/linux/amd64|out/standalone-amd64.tar.gz|https://updates.example.com/uvp-gb28181/releases/r-20261016/standalone-amd64.tar.gz' \
  --artifact 'systemd/linux/amd64|out/systemd-amd64.tar.gz|https://updates.example.com/uvp-gb28181/releases/r-20261016/systemd-amd64.tar.gz' \
  --artifact 'compose/linux/amd64|out/compose-amd64.tar.gz|https://updates.example.com/uvp-gb28181/releases/r-20261016/compose-amd64.tar.gz' \
  --artifact 'standalone/linux/arm64|out/standalone-arm64.tar.gz|https://updates.example.com/uvp-gb28181/releases/r-20261016/standalone-arm64.tar.gz' \
  --artifact 'systemd/linux/arm64|out/systemd-arm64.tar.gz|https://updates.example.com/uvp-gb28181/releases/r-20261016/systemd-arm64.tar.gz' \
  --artifact 'compose/linux/arm64|out/compose-arm64.tar.gz|https://updates.example.com/uvp-gb28181/releases/r-20261016/compose-arm64.tar.gz' \
  --out out/r-20261016-manifest.json
```

先执行 dry-run。未传 `--target` 时，发布器要求上述完整六目标矩阵：

```bash
node scripts/publish-upgrade-release.mjs \
  --site-dir /srv/uvp-updates-staging \
  --base-url https://updates.example.com/uvp-gb28181 \
  --release-manifest out/r-20261016-manifest.json \
  --artifact out/standalone-amd64.tar.gz \
  --artifact out/systemd-amd64.tar.gz \
  --artifact out/compose-amd64.tar.gz \
  --artifact out/standalone-arm64.tar.gz \
  --artifact out/systemd-arm64.tar.gz \
  --artifact out/compose-arm64.tar.gz \
  --private-key /secure/release-2026.pem \
  --key-id release-2026 \
  --published-at 2026-10-16T00:00:00Z \
  --expires-at 2026-11-16T00:00:00Z \
  --dry-run
```

确认暂存站点内容、签名、下载地址和 SHA-256 后，移除 `--dry-run` 才会写入本地站点目录。该操作不会把内容发布到外部网络；外部站点发布仍由发布平台的受控部署步骤负责。

重新签发同一 release 的通道有效期时，使用 `--refresh --channel-sequence <new-sequence>`，并且不传制品。`--refresh` 只更新已存在且摘要一致的通道指针，不会改写 release 目录。

## 实例接入

每个实例的 `config.yml` 配置受信任发布源和公钥。值示例中的域名、公钥和部署类型必须替换成该实例的实际值：

```yaml
upgrade:
  release_source: "https://updates.example.com/uvp-gb28181/channels/stable/manifest.json"
  trusted_keys:
    release-2026: "<Ed25519 public key in base64 or hex>"
  deployment: "standalone"
```

绿色安装包构建时可用 `UVP_UPGRADE_TRUSTED_KEYS` 注入同一组发行公钥，值为 JSON 对象，键是签名清单使用的 `key_id`，值为 Base64 或十六进制 Ed25519 公钥。例如 Linux 构建：

```bash
UVP_UPGRADE_TRUSTED_KEYS='{"release-2026":"<Ed25519 public key>"}' bash deploy/standalone/build-standalone.sh
```

Windows 构建前在 PowerShell 设置同名环境变量即可。发行私钥只供签名工具使用，不能放进包或部署配置。未指定公钥时，当前绿色包助手会使用内置官方公钥，未指定在线源时使用内置官方地址。自建站点请同时配置发布源和相应的发行公钥，重新登记并重启助手后核对。自定义的非空公钥集合会取代默认集合。离线导入也会使用当前助手信任的公钥验签。

历史安装须先完成实例注册，验证助手连接、共享状态目录、业务用户和部署适配器。检查更新与下载不会授权停服。页面及手动命令的确认、取消和恢复流程见 [Linux 绿色包](../deploy/standalone/README.md) 和 [Windows 绿色包](../deploy/standalone-windows/README.md)。

已登记的绿色包可用 `./uvp-gb28181-ctl.sh upgrade storage` 或 `.\uvp-gb28181-ctl.cmd upgrade storage` 只读检查本机容量。先用 `upgrade help` 确认版本支持。如何定位 SQLite、文件日志及备份占用，如何检查清理任务和选择恢复点，见[绿色包容量检查手册](green-package-storage.md)。

### Docker 部署

Docker 单镜像和 Compose 均由管理员在宿主机更新镜像并按原挂载重建容器。平台不提供在线或离线升级入口，无需为此部署宿主升级助手。发布工具中的 Compose 制品目标仅说明制品格式，具体操作见[单镜像说明](../deploy/all-in-one/README.md)和 [Compose 部署说明](../README.md)。

## 定时检查和停服确认

定时检查只检查更新。页面上的「准备升级包」会下载或读取已导入的包，校验目标和磁盘空间。进入 `awaiting_confirmation` 后业务仍在运行。刷新、离开或重新打开页面均不会提交停服。

维护窗口内，管理员核对数据库备份、目标构建和兼容性后，选择「立即升级」并确认，或在安装目录执行 `upgrade apply TASK_ID` 并按提示输入目标版本。准备期间和等待确认时可用 `upgrade cancel TASK_ID` 取消。手动命令均须通过对应平台的控制脚本运行。

断线后用 `upgrade status TASK_ID` 查看原任务。只有 `succeeded` 且已提交，实际版本和构建也与目标一致，才算升级成功。`rolled_back` 表示已退回旧版本。如提示 `recovery_required`，先核验备份、诊断及助手授权的任务 ID，再按手册执行恢复。不要对已提交任务或旧的失败任务强制回退。

## 发布前核对

- `build_id`、后端运行时身份、前端已编译 JavaScript、包内元数据和签名 manifest 一致。
- 六目标制品均来自同一个已核对的构建输入；签名后任一制品替换、截断或缺失都会被 SHA-256 检查拒绝。
- release manifest 和 channel pointer 的 Ed25519 签名均可用目标实例内置的公钥验证。
- 静态站点从目标网络可访问，且运行时请求不会触及 GitHub。
- 生产发布前在隔离环境完成对应的 Linux 架构、部署方式、数据库和恢复测试；不要用本地脚本测试代替这些证据。

## 停服期间查看升级进度

新版助手会把当前任务的脱敏进度写入安装根的 `updater-progress/`，由 Nginx 直接提供。已登录且具有升级查看权限的页面通过原状态接口取得当前任务的只读查看地址；该地址含任务专属随机凭据，不要转发。该通道不依赖业务后端或数据库，也不能创建、应用或回退任务。快照不含备份路径、暂存路径、账号和原始错误；完整诊断仍从恢复后的管理接口或本机助手日志读取。

启用时需要配套更新运行中的升级助手、管理页面、控制脚本和 Nginx 配置。仅更新页面不会让旧助手具备发布能力。已有安装从旧组件升级到这一版时，执行升级的仍可能是旧助手，所以这一次仍可能只能看到重连；组件全部更新并重启助手、重新加载 Nginx 后，后续升级才能持续显示进度。Linux 标准安装的助手启动时会从已激活的 release 同步安装根控制脚本，补齐旧助手只切换 current 的缺口；自定义控制脚本不自动覆盖。旧控制脚本不支持升级专用停止动作时，助手保留原停止行为以兼容，不能承诺停服期间可见。

- Linux 绿色部署的升级专用停止动作保留 Nginx 和助手，业务后端、缓存及媒体服务照常停止；切换后校验并重载 Nginx 配置。保留的 Nginx 程序文件在下次正常重启时更新。
- Windows 在备份和迁移期间保留页面入口，替换程序文件前停止 Nginx 以释放文件锁；此时会短暂显示重连，启动后自动接续。
- systemd 的宿主 Nginx 读取安装根的快照目录。Compose 前端需要只读挂载该目录；更新前端容器期间也可能短暂重连。
- 快照每秒刷新心跳。助手停止或文件不可读时，页面会将进度标记为不可实时读取；助手的成功结果不替代业务后端恢复后的版本身份核验。
- Nginx 仅开放符合固定格式的进度 JSON，禁止目录列表、写请求、缓存和该地址的访问日志。快照在终态 24 小时后由助手移除；不要把整个 `updater-state/` 暴露为静态目录。
