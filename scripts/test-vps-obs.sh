#!/usr/bin/env bash
# 운영 주소나 토큰 없이 실제 nginx로 헤더 전달과 허용 경로를 검사한다.
set -euo pipefail
cd "$(dirname "$0")/.."
image=nginx:1.31.9-alpine-otel
dir=$(mktemp -d)
network="vps-obs-test-$(basename "$dir")"
container=
cleanup() {
  if [[ -n $container ]]; then docker stop -t 1 "$container" >/dev/null; fi
  docker network rm "$network" >/dev/null
  rm -f "$dir/default.conf"
  rmdir "$dir"
}
docker network create "$network" >/dev/null
trap cleanup EXIT
cat >"$dir/default.conf" <<'CONF'
server {
    listen 3000;
    location / {
        if ($http_remote_user != "") { return 403; }
        if ($http_cookie != "") { return 403; }
        if ($http_x_grafana_org_id != "") { return 403; }
        if ($http_authorization != "Bearer fixture") { return 401; }
        return 200 "$request_uri";
    }
}
CONF
container=$(docker run -d --rm --network "$network" --network-alias grafana \
  -p 127.0.0.1::9081 \
  -v "$dir/default.conf:/etc/nginx/conf.d/default.conf:ro" \
  -v "$PWD/nginx/nginx.conf:/etc/nginx/nginx.conf:ro" \
  -v "$PWD/nginx/templates/vps-obs.conf.template:/etc/nginx/templates/vps-obs.conf.template:ro" "$image")
url="http://$(docker port "$container" 9081/tcp)"
for i in {1..20}; do
  if curl -s --max-time 1 "$url/" >/dev/null; then break; fi
  sleep 0.5
done
assert_http() {
  local expected=$1 path=$2 actual
  shift 2
  actual=$(curl --max-time 5 -sS -w ' %{http_code}' -H 'Remote-User: admin' \
    -H 'Cookie: session=browser' -H 'X-Grafana-Org-Id: 2' "$@" "$url$path")
  [[ ${actual##* } == "$expected" ]] || { echo "$path expected $expected, got $actual"; exit 1; }
  if [[ $expected == 200 && $actual != "$path 200" ]]; then echo "unexpected upstream URI $actual"; exit 1; fi
}
rules=/api/prometheus/grafana/api/v1/rules
ds=/api/datasources/proxy/uid
assert_http 401 "$rules"
assert_http 401 "$rules" -H 'Authorization: Bearer wrong'
assert_http 405 "$rules" -X POST -H 'Authorization: Bearer fixture'
for path in "$rules%0a" /api/admin/settings "$ds/prometheus/api/v1/admin" "$ds/tempo/api/search/other"; do
  assert_http 404 "$path" -H 'Authorization: Bearer fixture'
done
for path in "$rules" "$ds/prometheus/api/v1/query?query=up%2B1" "$ds/prometheus/api/v1/query_range" \
  "$ds/loki/loki/api/v1/query_range" "$ds/tempo/api/search" "$ds/tempo/api/v2/traces/0123456789abcdef0123456789abcdef"; do
  assert_http 200 "$path" -H 'Authorization: Bearer fixture'
done
echo 'vps-obs proxy checks passed'
