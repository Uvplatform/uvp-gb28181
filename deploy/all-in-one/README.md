# UVP-GB28181 Docker 单镜像部署

[`uvplatform/uvp-gb28181`](https://hub.docker.com/r/uvplatform/uvp-gb28181) 支持 Linux AMD64 和 ARM64。一个容器包含 Nginx、UVP 后端、SQLite、Redis、ZLMediaKit 和 FFmpeg，Docker 会自动选择对应架构。

## 启动

在受信任的 Linux 服务器上安装 Docker，先检查默认端口 51000–51065 是否冲突。以下命令以已发布的 `1.4.0` 为例。如需最新发布版，将两处镜像名都换成 `uvplatform/uvp-gb28181:latest`。首次部署时，请确保 `/opt/uvp` 为空或尚未创建。已有实例请直接看[升级与回退](#升级与回退)。

```bash
docker pull uvplatform/uvp-gb28181:1.4.0 &&
docker run -d --name uvp-gb28181 \
  --network host \
  --restart unless-stopped \
  --stop-timeout 45 \
  -v /opt/uvp:/data \
  uvplatform/uvp-gb28181:1.4.0
```

首次启动会生成本机密钥、自签证书、媒体节点标识和数据库。查看健康状态和最近的日志。

```bash
docker inspect --format '{{.State.Health.Status}}' uvp-gb28181
docker logs --tail 50 uvp-gb28181
```

状态为 `starting` 时稍后重查。显示 `healthy` 后访问 `http://服务器IP:51000`，使用 `admin` 和初始密码 `123456` 登录，立即修改密码并完成 SIP 向导。

## 网络与持久化

- 使用 Linux 主机网络，避免设备把媒体发往 Docker 内部地址。无需添加 `-p` 端口映射。引导页选择设备能访问的实际 IP。按 [端口说明](../standalone/PORTS.md) 放行所需端口，设备回传抓拍默认使用 51065。不要把整个端口段开放到公网。
- 后端、Nginx、Redis 和 ZLM 以 UID/GID 10001 运行。启动入口只会为新卷创建 `/data/uvp` 子目录并切换身份。如果该目录已存在，请确保 UID 10001 有读写权限，且能穿过挂载点。禁止两个实例共用一个数据目录。
- 配置在 `/opt/uvp/uvp/config`，数据库、Redis、录像和抓拍数据在 `/opt/uvp/uvp/data`，证书在 `/opt/uvp/uvp/nginx`，上传文件、通道快照和日志分别在同级的 `uploads`、`gb-channel-snapshot`、`logs`。自定义录像路径需额外挂载。备份时应保留整个挂载目录及其权限，切勿删除或单独重建密钥。
- 监控循环连续三次探测失败时会停止其余服务并退出，由 Docker 的重启策略恢复。可用 `docker inspect --format '{{.State.Health.Status}}' uvp-gb28181` 查看健康状态。
- 单容器版默认提供应用层防护。宿主机防火墙联动可单独安装，无需特权容器或 Docker 套接字。升级时替换镜像。请勿将绿色包的安装目录直接挂载到 `/data`。

## 升级与回退

Docker 部署不支持在管理页面在线升级或导入离线升级包。请在宿主机操作。下面的命令使用与首次启动相同的容器名和挂载路径。若调整过路径、环境变量或额外挂载，请在备份和重建时一并保留。

**1. 核对现有挂载并拉取目标版本。** 从 [Docker Hub 标签列表](https://hub.docker.com/r/uvplatform/uvp-gb28181/tags) 选择目标版本，在同一终端先设置 `VERSION`，例如 `VERSION=1.4.0`。记录原镜像 ID 和实际挂载，确认目标版本正确后再停服。

```bash
docker inspect --format '{{.Image}} {{range .Mounts}}{{.Source}} -> {{.Destination}} {{end}}' uvp-gb28181 &&
docker pull "uvplatform/uvp-gb28181:${VERSION:?请先设置目标版本 VERSION}"
```

**2. 停服并备份。** 先确认备份位置有足够空间。示例会把整个 `/opt/uvp/uvp` 目录连同配置、密钥和默认录像一起备份。自定义外部目录需另行备份。

```bash
BACKUP="/var/backups/uvp-gb28181/uvp-$(date +%Y%m%d-%H%M%S).tar.gz"
sudo install -d -m 700 /var/backups/uvp-gb28181 &&
docker stop -t 45 uvp-gb28181 &&
sudo tar -C /opt/uvp -czf "$BACKUP" uvp &&
sudo tar -tzf "$BACKUP" >/dev/null &&
echo "备份可读 $BACKUP"
```

若备份失败，保留旧容器，可用 `docker start uvp-gb28181` 恢复服务。确认备份完整且可恢复后，再进入下一步。

**3. 用新镜像重建容器。** 保留原数据目录。单独执行 `docker restart` 不会切换镜像。

```bash
docker image inspect "uvplatform/uvp-gb28181:${VERSION:?请先设置目标版本 VERSION}" >/dev/null &&
docker rm uvp-gb28181 &&
docker run -d --name uvp-gb28181 \
  --network host \
  --restart unless-stopped \
  --stop-timeout 45 \
  -v /opt/uvp:/data \
  "uvplatform/uvp-gb28181:$VERSION"
```

按[启动](#启动)中的命令复查健康状态和日志。显示 `healthy` 后，登录核对版本、设备、实时预览和录像回放。

**需要回退时**，先停止新容器并保留当前数据。若新版本已迁移数据库，请同时还原升级前的备份和原镜像，保留文件权限。不要直接用旧程序打开已迁移的库。

## 构建与验证

在仓库根目录执行。准备好 `release-output/<版本>` 里的两个 Linux 绿色包及同名 `.sha256` 校验文件。构建脚本会检查包摘要、构建编号和 ELF 架构，剔除随包私钥、旧媒体和用户文件，替换部署密钥后才生成 Docker 构建上下文。请勿直接把绿色包或仓库根目录作为镜像上下文。

```bash
version=$(cat VERSION)
context=$(mktemp -d)/context
python3 deploy/all-in-one/prepare.py "$context"
docker build -t "uvplatform/uvp-gb28181:$version" "$context"
bash deploy/all-in-one/smoke.sh "uvplatform/uvp-gb28181:$version"
```

在各自原生 Linux 架构上可用 `--arch amd64` 或 `--arch arm64` 单独生成上下文。测试脚本使用隔离网络和临时卷，检查管理页、后端、ZLM、Redis、卷排他锁、正常停机、容器重建与组件异常退出。依赖 Docker、Bash 和 GNU timeout。跨架构发布时应把两份通过验证的镜像合并为多架构索引，再让版本标签和 latest 指向同一索引。

在两台构建机上分别用 `docker save` 导出通过测试的镜像，传输后核对文件摘要。下面的合并步骤需要 `regctl` 和 `jq`，只创建本地 OCI 目录。它会检查架构、入口、健康检查、版本和构建编号。

```bash
python3 -B deploy/all-in-one/test_prepare.py
bash deploy/all-in-one/index.sh amd64.tar arm64.tar ./uvp-oci
```

发布前确认 Docker Hub 目标账号和标签。以下命令会公开发布版本标签并更新 `latest`。

```bash
version=$(cat VERSION)
repo=docker.io/uvplatform/uvp-gb28181
regctl image copy "ocidir://uvp-oci:$version" "$repo:$version"
regctl image copy "$repo:$version" "$repo:latest"
regctl manifest get "$repo:$version"
regctl manifest digest "$repo:latest"
```

## 可选的 Linux 宿主机防火墙联动

使用带有 `/opt/uvp/host-tools` 的新版镜像。旧镜像没有该目录。宿主机需要 systemd、iproute2 和 nftables，一台主机只运行一个 UVP SIP 防火墙代理。已有绿色包或其他项目占用 `inet uvp_sip_guard` 时，请勿共用。

从已验证的发行镜像中取出安装工具。以下命令在宿主机的空目录执行，镜像版本应与运行中的 UVP 一致。

```bash
image=uvplatform/uvp-gb28181:1.4.0  # 替换为实际使用的新版镜像
id=$(docker create "$image")
docker cp "$id:/opt/uvp/host-tools" ./host-tools
docker rm -v "$id"
sudo ./host-tools/uvp-firewall.sh install 51064 10001
```

按实际 SIP 端口调整 51064。容器后端使用 GID 10001。重建业务容器时保留数据目录与原启动参数，并在镜像名称前增加以下挂载。不要把整个宿主机 /run 或 Docker 套接字挂入容器。

```bash
-v /run/uvp-sip-firewall:/run/uvp-sip-firewall:ro
```

在「国标接入安全」确认代理在线，选择「保护」或「严格」并保存。检查 `sudo nft list table inet uvp_sip_guard`，核对入口网卡、目标 IP 与 SIP 端口。多网卡环境特别注意当前实现按默认路由选取入口地址。当前代理默认豁免本机和私网来源。仅应用层保护无需安装代理。

在「国标接入安全 → 黑名单」按来源查看自动封禁和手动添加的规则。保护和严格模式下，启用的 IP 与 CIDR 规则会同步到主机的 SIP 端口，User-Agent 只在应用层拦截。白名单优先，部分重叠的网段只封禁其余地址。同一地址有多个来源时，解除一条后其他规则继续生效。升级时请同步更新后端和主机代理，并在黑名单中核对防火墙状态。

更新宿主机代理时用新发行镜像重新提取工具并执行 install。移除前先切换至「仅应用层保护」，再执行 `sudo ./host-tools/uvp-firewall.sh uninstall` 并在下次重建时移除挂载。卸载只清理 UVP 专用规则表。
