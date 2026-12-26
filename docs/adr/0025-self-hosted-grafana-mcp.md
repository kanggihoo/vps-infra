---
type: Decision
title: 장애 조사용 Grafana MCP를 VPS에서 직접 운영한다
description: Codex CLI, Claude Code, Antigravity CLI가 공식 Grafana MCP의 조회 도구를 공통으로 사용한다.
tags: [observability, grafana, mcp]
timestamp: 2026-12-26T00:00:00+09:00
---

# 상태

운영 배포 전에 [ADR 0026](0026-vps-obs-cli.md)으로 대체했다. 아래는 처음 검토한 배치안이다.

# 배경

[관측 스택](0016-self-hosted-observability.md)에서 수집한 같은 시점의 경보, 메트릭, 로그, trace를 세 CLI가 함께 조사할 수 있어야 한다.
기존 [Grafana 로그인](0022-tinyauth-sso.md)은 사람이 브라우저로 쓰는 경로다. nginx가 Tinyauth 결과로 `Remote-User`를 설정하고 `Authorization`을 비우므로 그대로는 Grafana API 토큰이 전달되지 않는다.

# 결정

- `vps-infra`에서 [공식 grafana/mcp-grafana](https://github.com/grafana/mcp-grafana)를 독립 컨테이너로 self-host한다. 한 서버에서 버전과 도구 정책을 관리한다.
- 초기 범위는 운영자가 진행하는 읽기 전용 장애 조사다. 경보, Prometheus, Loki, Tempo에서 필요한 도구만 노출한다. 배포, 서버 변경, 알림 변경 권한은 부여하지 않는다.
- Codex CLI·Claude Code·Antigravity CLI는 진단 작업에서만 같은 서버에 연결한다. 공통 조사 절차는 로컬 Skill로 관리할 수 있어야 한다. 서버가 제공하는 Skill을 자동으로 인식하는 기능에 의존하지 않는다.
- 사람의 Grafana 접근과 기존 ntfy 알림을 유지한다. MCP를 중지해도 관측과 알림이 계속 동작해야 한다.

# 대안과 영향

CLI별로 `stdio` 프로세스를 시작하면 상주 프로세스를 줄일 수 있지만 각 기기에 Grafana 접근 경로와 자격증명을 마련해야 한다.
자체 서버로 모든 조회를 구현하면 반환 필드를 엄격히 통제할 수 있지만 Grafana API와 도구 호환성도 직접 유지해야 한다.
먼저 공식 서버에서 불필요한 기능을 끄고, 실제 조사가 반복되거나 반환 데이터를 더 좁혀야 할 때 전용 도구를 검토한다.

서버 한 개의 장애나 권한 오류가 세 CLI 모두에 영향을 준다. VPS 전체가 내려가면 이 경로도 사라진다.
외부 가용성 감시와 운영자용 SSH 복구 경로를 유지한다.
