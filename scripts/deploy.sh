#!/usr/bin/env bash
# ==============================================================================
# Hostinger VPS 및 로컬 인프라 배포 스크립트 (scripts/deploy.sh)
#
# [실행 시점]
# 1. GitHub Actions CD: main 브랜치 push 시 SSH로 scripts/ci-deploy.sh가 실행되고, 그 스크립트가 부른다(ADR 0020)
#    (ci-deploy.sh -> ./scripts/deploy.sh "$target")
# 2. 로컬 / 운영 수동 배포: 터미널에서 전체 스택 또는 특정 대상을 배포할 때 직접 실행
#
# [사용법]
#   ./scripts/deploy.sh [all|portal|observability]
#   - all (기본값): 전체 인프라 스택 배포 (Nginx, DB, Redis, Portal 등) + 관측 스택
#   - portal: 웹 애플리케이션(React/Go) 코드 변경 시 다른 인프라 중단 없이 Portal 단독 배포
#   - observability: 관측 스택(observability/compose.yml)만 배포
# ==============================================================================

# 에러 발생 시 즉시 중단(-e), 정의되지 않은 변수 참조 시 중단(-u), 파이프라인 중간 에러 감지(-o pipefail)
set -euo pipefail

# 배포 대상 지정 (인자가 없으면 기본값은 'all')
target="${1:-all}"
build_mode=--build
if [[ -n "${PORTAL_IMAGE:-}" ]]; then
  build_mode=--no-build
fi

# 스크립트 위치와 상관없이 저장소 루트 디렉터리로 이동
cd "$(dirname "$0")/.."

# ------------------------------------------------------------------------------
# 1. 대상 파라미터 유효성 검사
# ------------------------------------------------------------------------------
case "$target" in
  all|portal|observability) ;;
  *)
    echo "[deploy] unknown target: $target" >&2
    echo "[deploy] usage: $0 [all|portal|observability]" >&2
    exit 2
    ;;
esac

# ------------------------------------------------------------------------------
# 2. 필수 파일 존재 여부 확인
# ------------------------------------------------------------------------------
echo "[deploy] checking required files"
test -f .env
test -f compose.yml

# ------------------------------------------------------------------------------
# 3. .env 파일 유효성 검사 및 환경변수 로드
# ------------------------------------------------------------------------------
# .env를 셸로 읽는다. 공백이 든 값에 따옴표가 없으면 여기서
# "ssl: command not found"처럼 엉뚱한 오류가 나므로 미리 잡아준다.
# (예: NGINX_LISTEN=443 ssl 대신 NGINX_LISTEN="443 ssl" 이어야 함)
if grep -qE '^[A-Z_]+=[^"'"'"']*[[:space:]]' .env; then
  echo "[deploy] .env에 따옴표 없는 공백 값이 있다. 예: NGINX_LISTEN=\"443 ssl\"" >&2
  grep -nE '^[A-Z_]+=[^"'"'"']*[[:space:]]' .env | sed 's/=.*/=<...>/' >&2
  exit 2
fi

# 따옴표 없는 $도 같은 이유로 막는다. bcrypt 해시(TINYAUTH_AUTH_USERS)의 $2y$...가
# set -u 상태에서 "unbound variable"로 죽거나, 조용히 다른 값으로 바뀐다.
# 작은따옴표만 허용한다. 큰따옴표 안의 $도 셸이 치환한다.
if grep -qE '^[A-Z_]+=([^'"'"'].*)?[$]' .env; then
  echo "[deploy] .env에 작은따옴표 없는 \$ 값이 있다. 예: TINYAUTH_AUTH_USERS='user:\$2y\$10\$...'" >&2
  grep -nE '^[A-Z_]+=([^'"'"'].*)?[$]' .env | sed 's/=.*/=<...>/' >&2
  exit 2
fi

# .env의 환경변수들을 현재 셸 환경으로 export
set -a
. ./.env
set +a

# ------------------------------------------------------------------------------
# 4. 운영 환경(live TLS) 보안 안전장치
# ------------------------------------------------------------------------------
# Tinyauth는 OAuth 화이트리스트가 비어 있으면 모든 Google 계정을 통과시킨다.
# Google client를 설정했다면 환경과 상관없이 화이트리스트가 있어야 한다.
if [ -n "${TINYAUTH_OAUTH_PROVIDERS_GOOGLE_CLIENTID:-}" ] && [ -z "${TINYAUTH_OAUTH_WHITELIST:-}" ]; then
  echo "[deploy] Google OAuth를 쓰려면 TINYAUTH_OAUTH_WHITELIST가 필요하다" >&2
  exit 2
fi

# 로컬 clean clone은 공개 테스트 계정(test/test)으로 기동하고, 운영 진입점만 막는다.
if [ "${TLS_MODE:-none}" = "live" ]; then
  if [ -z "${TINYAUTH_AUTH_USERS:-}" ]; then
    echo "[deploy] TLS_MODE=live에서는 TINYAUTH_AUTH_USERS가 필요하다" >&2
    exit 2
  fi
  case ",${TINYAUTH_AUTH_USERS}" in
    *,test:*)
      echo "[deploy] TLS_MODE=live에서는 로컬 테스트 계정(test)을 쓸 수 없다" >&2
      exit 2
      ;;
  esac
  if [ -z "${TINYAUTH_OAUTH_WHITELIST:-}" ]; then
    echo "[deploy] TLS_MODE=live에서는 TINYAUTH_OAUTH_WHITELIST가 필요하다" >&2
    exit 2
  fi
  if [[ -z "${NTFY_AUTH_USERS:-}" || -z "${NTFY_INFRA_TOKEN:-}" || -z "${NTFY_INFO_TOKEN:-}" || -z "${NTFY_COLLECTOR_TOKEN:-}" || -z "${NTFY_GRAFANA_TOKEN:-}" || -z "${NTFY_MAC_TOKEN:-}" ]]; then
    echo "[deploy] TLS_MODE=live에서는 ntfy 계정과 발행·구독 토큰이 필요하다" >&2
    exit 2
  fi
fi

# ------------------------------------------------------------------------------
# 5. Docker Compose 설정 문법 검증
# ------------------------------------------------------------------------------
echo "[deploy] validating compose"
docker compose config >/dev/null

# ------------------------------------------------------------------------------
# 6. Nginx 템플릿 검증 함수 정의
# ------------------------------------------------------------------------------
validate_nginx_template() {
  echo "[deploy] validating rendered nginx template"
  # nginx 공식 entrypoint가 envsubst를 실행한 뒤 nginx -t를 수행한다.
  # 포트를 publish하지 않는 일회성 컨테이너라 현재 운영 중인 nginx에 영향이 없다.
  docker compose run --rm --no-deps nginx nginx -t
}

# ------------------------------------------------------------------------------
# 관측 스택 배포 함수 (ADR 0016)
# ------------------------------------------------------------------------------
# 별도 Compose project다. 인프라 배포가 관측 스택을 재생성하지 않아야 배포 중 장애를 관측할 수 있다.
# up -d는 바뀐 서비스만 재생성하므로 매 배포마다 불러도 멈추지 않는다.
#
# 설정 파일은 bind mount라 내용만 바뀌면 compose가 컨테이너를 재생성하지 않는다.
# 서비스별 설정 파일 checksum을 환경변수로 넘겨, 설정이 바뀐 서비스만 재생성되게 한다.
# Grafana 대시보드는 Grafana가 스스로 다시 읽으므로 checksum에서 뺀다.
config_checksum() {
  find "$@" -type f | LC_ALL=C sort | xargs cat | cksum | cut -d' ' -f1
}

deploy_observability() {
  echo "[deploy] applying observability"
  DOCKER_STATE_CONFIG_SUM="$(config_checksum observability/docker-state)"
  ALLOY_CONFIG_SUM="$(config_checksum observability/alloy)"
  PROMETHEUS_CONFIG_SUM="$(config_checksum observability/prometheus)"
  LOKI_CONFIG_SUM="$(config_checksum observability/loki)"
  TEMPO_CONFIG_SUM="$(config_checksum observability/tempo)"
  GRAFANA_CONFIG_SUM="$(config_checksum observability/grafana/provisioning)"
  export DOCKER_STATE_CONFIG_SUM ALLOY_CONFIG_SUM PROMETHEUS_CONFIG_SUM LOKI_CONFIG_SUM TEMPO_CONFIG_SUM GRAFANA_CONFIG_SUM

  local obs=(docker compose -f observability/compose.yml --env-file .env)
  "${obs[@]}" config >/dev/null
  "${obs[@]}" pull --ignore-buildable
  local previous_alloy
  previous_alloy="$("${obs[@]}" ps -q alloy)"
  "${obs[@]}" up -d --wait --wait-timeout 180

  # nginx otel 모듈은 기존 Alloy의 IP를 계속 쓸 수 있다. 교체됐을 때만 worker가 다시 해석하게 한다.
  if [ "$previous_alloy" != "$("${obs[@]}" ps -q alloy)" ] && [ -n "$(docker compose ps -q nginx)" ]; then
    docker compose exec -T nginx nginx -t
    docker compose exec -T nginx nginx -s reload
  fi

  # up --wait는 컨테이너가 뜬 순간 통과한다. 설정 오류로 기동 직후 죽고 재시작을 반복하는
  # 컨테이너(Alloy 설정 평가 실패 등)는 놓치므로, 잠시 뒤 재시작 횟수가 늘지 않았는지 본다.
  # 이 확인이 없으면 파이프라인은 성공인데 수집은 멈춘 상태가 된다.
  local before after
  before="$(docker inspect -f '{{.Name}} {{.RestartCount}}' $("${obs[@]}" ps -aq))"
  sleep 20
  after="$(docker inspect -f '{{.Name}} {{.RestartCount}}' $("${obs[@]}" ps -aq))"
  if [ "$before" != "$after" ] || [ -n "$("${obs[@]}" ps -q --status restarting --status exited)" ]; then
    echo "[deploy] observability container is restarting" >&2
    printf '%s\n' "$after" >&2
    "${obs[@]}" ps -a >&2
    "${obs[@]}" logs --tail 20 >&2
    exit 1
  fi
  "${obs[@]}" ps
}

# ------------------------------------------------------------------------------
# 7. 대상이 'observability'인 경우: 관측 스택만 배포 후 종료
# ------------------------------------------------------------------------------
if [ "$target" = "observability" ]; then
  deploy_observability
  echo "[deploy] complete"
  exit 0
fi

# ------------------------------------------------------------------------------
# 7-1. 대상이 'portal'인 경우: Portal 웹 앱만 단독 배포 후 종료
# ------------------------------------------------------------------------------
if [ "$target" = "portal" ]; then
  echo "[deploy] applying portal only"
  # Portal-only 배포는 React/Go 코드만 바뀌었을 때 Nginx/DB 등 인프라 서비스를
  # 불필요하게 재기동하지 않고 빠르게 단독 빌드 및 교체한다.
  docker compose up -d "$build_mode" --no-deps portal

  echo "[deploy] portal status"
  docker compose ps portal

  echo "[deploy] complete"
  exit 0
fi

# ------------------------------------------------------------------------------
# 8. 대상이 'all'인 경우: 전체 인프라 스택 배포
# ------------------------------------------------------------------------------
# Dockerfile 빌드 대상이 아닌 외부 공식 이미지(nginx, postgres, redis 등)를 미리 pull
echo "[deploy] pulling images"
docker compose pull --ignore-buildable
# Portal은 GHCR에서 받아도 알림 대시보드는 이번 checkout으로 빌드한다.
if [[ "$build_mode" == --no-build ]]; then
  docker compose build notification
fi

# 배포 전 Nginx 템플릿 환경변수 치환 및 문법 사전 검증
validate_nginx_template

# 전체 서비스 백그라운드 빌드 및 실행 (모든 헬스체크가 통과할 때까지 최대 120초 대기)
echo "[deploy] applying stack"
docker compose up -d "$build_mode" --wait --wait-timeout 120

# bind mount의 template만 바뀌면 일반 up은 nginx를 재생성하지 않는다.
# 후보 설정 검증을 통과한 뒤 nginx만 강제로 재생성해 envsubst 결과를 갱신한다.
echo "[deploy] recreating nginx for rendered configuration"
docker compose up -d --no-deps --force-recreate --wait --wait-timeout 120 nginx

# ------------------------------------------------------------------------------
# 운영(live TLS): CHALLENGE_DOMAINS가 모두 인증서에 들어 있는지 확인
# ------------------------------------------------------------------------------
# HTTP-01은 이름마다 검증하므로 새 서브도메인은 인증서에 따로 추가해야 한다.
# 빠진 도메인이 있으면 전체 목록으로 같은 인증서를 확장(--expand)한다.
# nginx가 방금 새 CHALLENGE_DOMAINS로 challenge 경로를 서빙하므로 여기서 발급할 수 있다.
# cert_name은 nginx/tls/live.conf의 인증서 경로와 같아야 한다.
if [ "${TLS_MODE:-none}" = "live" ]; then
  cert_name=kkh-hub.tech
  echo "[deploy] checking certificate domains"
  current_domains="$(docker compose run --rm --no-deps -T --entrypoint certbot certbot \
    certificates --cert-name "$cert_name" 2>/dev/null \
    | sed -nE 's/^[[:space:]]*(Domains|Identifiers):[[:space:]]*//p')"

  missing_domains=""
  domain_args=""
  for domain in ${CHALLENGE_DOMAINS:?CHALLENGE_DOMAINS is required}; do
    case " $current_domains " in
      *" $domain "*) ;;
      *) missing_domains="$missing_domains $domain" ;;
    esac
    domain_args="$domain_args -d $domain"
  done

  if [ -n "$missing_domains" ]; then
    echo "[deploy] adding to certificate:$missing_domains"
    # domain_args는 "-d a -d b" 형태로 단어 분리되어야 하므로 따옴표를 두지 않는다.
    # shellcheck disable=SC2086
    docker compose run --rm --no-deps -T --entrypoint certbot certbot \
      certonly --webroot -w /var/www/certbot --cert-name "$cert_name" \
      --expand --non-interactive $domain_args
    docker compose exec -T nginx nginx -t
    docker compose exec -T nginx nginx -s reload
  else
    echo "[deploy] certificate covers all CHALLENGE_DOMAINS"
  fi
fi

# 배포된 컨테이너 상태 목록 출력
echo "[deploy] compose status"
docker compose ps

# 인프라 뒤에 올린다. 관측 스택은 nginx(grafana 라우팅)와 vps_proxy·vps_data 네트워크를 전제한다.
deploy_observability

# ------------------------------------------------------------------------------
# 9. 데이터베이스 및 캐시 서비스 로컬 연결 상태 검증
# ------------------------------------------------------------------------------
echo "[deploy] local postgres check"
docker compose exec -T postgres pg_isready -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}"

echo "[deploy] local redis check"
docker compose exec -T redis redis-cli -a "${REDIS_PASSWORD:?REDIS_PASSWORD is required}" ping | grep -q PONG

echo "[deploy] complete"
