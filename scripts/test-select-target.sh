#!/usr/bin/env bash
# seam 1 검증. 가짜 git 레포를 만들어 select-target.sh의 stdout과 종료 코드를 본다.
# 프레임워크 없음. 실패하면 즉시 죽는다.
set -euo pipefail

script_dir="$(cd "$(dirname "$0")" && pwd)"
select_target="$script_dir/select-target.sh"

repo="$(mktemp -d)"
trap 'rm -rf "$repo"' EXIT

cd "$repo"
git init -q
git config user.email test@example.com
git config user.name test

fail=0

# expect <설명> <기대 stdout> <기대 exit> <before> <after>
expect() {
  local desc="$1" want_out="$2" want_code="$3" before="$4" after="$5"
  local got_out got_code
  set +e
  got_out="$("$select_target" "$before" "$after" 2>/dev/null)"
  got_code=$?
  set -e
  if [ "$got_out" = "$want_out" ] && [ "$got_code" = "$want_code" ]; then
    echo "ok   - $desc"
  else
    echo "FAIL - $desc: want out='$want_out' code=$want_code, got out='$got_out' code=$got_code" >&2
    fail=1
  fi
}

# --- fixture ---
mkdir -p portal
echo base > README.md
git add -A && git commit -qm base
base="$(git rev-parse HEAD)"

echo a > portal/App.tsx
git add -A && git commit -qm portal-only
portal_only="$(git rev-parse HEAD)"

echo b > compose.yml
echo c > portal/main.go
git add -A && git commit -qm mixed
mixed="$(git rev-parse HEAD)"

git commit -q --allow-empty -m empty
empty="$(git rev-parse HEAD)"

# 배포가 마지막 커밋만 보면 놓치는 실제 push 순서.
# nginx 변경 뒤 portal 변경이 따로 들어오면 누적 범위는 all이어야 한다.
mkdir -p nginx
echo nginx-change > nginx/site.conf
git add -A && git commit -qm infra-before-portal
infra_before_portal="$(git rev-parse HEAD)"

echo portal-after-infra > portal/App.tsx
git add -A && git commit -qm portal-after-infra
portal_after_infra="$(git rev-parse HEAD)"

# 관측 스택만 바뀐 커밋. 별도 Compose project라 인프라 전체를 재적용하지 않는다(ADR 0016).
mkdir -p observability
echo alloy-change > observability/config.alloy
git add -A && git commit -qm observability-only
observability_only="$(git rev-parse HEAD)"

echo portal-and-observability > portal/App.tsx
echo alloy-change-2 > observability/config.alloy
git add -A && git commit -qm portal-and-observability
portal_and_observability="$(git rev-parse HEAD)"

mkdir -p docs/specs okf/services portal/public/skills
echo change >> README.md
echo guide > CONTRIBUTING.md
echo note > docs/specs/배포.md
echo screenshot > docs/specs/evidence.png
echo note > okf/services/deploy.md
git add -A && git commit -qm docs
docs="$(git rev-parse HEAD)"

echo content > portal/public/skills/example.md
git add -A && git commit -qm portal-content
content="$(git rev-parse HEAD)"

git mv portal/public/skills/example.md docs/moved.md
git commit -qm move-to-docs
moved="$(git rev-parse HEAD)"

echo another >> README.md
echo change >> nginx/site.conf
git add -A && git commit -qm docs-and-infra
docs_and_infra="$(git rev-parse HEAD)"

echo note > scripts.md
git add -A && git commit -qm root-markdown
root_markdown="$(git rev-parse HEAD)"

mkdir -p scripts
echo note > scripts/help.md
git add -A && git commit -qm nested-markdown
nested_markdown="$(git rev-parse HEAD)"

mkdir -p observability/cli
echo cli > observability/cli/results.go
git add -A && git commit -qm cli-only
cli_only="$(git rev-parse HEAD)"
echo note >> docs/guide.md
git add -A && git commit -qm cli-docs
cli_docs="$(git rev-parse HEAD)"
echo cli2 >> observability/cli/results.go
echo rule >> observability/config.alloy
git add -A && git commit -qm cli-observability
cli_observability="$(git rev-parse HEAD)"
git mv portal/App.tsx observability/cli/moved.go
git commit -qm move-portal-to-cli
cli_move="$(git rev-parse HEAD)"

# --- 검증 ---
expect "Mac CLI만 수정하면 none" none 0 "$nested_markdown" "$cli_only"
expect "CLI와 문서를 함께 수정하면 none" none 0 "$nested_markdown" "$cli_docs"
expect "CLI와 관측 설정을 함께 바꾸면 observability" observability 0 "$cli_docs" "$cli_observability"
expect "미배포 nginx 변경 뒤 CLI를 수정하면 all" all 0 "$moved" "$cli_only"
expect "서비스 파일을 CLI로 옮겨도 삭제를 감지한다" all 0 "$cli_observability" "$cli_move"
expect "문서와 증빙 파일만 바뀌면 none" none 0 "$portal_and_observability" "$docs"
expect "루트 Markdown만 바뀌면 none" none 0 "$docs_and_infra" "$root_markdown"
expect "Portal이 제공하는 Markdown은 portal" portal 0 "$docs" "$content"
expect "서비스 파일을 docs로 옮기면 삭제도 감지한다" all 0 "$content" "$moved"
expect "문서와 nginx 변경이 섞이면 all" all 0 "$moved" "$docs_and_infra"
expect "직전 인프라 배포가 빠진 뒤 문서를 수정해도 all" all 0 "$moved" "$root_markdown"
expect "scripts 아래 Markdown은 배포 대상" all 0 "$root_markdown" "$nested_markdown"

expect "portal/ 아래만 바뀌면 portal" \
  portal 0 "$base" "$portal_only"

expect "portal/ 밖 파일이 섞이면 all" \
  all 0 "$portal_only" "$mixed"

expect "인프라 파일만 바뀌면 all" \
  all 0 "$base" "$mixed"

expect "최신 커밋만 보면 portal인 변경" \
  portal 0 "$infra_before_portal" "$portal_after_infra"

expect "누적 범위에 인프라 변경이 있으면 all" \
  all 0 "$empty" "$portal_after_infra"

expect "observability/ 아래만 바뀌면 observability" \
  observability 0 "$portal_after_infra" "$observability_only"

expect "portal/과 observability/가 섞이면 all" \
  all 0 "$observability_only" "$portal_and_observability"

# 핵심 결정: 빈 diff는 portal이 아니라 판정 불가다.
expect "변경 파일이 없으면 판정 불가로 실패" \
  "" 1 "$mixed" "$empty"

expect "존재하지 않는 리비전은 판정 불가로 실패" \
  "" 1 "$base" "does-not-exist"

expect "인자가 부족하면 사용법 오류" \
  "" 2 "$base" ""

if [ "$fail" -ne 0 ]; then
  echo "seam 1: FAILED" >&2
  exit 1
fi
echo "seam 1: all passed"
