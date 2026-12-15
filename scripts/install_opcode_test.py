"""Offline installer regressions. No administrative access, containers or network."""
import contextlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import install_opcode as setup
import opcode_identity as oidc

INPUT = ["--domain", "opcode.example.com", "--auth-domain", "auth.example.com",
         "--email", "user@example.com"]


class InstallerTest(unittest.TestCase):
    def setUp(self):
        self.cfg = setup.settings_for(setup.args_for(INPUT))
        self.keys = oidc.new_secrets()

    def test_preview_is_offline(self):
        out = io.StringIO()
        with (patch.object(setup, "install", side_effect=AssertionError),
              patch.object(setup, "run", side_effect=AssertionError),
              patch.object(setup, "new_secrets", side_effect=AssertionError),
              contextlib.redirect_stdout(out)):
            setup.main(["--dry-run", *INPUT])
        plan = json.loads(out.getvalue())
        self.assertEqual(plan["portas_publicas"], [80, 443])
        self.assertEqual(plan["mcp"]["listen"], "127.0.0.1:4097")
        self.assertEqual(plan["mcp"]["oauth"]["resource"], "https://opcode.example.com/mcp")
        self.assertFalse(plan["mcp"]["projects"]["demo"]["publish"])

    def test_optional_repo(self):
        args = INPUT + ["--project", "example", "--check", "bash check.sh", "--repo"]
        cfg = setup.settings_for(setup.args_for([*args, "https://git.example.com/team/project.git"]))
        projects = setup.server_config(cfg, "test")["projects"]
        self.assertEqual(projects["example"]["checks"]["test"]["command"], "bash check.sh")
        self.assertFalse(projects["example"]["publish"])
        for bad in ("https://user:secret@git.example.com/x", "file:///private", "https://example.com/x?t=k"):
            with self.assertRaises(ValueError):
                setup.settings_for(setup.args_for([*args, bad]))
        with self.assertRaises(ValueError):
            setup.settings_for(setup.args_for([*INPUT, "--project", "../x"]))

    def test_bad_inputs(self):
        for flag, value in (("--domain", self.cfg["auth"]), ("--auth-domain", "abc;server.com"),
                            ("--domain", "example.com:4097"), ("--domain", "127.0.0.1"),
                            ("--email", "-a@b"), ("--model", "--unknown"), ("--model", "../secret")):
            with self.subTest(value=value), self.assertRaises(ValueError):
                setup.settings_for(setup.args_for([*INPUT, flag + "=" + value]))
        for url in ("https://chatgpt.com.attacker/connector/oauth/a", "https://chatgpt.com/connector/oauth/*",
                    "https://chatgpt.com/connector/oauth/..", "https://chatgpt.com/connector/oauth/a?x=1"):
            with self.assertRaises(ValueError):
                oidc.validate_callback(url)

    def test_issuer_and_clients(self):
        cfg = self.cfg
        realm = oidc.realm(cfg["domain"], cfg["email"], cfg["callback"], self.keys)
        clients = {c["clientId"]: c for c in realm["clients"]}
        self.assertEqual(len(set(self.keys.values())), len(self.keys))
        self.assertFalse(clients[oidc.RESOURCE]["standardFlowEnabled"])
        self.assertTrue(realm["users"][0]["credentials"][0]["temporary"])
        self.assertFalse(realm["registrationAllowed"])
        for name in ("opcode-claude", "opcode-chatgpt"):
            client = clients[name]
            self.assertEqual(client["attributes"]["pkce.code.challenge.method"], "S256")
            self.assertFalse(client["directAccessGrantsEnabled"])
            self.assertIn("opcode", client["defaultClientScopes"])
        server = setup.server_config(cfg, "user")
        mappers = realm["clientScopes"][0]["protocolMappers"]
        self.assertEqual(mappers[0]["config"]["included.custom.audience"], server["oauth"]["resource"])
        self.assertEqual(mappers[1]["config"]["included.client.audience"], server["oauth"]["clientId"])
        self.assertEqual(server["oauth"]["subject"], "user")

    def test_nginx(self):
        acme = setup.render_nginx(self.cfg, False)
        self.assertIn("/.well-known/acme-challenge/", acme)
        self.assertNotIn("443", acme)
        rendered = setup.render_nginx(self.cfg, True)
        self.assertNotIn("@", rendered)
        self.assertEqual(rendered.count("listen 443 ssl;"), 2)
        self.assertIn("proxy_ssl_verify on", rendered)
        self.assertIn("proxy_pass https://127.0.0.1:4097", rendered)
        self.assertNotIn("/admin/", rendered)
        self.assertIn("location / { return 404; }", rendered)
        self.assertIn("proxy_set_header Host opcode.example.com;", rendered)

    def test_resume_preserves_secrets_and_projects(self):
        with tempfile.TemporaryDirectory() as folder, contextlib.ExitStack() as stack:
            base = Path(folder)
            private = base / "private"
            stack.enter_context(patch.multiple(setup, PRIVATE=private, SETTINGS=private / "settings.json",
                                               KEYS=private / "credentials.json", CONFIG=base, UNIT=base))
            stack.enter_context(patch.object(setup.os, "fchown"))
            stack.enter_context(patch.object(setup.grp, "getgrnam"))
            keys = setup.settings_and_keys(self.cfg)
            self.assertEqual(setup.KEYS.stat().st_mode & 0o777, 0o600)
            setup.configure(self.cfg, keys, "operator-id")
            path = base / "server.json"
            saved = json.loads(path.read_text())
            saved["projects"]["custom"] = saved["projects"].pop("demo")
            path.write_text(json.dumps(saved))
            self.assertEqual(setup.settings_and_keys(self.cfg), keys)
            with self.assertRaises(RuntimeError):
                setup.settings_and_keys(dict(self.cfg, domain="other.example.com"))
            setup.configure(self.cfg, keys, "operator-id")
            self.assertEqual(json.loads(path.read_text()), saved)
            self.assertEqual((base / "mcp.env").stat().st_mode & 0o777, 0o600)
            for value in keys.values():
                self.assertNotIn(value, path.read_text())

    def test_nginx_rolls_back_bad_configuration(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "site.conf"
            path.write_text("old")
            with (patch.object(setup, "NGINX", path), patch.object(setup.os, "fchown"),
                  patch.object(setup, "run", side_effect=subprocess.CalledProcessError(1, "nginx")),
                  self.assertRaises(subprocess.CalledProcessError)):
                setup.apply_nginx("new")
            self.assertEqual(path.read_text(), "old")

    def test_refuses_exposed_state(self):
        with tempfile.TemporaryDirectory() as folder, patch.object(setup, "PRIVATE", Path(folder)):
            Path(folder).chmod(0o755)
            with self.assertRaises(RuntimeError):
                setup.settings_and_keys(self.cfg)


if __name__ == "__main__":
    unittest.main()
