#!/usr/bin/env bash
# 실제 git 이력과 VPS checkout을 사용하고 Docker, 배포, 검사는 호출 여부만 기록한다.
set -euo pipefail
cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/origin/scripts" "$work/bin"
cp scripts/select-target.sh "$work/origin/scripts/"
sed 's|/tmp/vps-deploy.lock|.deploy-state/test.lock|' scripts/ci-deploy.sh > "$work/origin/scripts/ci-deploy.sh"
printf '#!/bin/sh\nexit 0\n' > "$work/bin/flock"
for cmd in bin/docker origin/scripts/deploy.sh origin/scripts/healthcheck.sh; do
    printf '#!/bin/sh\necho "$(basename "$0") $*" >> "$CALLS"\n' > "$work/$cmd"
done
chmod +x "$work/bin/"* "$work/origin/scripts/"*
export PATH="$work/bin:$PATH" CALLS="$work/calls"
unset SSH_ORIGINAL_COMMAND
cd "$work/origin"
git init -q -b main
git config user.email test@example.com
git config user.name test
commit_fixture() {
    git add -A
    git commit -qm "$1"
    git rev-parse HEAD
}
base=$(commit_fixture base)
echo doc > README.md
docs=$(commit_fixture docs)
echo infra > compose.yml
infra=$(commit_fixture infra)
echo next >> README.md
next=$(commit_fixture next)
git clone -q . "$work/vps"
cd "$work/vps"
git checkout -q --detach "$base"
mkdir .deploy-state
state=.deploy-state/last-successful-sha
portal=.deploy-state/portal
image="$base sha256:$(printf '%064d' 1)"
echo "$image" > "$portal"

# 성공 기록이 없으면 게시·배포 경로로 돌려보낸다. 외부 입력으로 none을 강제할 수 없다.
[[ $(./scripts/ci-deploy.sh "$docs" check-docs) == deploy-required ]]
[[ ! -e "$state" && $(git rev-parse HEAD) == "$base" ]]
if ./scripts/ci-deploy.sh "$docs" none 2>/dev/null; then exit 1; fi
if ./scripts/ci-deploy.sh "$docs" check-docs reuse; then exit 1; fi
echo "$base" > "$state"
for attempt in 1 2; do
    result=$(SSH_ORIGINAL_COMMAND="$docs check-docs" ./scripts/ci-deploy.sh)
    [[ "$result" == docs-only && $(cat "$state") == "$docs" && $(git rev-parse HEAD) == "$docs" ]]
done
[[ $(cat "$portal") == "$image" && ! -e "$CALLS" ]]

# 직전 배포가 누락됐다면 문서 push도 정상 배포로 이어져야 한다.
[[ $(./scripts/ci-deploy.sh "$next" check-docs) == deploy-required ]]
[[ $(cat "$state") == "$docs" && $(git rev-parse HEAD) == "$docs" && ! -e "$CALLS" ]]
./scripts/ci-deploy.sh "$next" auto
grep -Fx 'deploy.sh all' "$CALLS"
grep -q '^healthcheck.sh' "$CALLS"
[[ $(cat "$state") == "$next" ]]

# 수동 auto도 문서만 남았으면 상태만 갱신한다. 명시적 all은 그대로 실행한다.
echo "$infra" > "$state"
echo "$image" > "$portal"
: > "$CALLS"
./scripts/ci-deploy.sh "$next" auto reuse
[[ ! -s "$CALLS" && $(cat "$portal") == "$image" && $(cat "$state") == "$next" ]]
./scripts/ci-deploy.sh "$next" all
grep -Fx 'deploy.sh all' "$CALLS"
echo 'Document-only deployment checks passed.'
