---
type: Decision
title: 로컬 vps-obs CLI와 Skill로 장애를 조사한다
description: 전용 nginx 경로에서 Grafana Viewer 토큰으로 경보·메트릭·로그·trace를 조회한다.
tags: [observability, grafana, cli, tailscale]
timestamp: 2026-12-26T22:46:00+09:00
---

# 배경

[ADR 0025](0025-self-hosted-grafana-mcp.md)의 조회 기능을 세 Coding Agent가 사용하려면 각 클라이언트에 서버와 호출 인증을 등록해야 한다. 세 환경 모두 로컬 명령을 실행할 수 있고 vps-info에서 하나의 Skill과 CLI를 공유하는 방식이 이미 동작한다.

# 결정

- Go 표준 라이브러리로 만든 [vps-obs](../../observability/cli/README.md)를 Mac에서 실행한다. my-skills의 사용자 호출형 Skill은 조사 순서와 판정 기준을 담당한다. CLI는 제한된 필드를 JSON으로 출력하며 Grafana에 쓰지 않는다. Dashboard의 원본은 계속 저장소의 JSON이다.
- Grafana는 기존 데이터소스 UID와 경보 평가 상태를 제공한다. 운영 서버 SSH나 별도 MCP 컨테이너 없이 Tailscale Serve의 HTTPS를 통해 기존 nginx의 loopback 전용 호스트 포트로 접근한다. 공개 서브도메인과 [Tinyauth SSO](0022-tinyauth-sso.md)는 변경하지 않는다.
- Grafana가 신뢰하는 Remote-User와 브라우저 쿠키는 이 경로에서 전달하지 않는다. nginx는 정해진 GET 경로와 Bearer 형식을 검사한다. Grafana는 Mac에 보관한 기기별 전용 service account 토큰과 권한을 검증한다.

# 영향

CLI가 로그 원문과 span 속성을 생략해도 토큰 소유자는 허용된 경로에 쿼리를 보낼 수 있다. 공용 팀 계정으로 배포하지 않는다. 신뢰하는 개인 기기와 tailnet 접근 정책이 필요하다. Grafana가 중단되면 조회도 중단되므로 기존 외부 감시와 운영자 복구 경로를 유지한다. ntfy 경보는 CLI 설치와 독립적으로 동작한다.

[검증 기록](../specs/vps-obs/evidence.md)에 로컬, 실제 저장소 조회, 배포 이후 검증을 구분한다.
