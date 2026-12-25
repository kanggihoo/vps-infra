---
type: Decision
title: GitHub Actions에서 Tailscale을 통해 VPS에 배포한다
description: main 배포와 수동 재배포가 OIDC로 임시 기기를 등록하고 기존 OpenSSH 배포 키로 접속한다.
tags: [deployment, github-actions, tailscale, oidc, ssh]
timestamp: 2026-12-25T00:00:00+09:00
---

# 배경

[PR #18의 첫 배포](https://github.com/kanggihoo/vps-infra/actions/runs/51604643832/job/159503095103)에서 runner가 VPS 공인 IP의 TCP 22에 연결하지 못했다.
[같은 커밋의 재실행](https://github.com/kanggihoo/vps-infra/actions/runs/51604643832/job/159504803112)은 성공했다. 어느 구간에서 패킷이 유실됐는지는 확인되지 않았다.
vps-info는 [같은 runner에서 두 경로를 비교](https://github.com/kanggihoo/vps-info/actions/runs/50986147070)한 뒤 배포를 Tailscale로 옮겼다.

# 결정

[ADR 0020](0020-infra-cd-on-github-actions.md)의 SSH 접속 경로를 바꾼다. 자동 배포와 수동 재배포 모두 같은 `cd.yml`을 호출한다.

```text
main.yml / redeploy.yml → cd.yml → GitHub OIDC → tag:vps-infra-deploy
  → Tailscale IPv4:2222 → 127.0.0.1:22 → OpenSSH → scripts/ci-deploy.sh
```

- [GitHub의 job_workflow_ref](https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-with-reusable-workflows)로 두 호출자가 공유하는 배포 workflow를 제한한다. OIDC 발급 권한은 배포 job만 받는다.
- [Tailscale GitHub Action](https://tailscale.com/docs/integrations/github/github-action)이 임시 기기를 만든다. 배포용 태그는 이 VPS의 TCP 2222에만 접근한다. Tailscale 관리용 API 키를 저장하지 않는다.
- Tailscale SSH가 맡은 22번과 배포용 OpenSSH를 분리한다. vps-info와 같은 socket을 사용하되 OIDC 신뢰 설정과 태그, SSH 배포 키는 각각 관리한다. Ed25519 host key와 `authorized_keys`의 forced command 제약을 유지한다.
- 공인 IP로 자동 전환하지 않는다. OpenSSH에서 TCP 연결 전 timeout이 확인될 때만 같은 인자로 새 runner에서 한 번 재시도한다. 인증 실패와 원격 명령 전송 이후 실패는 재시도하지 않는다.

# 결과

두 저장소가 쓰는 사용자 systemd socket의 설치 스크립트와 유닛은 vps-infra의 `scripts/deploy-ssh/`에서 관리한다. 기존 서버에서 재설치할 필요가 없도록 `vps-info-ssh.socket` 이름을 유지한다. 한쪽 배포를 되돌려도 공유 socket은 유지한다.
OIDC, 정책, host key, 수동 복구 절차는 [배포 문서](../../okf/services/deploy.md)에 둔다.
