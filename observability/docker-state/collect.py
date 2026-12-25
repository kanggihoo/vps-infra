"""Docker 상태를 Alloy textfile collector에 전달한다. 별도 서버나 외부 패키지는 쓰지 않는다."""
from datetime import datetime
from http.client import HTTPConnection, HTTPException
import json
import os
from pathlib import Path
import socket
import time

OUT = Path("/metrics/docker.prom")
STATES = {"running": 1, "restarting": 2, "paused": 3, "created": 4, "removing": 5}
HEALTH = {"healthy": 1, "unhealthy": 0, "starting": 2}


def log(level, message, **fields):
    print(json.dumps({"level": level, "time": time.time_ns() // 1_000_000,
                      "msg": message, **fields}), flush=True)


class Docker(HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.settimeout(3)
        self.sock.connect("/var/run/docker.sock")


def get(path):
    client = Docker("localhost")
    try:
        client.request("GET", "/v1.44/containers/" + path)
        response = client.getresponse()
        if response.status == 404:
            return None  # 목록 조회와 inspect 사이에 삭제된 컨테이너
        if response.status != 200:
            raise OSError(f"Docker API HTTP {response.status}")
        return json.load(response)
    finally:
        client.close()


def seconds(stamp):
    if not stamp or stamp.startswith("0001-"):
        return 0
    return datetime.fromisoformat(stamp).timestamp()


def describe(info):
    config = info["Config"].get("Labels") or {}
    labels = {"name": info["Name"].lstrip("/"),
              "project": config.get("com.docker.compose.project") or "standalone",
              "service": config.get("com.docker.compose.service") or "standalone"}
    state = info["State"]
    health = state.get("Health") or {}
    checks = health.get("Log") or []
    metrics = {
        "memory_limit_bytes": info["HostConfig"].get("Memory", 0),
        "status": STATES.get(state["Status"], 0),
        "health": HEALTH.get(health.get("Status"), -1),
        "last_check_seconds": seconds(checks[-1]["End"]) if checks else 0,
        "started_seconds": seconds(state["StartedAt"]),
        "created_seconds": seconds(info["Created"]),
        "restarts_total": info["RestartCount"],
        "oom_killed": int(state.get("OOMKilled", False)),
    }
    return labels, metrics


def resources(stats):
    # OrbStack에서는 cAdvisor가 컨테이너별 cgroup을 찾지 못한다.
    memory = stats["memory_stats"]
    cache = memory.get("stats", {}).get("inactive_file", 0)
    networks = list(stats.get("networks", {}).values())
    return {
        "cpu_seconds_total": stats["cpu_stats"]["cpu_usage"]["total_usage"] / 1e9,
        "memory_bytes": max(0, memory.get("usage", 0) - cache),
        "rx_bytes_total": sum(net["rx_bytes"] for net in networks),
        "tx_bytes_total": sum(net["tx_bytes"] for net in networks),
    }


def collect(with_stats):
    lines = []
    for item in get("json?all=1"):
        # 재시작 사이에도 inspect한다. 종료한 단발 작업(migrate 등)은 장애 대상에서 제외한다.
        info = get(item["Id"] + "/json")
        if info is None:
            continue
        policy = info["HostConfig"]["RestartPolicy"]["Name"]
        labels, values = describe(info)
        if values["status"] == 0 and policy not in ("always", "unless-stopped", "on-failure"):
            continue
        if with_stats and values["status"] == 1:
            try:
                stats = get(item["Id"] + "/stats?stream=false&one-shot=true")
                if stats:
                    values.update(resources(stats))
            except (OSError, HTTPException, KeyError, ValueError):
                log("warn", "Docker stats unavailable", containerName=labels["name"])
        tags = ",".join(f"{k}={json.dumps(v, ensure_ascii=False)}" for k, v in labels.items())
        for metric, value in values.items():
            lines.append(f"vps_docker_{metric}{{{tags}}} {value}")
    lines.append(f"vps_docker_collected_seconds {time.time()}")
    return "\n".join(lines) + "\n"


if __name__ == "__main__":
    while True:
        try:
            data = collect(os.getenv("DOCKER_STATE_STATS") == "1")
            tmp = OUT.with_suffix(".tmp")
            tmp.write_text(data)
            tmp.replace(OUT)
        except (OSError, HTTPException, KeyError, ValueError) as exc:
            # inspect에는 환경변수가 포함될 수 있으므로 원문은 로그에 남기지 않는다.
            log("error", "Docker state collection failed", errorType=type(exc).__name__)
        time.sleep(15)
