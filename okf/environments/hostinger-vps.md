---
type: Environment
title: Hostinger VPS
description: 현재 인프라가 배포될 VPS와 public 운영 메타데이터.
tags: [hostinger, vps, environment, deployment]
generated:
  by: process:okf-migrate
  at: 2026-11-20T00:00:00+09:00
---

# 개요

이 환경은 `vps-infra` repository가 관리하는 Hostinger VPS다. 민감 정보는 기록하지
않고, 배포와 라우팅에 필요한 public 운영 메타데이터만 보관한다.

# Public Metadata

| 항목 | 값 |
|------|----|
| Provider | Hostinger VPS |
| Public IP | `187.77.114.68` |
| Domain | `kkh-hub.tech` |
| SSH user | `kkh` |
| Deploy path | `~/app/vps-infra` |
| Public ports | `80`, `443` |

# DNS Records

초기 목표 DNS record:

```txt
A      @          187.77.114.68
CNAME  www        kkh-hub.tech
A      health     187.77.114.68
A      portal     187.77.114.68
A      jenkins    187.77.114.68   (ADR 0021로 미사용. 인증서에서는 뺐다. 레코드는 지워도 된다)
A      grafana    187.77.114.68
```

# SSH / Docker 조건

`kkh` 사용자는 Docker 명령을 실행할 수 있어야 한다.

```txt
groups: kkh sudo users docker
```

GitHub Actions 배포 key는 `authorized_keys`에 forced command로 묶여 있다(`vps-infra-deploy`, `vps-info-deploy`).
private key는 각 레포 secret `VPS_DEPLOY_KEY`에만 두고 repository에 저장하지 않는다([배포](/services/deploy.md)).

# Secret 제외 규칙

다음 값은 이 OKF bundle이나 Git tracked 파일에 기록하지 않는다.

- SSH private key.
- 평문 `.env` 실제 값. SOPS 암호화본은 Git에 기록한다.
- DB password.
- Redis password.
- Let's Encrypt 인증서/키 (certbot named volume 상태).

# 관련 개념

- [배포](/services/deploy.md)
- [nginx 리버스 프록시](/services/nginx.md)
- [서브도메인 라우팅](../../docs/adr/0005-subdomain-routing.md)
- [초기 배포 검증](/runbooks/initial-deployment-validation.md)
