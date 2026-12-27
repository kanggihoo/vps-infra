"""격리된 Loki에서 대시보드가 사용하는 LogQL과 실제 로그 형식의 호환성을 검사한다."""
import json
from pathlib import Path
import subprocess
import time
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen

import yaml

ROOT = Path(__file__).resolve().parents[1] / "observability"
LOGS = "Observability/container-logs"
INFO = "Observability/vps-info"


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


def query(base, dashboard, panel_id, search="", *, target=0, project="vps-info", view="Focused"):
    panels = json.loads((ROOT / "grafana/dashboards" / (dashboard + ".json")).read_text())["panels"]
    query = next(p for p in panels if p["id"] == panel_id)["targets"][target]["expr"]
    # Grafana의 textbox는 단일 문자열이다. percentencode는 따옴표·역슬래시도 인코딩한다.
    query = query.replace("${search:percentencode}", quote(search, safe=""))
    for key, value in {"project": project, "container": ".+", "service": ".+",
                       "view": view, "level": "All", "__auto": "1m", "__interval": "1m",
                       "label_name": "container", "label_value": "vps-nginx",
                       "job": ".*", "instance": ".*", "cluster": ".*"}.items():
        query = query.replace("$" + key, value)
    params = urlencode({"query": query, "since": "2m", "step": 5})
    try:
        with urlopen(base + "/loki/api/v1/query_range?" + params, timeout=10) as response:
            return json.load(response)["data"]["result"]
    except HTTPError as error:
        raise AssertionError(error.read().decode()) from error


def check(base):
    now = time.time_ns() - 10_000_000_000
    request = dict(level="info", event="api.request", msg="request completed", method="GET", route="/api/test")
    lines = [
        dict(request, statusCode=200), dict(request, statusCode=502, trace_id="a"*32),
        dict(request, statusCode=404, level="warn"), dict(request, statusCode=503, level="fatal"),
        "SyntaxError: unexpected identifier", "Error [ERR_MODULE_NOT_FOUND]: missing module",
        dict(level="error", event="feed.fetch", outcome="failed", msg="failed", feedId="test",
             durationMs=12, err=dict(type="TimeoutError", message="read timeout")),
        dict(level="error", event="entry.prefetch", outcome="failed", msg="failed", entryId=1,
             durationMs=15, reason="upstream-status"),
        dict(level="warn", msg="LLM", error="limit reached"),
        dict(level="info", msg=r"a\b"),
    ]
    values = [[str(now+i), line if isinstance(line, str) else json.dumps(line, separators=(",", ":"))]
              for i, line in enumerate(lines)]
    labels = dict(compose_project="vps-info", compose_service="app", container="vps-info-app-1")
    streams = [{"stream": labels, "values": values}]

    def add(container, project, lines):
        tags = dict(container=container, compose_project=project, compose_service=container.removeprefix("vps-"))
        streams.append({"stream": tags, "values": [[str(now+i), line] for i, line in enumerate(lines)]})

    add("vps-collector", "vps-info", [
        json.dumps(line, separators=(",", ":")) for line in [
            dict(event="notification.delivery", outcome="failed", topic="test", reason="HTTP 403", statusCode=403, durationMs=50),
            dict(event="notification.queue", pending=2, overdueSeconds=601),
        ]
    ])
    add("vps-nginx", "vps-infra", [
        json.dumps(dict(status=status, request_uri=uri, request_time=elapsed, server_name="example.test"))
        for status, uri, elapsed in [("101", "/api/live/ws", "3800"), ("200", "/api/stream", "7200"),
                                     ("200", "/api/test", "0.25")]
    ])
    add("vps-loki", "vps-observability", [
        'level=error component=querier msg="error notifying scheduler about finished query" err=EOF',
        'level=error message="closing iterator" error="context canceled"',
        'level=error component=querier msg="error notifying scheduler about finished query" err="storage failure"',
    ])
    add("vps-prometheus", "vps-observability", [
        'level=ERROR msg="error writing response" component=web url=/query_range err="write tcp: write: broken pipe"',
        'level=ERROR msg="error writing response" component=web url=/write err="write tcp: write: broken pipe"',
    ])
    add("vps-tinyauth", "vps-infra", [
        json.dumps(dict(level="info", message="Request", method="GET", path="/api/auth/nginx", status=200))
    ])
    body = json.dumps({"streams": streams}).encode()
    with urlopen(Request(base + "/loki/api/v1/push", body, {"Content-Type": "application/json"}), timeout=5):
        pass

    for name, panel in [(LOGS, 3), ("Infra/docker-cadvisor", 10)]:
        focused = query(base, name, panel, project="vps-observability")
        rows = [line for row in focused for _, line in row["values"]]
        assert len(rows) == 2 and any("storage failure" in line for line in rows), rows
    raw = query(base, LOGS, 3, project="vps-observability", view="Raw")
    assert sum(len(row["values"]) for row in raw) == 5, raw
    auth = query(base, LOGS, 3, project="vps-infra")
    assert any(row["stream"]["detected_level"] == "info" and "GET /api/auth/nginx" in str(row)
               for row in auth), auth

    for target in (0, 1):
        latency = query(base, "Infra/nginx-logs", 16, target=target)
        assert len(latency) == 1 and latency[0]["metric"]["host"] == "example.test", latency
        assert {float(v) for _, v in latency[0]["values"]} == {0.25}, latency

    for name, panel in [(LOGS, 3), ("Infra/docker-cadvisor", 10), (INFO, 11)]:
        results = query(base, name, panel)
        rows = {line: row["stream"] for row in results for _, line in row["values"]}
        text = "\n".join(rows)
        for expected in ["502", "GET /api/test", "SyntaxError", "ERR_MODULE_NOT_FOUND",
                         "TimeoutError", "read timeout", "upstream-status"]:
            assert expected in text, (name, expected, rows)
        assert "200" not in text, rows
        assert any("502" in line and tags.get("trace_id") == "a"*32 and tags["detected_level"] == "error"
                   for line, tags in rows.items()), rows
        assert any("503" in line and tags["detected_level"] == "fatal" for line, tags in rows.items()), rows
        if name == INFO:
            assert "limit reached" in text
            assert any("404" in line and tags["detected_level"] == "warn" for line, tags in rows.items())
    for panel in (9, 10):
        for target, maximum in [(0, 0), (1, 1)]:
            results = query(base, INFO, panel, target=target)
            assert len(results) == 1, results
            assert max(float(v) for _, v in results[0]["values"]) == maximum, results
    for panel, expected in [(17, 1), (18, 50), (19, 2), (20, 601), (21, 1), (22, 1)]:
        results = query(base, INFO, panel)
        assert len(results) == 1 and max(float(v) for _, v in results[0]["values"]) == expected, (panel, results)
    attempts = str(query(base, INFO, 13))
    assert "Entry" in attempts
    assert "read timeout" in attempts and "upstream-status" in attempts
    for search, count in [('"event":"api.request"', 3), (r"a\\b", 1), ("missing-search", 0)]:
        results = query(base, LOGS, 3, search)
        assert sum(len(row["values"]) for row in results) == count, results
        volume = query(base, LOGS, 1, search)
        assert len(volume) == count, volume


def check_alerts(base):
    config = yaml.safe_load((ROOT / 'grafana/provisioning/alerting/alerting.yaml').read_text())
    expr = {r['uid']: r['data'][0]['model']['expr'] for group in config['groups'] for r in group['rules']}
    # 대시보드 테스트와 겹치지 않도록 4분 전 로그를 넣고 그 직후 시점을 평가한다.
    at = int(time.time()) - 240
    timestamp = (at - 1) * 1_000_000_000

    def read(uid):
        with urlopen(
            base + '/loki/api/v1/query?' + urlencode(dict(query=expr[uid], time=at)), timeout=10
        ) as res:
            return [(row['metric'], float(row['value'][1])) for row in json.load(res)['data']['result']]

    def send(name, logs):
        nonlocal timestamp
        labels = {
            'compose_project': 'vps-infra' if name == 'vps-nginx' else 'vps-info',
            'compose_service': name,
            'container': name if name == 'vps-nginx' else 'vps-info-' + name + '-1',
        }
        now = timestamp
        timestamp += len(logs)
        rows = [[str(now + i), json.dumps(m, separators=(',', ':'))] for i, m in enumerate(logs)]
        body = json.dumps({'streams': [{'stream': labels, 'values': rows}]}).encode()
        with urlopen(
            Request(base + '/loki/api/v1/push', body, {'Content-Type': 'application/json'}), timeout=5
        ):
            pass

    assert read('info-collector-idle') == [({}, 0)]
    api = dict(event='api.request', durationMs=2500)
    send('app', [dict(api, statusCode=500)] * 5 + [dict(api, statusCode=200)] * 14)
    assert read('info-api-latency') == []
    send('app', [dict(api, statusCode=200)])
    feed = dict(event='feed.fetch', outcome='failed', consecutiveFailures=3)
    entry = dict(event='entry.prefetch', outcome='failed')
    send(
        'collector',
        [
            dict(feed, feedId='one'),
            dict(feed, feedId='two'),
            dict(feed, feedId='three', consecutiveFailures=2),
        ]
        + [entry] * 6
        + [dict(entry, outcome='success')] * 3,
    )
    assert read('info-entry-failures') == []
    send(
        'collector',
        [dict(event='feed.fetch', feedId='two', outcome='success'), dict(entry, outcome='success')],
    )
    send(
        'vps-nginx',
        [dict(server_name='info.local', status=s) for s in ['502', '504', '502', '502', '504', '500']]
        + [dict(server_name='other.local', status='502')],
    )
    alert = dict(event="notification.delivery", topic="vps-codex-reset", outcome="failed")
    send("collector", [
        dict(alert, outcome="pending", reason="HTTP 503"), dict(alert, reason="HTTP 503"),
        dict(alert, reason="HTTP 403"), dict(event="notification.queue", pending=1, overdueSeconds=601),
        dict(event="notification.worker", outcome="failed"),
    ])
    assert read("info-notification-auth") == [({"topic": alert["topic"], "reason": "HTTP 403"}, 1)]
    assert read("info-notification-failure") == [({"topic": alert["topic"], "reason": "HTTP 503"}, 1)]
    assert read("info-notification-worker") == [({}, 1)]
    assert read("info-notification-late") == [({}, 601)]
    send("collector", [dict(event="notification.queue", pending=0, overdueSeconds=0)])
    assert read("info-notification-late") == [({}, 0)]
    assert read('info-api-errors') == [({}, 5)]
    assert read('info-api-latency') == [({}, 2500)]
    assert read('info-collector-idle') == [({}, 4)]
    assert read('info-entry-failures') == [({}, 60)]
    assert {m['feed']: v for m, v in read('info-feed-failures')} == {'one': 3, 'two': 0, 'three': 2}
    assert {m['host']: v for m, v in read('nginx-gateway-errors')} == {'info.local': 5, 'other.local': 1}


if __name__ == "__main__":
    image = next(s.split("image: ")[1] for s in (ROOT / "compose.yml").read_text().splitlines()
                 if "image: grafana/loki:" in s)
    container = docker("run", "-d", "--rm", "-p", "127.0.0.1::3100",
                       "-v", f"{ROOT}/loki/config.yaml:/etc/loki/check.yaml:ro",
                       image, "-config.file=/etc/loki/check.yaml")
    try:
        base = "http://" + docker("port", container, "3100")
        for _ in range(60):
            try:
                with urlopen(base + "/ready", timeout=2):
                    break
            except (URLError, ConnectionError, TimeoutError):
                time.sleep(1)
        else:
            raise RuntimeError("Loki did not become ready")
        check_alerts(base)
        check(base)
        print("Loki log panel checks passed")
    finally:
        docker("rm", "-f", container)
