---
type: Runbook
title: 장애 진단
description: DNS, firewall, nginx, Compose, container 문제를 순서대로 진단하는 절차.
tags: [operations, troubleshooting, deployment]
generated:
  by: process:okf-migrate
  at: 2026-11-20T00:00:00+09:00
---

# 순서

초기 배포 검증이 실패하면 다음 순서로 확인한다.

```txt
DNS
-> Hostinger/VPS firewall
-> nginx logs
-> certbot logs
-> docker compose ps
-> container logs
-> health checks
```

# 확인 항목

| 계층 | 확인 내용 |
|------|-----------|
| DNS | `health.kkh-hub.tech`, `portal.kkh-hub.tech`, `grafana.kkh-hub.tech`가 `187.77.114.68`로 resolve되는지 확인한다. |
| Firewall | Hostinger와 VPS가 inbound `80`, `443`을 허용하는지 확인한다. |
| nginx | [nginx](/services/nginx.md)가 시작되고 `80/443`을 소유하는지, `certbot-etc`에서 인증서를 읽는지 확인한다. |
| certbot | `docker logs vps-certbot`로 갱신 결과를, `docker logs vps-nginx`의 `signal process started`로 일일 reload를 확인한다. |
| Compose | 기대한 컨테이너가 running 상태인지 확인한다. |
| Container logs | backend service error, PostgreSQL readiness, Redis auth/readiness를 확인한다. |
| Health checks | [초기 배포 검증](/runbooks/initial-deployment-validation.md)이 통과하는지 확인한다. |

# 관련 개념

- [nginx 리버스 프록시](/services/nginx.md)
- [배포](/services/deploy.md)
