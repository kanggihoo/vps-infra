# vps-obs

Mac에서 Grafana의 경보와 Prometheus·Loki·Tempo를 조회한다. 평소에는 실행 중인 프로세스가 없다. 운영자는 Tailscale이 연결된 기기에서 CLI를 직접 실행하거나 `/vps-obs` Skill을 호출한다. Skill은 [my-skills](https://github.com/kanggihoo/my-skills)에서 관리한다.

## VPS 최초 설정

1. PR이 배포된 뒤 VPS에서 `curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:9081/api/prometheus/grafana/api/v1/rules`가 401인지 확인한다. [Compose](../../compose.yml)의 포트 매핑은 호스트 loopback 전용이다. 공인 IP로 이 포트에 접근할 수 없어야 한다. Docker 내부에서 nginx에 도달할 수 있는 컨테이너도 있어 Bearer 검증은 항상 필요하다.
2. tailnet에서 MagicDNS와 HTTPS를 확인한다. [HTTPS 인증서](https://tailscale.com/docs/how-to/set-up-https-certificates)를 발급하면 기기 도메인이 공개 인증서 투명성 로그에 남는다. Tailscale grants에서 운영자 기기만 VPS TCP 9443에 접근하도록 제한하고 다른 포괄 규칙이 허용하지 않는지 확인한다. 배포용 태그와 2222 포트 권한은 유지한다.
3. `tailscale serve status`로 9443이 사용 중이지 않은지 확인하고 VPS에서 다음 명령을 실행한다. [Serve](https://tailscale.com/docs/reference/tailscale-cli/serve)가 출력하는 HTTPS 주소를 사용한다. 인터넷에 공개하는 Funnel은 사용하지 않는다.

```sh
sudo tailscale serve --bg --https=9443 http://127.0.0.1:9081
```

4. 기존 Grafana 웹에서 Administration → Users and access → Service accounts로 이동한다. `vps-obs` 전용 Viewer를 만들고 기기별로 만료일이 있는 토큰을 발급한다. 이 토큰은 Grafana 조직 내 전체 데이터소스를 조회할 수 있으므로 운영자 개인용으로만 쓴다. [데이터소스 권한](https://grafana.com/docs/grafana/latest/administration/data-source-management/)과 대시보드 권한의 범위가 다르다.

## Mac 설치

Go 1.23 이상을 사용한다. 이 디렉터리에서 실행한다.

```sh
go test ./...
go build -o "$HOME/.local/bin/vps-obs" .
vps-obs --help
```

`~/.local/bin`을 PATH에 넣는다. `~/.config/vps-obs`를 0700으로 만들고 그 안의 `config.json`을 0600으로 저장한다. 토큰을 명령 인자, 저장소, Skill이나 대화에 넣지 않는다.

```json
{"url":"https://machine.tailnet.ts.net:9443","token":"REPLACE_WITH_VIEWER_TOKEN"}
```

환경변수 `VPS_OBS_URL`, `VPS_OBS_TOKEN`을 함께 설정하면 파일 대신 사용한다. 서로 다른 출처의 URL과 토큰을 합치지 않는다. 로컬 통합 테스트에서는 `http://127.0.0.1:9081`도 허용한다. 리다이렉트와 환경변수 HTTP proxy를 따라가지 않는다.

## 확인 및 조사

```sh
vps-obs alerts list --json
vps-obs metrics query 'probe_success' --json
vps-obs metrics query 'time() - max(vps_docker_collected_seconds)' --since 15m --json
vps-obs logs search --service nginx --status 5xx --limit 10 --json
vps-obs logs search --service app --project vps-info --level error --json
vps-obs traces search --service nginx --since 30m --limit 3 --json
vps-obs traces get "$trace_id" --json
```

- `--json`을 마지막에 붙이면 한 줄 JSON을 출력한다. 실패하면 stderr와 종료 코드 1을 돌려준다. 401은 토큰, 403은 Grafana 권한, 429는 요청량부터 확인한다. 요청이 실패하면 빈 결과로 해석하지 않는다.
- `alerts list`는 현재 평가 상태다. `health`, `paused`, `lastEvaluation`도 확인한다. 과거 장애를 보려면 검색과 메트릭에 같은 `--end 2026-12-25T23:15:00+09:00`을 지정한다. 검색은 기본 15분, 최대 2시간이며 기본 10건, 최대 50건이다. 메트릭은 기본 instant, `--since` 지정 시 30초 간격의 range다. `values`는 Unix 초와 값 문자열 쌍이다.
- Loki의 `--service`는 `compose_service`, Tempo는 `resource.service.name`이다. `--status`는 JSON의 status 또는 statusCode, `--level`은 Loki의 detected_level로 필터링한다. trace_id는 검색 결과의 32자리 소문자 hex `traceId`를 사용한다. 상세 span은 지연이 긴 순서로 본다.
- `items: []`는 조회 범위에서 반환된 항목이 없다는 뜻이다. `partial`은 경고·불완전한 평가·일부만 처리된 검색·결과 잘림 등을, `limitReached`는 개수 상한 도달을 나타낸다. 둘 중 하나가 참이면 전체 건수로 해석하지 않는다.
- 요청당 15초, 본문 2 MiB, 압축하지 않은 한 줄 JSON의 항목 합계 약 32 KiB로 제한한다. 로그 원문, 요청 인자, span 속성, alert 쿼리는 출력에서 제외한다. 필터링으로 서로 다른 시계열이 같은 라벨로 보일 수 있다. 외부 모델로 전달하기 전에 서비스 이름과 라벨도 확인한다.
- CLI의 시간 범위와 출력 제한은 사용 편의를 위한 것이다. PromQL 내부 범위, 같은 토큰으로 직접 보낸 HTTP 요청이나 원본 데이터 접근까지 제한하지 않는다. nginx는 허용 경로와 GET, 동시 요청 3개 및 초당 3건(순간 초과분 10건)을 검사한다. Grafana와 저장소에도 쿼리가 기록될 수 있으니 비밀값을 검색식에 넣지 않는다.

## 중단 및 복구

토큰 노출 시 Grafana에서 해당 토큰을 폐기한다. VPS에서 `sudo tailscale serve --https=9443 off`로 전용 진입점만 닫는다. 사람의 기존 SSO와 ntfy 경보는 유지된다. CLI 설정 파일도 삭제하거나 토큰을 교체한다. 재개 시 기존 토큰이 거부되고 새 토큰으로 조회되는지 확인한다. Grafana 자체가 다운되면 이 CLI로도 조회할 수 없다.
