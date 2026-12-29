# UVP-GB28181 统一视频接入平台 · Linux 绿色安装包

解压即用。**不需要预装任何东西** —— 数据库（SQLite）、缓存（Redis）、流媒体
（ZLMediaKit）、Web 服务器（nginx）全部随包自带，**自签证书也随包自带**。只需要：

- x86_64 或 aarch64 的 Linux，**glibc 2.28 及以上**（银河麒麟 V10 SP2 / 统信 UOS /
  openEuler 等国产系统均可）。

> 从 v1.1.6 起**不再需要 Python**（也不再需要 openssl）：建库、改端口、对齐密钥、
> 重置口令全部由包内 `bin/uvp-setup`（纯 Go 静态二进制）完成。老版本需要
> python3 ≥ 3.5，这也是这版去掉它的原因 —— CentOS 7 只带 python2.7。

---

## 一、启动

```bash
tar -xzf uvp-gb28181-*.tar.gz
cd uvp-gb28181              # 解压出来的固定目录就是「安装根」，后面所有命令都在这里执行
./uvp-gb28181-ctl.sh start
```

> 如果提示 `Permission denied`，说明解压工具丢了可执行位：
> `chmod +x uvp-gb28181-ctl.sh` 即可（或直接用 `bash uvp-gb28181-ctl.sh start`）。

> 📌 **目录名不带版本号**：压缩包文件名带版本（`...-1.3.2.tar.gz`），解压出来的安装根
> 固定叫 **`uvp-gb28181`**。因为安装目录是一次选定、长期使用的路径，在线升级只替换
> 目录里的内容 —— 目录名要是跟着版本变，就会出现「目录写着 1.2.1、实际跑 1.3.2」。
> 要看当前实际版本，用 `./uvp-gb28181-ctl.sh status`（首行）或登录页右下角。

首次启动会自动建库（约 1 分钟，会打印进度），完成后输出访问地址：

```
http://<本机IP>:51000
```

> **默认是明文 HTTP**（免证书、免浏览器安全提示）。要用 HTTPS，登录后到
> **系统设置 → 系统配置 → HTTPS** 打开开关、指定端口即可（**证书已随包内置**，不传也能用；
> 只有想换成客户自己的证书时才需要上传）；
> 改完平台会自动重载并给出新地址，重启后也保持你的选择。
> 开 HTTPS 时若继续用自签名证书，浏览器会提示「不安全 / 证书不受信任」，选择**继续访问**即可。

**初始账号：`admin` / `123456`** —— 登录后系统会**强制要求修改密码**。

> 口令来自 `config/config.yml` 的 `server.demoaccount.defaultpassword`，`start` 的输出里
> 也会把它打出来；如果你改过配置，以配置为准。**把自己设的新口令忘了**见第四节。

`start` 是**幂等**的：重复执行只会把没起来的组件补起来。

---

## 二、日常操作

| 操作 | 命令 |
|---|---|
| 启动 | `./uvp-gb28181-ctl.sh start` |
| 停止 | `./uvp-gb28181-ctl.sh stop` |
| 重启 | `./uvp-gb28181-ctl.sh restart` |
| 查看状态 | `./uvp-gb28181-ctl.sh status` |

**开机自启**（可选，需要 root）：

```bash
./uvp-gb28181-service-install.sh          # 注册 + 开机自启（不立即启动）
./uvp-gb28181-service-install.sh --now    # 注册并立即接管（会先停掉手工实例）
sudo ./uvp-gb28181-service-install.sh --firewall-only  # 只注册并启动防火墙代理
./uvp-gb28181-service-uninstall.sh        # 卸载服务注册（不动数据）
```

服务名是 `uvp-gb28181`，之后用 `systemctl status uvp-gb28181` 查看。
注册服务时会**同时**装一个 `uvp-gb28181-firewall-agent`（root，nftables）—— 见下面「主机防火墙代理」。

### 主机防火墙代理（国标接入安全 · 内核级封禁）

**国标接入安全**页面的「保护 / 严格」模式有两层防护：应用层准入（后端进程内直接丢弃报文）
和**内核级封禁**（把攻击源 IP 写进 nftables，在 raw/prerouting 上丢包）。第二层由
`bin/uvp-firewall-agent` 执行。通过 systemd 注册时需要管理员授权，运行时由 systemd 授予管理 nftables 所需的能力。

从观察模式切换时，主机防火墙规则确认生效后才会保存保护模式。若页面提示代理未就绪，在绿色包目录运行
`sudo ./uvp-gb28181-service-install.sh --firewall-only`，再回页面重试。普通账号也可以选择「仅应用层保护」。

| 启动方式 | 内核级封禁 | 说明 |
|---|---|---|
| `sudo ./uvp-gb28181-ctl.sh start` | ✅ | 代理以 root 启动，socket 在 `run/firewall-agent.sock` |
| `./uvp-gb28181-ctl.sh start`（普通用户） | ❌ 仅应用层 | 页面显示「主机防火墙 降级」 |
| `sudo ./uvp-gb28181-service-install.sh --firewall-only` | ✅ | 只注册并启动由 systemd 托管的代理 |

> 普通用户启动不是错误：平台功能不受影响，只是少一层内核封禁。
> 内核封禁还需要目标机装了 **nftables**（`nft` 命令）；缺了代理会在 `logs/firewall-agent.log` 里报错，
> 页面同样显示「降级」，不会影响平台启动。
> ⚠️ 用 `sudo ./uvp-gb28181-ctl.sh start` 启动时，`data/`、`logs/`、`run/` 会变成 root 属主；
> 之后如果要改回普通用户或注册 systemd 服务，先 `sudo chown -R <用户>:<组> data logs run`。
> 想长期以内核封禁方式运行，**首选注册服务**（代理由 systemd 托管，业务仍按原用户跑）。
> 状态口径：`./uvp-gb28181-ctl.sh status` 会多打一行「防火墙代理」。

---

## 三、端口规划（局域网访问需放行）

整段 **51000-51064 连续无空洞**，一条防火墙规则即可覆盖：

| 端口 | 用途 |
|---|---|
| 51000 | 管理页面与设备明文入口（HTTP，**默认入口**）；开启 HTTPS 后自动跳转到 51001 |
| 51001 | 管理页面（HTTPS，**默认关闭**，在系统配置里开启后才监听） |
| 51002 | 后端 API（仅由本机 Nginx 转发） |
| 51003 | Redis（只监听 127.0.0.1，无需放行） |
| 51004-51013 | 流媒体（ZLM）各协议：HTTP/RTSP/RTMP/RTC/WebRTC 信令/SRT/ONVIF/STUN |
| 51014-51063 | 流媒体 RTP 收发端口段（UDP + TCP 成对占用） |
| 51064 | SIP 信令（**由平台引导页录入**，不在启动预检范围内） |

本机若开了防火墙（firewalld / ufw），放行：

```bash
# firewalld（银河麒麟 / openEuler / RHEL 系）
sudo firewall-cmd --permanent --add-port=51000-51064/tcp
sudo firewall-cmd --permanent --add-port=51004-51064/udp
sudo firewall-cmd --reload

# ufw（Ubuntu / 统信 UOS）
sudo ufw allow 51000:51064/tcp
sudo ufw allow 51004:51064/udp
```

> `start` 收尾会把上面两条命令**按本机实际端口**打印出来，直接照抄即可。
> 启动前脚本还会**逐个端口真实绑定一次**做预检；被占用会明确报出「谁占着」，
> 而不是起一半留在那里（端口被别人占着却硬启动时，nginx 会连到别的系统上，
> 而 `status` 仍报「运行中」，浏览器里看到的是别人的页面）。

---

## 四、忘记了登录口令

平台上**没有**「忘记密码」自助入口（登录页那个链接是预留的），口令忘了只能把它
**还原成出厂口令**：

```bash
./uvp-gb28181-ctl.sh reset-password            # 默认重置 admin
./uvp-gb28181-ctl.sh reset-password <账号名>   # 指定账号（一般用不到）
```

它会：

1. 把账号口令还原成出厂口令（同上：`config/config.yml` 的 `server.demoaccount.defaultpassword`）；
2. 标记该账号「首次登录必须改密」—— 所以下次登录后会**强制**让你设一个新口令；
3. 顺手清掉 Redis 里的登录失败/锁定记录（连错 3 次会锁 10 分钟，这一步省得等）。

> ⚠️ 这是「重置」不是「找回」：旧口令**不会被恢复**，改成新口令后请记好。
> ⚠️ 提示「找不到数据库」= 这台机器还没启动过（库里还没有账号），先执行 `start`。
> ⚠️ 命令只动一个账号，**不碰**设备、通道、录像等任何业务数据，也不删库不重建库。
> ⚠️ 它工作在 `data/uvp.db` 这一个文件上，改完即可直接登录（无需重启）；仍登不上就
> `./uvp-gb28181-ctl.sh restart` 再试。

---

## 五、改端口（可选，**全部 16 个都能改**）

打开 `config/config.env`，**最上面就是「端口区」**（`# [uvp-ports]` 开头那一段）——
出包时已把 16 个端口连同当前默认值写好，直接改数字即可：

```ini
UVP_NGINX_HTTP_PORT=51000
UVP_HTTPS_PORT=51001
UVP_HTTP_PORT=51002
UVP_REDIS_PORT=51003
UVP_ZLM_HTTP_PORT=51004
UVP_ZLM_SSL_PORT=51007
UVP_ZLM_RTSP_PORT=51005
UVP_ZLM_RTMP_PORT=51006
UVP_ZLM_RTC_PORT=51008
UVP_ZLM_RTP_PROXY_PORT=51014
UVP_ZLM_RTP_RANGE=51014-51063
UVP_ZLM_SIGNALING_PORT=51009
UVP_ZLM_SIGNALING_SSL_PORT=51010
UVP_ZLM_SRT_PORT=51011
UVP_ZLM_ONVIF_PORT=51012
UVP_ZLM_ICE_PORT=51013
```

改完 `./uvp-gb28181-ctl.sh restart`，就这些。每个键的用途在文件里的注释段和
`deploy/standalone/PORTS.md` 都有说明。

> ⭐ **不用**再手写 `UVP_USER_SET_…=1` 标记。程序每次启动把生效值记在
> `config/.port-baseline`，下次发现文件里的值跟它不一样，就认定是你改的，
> 自动采纳并补上标记。老包留下的标记仍然有效。
>
> ⭐ 1.1.19 起，**全新包解压后、第一次启动之前**改也生效（解压 → 改 → start）。
> 1.1.18 及更早的包没有这条：全新包还没有基线文件，改了会被**静默忽略**、回退默认段。
> 那些版本要先 `start` 一次再改，或手写上面那行标记。
>
> ⛔ `UVP_ZLM_RTP_RANGE` 与 `UVP_ZLM_RTP_PROXY_PORT` 必须同一个起点：
> 只改一个时程序会按你改的那个自动拉齐另一个；两个都改且互相矛盾 ⇒ **拒绝启动**并说明原因。
> 端口还必须 ≥ 1024（本包以普通用户运行，绑不上特权端口）。
>
> ⛔ **SIP 端口不在这个文件里**：登录后在引导页里设置（存数据库），
> 默认值 = RTP 段尾 + 1。改了它，存量设备必须逐台改成同一端口。
>
> ⛔ 改了端口后，`restart` 会重新打印「访问地址」和「防火墙放行命令」——
> 按新打印的来，旧规则里的端口可以删掉。

### 5.1 端口段和系统临时端口范围重叠（Linux 默认就会）

Linux 的 `net.ipv4.ip_local_port_range` 默认是 `32768 60999`，而本包默认段
`51000-51064` **整段落在里面**。后果是：本机任何一条出站连接（后端连 Redis / MySQL、
DNS 查询都算）都可能把段内某个端口当成**源端口**，此时 `ss -lnt` 里看不到监听，
但 ZLM / nginx 就是绑不上 —— 偶发启动失败、重试无效、过一会儿又好了。

`start` 的端口预检会把这类占用报出来（它会同时查非监听占用）。要根治（推荐）：

```bash
sudo sysctl -w net.ipv4.ip_local_reserved_ports="51000-51064"
# 持久化：追加，别覆盖已有的保留段
echo 'net.ipv4.ip_local_reserved_ports = 51000-51064' \
  | sudo tee -a /etc/sysctl.d/99-uvp-ports.conf
```

也可以整段换到 32768 以下（如 24000 段）。详见 `PORTS.md` 的「已知隐患」一节。

> ⚠️ 为什么**不**直接把默认段改掉：改默认值等于所有存量现场**升级后端口全变**
> （访问地址、防火墙规则、设备侧媒体配置都要重配），比偶发绑失败破坏大得多。
> 新部署可以直接选 32768 以下的段。

`config.env` 里**其他内容请勿删除** —— 里面有 SIP 报文诊断密钥和 OpenAPI 主密钥，
缺了对应功能会**静默**不可用（页面能打开，但相关菜单永远是空的）。

---

## 六、备份 / 迁移 / 升级

### 升级前先备份

先核对独立备份是否覆盖必要数据、经过恢复验证，且备份时间满足可接受的数据损失范围。满足这些条件的日常备份可复用。缺少可靠备份、迁机或涉及不可逆迁移时，应在维护窗口停服，确认写入已停止后备份整个安装目录。保留权限、符号链接和隐藏文件。至少核对 `config/`（含 `config.env`、密钥及 `zlm.ini`）、`data/`、`resource/public/uploads/`、`resource/public/gb-channel-snapshot/` 和 `vendor/nginx/conf/uvp.crt`、`uvp.key`。单独备份外置数据库、外接 Redis、自定义录像与快照目录。如为备份停过服，验证备份后按原方式启动平台与升级助手。

包含 `upgrade storage` 的版本可在不停服时查看 SQLite 主文件、WAL、可复用空闲页、常用日志和备份目录的大小。此命令不清理数据。在线、离线和手动升级均在停写后建立恢复点，按数据库大小与空闲比例选择分页复制或紧凑备份。默认录像和快照目录 `data/zlm-recordings/`、`data/zlm-snapshots/` 原地保留，请另外保护这些文件。备份进度和用时可在升级页或 `upgrade status TASK_ID` 查看。

下列步骤适用于原地升级。迁机或重建实例前应先停止旧实例，核实进程授权域与数据库的绑定、密钥、外部挂载、路径和端口。若提示 `database_domain_mismatch`，停止切换，保留原安装与完整备份，按迁移流程核对授权。请勿删除或改写数据库中的授权记录。

### 在线、离线和手动升级

- **在线**。进入「系统管理 → 服务升级」，选择「检查在线更新」，核对目标版本和更新说明，点击「准备升级包」。
- **离线**。在同一页面选择「导入离线升级包」，上传与本机匹配的 `uvp-版本-linux-amd64.upgrade.tar` 或 `uvp-版本-linux-arm64.upgrade.tar`，校验成功后准备升级包。
- **手动**。在安装根目录用启动平台的账号执行下方命令。使用签名的 `.upgrade.tar`，可从其他目录传入绝对或相对路径。不要用 `.tar.gz` 全量包覆盖旧目录，不要自行修改 `current`、`releases/` 或任务文件。已经升级过的安装可能从 `current` 指向的版本运行。

页面准备完成后服务仍在运行。进入维护窗口再点击「立即升级」并确认，视频和录像会短暂中断。离开页面、刷新或关闭浏览器都不会代替确认。

```bash
./uvp-gb28181-ctl.sh upgrade help
./uvp-gb28181-ctl.sh upgrade storage
./uvp-gb28181-ctl.sh upgrade status
# 将路径换成实际下载的、版本高于当前实例的签名升级包
./uvp-gb28181-ctl.sh upgrade "/path/to/uvp-版本-linux-amd64.upgrade.tar"
```

命令会显示任务 ID、目标版本、构建号和摘要。核对后在 5 分钟内输入提示中的版本号并回车，才会提交停服。其他输入或超时会保留待确认任务。也可以分步操作，将 `TASK_ID` 替换成实际任务 ID。

```bash
./uvp-gb28181-ctl.sh upgrade prepare "/path/to/uvp-版本-linux-amd64.upgrade.tar"
./uvp-gb28181-ctl.sh upgrade status TASK_ID
./uvp-gb28181-ctl.sh upgrade apply TASK_ID
```

- 如果准备时提示磁盘空间不足，先扩容或释放非业务文件占用的空间，再重新准备。请保留升级状态、备份和版本目录。确认时还会复查空间。
- 暂不升级时可在准备阶段或等待确认时执行 `./uvp-gb28181-ctl.sh upgrade cancel TASK_ID`。断线或 Ctrl+C 后后台任务可能仍在运行，先用 `upgrade status TASK_ID` 查询，避免重复提交。
- `succeeded` 且已提交才算升级成功。再用 `upgrade status` 核对当前版本和构建，并验证登录、播放和录像。`rolled_back` 代表已经退回，需排查原因。`failed` 应先处理诊断信息。
- 仅当 `upgrade status` 明确提示当前任务需要人工恢复，才执行 `./uvp-gb28181-ctl.sh upgrade rollback TASK_ID`，核对备份后输入 `ROLLBACK`。这可能恢复旧 SQLite 快照。外置数据库不会由该命令自动还原。已提交版本和历史失败记录不可通过此命令降级。

**存量安装**。先看已安装控制脚本是否支持 `upgrade help`。已发布的原版 1.2.14 没有这个子命令。旧版请在「服务升级」页使用匹配的签名升级包升级到带新助手的版本，确认助手已切换后再使用命令。若助手不可用，先检查 `status` 和 `logs/updater.log`，不要跳过验签或覆盖程序。Docker 采用拉取指定镜像并重建容器的流程。

### 使用外接 Redis

如已自行部署 Redis，先停止 UVP，再在 `config/config.env` 中设置 `UVP_REDIS_MODE=external`。
在 `config/config.yml` 中设置 `server.cachetype: redis`，并填写 `redis.host`、`redis.port`、
`redis.password`（无密码留空）及 `redis.indexdb`。执行 `./uvp-gb28181-ctl.sh start` 后会验证连接和认证。
外接 Redis 由管理员独立管理，UVP 启停及在线升级期间保持其运行，连接配置保存在 `config/`。
切回内置模式时先停止 UVP，将 `UVP_REDIS_MODE` 改为 `bundled`，并将 Redis 连接配置恢复为本机内置实例。

### 外置数据库的升级准备

在升级助手所在机器安装与数据库版本匹配的 `mysqldump` 或 `pg_dump`，确认助手账号的 `PATH` 能找到它，写库账号具备导出权限。SQLite 不需要配置外置备份。SQL Server 需安排人工维护升级。

- **默认使用写库口令**。助手在预检和正式导出时分别读取安装目录下的 `config/config.yml`。MySQL 使用 `gormv2.mysql.write.pass`，PostgreSQL 使用 `gormv2.postgresql.write.pass`。只有库类型、主机、端口、库名和用户名与登记一致才会使用该口令。注册文件不保存口令。
- **可选覆盖**。在 `config/config.env` 或 systemd 的 `EnvironmentFile` 中设置 `UVP_UPGRADE_DB_PASSWORD`，也可以通过 `UVP_UPGRADE_DB_PASSWORD_ENV` 指定其他变量名。非空环境变量优先。若其口令错误，预检会失败，请更新或移除覆盖值。两个来源都为空也会阻止升级。
- **旧版首次升级**。实际执行预检的是当前运行的助手。原版 v1.2.14 和 v1.3.0 仍需显式提供备份口令，换用支持自动读取的新助手后才能省略。

变更数据库连接目标、环境变量或工具路径后，需要重启助手。先确认没有升级任务执行。脚本启动时依次执行 `./uvp-gb28181-ctl.sh stop-updater` 和 `./uvp-gb28181-ctl.sh start-updater`。由 systemd 托管时，在维护窗口重启 `uvp-gb28181-updater.service` 并确认 `uvp-gb28181.service` 已运行，业务可能随助手停止。

准备阶段和停服前会调用实际导出工具做限时预检（每次最多 30 秒）。MySQL 使用 `--where=0` 跳过表数据，PostgreSQL 使用 `--schema-only`。预检不保存导出结果，可发现连接、认证和部分权限问题。停写后才执行完整备份。外置备份默认上限为 8 GiB，可用 `UVP_UPGRADE_EXTERNAL_BACKUP_MAX_BYTES` 指定正整数字节数，容量预检按上限预留空间。

助手使用 MySQL 的 SQL 文本格式或 PostgreSQL 的自定义归档格式。保留独立备份，先在独立空库中演练还原。请勿将恢复命令直接指向运行库。

### 录像目录

ZLM 的录像默认保存在 `data/zlm-recordings`（启动时由 `uvp-setup zlm-record-path` 写进
`config/zlm.ini` 的 `[protocol] mp4_save_path`），既不在版本目录里、也不随升级变化 ⇒
**升级后旧录像照样能播、也不会被清理旧版本时连带删掉**。现场的独立绝对录像目录继续使用，
同时会被自动收进 `[api] downloadRoot`（ZLM 的下载接口只肯读这个根下的文件）。
升级助手会跳过默认录像目录。将自定义录像目录放在 `data/` 内的其他位置时，目录仍可能计入升级备份。

### 更换录像和抓图缓存目录

在「节点详情 → 录制与截图」填写**媒体节点所在机器**的绝对路径。点击「检测目录」会在目标目录或最近已存在的上级目录创建并删除一个临时文件，不会创建目标目录或保存配置。保存时节点会重新检查并创建缺失目录。

- **录像**使用 `protocol.mp4_save_path`。已有下载范围之外的路径须使用独立空目录，不能经过符号链接。确认后节点会将该目录追加到 `api.downloadRoot`，并保留历史下载目录。旧文件不会自动迁移，旧磁盘仍需保持挂载。
- **抓图缓存**使用 `api.snapRoot`。请选择独立于录像的目录。更改它不会增加下载授权，也不会改变设备上传图片的图像库存储位置。
- **权限不足**时，在媒体节点用 `ps -C MediaServer -o user,group` 查看运行账号，再由管理员创建专用目录并授权。例如服务使用 `ubuntu:ubuntu`，且目标目录尚不存在时，可执行 `sudo install -d -m 0750 -o ubuntu -g ubuntu /opt/uvp-record /opt/uvp-snap`。无需修改整个 `/opt` 的权限。
- **旧版节点**仅支持原下载范围内的录像路径。自动扩展下载范围和上级目录写入检测需要配套升级 UVP 前后端及 MediaServer。发布前可用 `python3 scripts/test-zlm-storage.py /path/to/MediaServer` 在开发机上验证本机二进制，需要 Go 和 FFmpeg。

---

## 七、目录说明

```
uvp-gb28181-ctl.sh              唯一入口（启停 / 状态 / 重置口令）
uvp-gb28181-service-install.sh  注册成 systemd 服务（可选，开机自启）
uvp-gb28181-service-uninstall.sh
bin/                    本平台自己的程序（uvp-server）
vendor/redis/           自带 Redis
vendor/zlm/             自带流媒体服务 ZLMediaKit（MediaServer）
vendor/nginx/           自带 Web 服务器（前端 + HTTPS 终止）
config/                 config.yml（后端配置）+ config.env（环境变量/密钥）
data/                   uvp.db（数据库）+ zlm-recordings/（云端录像）+ redis AOF + secrets/（运行期密钥）
logs/                   全部日志（含 app/ 后端业务日志、zlm/ 流媒体日志）
run/                    运行期文件（pid 文件）
resource/               前端产物 + 建库脚本（baseline.sql）+ 内置证书（cert/）
```

---

## 八、常见问题

**页面打不开**

1. 先 `./uvp-gb28181-ctl.sh status`，看四项是否都「运行中」。
2. 都正常却打不开 → 以 `start` 打印的地址为准：**默认**是 **http://**、端口 **51000**；
   只有在系统配置里开过 HTTPS 才是 **https://** + **51001**。写成后端端口（51002）也不对。
3. 只有「管理页面」未运行 → 看 `logs/nginx.log`。

**登录页报 `no such table`**

先核对 `config/config.yml` 中的数据库类型和路径、启动日志及迁移记录。若是在升级中遇到，先用 `./uvp-gb28181-ctl.sh upgrade status` 检查任务和恢复提示，保留原数据库、备份和日志。请勿删除数据库或重新初始化已有实例。

**提示 `bin/uvp-setup 没有执行权限` / `Permission denied`**

解压工具把可执行位丢了。执行一次即可（不需要装任何东西）：

```bash
chmod +x uvp-gb28181-ctl.sh bin/uvp-setup bin/uvp-server updater/uvp-updater
```

> 本包**不需要** Python、OpenSSL、Java、Docker，也不需要 root（注册开机自启才要）。

**浏览器提示证书不受信任 / 证书已过期**

包内自带一套自签证书（`resource/cert/`），装机时直接拷过去，**不再现场生成**。
它只保证"链路加密"，浏览器仍会提示不安全（点「继续访问」即可）；要用真证书，
登录后到 **系统设置 → 系统配置 → HTTPS** 上传。
想让每台机器用一把唯一私钥，执行（然后 `restart`）：

```bash
./bin/uvp-setup certgen --dir vendor/nginx/conf --zlm-pem data/secrets/zlm-ssl.pem --force
```

**OpenAPI HLS 清单返回 200，但外部播放器请求分片返回 401**

媒体节点需要包含 ZLMediaKit-UVP `69795fdd` 的 HLS 授权传递修复（或将该修复移植到节点现用版本）。
它在每次返回 m3u8 时给本流的分片、子清单及 URI 属性补上播放 token，外部播放器无需依赖 Cookie；
只升级 Go 后端不能修复此问题。打包时确认 `bin/zlm/MediaServer` 已更新，并在 `zlm-buildinfo.txt` 记录源码和补丁版本。
替换媒体程序后需要重新建立点播会话；验收应禁用 Cookie，检查实际解码、超过入场 token 有效期后的持续播放，以及停止后的观看配额回收。

Linux / Windows 独立包和容器镜像构建脚本会根据 `deploy/zlm-artifacts.lock.json` 核对媒体程序及运行库的 SHA-256，并要求
`zlm-buildinfo.txt` 记录 HLS 修复版本；源 vendor 和组装后的目录都会校验，旧媒体程序不能继续出包。
单独检查可执行 `node scripts/verify-zlm-vendor.mjs linux-amd64 deploy/standalone/bin/zlm`。
ARM64 构建机用 `linux-arm64`，Windows 用 `windows-amd64` 和实际的 vendor/zlm 目录。
更新媒体依赖时，先完成对应平台的真实取流验收，再更新锁文件中的哈希；仅修改构建记录不能通过校验。

**启动时提示「端口已被占用」**

按提示先 `stop`；仍被占用就是别的软件在用 —— 改 `config/config.env` 的端口段（见第五节）
或先关掉那个软件。

**换了台机器，二维码扫不出接入信息**

二维码和抓拍回传地址由设备发起请求时的管理入口自动确定，无需在
`config/config.yml` 填写地址。换机或变更网络后，请从设备实际可访问的 Nginx
管理入口重新扫码或触发抓拍；确认防火墙已放行设备入口端口 51000。
