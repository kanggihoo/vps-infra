# vps-obs 검증 기록

2026-12-26 KST. CLI 사용법과 배포 후 점검은 [설치 가이드](../../../observability/cli/README.md)에 있다.

## 로컬 통합

- OrbStack의 격리 네트워크에서 nginx 1.31.9-alpine-otel, Grafana 13.2.3, Prometheus 3.15.0, Loki 3.7.8, Tempo 3.1.0을 실행했다. Grafana는 저장소의 데이터소스와 경보 provisioning을 사용하고 Auth Proxy를 켰다. 임시 Viewer service account를 만들었다.
- 테스트용 nginx 경로에서 가짜 Remote-User와 잘못된 Bearer를 함께 보낸 경보·메트릭 요청은 모두 401이었다. 실제 Viewer로 현재 규칙 16개와 Prometheus 자체 수집 결과를 instant와 range로 받았다.
- Loki에 502 예시와 임의의 query string을, Tempo에 같은 ID로 오류 span을 넣었다. 테스트에만 OTLP HTTP 수신을 추가했다. CLI에서 5xx 필터, error 필터, trace 검색과 상세 응답의 10ms 오류 span을 확인했다. 원문 URL과 span 이름은 출력에 없었다. 존재하지 않는 서비스를 검색하면 Tempo 3.1.0은 `traces: []`를 반환했다.
- `scripts/test-vps-obs.sh`는 별도의 임시 nginx upstream에서 헤더, 허용 경로, 메서드, query string을 검사한다. `scripts/test-nginx-templates.sh`는 HTTP와 TLS 렌더링을 검사한다. 기존 `scripts/test-routing.sh`는 임시 볼륨과 테스트용 ntfy 계정으로 SSO와 로그인 세션 유지를 확인했다.

## 실제 VPS 데이터

배포 전 검증에만 일회용 로컬 HTTP 중계기를 썼다. CLI가 만든 쿼리를 SSH로 기존 Prometheus, Loki, Tempo에 GET으로 전달했다. 운영 설정과 계정은 바꾸지 않았다. 응답은 메모리에서 처리하고 원문을 저장하지 않았다.

- `probe_success`의 시계열 11개가 초기 출력에서는 같은 라벨로 보였다. Alloy job의 슬래시를 보존한 뒤 11개를 구분했고 Docker 수집 지연도 range로 확인했다.
- nginx 최근 로그 3건과 Tempo 검색 3건, 검색된 ID의 상세 span을 조회했다. vps-info app의 10분 조회에서는 0건을 반환했다.
- 운영 nginx와 Grafana 토큰 및 Tailscale Serve를 함께 통과하는 검증은 배포 이후에 수행한다. 로컬 검증과 실제 저장소 쿼리 검증이 그 경로를 보장하지 않는다.

## 배포 후 Grafana 응답 확인

2026-12-26 KST. PR #27 배포 후 VPS loopback의 nginx에 임시 SSH 터널로 접속했다. Viewer로 경보 16개와 probe 11개, nginx 로그를 확인했다. 운영 Tempo 검색의 일부 trace ID는 앞자리 0을 생략한 31자리 hex였다. 원래 CLI는 그 행을 만났을 때 검색 전체를 형식 오류로 처리했다.

검색 결과의 유효한 hex ID를 32자리로 맞춘 뒤 같은 조회를 반복했다. 31자리였던 ID의 상세 span도 조회됐다. 빈 문자열, 0으로만 구성된 ID, 잘못된 문자, 32자리 초과는 계속 거부한다. nginx와 상세 조회 입력은 기존 32자리 규칙을 유지한다. `TestTempoSearchToLookup`이 검색에서 상세 조회로 넘어가는 경로를 검사한다.
