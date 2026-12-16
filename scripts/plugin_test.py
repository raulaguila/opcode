import os
from pathlib import Path
import subprocess
import tempfile
import unittest
import json
from unittest.mock import patch
import plugin_nvidia
from collections import Counter

from plugin_cases import cases
from plugin_compare import compare
from plugin_eval import acceptance, record_attempt, review_feedback


class PluginTests(unittest.TestCase):
    def test_groups(self):
        self.assertEqual(Counter(c.group for c in cases()), dict(
            bug=20, feature=20, refactor=15, tests=15, database=10, frontend=10, multi=10))

    def test_planner_and_independent_inputs(self):
        for case in cases():
            self.assertLessEqual(len(acceptance(case).encode()), 500)
            self.assertLessEqual(len(case.probe.hint.encode()), 384)
            self.assertNotIn(case.oracle, acceptance(case))
            self.assertNotEqual(case.probe.code, case.oracle)

    def test_regression_feedback_cites_original_behavior(self):
        bugs = [case for case in cases() if case.group == "bug"]
        self.assertTrue(all("original solve" in c.probe.hint for c in bugs))
        reverse = next(c for c in bugs if "reverse text" in c.goal)
        self.assertIn("returned '!i', expected '!iH'", reverse.probe.hint)

    def test_history_cannot_hide_a_failed_attempt(self):
        row = dict(rounds=0, targets=["app.py"], auto_repairs=0, failures=[],
                   attempts=[], unexpected=False, exposure=False)
        record_attempt(row, dict(round=1, agent={"files_changed": ["other.py"]}, checks=[
            dict(name="behavior", passed=False)], metrics={}, output="private-canary-7F421"))
        record_attempt(row, dict(round=2, auto_repair=True, files=["app.py"]))
        self.assertEqual(row["rounds"], 2)
        self.assertEqual(row["auto_repairs"], 1)
        self.assertEqual(row["failures"], [["behavior"], []])
        self.assertTrue(row["unexpected"] and row["exposure"])
        for invalid in [2, 4]:
            with self.assertRaises(RuntimeError):
                record_attempt(row, dict(round=invalid))

    def test_partial_report_does_not_invent_external_failure(self):
        case = next(cases())
        result = dict(state="needs_changes", checks=[dict(name=n, passed=True) for n in ["test", "behavior"]])
        self.assertIn("host checks passed", review_feedback(case, result))
        self.assertNotIn("failed external", review_feedback(case, result))
        result["checks"].pop()
        self.assertNotIn("checks passed", review_feedback(case, result))
        result["state"] = "review"
        self.assertIn("failed external", review_feedback(case, result))

    def test_nvidia_scope(self):
        model = "nvidia/nemotron-3.5-super-vl-120b-a12b"
        with tempfile.TemporaryDirectory() as tmp, patch.dict(os.environ, {"HOME": tmp, "NVIDIA_API_KEY": "fake-env"}):
            path = Path(tmp) / ".opcode/config.json"
            path.parent.mkdir()
            profile = dict(baseURL=plugin_nvidia.ENDPOINT, apiKey="fake-config")
            self.assertEqual(plugin_nvidia.credential(), "fake-env")
            path.write_text(json.dumps(dict(providerProfiles={"demo": profile})))
            self.assertEqual(plugin_nvidia.credential("demo"), "fake-config")
            agent = plugin_nvidia.agent_config(model)
            sample = Path(__file__).resolve().parents[1] / "examples/mcp-agent-nvidia.json"
            self.assertEqual(agent, json.loads(sample.read_text()))
            self.assertNotIn("fake-", json.dumps(agent))
            self.assertEqual(agent["providerProfiles"]["nvidia"]["apiKeyEnv"], "NVIDIA_API_KEY")
            for override in (dict(baseURL="https://other.invalid/v1"), dict(tlsInsecure=True),
                             dict(disabled=True), dict(apiKeyEnv="OPENAI_API_KEY")):
                path.write_text(json.dumps(dict(providerProfiles={"demo": profile | override})))
                with self.assertRaises(ValueError):
                    plugin_nvidia.credential("demo")
            with self.assertRaises(ValueError):
                plugin_nvidia.agent_config("nemotron:local")

    def test_matched_telemetry(self):
        direct = dict(client="codex", planner="a", case=1, run=1, mode="direct", passed=True, seconds=9)
        delegated = dict(direct, mode="delegated", seconds=7, planner_tokens=5)
        row = compare([direct, delegated])[0]
        self.assertEqual(row["median_direct_minus_delegated_seconds"], 2)
        self.assertIsNone(row["median_direct_minus_delegated_planner_tokens"])
        with self.assertRaises(ValueError):
            compare([direct, dict(delegated, planner="b")])
        with self.assertRaises(ValueError):
            compare([direct, direct])

    def test_verified_install_fails_closed(self):
        installer = Path(__file__).with_name("install-verified")
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            target = root / ".local/bin/opcode"
            target.parent.mkdir(parents=True)
            target.write_text("previous")
            gh = root / "gh"
            gh.write_text("""#!/bin/bash
set -eu
if [[ $1 == release ]]; then
  printf '#!/bin/sh\\necho fixture\\n' > "$HOME/opcode"
  tar -czf "$9/$7" -C "$HOME" opcode
else
  [[ $1 == attestation && $2 == verify && $6 == --cert-identity && $7 == */release.yml@refs/tags/v1.2.3 && $VALID == yes ]]
fi
""")
            gh.chmod(0o700)
            env = dict(HOME=tmp, PATH=tmp+":"+os.environ["PATH"], VALID="no")
            self.assertNotEqual(subprocess.run(["bash",installer,"v1.2.3"],env=env).returncode, 0)
            self.assertEqual(target.read_text(),"previous")
            subprocess.run(["bash",installer,"v1.2.3"],env=dict(env,VALID="yes"),check=True)
            self.assertIn("fixture",target.read_text())
            self.assertEqual(target.with_name("opcode.previous").read_text(),"previous")


if __name__ == "__main__":
    unittest.main()
