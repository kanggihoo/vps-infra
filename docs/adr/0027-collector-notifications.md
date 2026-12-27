---
type: Decision
title: Feed 알림 발행 권한을 CI와 분리한다
description: collector가 전용 토픽으로 예약을 관리하며 발송 장애는 Grafana가 관측한다.
tags: [ntfy, grafana, collector]
timestamp: 2026-12-27T14:40:00+09:00
---

# 배경

[ADR 0023](0023-ntfy.md)에서 vps-info의 검사와 배포 알림은 Actions가 맡았다. 상주 collector에 그 토큰을 넘기면 수집기가 배포 결과를 작성할 수 있고 CI에서 Feed 알림을 변경할 수도 있다.

# 결정

- 전용 계정 `info-collector`에 `vps-codex-reset` 쓰기만 허용한다. 기존 Mac 계정에는 읽기만 추가한다.
- 계정 해시와 토큰은 환경별로 생성한다. 운영 발행 토큰은 인프라와 vps-info가 각각 SOPS로 암호화하고 vps-info에서는 collector만 받는다.
- Grafana가 Loki에서 최종 실패, 권한 문제, worker 오류와 적체를 감지한다. 같은 실패를 Outbox에 다시 넣지 않는다.

# 결과

인프라를 먼저 배포해야 한다. 롤백할 때는 발행을 멈추고 미처리 예약을 확인한 후 ACL을 제거한다. ntfy 중단 중에는 기존 Grafana 경보 경로도 사용할 수 없다.
