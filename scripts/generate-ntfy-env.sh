#!/usr/bin/env bash
# 빈 환경을 위한 토큰 전용 계정. 출력은 .env 또는 SOPS 편집기에만 넣는다.
set -euo pipefail
if [[ -t 1 ]]; then
  echo '토큰을 터미널에 출력하지 않는다. 보호된 파일로 리다이렉트한다.' >&2
  exit 1
fi

users=()
for user in infra-ci info-ci info-collector grafana mac; do
  # ntfy는 토큰 전용 계정에도 bcrypt 해시를 요구한다. 원본 비밀번호는 버린다.
  hash=$(openssl rand -hex 32 | htpasswd -niBC 10 "$user")
  users+=("$hash:user")
done
IFS=,
printf "NTFY_AUTH_USERS='%s'\n" "${users[*]}"
for key in INFRA INFO COLLECTOR GRAFANA MAC; do
  token=$(openssl rand -hex 15)
  printf 'NTFY_%s_TOKEN=tk_%s\n' "$key" "${token:0:29}"
done
