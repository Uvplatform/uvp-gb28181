#!/bin/bash
set -Eeuo pipefail
umask 077
cd /opt/uvp
state=/data/uvp
action=${1:-start}
case "$action" in start|health) ;; *) echo "usage: uvp-container [start|health]" >&2; exit 2 ;; esac
if [ "$(id -u)" = 0 ]; then
  # Never recursively chown a host mount or run volume-supplied files as root.
  if [ "$action" = start ] && mkdir -m 700 "$state" 2>/dev/null; then
    chown -h 10001:10001 "$state"
  fi
  exec setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs "$0" "$action"
fi

random32() { head -c 32 /dev/urandom | base64; }
initialize() {
  local tmp secret node
  if [ ! -d "$state/config" ]; then
    if [ -e "$state/data" ]; then
      echo "缺少原始 config 目录，请恢复配置和密钥后重启。" >&2
      exit 1
    fi
    tmp=$(mktemp -d "$state/.init.XXXXXXXX")
    secret=$(cat /proc/sys/kernel/random/uuid)
    node="uvp-$(od -An -N8 -tx1 /dev/urandom | tr -d ' ')"
    # Feed replacements on stdin so credentials don't appear in process arguments.
    sed -f - seed/config/config.yml > "$tmp/config.yml" <<SED
s|@UVP_JWT@|$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')|
s|@UVP_ZLM_SECRET@|$secret|
s|@UVP_ZLM_ID@|$node|
SED
    sed -f - seed/config/config.env > "$tmp/config.env" <<SED
s|@UVP_SIP_TRACE_ENCRYPTION_KEY@|$(random32)|
s|@UVP_OPENAPI_MASTER_KEY@|$(random32 | tr '+/' '-_' | tr -d '=')|
SED
    sed -f - vendor/zlm/config.ini > "$tmp/zlm.ini" <<SED
s|@UVP_ZLM_SECRET@|$secret|
s|@UVP_ZLM_ID@|$node|
SED
    if grep -q '@UVP_' "$tmp"/*; then echo '未解析的配置占位符' >&2; exit 1; fi
    mv -T "$tmp" "$state/config"
  fi
  for f in config.yml config.env zlm.ini; do
    [ -s "$state/config/$f" ] || { echo "请恢复 /data/uvp/config/$f" >&2; exit 1; }
  done
  mkdir -p "$state"/{data/redis,logs,nginx,uploads/seed,gb-channel-snapshot}
  cp seed/nginx/{mime.types,nginx.conf.template} "$state/nginx/"
  if [ ! -e "$state/uploads/seed/admin.png" ]; then
    cp seed/uploads/seed/admin.png "$state/uploads/seed/"
  fi
}

if [ "$action" = start ]; then
  [ -d "$state" ] && [ ! -L "$state" ] && [ -w "$state" ] || {
    echo "请为 UID 10001 提供可写的 /data/uvp 目录" >&2; exit 1;
  }
  exec 9<"$state"
  flock -n 9 || { echo '已有容器使用此数据卷，拒绝重复启动' >&2; exit 1; }
  initialize
  rm -f run/{backend,redis,nginx,zlm}.pid run/ready
fi

# shellcheck source=../standalone/uvp-gb28181-ctl.sh
source ./uvp-gb28181-ctl.sh
FIREWALL_AGENT_SOCKET=/run/uvp-sip-firewall/firewall-agent.sock
healthy() {
  [ -f run/ready ] && proc_alive_by_exe "$SERVER_BIN" && proc_alive_by_exe "$REDIS_BIN" &&
    nginx_healthy && zlm_healthy && redis_healthy &&
    curl --noproxy '*' -fsS --max-time 3 -o /dev/null "http://127.0.0.1:$HTTP_PORT/api/config/get" &&
    curl --noproxy '*' -fsS --max-time 3 -o /dev/null "http://127.0.0.1:$NGINX_HTTP_PORT/"
}
if [ "$action" = health ]; then
  healthy
  exit $?
fi

shutdown() {
  trap - EXIT TERM INT
  set +e
  rm -f run/ready
  log '正在关闭一体化服务'
  stop_nginx
  stop_backend
  stop_zlm
  stop_redis
}
trap 'exit 0' TERM INT
trap shutdown EXIT
print_banner
check_preconditions
[ "$REDIS_MODE" = bundled ] || fail '一体化镜像需要内置 Redis'
check_ports_free
ensure_database
sync_ports_into_config
export UVP_PROCESS_AUTHORITY_DIR="$state/data/process-authority"
"$SETUP_BIN" zlm-record-path --root "$ROOT"
sync_zlm_secret
sync_zlm_ports_ini
sync_zlm_externip
ensure_tls_material
start_zlm
start_redis
start_backend --image-managed
start_nginx
touch run/ready
log "一体化服务已启动，管理页面 HTTP 端口 $NGINX_HTTP_PORT"

# Give intentional reloads (e.g. a ZLM certificate change) time to finish.
failures=0
while :; do
  sleep 5 & wait $!
  if healthy; then
    failures=0
  else
    failures=$((failures + 1))
    log "健康检查失败 ($failures/3)，请检查 /data/uvp/logs"
    [ "$failures" -lt 3 ] || exit 1
  fi
done
