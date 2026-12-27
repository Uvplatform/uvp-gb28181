#!/usr/bin/env bash
# Install the host agent only. Never grant NET_ADMIN or the Docker socket to UVP.
set -Eeuo pipefail
umask 027
dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
unit=uvp-sip-firewall.service
unit_file=/etc/systemd/system/$unit
bin=/usr/local/libexec/uvp-sip-firewall
run=/run/uvp-sip-firewall
fail() { printf 'UVP firewall: %s\n' "$*" >&2; exit 1; }
case "${1:-}" in
  install|uninstall) ;;
  status) systemctl --no-pager status "$unit"; exit ;;
  *) echo 'Usage: sudo ./uvp-firewall.sh install [SIP_PORT [GID]] | status | uninstall'; exit 2 ;;
esac
[[ $EUID == 0 && $(uname -s) == Linux ]] || fail '需要在 Linux 宿主机上以 root 运行'
for cmd in systemctl ip nft; do command -v "$cmd" >/dev/null || fail "请先安装 $cmd"; done
if [[ -e "$unit_file" ]]; then
  grep -qF "ExecStart=$bin --socket $run/firewall-agent.sock " "$unit_file" || fail "已有同名服务，请核对 $unit_file"
fi
for other in uvp-firewall-agent.service uvp-gb28181-firewall-agent.service; do
  if systemctl is-active --quiet "$other"; then fail "检测到其他防火墙代理 $other，不能共享规则表"; fi
done
# A failed permission check must not look like a missing table.
tables=$(nft list tables) || fail '无法读取 nftables'
if [[ $1 == uninstall ]]; then
  [[ -f "$unit_file" ]] || fail '未找到该安装程序管理的服务'
  systemctl disable --now "$unit"
  if grep -qx 'table inet uvp_sip_guard' <<<"$tables"; then nft delete table inet uvp_sip_guard; fi
  rm -f "$unit_file" "$bin" "$run/firewall-agent.sock"
  systemctl daemon-reload
  exit
fi
port=${2:-51064}
gid=${3:-10001}
[[ $port =~ ^[1-9][0-9]{0,4}$ ]] && ((port <= 65535)) || fail 'SIP 端口无效'
[[ $gid =~ ^[1-9][0-9]{0,9}$ ]] && ((gid < 4294967295)) || fail '业务用户组 ID 无效'
[[ -f "$dir/uvp-firewall-agent" ]] || fail '请将代理和安装脚本放在同一目录'
if [[ ! -f "$unit_file" ]] && grep -qx 'table inet uvp_sip_guard' <<<"$tables"; then fail '已有 UVP 规则表，拒绝覆盖'; fi
[[ ! -L "$run" ]] || fail '拒绝使用软链接作为通信目录'
install -d -o root -g "$gid" -m 0750 "$run"
install -d -m 0755 /usr/local/libexec
install -m 0755 -o root -g root "$dir/uvp-firewall-agent" "$bin.new"
mv -f "$bin.new" "$bin"
cat >"$unit_file" <<UNIT
[Unit]
Description=UVP SIP firewall for Docker
Wants=network-online.target
After=network-online.target
Before=docker.service

[Service]
User=root
Group=$gid
RuntimeDirectory=uvp-sip-firewall
RuntimeDirectoryMode=0750
RuntimeDirectoryPreserve=yes
ExecStart=$bin --socket $run/firewall-agent.sock --sip-port $port
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6

[Install]
WantedBy=multi-user.target
UNIT
chmod 0644 "$unit_file"
systemctl daemon-reload
systemctl enable "$unit"
systemctl restart "$unit"
for ((i=0; i<60; i++)); do
  if [[ -S "$run/firewall-agent.sock" ]] && systemctl is-active --quiet "$unit"; then
    echo "宿主机代理已就绪。容器只读挂载 -v $run:$run:ro，后端 GID 为 $gid。"
    exit
  fi
  sleep 0.2
done
fail "代理未就绪，请查看 journalctl -u $unit"
