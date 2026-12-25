#!/usr/bin/env bash
# Tailscale SSH(22)와 분리된 OpenSSH socket으로 기존 forced command를 호출한다.
set -euo pipefail
: "${DEPLOY_KEY:?}" "${VPS_HOST_KEY:?}" "${VPS_USER:?}" "${VPS_HOST:?}" "${GITHUB_SHA:?}" "${TARGET:?}"

if ! [[ "$VPS_HOST" =~ ^100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])(\.(0|[1-9][0-9]?|1[0-9]{2}|2[0-4][0-9]|25[0-5])){2}$ ]]; then
  echo '배포 대상은 Tailscale IPv4 주소여야 합니다.' >&2
  exit 1
fi
[[ "$GITHUB_SHA" =~ ^[0-9a-f]{40}$ && "$TARGET" =~ ^(auto|all|portal|observability|check-docs)$ ]] || exit 2
request="$GITHUB_SHA $TARGET"
if [[ "$TARGET" == check-docs ]]; then
  [[ "${GITHUB_EVENT_NAME:-}" == push && -z "${DIGEST:-}" && -n "${GITHUB_OUTPUT:-}" ]] || exit 2
elif [[ "${USE_GHCR:-false}" == true ]]; then
  DIGEST=${DIGEST:-}
  [[ -z "$DIGEST" || "$DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]] || exit 2
  if [[ "${GITHUB_EVENT_NAME:-}" == push && -z "$DIGEST" ]]; then
    echo "::error::Published Portal digest is missing."
    exit 1
  fi
  request+=" ${DIGEST:-reuse}"
fi

umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf '%s\n' "$DEPLOY_KEY" > "$work/key"
unset DEPLOY_KEY
printf '[%s]:2222 %s\n' "$VPS_HOST" "$VPS_HOST_KEY" > "$work/known_hosts"
echo "[deploy] transport=tailscale port=2222 sha=$GITHUB_SHA target=$TARGET"
status=0
result=/dev/null
if [[ "$TARGET" == check-docs ]]; then result="$work/result"; fi
LC_ALL=C ssh -F /dev/null -v -E "$work/ssh.log" -p 2222 -i "$work/key" \
  -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes \
  -o UserKnownHostsFile="$work/known_hosts" -o GlobalKnownHostsFile=/dev/null \
  -o ConnectTimeout=15 -o ConnectionAttempts=1 -o ServerAliveInterval=30 \
  "$VPS_USER@$VPS_HOST" "$request" | tee "$result" || status=$?

# 원격 프로세스의 stderr와 분리한 OpenSSH 진단만 사용한다. 배포 시작 후의 255는 재실행하지 않는다.
sed '/^debug[123]:/d' "$work/ssh.log" >&2
if [[ "$status" == 255 && "${GITHUB_JOB:-}" == deploy && -n "${GITHUB_OUTPUT:-}" ]] &&
   ! grep -Eq '^debug1: (Connection established|Sending command:)|^Authenticated to ' "$work/ssh.log" &&
   grep -Eq '^ssh: connect to host [^ ]+ port 2222: (Connection|Operation) timed out[[:space:]]*$' "$work/ssh.log"; then
  echo "::warning::Tailscale TCP 연결 시간 초과. 새 runner에서 한 번 더 연결합니다."
  echo 'retry=true' >> "$GITHUB_OUTPUT"
  exit 0
fi
if [[ "$status" == 0 && "$TARGET" == check-docs ]]; then
  case "$(cat "$result")" in
    docs-only) echo 'docs_only=true' >> "$GITHUB_OUTPUT" ;;
    deploy-required) echo 'docs_only=false' >> "$GITHUB_OUTPUT" ;;
    *) echo "::error::Unexpected deployment decision from VPS." >&2; exit 1 ;;
  esac
fi
exit "$status"
