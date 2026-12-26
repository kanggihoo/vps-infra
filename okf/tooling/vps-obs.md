---
type: Tooling
title: vps-obs
description: 개인 Mac에서 Grafana의 경보·메트릭·로그·트레이스를 읽는 Go CLI.
tags: [observability, cli, tailscale]
generated:
  by: agent:codex
  at: 2026-12-26T22:46:00+09:00
---

# 사용 조건

[ADR 0026](../../docs/adr/0026-vps-obs-cli.md)에 따른 운영자 전용 도구다. 배포만으로 Tailscale Serve나 계정이 활성화되지 않는다.
[설치와 원복](../../observability/cli/README.md)에 따라 전용 HTTPS 경로와 기기별 Viewer 토큰을 준비한다.
서비스를 바꾸거나 재시작하는 명령은 제공하지 않는다.

# 조회

`vps-obs alerts list --json`으로 평가 상태를 확인하고 `vps-obs metrics query 'probe_success' --json`에서 job별 결과를 확인한다.
장애 시각을 고정해 [관측 스택](/services/observability.md)의 nginx 로그와 app 로그를 비교하고 traceId를 추적한다.
권한 오류나 수집 중단, 부분 응답을 정상으로 판정하지 않는다. [nginx](/services/nginx.md)의 공개 Grafana 경로는 브라우저 로그인 전용이다.
