# Application logging

VPS에 배포하는 자체 개발 서비스의 공통 로그 형식이다. 각 서비스는 사용하는 언어에 맞는 로거를 선택한다.
nginx access log와 외부 제품의 로그는 기존 형식을 유지한다.

## 필수 필드

이벤트 하나를 JSON 한 줄로 stdout에 쓴다. 경고와 오류는 stderr로 출력할 수 있다.

| 필드 | 형식 | 의미 |
|---|---|---|
| `level` | 문자열 | `trace`, `debug`, `info`, `warn`, `error`, `fatal` |
| `time` | 정수 | 이벤트가 발생한 시각을 Unix epoch 밀리초로 표시 |
| `msg` | 문자열 | 같은 이벤트에 공통으로 쓰는 짧은 설명 |

```json
{"level":"error","time":1797391120373,"msg":"Feed 수집 실패","feedId":"geeknews","durationMs":1520,"err":{"type":"Error","message":"HTTP 503"}}
```

운영에서는 `info` 이상을 기본으로 한다. 정상 healthcheck와 처리할 일이 없는 주기적 확인은 생략한다.
대체 경로로 계속 처리할 수 있으면 `warn`, 요청이나 작업이 실패하면 `error`, 프로세스를 계속 실행할 수 없으면 `fatal`을 쓴다.

## 추가 필드

- 소요 시간은 `durationMs`에 숫자로 기록한다. 요청과 도메인 식별자는 `reqId`, `feedId`, `entryId`처럼 별도 필드로 둔다.
- 예외는 `err.type`과 `err.message`로 구분한다. 필요한 경우 `err.stack`도 같은 레코드에 넣는다. 같은 예외는 한 번만 기록한다.
- 활성 span이 있을 때만 `trace_id`, `span_id`를 붙인다. HTTP 요청은 [ADR 0017](../adr/0017-nginx-starts-traces.md)에 따라 nginx가 전달한 trace를 이어간다.
- Alloy가 `compose_project`, `compose_service`, `container` 라벨을 붙인다. 요청별로 달라지는 ID는 로그 본문에 둔다.

## 출력 전 확인

앱에서 API 키, 토큰, 비밀번호, 쿠키, 인증 헤더와 대화 내용을 제거한다. 외부 응답 본문 전체를 기록하지 않는다.
URL의 쿼리 문자열과 예외 메시지, stack에도 민감한 값이 포함될 수 있다.

이 문서는 신규 로그와 기존 로그 전환에 적용한다. 실제 수집과 이전 형식의 조회 방법은 [관측 스택](../../okf/services/observability.md)을 따른다.
