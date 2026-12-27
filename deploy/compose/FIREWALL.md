# Compose 宿主机防火墙

首次安装可追加 `--with-firewall`。默认只使用应用层防护能力，不安装特权服务。Linux 宿主机需要 systemd、iproute2 和 nftables，且不能已有其他 UVP 实例管理同一张 `inet uvp_sip_guard` 表。

```bash
sudo ./install.sh --with-firewall
```

已完成安装的实例可在同版本安装包目录执行以下命令。该操作需要新版 Compose 模板，会重新创建后端容器，安排在允许业务中断的时段。自定义目录需替换为实际安装根目录。

```bash
sudo ./install.sh --firewall-only --root /opt/uvp-gb28181
sudo systemctl status uvp-sip-firewall
sudo nft list table inet uvp_sip_guard
```

安装程序读取业务 GID、SIP 端口，写入 `UVP_FIREWALL_DIR=/run/uvp-sip-firewall`，仅向后端容器只读挂载专用目录。无需向业务容器授予 NET_ADMIN。主机代理使用默认路由的入口网卡与目标地址，请核对实际接入路径、UDP/TCP 端口及「国标接入安全」中显示的代理状态。代理默认豁免本机与私网地址。选择「保护」或「严格」并保存，启用主机防火墙联动。

在「国标接入安全 → 黑名单」按来源查看自动封禁和手动添加的规则。保护和严格模式下，启用的 IP 与 CIDR 规则会同步到主机的 SIP 端口，User-Agent 只在应用层拦截。白名单优先，部分重叠的网段只封禁其余地址。同一地址有多个来源时，解除一条后其他规则继续生效。升级时请同步更新后端和主机代理，并在黑名单中核对防火墙状态。

升级镜像不会替换宿主机服务。需要升级代理时用新包再次执行 `--firewall-only`。卸载前先切换至「仅应用层保护」，再执行 `sudo ./tools/uvp-firewall.sh uninstall`，移除安装根目录 .env 的 UVP_FIREWALL_DIR 设置后用同一 Compose 项目重建后端。该命令仅删除 UVP 专用规则表。
