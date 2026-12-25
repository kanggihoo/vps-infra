"""격리된 Loki에서 대시보드가 사용하는 LogQL과 실제 로그 형식의 호환성을 검사한다."""
import json
from pathlib import Path
import subprocess
import time
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1] / "observability"
LOGS = "Observability/container-logs"
INFO = "Observability/vps-info"


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


def query(base, dashboard, panel_id, search=""):
    panels = json.loads((ROOT / "grafana/dashboards" / (dashboard + ".json")).read_text())["panels"]
    query = next(p for p in panels if p["id"] == panel_id)["targets"][0]["expr"]
    # Grafana의 textbox는 단일 문자열이다. percentencode는 따옴표·역슬래시도 인코딩한다.
    query = query.replace("${search:percentencode}", quote(search, safe=""))
    for key, value in {"project": "vps-info", "container": ".+", "service": ".+",
                       "view": "Focused", "level": "All", "__auto": "1m"}.items():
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
    body = json.dumps({"streams": [{"stream": labels, "values": values}]}).encode()
    with urlopen(Request(base + "/loki/api/v1/push", body, {"Content-Type": "application/json"}), timeout=5):
        pass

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
    attempts = str(query(base, INFO, 13))
    assert "read timeout" in attempts and "upstream-status" in attempts
    for search, count in [('"event":"api.request"', 3), (r"a\\b", 1), ("missing-search", 0)]:
        results = query(base, LOGS, 3, search)
        assert sum(len(row["values"]) for row in results) == count, results
        volume = query(base, LOGS, 1, search)
        assert len(volume) == count, volume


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
        check(base)
        print("Loki log panel checks passed")
    finally:
        docker("rm", "-f", container)
