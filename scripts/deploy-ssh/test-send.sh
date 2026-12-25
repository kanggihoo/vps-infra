#!/usr/bin/env bash
# 실제 네트워크 대신 SSH 인자와 인증 파일을 확인하는 실행 파일을 사용한다.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export PATH="$work:$PATH" GITHUB_OUTPUT="$work/output" GITHUB_JOB=deploy
export record=$GITHUB_OUTPUT
export GITHUB_SHA=0123456789abcdef0123456789abcdef01234567 GITHUB_EVENT_NAME=push
export VPS_HOST=100.64.0.1 VPS_USER=kkh VPS_HOST_KEY='ssh-ed25519 fixture' DEPLOY_KEY=test-only
export TARGET=auto DIGEST="sha256:$(printf '%064d' 1)" USE_GHCR=true

cat > "$work/ssh" <<'SSH'
#!/usr/bin/env bash
set -eu
echo invoked > "$record.call"
[[ -z "${DEPLOY_KEY:-}" ]]
[[ "$*" == *' -p 2222 '* && "$*" == *' -o StrictHostKeyChecking=yes '* ]]
[[ "$*" == *' -o IdentitiesOnly=yes '* && "$*" == *' -o BatchMode=yes '* ]]
[[ "$*" == *' -o GlobalKnownHostsFile=/dev/null '* ]]
while (( $# > 2 )); do
  case "$1" in
    -E) log=$2 ;;
    -i) key=$2 ;;
    UserKnownHostsFile=*) hosts=${1#*=} ;;
  esac
  shift
done
[[ $1 == kkh@100.64.0.1 && $2 == "$GITHUB_SHA $EXPECTED" ]]
[[ $(cat "$key") == test-only && $(cat "$hosts") == '[100.64.0.1]:2222 ssh-ed25519 fixture' ]]
echo "$key" > "$record.keypath"
printf '%s\n' "$SSH_LOG" > "$log"
printf '%s' "${REMOTE_RESULT:-}"
exit "$SSH_STATUS"
SSH
chmod +x "$work/ssh"

check() {
  local actual=0
  : > "$record"
  : > "$record.call"
  : > "$record.keypath"
  EXPECTED=$1 SSH_STATUS=${3:-0} SSH_LOG=${4:-} ./send.sh > "$work/result" 2>&1 || actual=$?
  if [[ "$actual" != "$2" || $(cat "$record") != "${5:-}" ]]; then
    cat "$work/result" >&2
    echo "expected exit $2, got $actual" >&2
    return 1
  fi
  if [[ -n "$1" ]]; then
    [[ -s "$record.keypath" && ! -f $(cat "$record.keypath") ]]
  else
    [[ ! -s "$record.call" ]]
  fi
}

check "auto $DIGEST" 0
GITHUB_EVENT_NAME=workflow_dispatch TARGET=all check "all $DIGEST" 0
GITHUB_EVENT_NAME=workflow_dispatch TARGET=portal DIGEST='' check 'portal reuse' 0
USE_GHCR=false TARGET=observability check 'observability' 0
DIGEST='' check '' 1
TARGET=check-docs check '' 2
TARGET=check-docs DIGEST='' GITHUB_EVENT_NAME=workflow_dispatch check '' 2
TARGET=check-docs DIGEST='' REMOTE_RESULT=docs-only check check-docs 0 0 '' 'docs_only=true'
TARGET=check-docs DIGEST='' REMOTE_RESULT=deploy-required check check-docs 0 0 '' 'docs_only=false'
TARGET=check-docs DIGEST='' REMOTE_RESULT=unknown check check-docs 1
TARGET=check-docs DIGEST='' REMOTE_RESULT=docs-only check check-docs 42 42
DIGEST=invalid check '' 2
TARGET='auto all' check '' 2
VPS_HOST=192.0.2.1 check '' 1
VPS_HOST=100.128.0.1 check '' 1
VPS_HOST=100.64.0.256 check '' 1

timeout='ssh: connect to host 100.64.0.1 port 2222: Connection timed out'
TARGET=check-docs DIGEST='' check check-docs 0 255 "$timeout" 'retry=true'
GITHUB_JOB=deploy_retry TARGET=check-docs DIGEST='' REMOTE_RESULT=docs-only check check-docs 0 0 '' 'docs_only=true'
check "auto $DIGEST" 0 255 "$timeout" 'retry=true'
GITHUB_JOB=deploy_retry check "auto $DIGEST" 255 255 "$timeout"
GITHUB_JOB=deploy_retry TARGET=portal DIGEST='' GITHUB_EVENT_NAME=workflow_dispatch check 'portal reuse' 0
check "auto $DIGEST" 255 255 'Host key verification failed.'
check "auto $DIGEST" 255 255 'Permission denied (publickey).'
check "auto $DIGEST" 255 255 $'debug1: Connection established.\n'"$timeout"
check "auto $DIGEST" 255 255 $'debug1: Sending command: deploy\n'"$timeout"
check "auto $DIGEST" 42 42 'remote error'
(unset USE_GHCR DIGEST GITHUB_EVENT_NAME GITHUB_JOB GITHUB_OUTPUT
 check 'auto' 0
 check 'auto' 255 255 "$timeout"
 USE_GHCR=true check 'auto reuse' 0
 GITHUB_JOB=deploy check 'auto' 255 255 "$timeout")
echo 'Tailscale, SSH host key, deployment arguments and retry checks passed.'
