import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from collections import Counter

from plugin_cases import cases
from plugin_compare import compare


class PluginTests(unittest.TestCase):
    def test_groups(self):
        self.assertEqual(Counter(c.group for c in cases()), dict(
            bug=20, feature=20, refactor=15, tests=15, database=10, frontend=10, multi=10))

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
