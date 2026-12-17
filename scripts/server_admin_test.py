"""Offline administration tests. Paths and service boundaries are disposable."""
import argparse
import fcntl
import io
import subprocess
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import server_admin as admin


class TestAdmin(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name).resolve()
        etc = root / "etc"
        scope = patch.multiple(admin, ETC=etc, PRIVATE=root / "private", HOME=root / "srv",
                               CONFIG=etc / "server.json", BACKUPS=root / "backups",
                               BIN=root / "opcode", PREVIOUS=root / "previous")
        scope.start()
        self.addCleanup(scope.stop)
        for path in (admin.ETC, admin.PRIVATE, admin.HOME):
            path.mkdir()
        admin.CONFIG.write_text(json.dumps(dict(projects={"demo": {"root": str(admin.HOME)}})))

    @patch.object(admin, "compose")
    def test_restore_and_corruption(self, compose):
        old = admin.CONFIG.read_bytes()
        name = admin.backup()
        folder = admin.check_backup(name)
        admin.CONFIG.write_bytes(b"changed")
        admin.restore(folder)
        self.assertEqual(old, admin.CONFIG.read_bytes())
        (folder / "data.tar").write_bytes(b"incomplete")
        with self.assertRaises(ValueError):
            admin.check_backup(name)
        with self.assertRaises(ValueError):
            admin.check_backup("../etc")
        with self.assertRaises(ValueError):
            admin.manage(argparse.Namespace(action="restore", confirm=False))
        self.assertIn("pg_restore", str(compose.call_args_list))

    @patch.object(admin, "compose")
    def test_only_task_tickets_are_excluded(self, compose):
        task = admin.HOME / "tasks" / "00000000-1111-2222-aaaa-bbbbbbbbbbbb"
        source = admin.HOME / "repos" / "demo"
        work = task / "work"
        for folder in (source, work):
            folder.mkdir(parents=True)
            for name in ("spec.approval", "commit.approval", "push.approval"):
                (folder / name).write_text("project")
        for name in ("commit.approval", "push.approval"):
            (task / name).write_text("ticket")
        backup = admin.check_backup(admin.backup())
        admin.restore(backup)
        for folder in (source, work):
            for name in ("spec.approval", "commit.approval", "push.approval"):
                self.assertEqual((folder / name).read_text(), "project")
        self.assertFalse((task / "commit.approval").exists())
        self.assertFalse((task / "push.approval").exists())

    @patch.object(admin, "service")
    @patch.object(admin, "active", return_value=True)
    def test_update_and_rollback(self, active, service):
        admin.BIN.write_bytes(b"original")
        staged = admin.PRIVATE / "staged"
        staged.write_bytes(b"#!/bin/sh\nexit 0\n")
        with self.assertRaises(ValueError):
            admin.checked_update(staged, "0" * 64)
        with patch.object(admin, "check_ready", side_effect=RuntimeError):
            with self.assertRaises(RuntimeError):
                admin.checked_update(staged, admin.digest(staged))
        self.assertEqual(admin.BIN.read_bytes(), b"original")
        service.assert_called_with("restart")
        with patch.object(admin, "check_ready"):
            admin.checked_update(staged, admin.digest(staged))
        self.assertEqual(admin.BIN.read_bytes(), staged.read_bytes())
        self.assertEqual(admin.PREVIOUS.read_bytes(), b"original")

    @patch.object(admin, "active", return_value=False)
    def test_project_guards(self, active):
        args = argparse.Namespace(action="checks", id="demo", check=["unit=echo ok"])
        with patch.object(admin, "call", side_effect=RuntimeError):
            with self.assertRaises(RuntimeError):
                admin.project(args)
        self.assertNotIn("checks", admin.read(admin.CONFIG)["projects"]["demo"])
        with patch.object(admin, "call"):
            admin.project(args)
        self.assertEqual(admin.read(admin.CONFIG)["projects"]["demo"]["checks"]["unit"]["command"], "echo ok")
        args.action = "remove"
        with self.assertRaises(ValueError):
            admin.project(args)
        with self.assertRaises(ValueError):
            admin.checks(["a=echo", "a=echo"])
        with patch.object(admin, "tasks", return_value=[dict(state="running")]):
            with self.assertRaises(RuntimeError):
                admin.idle()
        with self.assertRaises(ValueError):
            admin.prune(0, True)

    def test_each_inactive_unit_is_reported(self):
        def run(*args, **kwargs):
            # systemctl is-active succeeds if any requested unit is active.
            if args[:2] == ("systemctl", "is-active"):
                if args[3:] == (inactive,):
                    raise subprocess.CalledProcessError(3, args)

        def response(url, **kwargs):
            data = {"models": [{"name": "demo"}]} if url.endswith("tags") else {"issuer": "fixture"}
            return io.StringIO(json.dumps(data))

        config = {"oauth": {"issuer": "fixture"}, "models": {"local.coder": {"api_model": "demo"}}}
        with patch.object(admin, "call", side_effect=run), patch.object(admin, "check_ready"), \
                patch.object(admin, "read", return_value=config), \
                patch.object(admin.urllib.request, "urlopen", side_effect=response), \
                patch.object(admin.shutil, "disk_usage") as disk:
            disk.return_value.free = 2 * 1024**3
            for inactive in ("nginx", "opcode-ollama", "certbot.timer"):
                with self.subTest(unit=inactive), self.assertRaisesRegex(RuntimeError, inactive):
                    admin.doctor()

    @patch.object(admin, "active", return_value=True)
    @patch.object(admin, "service")
    @patch.object(admin, "call")
    @patch.object(admin, "backup")
    def test_invalid_task_does_not_prevent_recovery_backup(self, backup, call, service, active):
        task = admin.HOME / "tasks" / "00000000-1111-2222-aaaa-bbbbbbbbbbbb"
        task.mkdir(parents=True)
        (task / "task.json").write_text("{")
        lock = task.parent / ".server.lock"
        lock.touch()
        args = argparse.Namespace(action="backup")
        call.return_value.stdout = "active"
        with self.assertRaises(RuntimeError):
            admin.manage(args)
        call.return_value.stdout = "inactive"
        with lock.open() as other:
            fcntl.flock(other, fcntl.LOCK_EX)
            with self.assertRaises(RuntimeError):
                admin.manage(args)
        backup.assert_not_called()
        admin.manage(args)
        backup.assert_called_once()
        service.assert_called_with("start")
        self.assertEqual("{", (task / "task.json").read_text())
        pending = task.parent / "00000000-1111-2222-aaaa-bbbbbbbbbbbc"
        pending.mkdir()
        (pending / "task.json").write_text(json.dumps(dict(task_id=pending.name, state="running")))
        with self.assertRaises(RuntimeError):
            admin.manage(args)
        backup.assert_called_once()


if __name__ == "__main__":
    unittest.main()
