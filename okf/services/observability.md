---
type: Service
title: 관측 스택 (Grafana·Prometheus·Loki·Tempo·Alloy)
description: VPS의 메트릭·로그·트레이스를 Alloy 하나로 모아 Grafana에서 조회하고 ntfy로 알린다.
tags: [observability, grafana, prometheus, loki, tempo, alloy, monitoring]
generated:
  by: agent:codex
  at: 2026-12-25T22:51:10+09:00
---

# 개요

`observability/compose.yml`이 띄우는 별도 Compose project(`vps-observability`)다. 결정과 근거는
[ADR 0016](../../docs/adr/0016-self-hosted-observability.md), 트레이스 규칙은 [ADR 0017](../../docs/adr/0017-nginx-starts-traces.md)에 있다.
외부에는 `grafana.kkh-hub.tech`만 노출하고 Tinyauth로 로그인한다.

```txt
nginx(gRPC), vps-info app·collector(HTTP) → Alloy → Tempo (트레이스, 72시간)
모든 컨테이너 stdout·stderr → Docker API → Alloy → Loki (로그, 7일)
호스트, 컨테이너, HTTP probe            → Alloy → Prometheus (메트릭, 15일/5GB)

Grafana → Tempo, Loki, Prometheus 조회
Grafana → ntfy 알림
```

# 구성 파일

| 경로 | 내용 | 반영 |
|------|------|------|
| `observability/docker-state/collect.py` | Docker 상태와 최근 검사 결과를 Alloy에 전달 | 재배포(checksum으로 재생성) |
| `observability/alloy/config.alloy` | 수집 대상과 경로, cAdvisor 허용 목록, probe 대상 | 재배포(checksum으로 재생성) |
| `observability/prometheus/prometheus.yml` | 보존 기간·크기 | 재배포 |
| `observability/loki/config.yaml` | 보존, 캐시 크기 | 재배포 |
| `observability/tempo/tempo.yaml` | 보존 (Tempo 3.x 키) | 재배포 |
| `observability/grafana/provisioning/` | 데이터소스(UID 고정), 대시보드 provider, 알림 | 재배포 |
| `observability/grafana/dashboards/<폴더>/*.json` | 대시보드. 하위 폴더 이름이 Grafana 폴더 | git pull 후 30초 안에 자동 반영 |

admin 계정(`GRAFANA_ADMIN_USER`, `GRAFANA_ADMIN_PASSWORD`)과 [ntfy](ntfy.md) 발행 토큰(`NTFY_GRAFANA_TOKEN`)은
`secrets/env.<환경>.sops.env`에 있다. 사람은 이 계정으로 로그인하지 않는다. Grafana는 Auth Proxy로 동작하고
(`GF_AUTH_PROXY_ENABLED`), nginx가 Tinyauth 로그인 결과를 `Remote-User`로 넘긴다. 처음 보는 사용자는 Admin으로
자동 가입되며, 로그인 폼과 Basic Auth API는 꺼져 있다([ADR 0022](../../docs/adr/0022-tinyauth-sso.md)).
같은 사람이라도 로컬 계정(아이디)과 Google 계정(이메일)으로 들어오면 Grafana 사용자가 따로 생긴다.
Grafana 생존 확인은 공개 이름 대신 `http://grafana:3000/api/health`를 vps_proxy 안에서 본다.

# 조회

자체 개발 서비스의 공통 규격은 `docs/conventions/logging.md`에 있다. Portal은 아직 Go 기본 로거를 쓰고
vps-info의 app, collector, migrate, llm은 Pino JSON을 쓴다. notification과 docker-state도 같은 필드로 JSON 로그를 남긴다. Tinyauth는 `TINYAUTH_LOG_JSON=true`로 JSON의 `level`을 기록한다. nginx access log와 다른 외부 서비스는 각자의 형식을 유지한다.

로그는 Grafana Explore의 LogQL로 본다. `docker logs`는 관측 스택 자체가 죽었을 때만 쓴다.

```logql
{container="vps-nginx"} | json | status >= 500
{compose_project="vps-info"} | detected_level="error"
```

- 로그 레벨은 로그를 만드는 쪽이 쓴다. nginx는 access log에 HTTP 상태로 정한 `level`(5xx error, 4xx warn,
  나머지 info)을 쓰고, vps-info 서버는 pino 레벨을 이름(`"level":"info"`)으로 쓴다(vps-info
  `docs/conventions/logging.md`). Alloy는 로그 내용을 바꾸지 않는다. 레벨이 없는 텍스트 로그는 unknown으로 표시한다.
- nginx와 vps-info의 로그에서 `trace_id`로 Tempo 트레이스를 연다.
- 배포 로그는 여기 없다. 각 레포의 GitHub Actions run에서 본다([배포](/services/deploy.md)).
  Jenkins OTel trace·메트릭·빌드 로그는 [ADR 0021](../../docs/adr/0021-remove-jenkins.md)로 끊겼다.

| 대시보드 | 출처와 용도 |
|---|---|
| `Infra/Node Exporter Full` | grafana.com 1860 rev 45. VPS 전체 리소스와 디스크 I/O |
| `Infra/Docker monitoring` | 15798 rev 16에서 출발해 기존 UID를 유지하고 패널을 교체했다. 프로젝트·컨테이너별 상태와 최근 오류, CPU·메모리·송수신량 |
| `Infra/NGINX Logs` | grafana/jsonnet-libs nginx-mixin(12559 기반). nginx 요청과 응답 통계. 호스트별 p95와 최댓값에서 WebSocket(101)과 알림 SSE(`/api/stream`)를 제외한다 |
| `Observability/Container logs` | Loki에서 프로젝트·서비스·컨테이너별 로그와 오류 추이를 조회한다. `Level`로 심각도를 선택하고 `Search`로 원문을 검색한다. |
| `Observability/VPS Info` | [VPS Info](https://grafana.kkh-hub.tech/d/vps-info/vps-info)에서 API 응답과 수집 결과, 오류, 요청별 Trace를 확인한다. |

Docker monitoring에서 컨테이너 이름을 누르면 선택한 시간의 로그를 연다. 실행 상태와 Docker healthcheck 결과는 별개다.
`Not set`은 검사 자체가 없는 경우다. 마지막 검사는 검사 종료 시각이며, 가동 시간은 마지막 시작 이후 경과 시간이다.
표의 재시작 횟수는 현재 컨테이너의 Docker `RestartCount`다. 컨테이너를 교체하면 새로 센다.
CPU는 표에서 코어 한 개, 상단에서 호스트 전체를 100%로 본다. 네트워크 수치는 내부 통신도 포함한다.

`Focused`는 관측 스택의 info 로그, 앱의 일반 요청 시작·완료 메시지(5xx 제외), 반복되는 probe와 조회 취소 등을 기본 화면에서 숨긴다.
`Raw`를 선택하면 같은 검색 조건으로 원문을 본다. 두 대시보드 모두 JSON의 `level`을 우선한다.
기존 텍스트 로그에는 줄 시작의 비정상 종료 문구와 Loki의 `detected_level`을 사용한다. 분류할 수 없으면 `Other`로 표시한다.
`Errors and crashes`에는 Error와 Fatal을 함께 표시한다. `Focused`는 `msg` 옆에 식별자, 소요 시간, 예외 유형과 메시지를 보여 준다.
검색어에 포함된 따옴표와 역슬래시를 그대로 찾을 수 있도록 Grafana가 검색어를 URL 인코딩하고 Loki가 복원해 원문과 비교한다.
행을 펼치면 `event_time`에서 앱이 남긴 `time`을 확인할 수 있다. 목록의 시간축은 Loki에 저장된 시각을 따른다.
Grafana가 기록한 쿼리에 `error`라는 단어가 있어도 로그 레벨이 info면 오류로 세지 않는다.
Tempo 3.1에서 BackendScheduler가 작업을 기다리다 `NotFound desc = no jobs found`를 반환한 경우는 기본 화면에서 제외한다.
Loki querier가 완료된 쿼리를 알리다 받은 EOF, iterator 종료 시의 context canceled, Prometheus가 `/query_range` 응답을 쓰다가 받은 broken pipe도 기본 화면에서 숨긴다.
저장소 장애와 다른 scheduler 오류는 계속 표시한다. 전체 로그가 필요하면 Container logs에서 Raw를 선택한다.

nginx 로그에서 행을 펼쳐 `View trace`를 누른다. Tempo에서 nginx span을 펼치고 `Logs for this trace`를 누르면
같은 trace ID의 원본 로그를 찾는다. nginx의 `service.name`은 Loki의 `compose_service`와 같다.
`service_name`은 컨테이너 이름인 `vps-nginx`라 일치하지 않는다. 외부 감시와 blackbox probe 요청은 trace를 내보내지 않는다.
Alloy 교체 후 로그만 보이면 nginx의 OTel 전송 오류를 확인한다. 배포 스크립트는 Alloy 컨테이너가 바뀌면
실행 중인 nginx에서 설정 검사 후 reload해 새 주소를 반영한다.

# VPS Info

- `API health`는 Prometheus의 최신 내부 `/api/health` 결과다. DB 연결도 검사한다. `Collector`는 Docker의 실행 상태만 보여 준다. `Unknown`이면 해당 시계열이 없다. 실제 진행은 `Feed runs`와 `Entry prefetches`에서 확인한다.
- `Status history`는 구간에 실패가 한 번이라도 있으면 빨간색으로 표시한다. `Availability`는 조회 기간에 관측한 값 중 성공 비율이다. 수집이 끊긴 구간은 비워 두고 비율 계산에서 제외한다. Collector는 프로세스가 실행 중이던 비율이다.
- Loki에서 `compose_project="vps-info"`의 JSON 로그를 집계한다. `api.request`의 상태 코드와 구간별 p95 응답 시간, `feed.fetch`와 `entry.prefetch`의 성공·실패 횟수를 구분한다. 상단 횟수는 선택한 기간의 합계다. 재시도는 한 번 더 세고, 새 Entry 수는 Feed 성공 로그의 `inserted`를 합한다.
- `Errors and warnings`에서 HTTP 응답 코드와 수집 실패 사유, 예외 이름과 메시지를 확인한다. JSON으로 기록되기 전의 Node.js 오류도 원문으로 표시한다. `Recent collection attempts`에서도 실패 원인을 볼 수 있다.
- 오류 횟수는 현재 미해결 건수와 다르다. 이벤트가 없는 구간에는 Feed와 Entry의 성공·실패 건수를 각각 0으로 표시한다. 로그 수집이 중단돼도 0으로 보일 수 있다. API 응답 시간은 측정값이 없으면 비워 둔다. 배포 전 구간에는 세 이벤트가 없다. 실패 후 복구 여부는 최근 수집 결과에서 확인한다.
- 최근 요청 또는 수집 로그를 펼쳐 `View trace`를 누르거나 `Recent traces`의 Trace ID를 연다. Tempo에서 `resource.service.namespace = "vps-info"`로 검색한다. 앱 요청은 nginx → app → PostgreSQL, 독립 수집은 collector → HTTP·PostgreSQL 순서로 본다. 내부 직접 호출에는 nginx가 없다. DB 연결 대기와 쿼리 시간을 구분하며 외부 HTTP 시간은 응답 헤더 수신까지다.
- app과 collector는 `vps_proxy`에서 `http://alloy:4318/v1/traces`로 전송한다. 로그에 ID가 있어도 72시간이 지나면 Tempo에서 찾을 수 없다. 방금 발생한 작업은 전송과 검색 반영에 몇 초가 걸린다.

## Feed 알림 발송

VPS Info 패널 17~22는 collector의 `notification.delivery`, `notification.queue` 로그로 요청 결과, 응답 p95, 미처리 건수, 기한 초과 시간, HTTP 상태와 최종 실패 원인을 표시한다.
`accepted`는 ntfy 접수, `pending`은 재시도 예정이다. 유휴 상태에서는 마지막 0건 이후 대기열 로그를 생략한다. 빈 구간은 collector 상태와 함께 확인한다.
최종 실패 경보가 조회 구간을 벗어나 해제돼도 실패했던 알림이 재발송되지는 않는다. 관리 화면의 알림 발송 탭에서 원인과 시도 내역을 확인하고 기한 내에 재발송한다.
권한 오류는 양쪽 SOPS의 수집기 토큰 일치 여부와 토픽 ACL을 점검한다. 장애 경보 수신 경로는 기존 Grafana 계정과 `vps-alerts` 토픽이다.

# Docker 상태 수집

`docker-state`는 15초 간격으로 Docker API에서 목록과 inspect 결과를 읽고 공유 볼륨의 `docker.prom`을 원자적으로 교체한다.
Alloy의 textfile collector가 15초마다 이 파일을 읽는다. `vps_docker_*`에는 이름·Compose 프로젝트·서비스와 숫자만 담는다.
환경변수와 검사 출력은 저장하지 않는다. 재시작 대기 중인 컨테이너도 검사하며, 종료한 일회성 작업은 제외한다.
Compose 라벨이 없는 컨테이너는 메트릭과 로그 양쪽에서 프로젝트와 서비스 이름을 `standalone`으로 표시한다.
Docker socket은 읽기 전용으로 마운트해도 호스트 제어 권한이 있다. 이 프로세스는 네트워크 없이 실행하며 외부 요청을 받지 않는다.

VPS의 리소스는 cAdvisor의 `name`으로 묶는다. OrbStack에서 컨테이너별 cgroup을 볼 수 없으면
`DOCKER_STATE_STATS=1`로 기동해 Docker stats를 추가 수집한다. 없는 시계열만 보완하므로 같은 값을 이중 합산하지 않는다.
컨테이너별 Disk I/O 수집은 계속 꺼 둔다.

같은 이름의 컨테이너가 여러 개 조회되면 최근 90초 안에 cAdvisor가 마지막으로 확인한 인스턴스를 고른다.
`Memory usage vs. limit`은 working set을 Docker의 `HostConfig.Memory` 값(`vps_docker_memory_limit_bytes`)으로 나눈 비율이다. 한도가 없는 컨테이너는 0으로 기록하고 비율 계산에서 제외한다.
`Host OOM kills over 5 minutes`는 커널 카운터 증가량의 추정치다. 컨테이너가 바로 재시작해 Docker에서 OOM 기록이 사라져도 확인할 수 있다. 어느 프로세스가 종료됐는지는 같은 시각의 Docker 이벤트와 커널 로그를 대조한다.

Docker monitoring 하단의 HTTP probe 이력과 가용률은 전체 VPS를 대상으로 한다. 프로젝트·컨테이너 필터는 적용하지 않는다.
Alloy가 Prometheus(`/-/ready`), Loki·Tempo(`/ready`), Alloy 자체(`/-/healthy`)를 30초마다 확인한다. Docker 자체 검사와 독립적이므로 표의 Health에는 계속 `Not set`이 표시될 수 있다.
Alloy 자체가 멈추면 probe 결과도 끊긴다. 이때는 Docker metrics stale과 HTTP probe failed의 데이터 누락 알림을 확인한다.

# 수집 규칙 바꾸기

Alloy의 수집 경로와 로그 가공은 `observability/alloy/config.alloy` 한 파일에 있다. 컴포넌트를 선으로 잇는
구조이고(`forward_to`), 로그는 `loki.source.docker` → (가공) → `loki.write` 순서로 흐른다.

- **원칙: 로그 형식은 로그를 만드는 쪽에서 고친다.** 레벨, 필드 이름, 비밀값 제거는 앱 코드나 nginx 설정에서 한다.
  Alloy에서 고치면 인프라가 각 앱의 형식을 알아야 하고, `docker logs`로 볼 때는 고쳐지지 않는다.
- **Alloy에서 가공하는 경우:** 소스를 바꿀 수 없는 서드파티 로그만 다룬다. 시끄러운 로그 버리기, 새어 나온 비밀값 가리기 등이다.
  `loki.source.docker`와 `loki.write` 사이에 `loki.process`를 넣고 `stage.*`로 처리한다.
  - `stage.match`: 대상 고르기. selector에는 라벨만 쓴다. 라인 필터의 백틱 문자열은 파서가 받지 않는다.
  - `stage.regex`, `stage.json`: 값 뽑기
  - `stage.template`: 값 만들기. 없는 키를 `eq`로 비교하지 말고 `{{ with .x }}`로 감싼다.
  - `stage.structured_metadata`, `stage.labels`: 붙이기. 라벨은 stream 수를 늘리므로 값 종류가 적을 때만 쓴다.
  - `stage.drop`: 버리기
- **검증 순서:**
  1. `docker run --rm -v "$PWD/observability/alloy:/a:ro" grafana/alloy:<버전> fmt /a/config.alloy`로 문법을 본다.
  2. 로컬에서 `./scripts/deploy.sh observability`로 띄운다. 설정 평가 오류로 Alloy가 재시작을 반복하면 배포가 실패한다.
  3. 시험 로그를 내는 컨테이너를 몇 초 이상 띄워(너무 빨리 끝나면 수집 전에 사라진다) Loki 결과를 확인한다.
- 파일이 커지면 디렉터리로 나눌 수 있다. Alloy는 디렉터리를 주면 그 안의 `*.alloy`를 모두 읽는다.

# 알림

| 규칙 | 조건 |
|------|------|
| High disk usage | `/` 사용률 85% 초과 5분 지속 |
| Low available memory | 가용 메모리 500MiB 미만 2분 지속 |
| HTTP probe failed | `probe_success` 0, 2분 지속. health, portal, auth, ntfy, notification, grafana, vps-info, prometheus, loki, tempo, alloy를 검사한다. 90초 이상 지난 결과는 제외한다 |
| Container restart loop | 최근 15분간 자동 재시작 3회 이상. 새 컨테이너는 첫 관측 전에 발생한 횟수도 포함 |
| Container unhealthy | 실행 중인 컨테이너가 2분 연속 unhealthy |
| Container stopped | 정지, 일시정지 또는 생성 후 시작하지 못한 상태가 2분간 지속. 최근 60초 안에 상태 파일과 해당 컨테이너의 측정값이 모두 갱신된 경우만 판정한다 |
| Container memory near limit | 실행 중인 컨테이너의 working set이 메모리 한도의 85%를 초과한 상태로 2분 지속 |
| Host OOM kill | 최근 5분간 커널의 `node_vmstat_oom_kill` 증가 |
| Container out of memory | cAdvisor OOM 이벤트가 최근 5분간 증가하거나 Docker가 OOM 종료로 표시 |
| Docker metrics stale | 마지막 파일 갱신이 90초보다 오래된 상태가 1분 지속되거나 결과 없음 |
| VPS Info API 5xx | 최근 5분간 HTTP 5xx 응답 5건 이상 |
| VPS Info API latency | 10분간 요청 20건 이상이고 p95가 2초를 초과한 상태로 5분 지속 |
| VPS Info repeated Feed failures | 최근 2시간 안에 실행된 Feed별 마지막 결과에서 연속 실패 3회 이상 |
| VPS Info Collector inactive | 최근 2시간 동안 Collector의 Feed 수집 완료 로그가 없는 상태로 5분 지속 |
| VPS Info notification failed | 최근 10분간 최종 실패가 한 건 이상이다. 토픽과 오류별로 묶고 인증·권한 오류는 따로 보낸다 |
| VPS Info notification access denied | 최근 10분간 ntfy HTTP 401 또는 403 최종 실패가 한 건 이상이다 |
| VPS Info notification overdue | 대기열의 가장 오래된 요청 기한 또는 선점 만료 시각에서 600초가 넘었다. 최근 2분 내 마지막 값을 사용한다 |
| VPS Info notification worker failed | 최근 10분간 알림 대기열 처리 자체가 한 번 이상 실패했다 |
| VPS Info Entry prefetch failures | 최근 1시간 동안 원문 미리 수집 10건 이상, 실패율 50% 초과 |
| NGINX gateway errors | 호스트별로 최근 5분간 502와 504 응답이 합계 5건 이상 |

[Alert rules](https://grafana.kkh-hub.tech/alerting/list)에서 1분마다 평가하는 규칙을 확인한다. 알림을 누르면 해당 시점의 패널이 열린다. `Alerts` 폴더에 별도 대시보드를 두지 않는다.
Jenkins를 제거하기 전에 등록된 `jenkins-queue-stuck`은 `deleteRules`로 삭제한다. 설정 파일에서 규칙을 지우기만 하면 DB에는 남는다.

앱과 NGINX 경보는 Loki 로그를 집계한다. Feed 수집이 성공하면 해당 Feed의 연속 실패는 0으로 본다. 마지막 시도 후 2시간이 지나도 집계에서 빠진다.
Collector는 Feed 수집 성공과 실패를 모두 활동으로 센다. 수동 API 요청은 제외한다. 전체 Feed를 일시정지했거나 로그 전송이 끊겨도 활동이 없다고 감지할 수 있다. Docker 실행 상태와 관리 화면의 다음 수집 시각을 함께 확인한다.

VPS 전체 다운은 외부 UptimeRobot이 `health.kkh-hub.tech`를 5분마다 확인한다(레포 밖 설정).

# 주의

- 컨테이너는 VPS 공개 IP로 hairpin하지 못한다. 공개 이름은 nginx의 `vps_proxy` alias로 해석되므로
  probe 대상 서브도메인을 늘리면 루트 `compose.yml`의 nginx alias에도 추가한다.
- 로컬 Docker(OrbStack) VM은 파일시스템 마운트포인트가 VPS와 달라 루트 디스크 알림에 NoData가 나올 수 있다.
- Alloy는 privileged이고 `docker.sock`을 가진다. 호스트 root에 준하는 권한이다.
- Prometheus·Loki·Tempo는 `vps_observability` 네트워크에만 있어 다른 앱 컨테이너가 직접 닿지 않는다.

# 관련 개념

- [관측 스택을 VPS에 셀프호스팅하고 Alloy 하나로 수집한다](../../docs/adr/0016-self-hosted-observability.md)
- [외부 요청의 trace는 nginx가 시작한다](../../docs/adr/0017-nginx-starts-traces.md)
- [nginx 리버스 프록시](/services/nginx.md)
- [배포](/services/deploy.md)
- [Jenkins를 VPS에서 걷어낸다](../../docs/adr/0021-remove-jenkins.md)
