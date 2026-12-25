"""Docker Engine 응답에서 상태와 검사 시각을 읽는 규칙을 확인한다."""
import json
import unittest
from unittest.mock import patch

import collect


def inspect(status="running", policy="unless-stopped"):
    return {
        "Name": "/info-1", "RestartCount": 7, "Created": "2026-01-01T00:00:00Z",
        "Config": {"Labels": {"com.docker.compose.project": "vps-info",
                              "com.docker.compose.service": "app", "private": "omit-me"},
                   "Env": ["VALUE=omit-me"]},
        "State": {"Status": status, "StartedAt": "2026-01-01T00:00:01Z"},
        "HostConfig": {"RestartPolicy": {"Name": policy}},
    }


class TestState(unittest.TestCase):
    def test_memory_limit_is_in_bytes_and_zero_means_unlimited(self):
        info = inspect()
        for limit in (0, 512 * 1024**2):
            info["HostConfig"]["Memory"] = limit
            self.assertEqual(collect.describe(info)[1]["memory_limit_bytes"], limit)

    def test_last_check_uses_end_of_newest_check(self):
        info = inspect()
        info["State"]["Health"] = {"Status": "unhealthy", "Log": [
            {"End": "1970-01-01T00:00:01Z"},
            {"End": "1970-01-01T09:00:02.500000000+09:00", "Output": "omit-me"},
        ]}
        with patch.object(collect, "get", side_effect=[[{"Id": "abc"}], info]):
            data = collect.collect(False)
        labels = '{name="info-1",project="vps-info",service="app"}'
        self.assertIn("vps_docker_last_check_seconds" + labels + " 2.5\n", data)
        self.assertIn("vps_docker_health" + labels + " 0\n", data)
        self.assertNotIn("omit-me", data)

    def test_restart_count_is_available_while_restarting_without_healthcheck(self):
        _, values = collect.describe(inspect("restarting"))
        self.assertEqual(values["status"], 2)
        self.assertEqual(values["restarts_total"], 7)
        self.assertEqual(values["health"], -1)
        self.assertEqual(values["last_check_seconds"], 0)

    def test_keep_stopped_service_but_skip_removed_container_and_completed_job(self):
        items = [{"Id": key} for key in ("gone", "migration", "server")]
        with patch.object(collect, "get", side_effect=[items, None, inspect("exited", "no"), inspect("exited")]):
            data = collect.collect(False)
        self.assertEqual(data.count("vps_docker_status{"), 1)
        self.assertIn('service="app"} 0\n', data)

    def test_standalone_and_stats_warning_omit_docker_response(self):
        info = inspect()
        info["Config"]["Labels"] = {}
        with patch.object(collect, "get", side_effect=[[{"Id": "abc"}], info, OSError("omit-me")]), \
                patch("builtins.print") as output:
            data = collect.collect(True)
        self.assertIn('project="standalone",service="standalone"', data)
        line = output.call_args.args[0]
        self.assertNotIn("omit-me", line)
        record = json.loads(line)
        self.assertEqual(record["level"], "warn")
        self.assertTrue(record["msg"])
        self.assertIsInstance(record["time"], int)

    def test_local_stats_sum_interfaces_and_exclude_cache(self):
        stats = {"cpu_stats": {"cpu_usage": {"total_usage": 2000000000}},
                 "memory_stats": {"usage": 500, "stats": {"inactive_file": 120}},
                 "networks": {"a": {"rx_bytes": 10, "tx_bytes": 20}, "b": {"rx_bytes": 2, "tx_bytes": 4}}}
        self.assertEqual(collect.resources(stats), {
            "cpu_seconds_total": 2, "memory_bytes": 380, "rx_bytes_total": 12, "tx_bytes_total": 24,
        })
