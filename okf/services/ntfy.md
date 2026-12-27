---
type: Service
title: ntfy 알림
description: vps-infra 배포, vps-info 검사·배포 결과, Codex 초기화 공지와 Grafana 경보를 수신하는 토픽, 인증, 초기 배포와 로컬 검증 절차.
tags: [ntfy, notifications, grafana]
generated:
  by: agent:codex
  at: 2026-12-25T22:51:10+09:00
---

# 구성

루트 `compose.yml`의 ntfy는 `vps_proxy` 안에서 80번 포트를 사용한다. 호스트 포트는 노출하지 않는다.
[nginx](nginx.md)가 `ntfy.<BASE_DOMAIN>`에서 React 기반 알림 센터와 ntfy API를 제공한다. 기본 Web UI는 꺼 둔다. 로컬은 HTTP, 운영은 HTTPS다.
사용자 DB와 7일 메시지 캐시를 `vps_ntfy_data` 볼륨에 저장한다. 기본 접근은 차단한다.

| 계정 | 허용 범위 | SOPS 항목 |
|---|---|---|
| infra-ci | `vps-deploy` 발행 | `NTFY_INFRA_TOKEN` |
| grafana | `vps-alerts` 발행 | `NTFY_GRAFANA_TOKEN` |
| info-ci | `vps-info-ci`, `vps-info-deploy` 발행 | `NTFY_INFO_TOKEN` |
| info-collector | `vps-codex-reset` 발행·예약 교체·취소 | `NTFY_COLLECTOR_TOKEN` |
| mac | 다섯 토픽 구독·내역 조회 | `NTFY_MAC_TOKEN` |

[배포](deploy.md) 성공은 보통 우선순위, 실패는 5로 전송한다. 본문의 첫 줄과 실패 단계, 실행자, 대상, 커밋 URL을 담고 클릭하면 Actions 실행으로 이동한다.
[Grafana](observability.md)는 `http://ntfy/`에 JSON을 POST해 `vps-alerts`로 경보 발생과 해제를 알린다.
기본 Grafana 템플릿은 패널 주소를 전달하지 않아 Grafana에서 제목과 본문, 클릭 주소를 만든다.
Mac 앱이 구분할 수 있도록 제목에 `🚨 [FIRING:건수]` 또는 `✅ [RESOLVED]`를 붙인다. `click`은 묶음에 진행 중인 경보가 있으면 그중 첫 번째, 모두 해제됐으면 첫 번째 해제 기록에 연결된 패널 주소다. 패널이 없으면 규칙 주소를 사용한다. ntfy 본문 크기 제한을 넘지 않도록 한 묶음에 최대 6건, 요약은 건당 120자까지 표시한다. 현재 경보 전체는 알림 센터에서 확인한다.
기존 Grafana 데이터가 있는 경우에도 같은 contact point UID를 갱신해 이전 URL을 교체한다. 규칙과 묶음 주기는 유지한다.

# Feed 알림

[ADR 0027](../../docs/adr/0027-collector-notifications.md)에 따라 `info-collector`만 Codex 한도 토픽에 발행한다.
`vps-info` 상주 collector는 `vps_proxy` 안에서 `http://ntfy/`에 직접 요청한다. 예약은 `delay`에 UTC Unix 초를 넣고, 변경은 같은 `sequence_id`로 다시 등록한다. 취소는 해당 토픽과 예약 식별자로 DELETE한다. 예약 접수와 기기 수신은 별개다.
먼저 인프라 전체 배포에서 토픽과 권한을 반영하고 `/api/topics`와 읽기 권한을 확인한 후 vps-info를 배포한다.
기존 Mac은 설정에서 **Codex 한도**를 선택한다. 기존 Mac 토큰은 그대로 쓴다.
로컬과 운영은 토큰이 다르다. 운영 SOPS의 수집기 토큰을 변경할 때는 두 저장소의 동일 항목을 함께 갱신한다.
수집기 자체의 발송 장애는 [Grafana](observability.md)가 기존 `vps-alerts`에 보고한다. ntfy가 중단되면 이 경보도 수신할 수 없다.

# 읽기 전용 대시보드

| 경로 | 처리 | 인증 |
|---|---|---|
| `GET /`, `GET /assets/*` | `notification:8080`의 정적 React 앱 | Tinyauth |
| `GET /api/topics` | 이름, 표시명, 설명, 발행자 목록 | Tinyauth 또는 Mac 읽기 토큰 |
| `GET /api/alerts` | Grafana Alertmanager가 현재 보고하는 경보 목록 | Tinyauth |
| `GET /api/notifications` | 7일 내역 중 최근 1,000건, 원본 JSON 합계 4 MiB 이내에서 최신순으로 반환 | Tinyauth |
| `GET /api/stream` | ntfy JSON Stream을 SSE로 중계 | Tinyauth |
| `GET /v1/health` | ntfy 상태 확인. 그 외 `/v1/` 하위 경로는 nginx에서 404로 차단 | 공개 |
| `POST /`, `PUT /`, `/<topic>/json`, `/<topic>/ws` 등 | 순정 ntfy | ntfy ACL |

Go 서비스는 호스트에 포트를 열지 않는다. Grafana처럼 nginx가 덮어쓴 `Remote-User` 헤더를 신뢰하므로 `vps_proxy`에는 신뢰하는 서비스만 연결한다. 웹 세션은 토큰을 받지 않는다. Go는 서버 환경변수의 Mac 읽기 토큰으로만 ntfy를 호출하고 SQLite에 접근하지 않는다.
현재 경보는 `http://grafana:3000/api/alertmanager/grafana/api/v2/alerts`에서 읽는다. Go는 Tinyauth가 확인한 사용자 이름만 `Remote-User`로 전달한다. 쿠키와 ntfy 토큰은 전송하지 않는다. 패널 주소는 `GRAFANA_PUBLIC_URL`에 대시보드 UID와 패널 번호를 붙여 만든다. 별도 DB나 관리용 Topic은 없다.

웹 화면은 스트림이 열리면 내역을 조회하고 ID로 중복을 제거한다. 조회 한도에 걸리면 서버가 `X-History-Truncated: true`를 보내고 화면에 일부 내역만 표시한다고 안내한다. ntfy의 7일 보관 기간은 그대로다.
스트림 연결이 끊기면 브라우저가 다시 연결한다. 브라우저가 재시도를 중단하면 세션을 확인하고 1초부터 최대 30초 간격으로 다시 연결한다. 401 응답을 받으면 로그인 안내를 표시한다.

nginx는 ntfy 요청의 메서드, 경로와 상태 코드를 기록한다. URL 쿼리와 인증 헤더는 access log에서 제외한다.
배포 시 로그인 리다이렉트와 별도로 Docker 네트워크에서 `http://ntfy/v1/health`와 `http://notification:8080/healthz`의 응답을 확인한다. 이 검사만으로 토큰 권한이나 실제 전송 성공 여부를 알 수는 없다.

제목을 누르면 본문, 시각, 태그와 원본 링크를 펼친다. 중요 알림은 장애 발생, 배포 실패, 우선순위 4 이상 등의 과거 이벤트를 모은다. 경보가 해제돼도 발생 기록은 남는다. 경보 해제 필터는 묶음 전체가 해제된 메시지를 모은다. 한 묶음에서 일부만 해제됐으면 본문에서 대상별 상태를 확인한다.

전체 알림과 중요 알림, 인프라 토픽 상단에 현재 경보가 표시된다. 화면을 보고 있는 동안 1분마다, 새 Grafana 메시지가 도착하거나 화면으로 돌아올 때 다시 확인한다. 알림이 일시 중지된 경보도 구분해 표시한다.
Grafana 조회에 실패하면 확인할 수 없다고 표시하며 기존 ntfy 기록은 계속 읽을 수 있다. 조회 기간이 지나 조건에서 벗어난 경우도 경보가 해제될 수 있으므로 서비스 복구 여부는 해당 패널에서 확인한다.

# 토픽 변경

1. `notification/config/topics.json`에서 고유한 `vps-` 이름, 표시명, 설명과 발행 계정(`infra-ci`, `info-ci`, `info-collector` 또는 `grafana`)을 지정한다. 발행 스크립트나 Grafana URL의 토픽 이름도 일치시킨다.
2. 레포 루트에서 `(cd notification && go run . -acl > config/ntfy.env && go test ./...)`를 실행한다. 두 파일을 함께 반영한다. 생성된 ACL은 지정 계정에 쓰기, Mac에 읽기만 허용한다. CI가 설정 불일치를 잡는다.
3. 전체 배포로 ntfy와 notification을 함께 갱신한다. Mac은 실행·새로고침 시 카탈로그를 읽는다. 처음에는 전체를 구독하고 이후에는 설정에서 새 토픽을 선택한다. 웹에서는 새로고침하면 목록이 갱신된다.

# 로컬 확인

레포 루트에서 `./scripts/test-ntfy.sh`를 실행하면 임시 컨테이너와 일회용 계정으로 권한과 메시지 형식을 확인한다. Docker Compose, curl, jq, openssl, htpasswd가 필요하다.

직접 구독할 때는 로컬 SOPS를 복호화한 .env를 사용한다. 기존 .env를 보존하려면 누락된 NTFY 항목만 로컬 SOPS에서 가져온다.
새 환경에서는 `scripts/generate-ntfy-env.sh`가 계정 해시와 토큰 다섯 개를 만든다. 출력은 권한 600인 파일에만 저장하고 환경별로 따로 생성한다.
예시 .env의 빈 값만으로는 발행·구독할 수 없다.

```bash
docker compose up -d --build --wait notification
docker compose run --rm -d --no-deps --use-aliases --name vps-ntfy-local-auth -e TINYAUTH_APPURL=http://auth.vps.localhost:18586 tinyauth
docker compose run --rm -d --no-deps --name vps-ntfy-local-nginx -p 127.0.0.1:18586:80 nginx
```

위 명령은 전체 스택이 꺼져 있을 때 사용하는 로컬 전용 구성이다. `http://ntfy.vps.localhost:18586/`에 접속해 로컬 Tinyauth 계정(예시 설정은 `test` / `test`)으로 로그인한다. 전체 스택을 실행하기 전에는 `docker stop vps-ntfy-local-nginx vps-ntfy-local-auth`로 두 임시 컨테이너를 종료한다.

다음 명령은 다섯 토픽의 캐시를 조회한다. 실시간 구독은 URL에서 `?poll=1`을 빼고 curl에 `-N`을 추가한다.


```bash
curl -fsS --noproxy '*' -H @<(sed -n 's/^NTFY_MAC_TOKEN=/Authorization: Bearer /p' .env) \
  'http://ntfy.vps.localhost:18586/vps-deploy,vps-alerts,vps-info-ci,vps-info-deploy,vps-codex-reset/json?poll=1'
```

# 운영 전환 순서

1. 최초 병합 전에 `kkh-hub.tech` DNS에 `ntfy` A 레코드를 추가한다. `dig +short ntfy.kkh-hub.tech A` 결과가 [VPS 공인 IP](../environments/hostinger-vps.md)와 같은지 확인한다. 전체 배포가 운영 SOPS의 `CHALLENGE_DOMAINS`를 읽고 Certbot으로 인증서를 확장한다. 잘못된 DNS는 인증서 발급을 막는다.
2. 두 저장소의 Repository variable `NTFY_URL`에는 `https://ntfy.kkh-hub.tech`를 넣는다. Repository secret `NTFY_TOKEN`에는 운영 SOPS에서 vps-infra는 `NTFY_INFRA_TOKEN`, vps-info는 `NTFY_INFO_TOKEN`을 각각 등록한다. 토큰을 로그나 URL에 넣지 않는다.
3. vps-infra 전체 배포 후 `/v1/health`, 대시보드 SSO, Mac의 `GET /api/topics`와 익명 구독 거부를 점검한다. Actions 배포 알림과 Grafana 테스트 알림이 서로 다른 토픽에 도착하는지 확인한다.
4. Mac에서는 읽기 전용 토큰으로 `GET /vps-deploy,vps-alerts,vps-info-ci,vps-info-deploy,vps-codex-reset/json`에 연결한다. 재접속 시 토픽별 `?poll=1&since=<마지막 ID>`로 누락분을 조회한다. 같은 초에 발생한 메시지는 재조회될 수 있으므로 ID 중복을 제거한다.
5. 토큰 교체 시 운영 SOPS와 해당 소비자의 값을 함께 갱신한다. ntfy에 새 토큰을 반영하려면 전체 배포가 필요하다.

vps-infra의 토픽과 ACL을 먼저 배포한 뒤 [vps-info](vps-info.md)의 workflow를 전환한다. 같은 레포의 PR에서는 `vps-info-ci`, main과 수동 재배포에서는 `vps-info-deploy`에 최종 결과 한 건과 Actions 링크가 오는지 확인한다. 기존 Mac 사용자는 새로고침 후 설정에서 새 토픽을 선택한다.
