"""Grafana에 배포할 PromQL을 promtool에서 실제 시계열로 검증한다."""
import json
from pathlib import Path
import subprocess
import tempfile

import yaml

ROOT = Path(__file__).resolve().parents[1] / "observability"
config = yaml.safe_load((ROOT / "grafana/provisioning/alerting/alerting.yaml").read_text())
rules = {rule["uid"]: rule for group in config["groups"] for rule in group["rules"]}


# Grafana는 존재하지 않는 패널도 링크로 저장하므로 저장소의 실제 UID와 대조한다.
panels = {}
for path in (ROOT / "grafana/dashboards").glob("*/*.json"):
    dashboard = json.loads(path.read_text())
    panels[dashboard["uid"]] = {p["id"] for p in dashboard["panels"]}
for uid, rule in rules.items():
    info = rule["annotations"]
    assert int(info["__panelId__"]) in panels[info["__dashboardUid__"]], uid
assert {"orgId": 1, "uid": "jenkins-queue-stuck"} in config["deleteRules"]
assert "jenkins-queue-stuck" not in rules


def check(uid, expected):
    expr = rules[uid]["data"][0]["model"]["expr"]
    return {"expr": expr, "eval_time": "3m", "exp_samples": [
        {"labels": labels, "value": value} for labels, value in expected.items()
    ]}


# 15초 간격. 사라진 임시 이름은 마지막 값만 남고, 실제 기동 실패는 계속 관측된다.
series = {
    'vps_docker_collected_seconds': '0+15x12',
    'vps_docker_status{name="temporary"}': '4',
    'vps_docker_status{name="blocked"}': '4x12',
    'vps_docker_status{name="paused"}': '3x12',
    'vps_docker_status{name="exited"}': '0x12',
    'vps_docker_status{instance="docker",name="api"}': '1x12',
    'vps_docker_memory_limit_bytes{instance="docker",name="api"}': '100x12',
    'container_memory_working_set_bytes{id="old",name="api"}': '98x10',
    'container_last_seen{id="old",name="api"}': '0+15x10',
    'container_memory_working_set_bytes{id="new",name="api"}': '90x12',
    'container_last_seen{id="new",name="api"}': '0+15x12',
    'vps_docker_status{instance="docker",name="unlimited"}': '1x12',
    'vps_docker_memory_bytes{instance="docker",name="unlimited"}': '100x12',
    'vps_docker_memory_limit_bytes{instance="docker",name="unlimited"}': '0x12',
    'node_vmstat_oom_kill': '0x10 1 1',
    'probe_success{job="missing"}': '1',
    'probe_success{job="down"}': '0x12',
    'probe_success{job="healthy"}': '1x12',
}
tests = [
    check("docker-stopped", {'{name="blocked"}': 1, '{name="paused"}': 1, '{name="exited"}': 1,
                             '{instance="docker",name="api"}': 0, '{instance="docker",name="unlimited"}': 0}),
    check("docker-memory-limit", {'{name="api"}': 90}),
    check("probe-failed", {'probe_success{job="down"}': 0, 'probe_success{job="healthy"}': 1}),
    check("host-oom", {'{}': 1}),
]
cases = [{"interval": "15s", "input_series": [{"series": k, "values": v} for k, v in series.items()],
          "promql_expr_test": tests}]
# Alloy가 같은 파일을 반복해서 읽어도 원본이 갱신되지 않으면 별도 stale 알림이 담당한다.
cases.append({"interval": "15s", "input_series": [
    {"series": "vps_docker_collected_seconds", "values": "0x12"},
    {"series": 'vps_docker_status{name="blocked"}', "values": "4x12"},
], "promql_expr_test": [check("docker-stopped", {})]})
image = yaml.safe_load((ROOT / "compose.yml").read_text())["services"]["prometheus"]["image"]
with tempfile.TemporaryDirectory() as directory:
    path = Path(directory) / "test.yml"
    path.write_text(json.dumps({"tests": cases}))
    subprocess.run(["docker", "run", "--rm", "-v", f"{path}:/test.yml:ro", "--entrypoint",
                    "/bin/promtool", image, "test", "rules", "/test.yml"], check=True)
