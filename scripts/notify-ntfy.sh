#!/usr/bin/env bash
# main.yml과 redeploy.yml 공용. 알림 실패는 배포 결과를 바꾸지 않는다.
set -uo pipefail
if [[ -z "${NTFY_URL:-}" || -z "${NTFY_TOKEN:-}" ]]; then
  echo "[notify] NTFY_URL 또는 NTFY_TOKEN이 없어 알림을 건너뛴다"
  exit 0
fi

# 운영 토큰이 평문 HTTP로 나가지 않도록 로컬 테스트만 예외로 둔다.
if [[ "$NTFY_URL" != https://* && ! "$NTFY_URL" =~ ^http://(127[.]0[.]0[.]1|ntfy[.]vps[.]localhost):[0-9]+/?$ ]]; then
  echo "[notify] HTTPS 주소가 필요해 알림을 건너뛴다"
  exit 0
fi

subject="${COMMIT_MESSAGE:-}"
subject="${subject%%$'\n'*}"
subject="${subject%$'\r'}"
sha="${GITHUB_SHA:-}"
summary="${subject:-수동 재배포}"
if [[ "${DEPLOY:-}" == success ]]; then
  title="배포 성공 · vps-infra main"
  priority=3
else
  stage=deploy
  if [[ -n "${CI_RESULT:-}" && "$CI_RESULT" != success ]]; then
    stage=ci
  elif [[ "${PUBLISH:-}" == failure ]]; then
    stage=publish
  fi
  title="배포 실패 · vps-infra main"
  summary="실패 단계: $stage · $summary"
  priority=5
fi

# JSON 발행은 서버 루트로 보낸다. 토픽 URL에 보내면 JSON 전체가 본문이 된다.
jq -cn --arg title "$title" --arg click "${RUN_URL:-}" --argjson priority "$priority" \
  --arg summary "$summary" --arg sha "${sha::7}" --arg commit "${COMMIT_URL:-}" \
  --arg actor "${ACTOR:-}" --arg target "${TARGET:-}" \
  '{topic:"vps-deploy", title:$title, click:$click, priority:$priority,
    message:"\($summary[:600])\n\($sha) · \($actor) · \($target)\n\($commit)"}' |
  curl -fsS --max-time 10 -H @<(printf 'Authorization: Bearer %s\n' "$NTFY_TOKEN") \
    -H 'Content-Type: application/json' --data-binary @- "${NTFY_URL%/}/" >/dev/null ||
  echo "[notify] 알림 전송 실패(결과에는 영향 없음)"
