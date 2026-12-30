#!/usr/bin/env bash
# End-to-end test on a native Linux Docker engine. No host ports or existing volumes.
set -Eeuo pipefail
image=${1:?usage: smoke.sh image}
name="uvp-aio-test-$(date +%s)-$$"
volume="$name-state"
cleanup() {
  docker rm -f -v "$name" "$name-peer" >/dev/null 2>&1 || true
  docker volume rm "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker volume create "$volume" >/dev/null
start() {
  docker run -d --pull=never --network none --name "$name" -v "$volume:/data" "$image" >/dev/null
  local status
  for ((i=0;i<60;i++)); do
    status=$(docker inspect --format '{{.State.Status}} {{.State.Health.Status}}' "$name")
    case "$status" in
      'running healthy') return 0 ;;
      'running starting') sleep 3 ;;
      *) break ;;
    esac
  done
  docker logs --tail 40 "$name" >&2
  return 1
}
stop() {
  docker stop -t 45 "$name" >/dev/null
  test "$(docker inspect --format '{{.State.ExitCode}}' "$name")" = 0
  docker rm "$name" >/dev/null
}
fingerprint() {
  docker exec -u 10001 "$1" bash -ec '
    sha256sum config/config.env vendor/nginx/conf/uvp.key
    grep -E "^ *(jwttokensignkey|secret|mediaserverid):" config/config.yml | sha256sum
    stat -c %i data/uvp.db'
}
start
docker exec -u 10001 "$name" bash -ec '
  test -s data/uvp.db && test -s data/secrets/zlm-ssl.pem
  test ! -e updater/uvp-updater && test ! -e bin/uvp-firewall-agent
  test -x host-tools/uvp-firewall-agent && test -x host-tools/uvp-firewall.sh
  test "$(stat -c %u /proc/$(cat run/backend.pid))" = 10001
  curl -fsS http://127.0.0.1:51000/ | grep -qi "<html"
  curl -fsS http://127.0.0.1:51000/api/config/get | grep -q "code"
  sed -n "s/^secret=//p" config/zlm.ini | tr -d "\r\n" | curl -fsS --data-urlencode secret@- http://127.0.0.1:51004/index/api/getServerConfig | grep -Eq "\"code\"[[:space:]]*:[[:space:]]*0"
  vendor/redis/redis-cli -p 51003 set uvp:smoke survived | grep -q OK
  touch resource/public/uploads/test-state resource/public/gb-channel-snapshot/test-state
  test -d data/zlm-recordings && touch data/zlm-recordings/test-state
'
# 读 /proc/<pid>/environ 需要 ptrace 权限：容器内后端降权后 dumpable=0，
# 普通 docker exec（包括 uid=10001 与 root）在 yama ptrace_scope 下都会被拒读；
# 这里单独用 --privileged 取 CAP_SYS_PTRACE 只做环境变量核验，不改变被测容器运行参数。
docker exec --privileged "$name" bash -ec '
  tr "\0" "\n" </proc/$(cat run/backend.pid)/environ | grep -qx UVP_GB28181_FIREWALL_SOCKET=/run/uvp-sip-firewall/firewall-agent.sock
'
before=$(fingerprint "$name")
if docker run --pull=never --network none --name "$name-peer" -v "$volume:/data" "$image"; then
  echo 'second writer unexpectedly allowed' >&2
  exit 1
fi
docker logs "$name-peer" 2>&1 | grep -q '已有容器使用此数据卷'
docker rm "$name-peer" >/dev/null
stop
start
test "$before" = "$(fingerprint "$name")"
docker exec -u 10001 "$name" bash -ec '
  vendor/redis/redis-cli -p 51003 get uvp:smoke | grep -q survived
  test -e resource/public/uploads/test-state
  test -e resource/public/gb-channel-snapshot/test-state
  test -e data/zlm-recordings/test-state
  kill -TERM "$(cat run/redis.pid)"
'
test "$(timeout 90 docker wait "$name")" = 1
echo "PASS: $image — healthy, volume lock, stop/recreate, persistence, component failure"
