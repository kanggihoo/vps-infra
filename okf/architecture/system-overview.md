---
type: Architecture
title: 시스템 아키텍처 개요
description: Hostinger VPS 1대에서 nginx, Docker Compose, PostgreSQL, Redis가 연결되고 GitHub Actions가 배포하는 현재 구조.
tags: [architecture, vps, docker-compose, nginx, deployment]
generated:
  by: process:okf-migrate
  at: 2026-11-20T00:00:00+09:00
---

# 개요

이 프로젝트는 Hostinger VPS 1대에서 공통 인프라를 Docker Compose로 운영한다.
외부 traffic은 [nginx 리버스 프록시](/services/nginx.md)만 받고, PostgreSQL과
Redis는 Docker internal network 안에서만 접근한다.

# 배포 구조

```txt
GitHub main push
  -> GitHub Actions (main.yml: CI gate -> GHCR publish -> deploy -> notify)
    -> ssh kkh@VPS "<sha> <target>" (forced command)
      -> ~/app/vps-infra/scripts/ci-deploy.sh
        -> git checkout <sha> -> SOPS 복호화 -> scripts/deploy.sh -> healthcheck
```

[배포](/services/deploy.md)는 `main` push마다 GitHub Actions가 검증 뒤 실행한다. VPS에는 배포용 상주 프로세스가 없다.
vps-info도 자기 레포의 Actions가 같은 방식으로 배포한다([ADR 0019](../../docs/adr/0019-vps-info-cd-on-github-actions.md)).
Jenkins는 [ADR 0021](../../docs/adr/0021-remove-jenkins.md)로 걷어냈다.

# 런타임 구조

```txt
Internet
  -> DNS: kkh-hub.tech
    -> VPS 187.77.114.68
      -> nginx :80/:443
        -> Docker internal network
          -> whoami
          -> portal
          -> PostgreSQL
          -> Redis
          -> Grafana (관측 스택, 별도 compose project)
      -> certbot (상주, 12시간마다 갱신 확인, public 포트 미점유)
```

# Docker 네트워크

| Compose network | Docker network | 용도 |
|-----------------|----------------|------|
| `proxy` | `vps_proxy` | nginx와 public HTTP backend가 연결되는 라우팅 경계. |
| `data` | `vps_data` | PostgreSQL과 Redis가 외부 port publish 없이 연결되는 내부 데이터 경계. |
| `observability` (`observability/compose.yml`) | `vps_observability` | Prometheus·Loki·Tempo 저장소 경계. Alloy와 Grafana만 `vps_proxy`와 함께 붙는다. |

# 라우팅 구조

```txt
health.kkh-hub.tech
  -> whoami
  -> DNS/TLS/routing 검증용

portal.kkh-hub.tech
  -> portal

grafana.kkh-hub.tech
  -> grafana
```

라우팅은 [서브도메인 라우팅](../../docs/adr/0005-subdomain-routing.md) 결정을 따른다.
서브도메인을 서비스 경계로 사용한다. nginx는 Docker label 기반 동적 라우팅이
없으므로 호스트의 `nginx/templates/*.template`에 서비스당 템플릿 파일 1개를 둔다.
nginx 공식 이미지가 기동 시 환경변수를 치환해 컨테이너 내부
`/etc/nginx/conf.d/*.conf`를 생성한다.

Traefik dashboard와 SSAFY webhook exact path 라우팅(`ssafy.kkh-hub.tech`)은
nginx 전환과 함께 제거했다.

# 서비스 경계

| 서비스 | 경계 | 외부 노출 |
|--------|------|-----------|
| [nginx](/services/nginx.md) | public HTTP/HTTPS entrypoint | `80`, `443` |
| [whoami](/services/whoami.md) | nginx 뒤 검증용 HTTP backend | 직접 노출 없음 |
| [PostgreSQL](/services/postgresql.md) | 공통 DB container | `5432` 미노출 |
| [Redis](/services/redis.md) | 공통 cache/session container | `6379` 미노출 |
| [관측 스택](/services/observability.md) | 메트릭·로그·트레이스 수집과 조회 | Grafana만 nginx 뒤 HTTPS |

# 데이터 서비스 격리 방향

초기 단계에서는 PostgreSQL과 Redis를 실행 상태로 검증하는 것이 목표다. 실제 앱이
생기면 [공통 데이터 서비스](../../docs/adr/0002-shared-data-services.md) 결정에 따라 격리한다.

PostgreSQL:

```txt
1 PostgreSQL container
-> app1_db + app1_user
-> app2_db + app2_user
```

Redis:

```txt
1 Redis container
-> app1_user -> ~app1:* access
-> app2_user -> ~app2:* access
```

# 운영 파일 경계

Git에 포함한다.

```txt
compose.yml
nginx templates (`nginx/templates/*.template`)
scripts
.github/workflows/{pipeline,ci,publish,cd}.yml
.env.example
SOPS 암호화 secret (`secrets/*.sops.env`, `secrets/*.sops.txt`)
docs
okf
```

VPS에만 둔다.

```txt
평문 .env (SOPS 복호화 결과)
age 복호화 key
PostgreSQL volume data
Redis volume data
certbot volume (인증서)
backups
```

# 재부팅 복구

재부팅 복구는 [Docker 재시작 복구](../../docs/adr/0003-docker-restart-recovery.md) 결정을 따른다.

```txt
sudo systemctl enable docker
+
restart: unless-stopped
```

Docker daemon이 boot 시 자동 시작되고, 이미 생성된 container는 restart policy에 따라
다시 올라온다.

# 핵심 원칙

- VPS 외부 공개는 nginx만 담당한다.
- 내부 서비스는 Docker network 안에서만 접근한다.
- 배포는 GitHub Actions가 forced command로 묶인 SSH key로 VPS의 배포 스크립트를 부른다.
- 평문 secret과 runtime state는 Git에 커밋하지 않는다. SOPS 암호화 파일은 Git에 커밋한다.

# 관련 개념

- [Hostinger VPS](/environments/hostinger-vps.md)
- [배포](/services/deploy.md)
- [nginx 리버스 프록시](/services/nginx.md)
- [초기 배포 검증](/runbooks/initial-deployment-validation.md)
