#!/usr/bin/env bash
# 로컬과 CI에서 같은 Compose 설정을 검사한다. 실제 .env, 외부 URL, 기존 볼륨을 사용하지 않는다.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
work=$(mktemp -d)
project="ntfy-check-$$"
stack=(docker compose --env-file .env.example -p "$project" -f "$work/compose.json")
cleanup() {
  if [[ -s "$work/compose.json" ]]; then "${stack[@]}" down --timeout 3 >/dev/null || true; fi
  rm -rf "$work"
}
trap cleanup EXIT
export NO_PROXY=127.0.0.1 no_proxy=127.0.0.1
start_server() {
  # 실제 service 설정을 사용하되 테스트용 네트워크·tmpfs·임시 포트만 사용한다.
  docker compose --env-file .env.example config --format json | jq '
    {services: {ntfy: (.services.ntfy | del(.networks, .volumes, .restart) |
      .ports=["127.0.0.1::80"] | .tmpfs=["/var/cache/ntfy"])}}' > "$work/compose.json"
  "${stack[@]}" up -d --wait --wait-timeout 20
  local address
  address=$("${stack[@]}" port ntfy 80)
  export NTFY_URL="http://$address"
}
expect_status() {
  local expected=$1 token=$2 path=$3
  shift 3
  local headers=(-H "Accept: application/json") actual
  if [[ -n "$token" ]]; then headers=(-H "Authorization: Bearer $token"); fi
  actual=$(curl -sS --max-time 5 -o /dev/null -w '%{http_code}' "${headers[@]}" "$NTFY_URL/$path" "$@")
  [[ "$actual" == "$expected" ]] || { echo "$path expected $expected, got $actual" >&2; exit 1; }
}
unset NTFY_AUTH_USERS NTFY_INFRA_TOKEN NTFY_INFO_TOKEN NTFY_COLLECTOR_TOKEN NTFY_GRAFANA_TOKEN NTFY_MAC_TOKEN
start_server
expect_status 403 '' vps-deploy -d blocked

./scripts/generate-ntfy-env.sh > "$work/ntfy.env"
set -a
source "$work/ntfy.env"
set +a
start_server
expect_status 403 '' vps-deploy -d blocked
expect_status 403 '' 'vps-alerts/json?poll=1'
expect_status 403 "$NTFY_MAC_TOKEN" vps-deploy -d blocked
expect_status 403 "$NTFY_INFRA_TOKEN" 'vps-deploy/json?poll=1'
expect_status 403 "$NTFY_INFRA_TOKEN" vps-alerts -d blocked
expect_status 403 "$NTFY_GRAFANA_TOKEN" vps-deploy -d blocked

for token in '' "$NTFY_MAC_TOKEN" "$NTFY_INFO_TOKEN" "$NTFY_INFRA_TOKEN" "$NTFY_GRAFANA_TOKEN"; do
  expect_status 403 "$token" vps-codex-reset -d blocked
done
for topic in vps-info-ci vps-info-deploy vps-alerts vps-deploy; do
  expect_status 403 "$NTFY_COLLECTOR_TOKEN" "$topic" -d blocked
done
expect_status 403 "$NTFY_COLLECTOR_TOKEN" 'vps-codex-reset/json?poll=1'
expect_status 200 "$NTFY_COLLECTOR_TOKEN" '' -H 'Content-Type: application/json' \
  -d '{"topic":"vps-codex-reset","message":"announcement"}'
# 예약, 동일 sequence 교체, 취소를 같은 발행 계정으로 실행한다.
for delay in 2h 3h; do
  expect_status 200 "$NTFY_COLLECTOR_TOKEN" '' -H 'Content-Type: application/json' \
    -d "{\"topic\":\"vps-codex-reset\",\"message\":\"reminder\",\"delay\":\"$delay\",\"sequence_id\":\"reset-test\"}"
done
read_scheduled() {
  curl -fsS --max-time 5 -H @<(printf 'Authorization: Bearer %s\n' "$NTFY_MAC_TOKEN") \
    "$NTFY_URL/vps-codex-reset/json?poll=1&scheduled=1" |
    jq -sc '[.[] | select(.event == "message" and .sequence_id == "reset-test")]'
}
read_scheduled | jq -e 'length == 1 and (.[0].time - now > 10000)' >/dev/null
expect_status 403 "$NTFY_INFO_TOKEN" vps-codex-reset/reset-test -X DELETE
expect_status 200 "$NTFY_COLLECTOR_TOKEN" vps-codex-reset/reset-test -X DELETE
read_scheduled | jq -e 'length == 0' >/dev/null

for topic in vps-info-ci vps-info-deploy; do
  expect_status 403 '' "$topic" -d blocked
  expect_status 403 "$NTFY_INFRA_TOKEN" "$topic" -d blocked
  expect_status 403 "$NTFY_GRAFANA_TOKEN" "$topic" -d blocked
  expect_status 403 "$NTFY_MAC_TOKEN" "$topic" -d blocked
  expect_status 403 "$NTFY_INFO_TOKEN" "$topic/json?poll=1"
  expect_status 200 "$NTFY_INFO_TOKEN" "$topic" -d "info result"
done
expect_status 403 "$NTFY_INFO_TOKEN" vps-deploy -d blocked
expect_status 403 "$NTFY_INFO_TOKEN" vps-alerts -d blocked

export NTFY_TOKEN=$NTFY_INFRA_TOKEN ACTOR=local TARGET=auto GITHUB_SHA=abcdef123456
export RUN_URL=https://example.invalid/run COMMIT_URL=https://example.invalid/commit
export COMMIT_MESSAGE=$'따옴표 "test"\r\nsecond line'
DEPLOY=success ./scripts/notify-ntfy.sh
CI_RESULT=failure DEPLOY=skipped ./scripts/notify-ntfy.sh
CI_RESULT=success PUBLISH=failure DEPLOY=skipped ./scripts/notify-ntfy.sh
CI=true DEPLOY=failure COMMIT_MESSAGE='' ./scripts/notify-ntfy.sh
NTFY_TOKEN='' DEPLOY=success ./scripts/notify-ntfy.sh | grep -q '알림을 건너뛴다'
NTFY_TOKEN=$NTFY_MAC_TOKEN DEPLOY=success ./scripts/notify-ntfy.sh 2>&1 | grep -q '알림 전송 실패'
expect_status 200 "$NTFY_GRAFANA_TOKEN" '' \
  -H 'Content-Type: application/json' -d '{"topic":"vps-alerts","title":"🚨 [FIRING:1] Local","message":"CPU high","click":"https://example.invalid/d/monitor?viewPanel=7"}'
expect_status 403 "$NTFY_GRAFANA_TOKEN" '' \
  -H 'Content-Type: application/json' -d '{"topic":"vps-deploy","message":"blocked"}'

read_topic() {
  curl -fsS --max-time 5 -H "Authorization: Bearer $NTFY_MAC_TOKEN" "$NTFY_URL/$1/json?poll=1"
}
read_topic vps-codex-reset | jq -se '[.[] | select(.event == "message") | .message] == ["announcement"]' >/dev/null
read_topic vps-info-ci,vps-info-deploy | jq -se '
  (map(.topic) | sort) == ["vps-info-ci","vps-info-deploy"] and all(.[]; .message == "info result")
' >/dev/null
read_topic vps-deploy | jq -se --arg run "$RUN_URL" '
  length == 4 and all(.[]; .click == $run and .topic == "vps-deploy") and
  (.[0].message | contains("따옴표 \"test\"") and (contains("\r") | not) and (contains("second line") | not)) and
  (map(.priority // 3) == [3,5,5,5]) and
  (.[1].message | contains("실패 단계: ci")) and
  (.[2].message | contains("실패 단계: publish")) and
  (.[3].message | contains("실패 단계: deploy") and contains("수동 재배포"))
' >/dev/null
read_topic vps-alerts | jq -se 'length == 1 and .[0].message == "CPU high" and (.[0].click | endswith("viewPanel=7"))' >/dev/null
(unset ACTOR TARGET GITHUB_SHA RUN_URL COMMIT_URL
 DEPLOY=success ./scripts/notify-ntfy.sh)
read_topic vps-deploy | jq -se 'length == 5' >/dev/null
echo "ntfy: ACL, 배포 결과, Grafana 패널 링크 확인 완료"
