"""Opt-in local CLI discovery in disposable user profiles, without chat requests."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile


def discover(proc):
    def rpc(method, params, seq=None):
        message = dict(method=method, params=params)
        if seq:
            message["id"] = seq
        proc.stdin.write(json.dumps(message)+"\n")
        proc.stdin.flush()
        if seq:
            for line in proc.stdout:
                response = json.loads(line)
                if response.get("id") == seq:
                    return response["result"]
            raise RuntimeError("Codex disconnected")

    rpc("initialize", dict(clientInfo=dict(name="opcode-test",title="Local plugin",version="1"),
                           capabilities=dict(experimentalApi=True)), 1)
    rpc("initialized", {})
    servers = rpc("mcpServerStatus/list", {}, 2)["data"]
    assert any("opcode" in item["name"] and len(item["tools"]) == 13 for item in servers), "Codex did not load Opcode"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary",type=Path,default=Path("bin/opcode"))
    parser.add_argument("--model",required=True)
    args = parser.parse_args()
    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        repo = root / "project"
        repo.mkdir()
        env = dict(PATH=os.environ["PATH"], HOME=str(root), CODEX_HOME=str(root/".codex"),
                   CLAUDE_CONFIG_DIR=str(root/".claude"), GIT_CONFIG_NOSYSTEM="1",
                   CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1", DISABLE_AUTOUPDATER="1")
        (root/".codex").mkdir()

        def run(*cmd):
            subprocess.run(cmd,cwd=repo,env=env,check=True,timeout=30)

        run("git","init","-q")
        run("git","-c","user.name=Test","-c","user.email=demo@example.com","commit","--allow-empty","-qm","start")
        run(binary, "init", "--model", args.model, "--check", "python3 -B -V",
            "--validation-check", "git --version", "--validation-hint", "Check the runner", "--auto-repair-rounds", "2")
        config = json.loads((root/".local/share/opcode/delegation/local/server.json").read_text())
        project = config["projects"]["local"]
        assert project["autoRepairRounds"] == 2 and project["validationChecks"]["acceptance"]["hint"] == "Check the runner"
        run(binary,"plugin","install","--client","both")
        run(binary,"plugin","status")
        run(binary,"plugin","update")
        run(binary,"plugin","rollback")
        run(binary,"plugin","repair")
        run(binary,"doctor","--plugin","--json")
        run("claude","plugin","validate",root/".opcode/plugins/opcode-local/plugins/opcode")
        connected = subprocess.check_output(["claude","mcp","list"],cwd=repo,env=env,timeout=30,text=True)
        assert any("opcode" in line and "Connected" in line for line in connected.splitlines()), connected
        with subprocess.Popen(["codex","app-server"], cwd=repo, env=env, stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE, text=True) as proc:
            try:
                discover(proc)
            finally:
                proc.terminate()
        run(binary,"plugin","uninstall","--client","both")
        print("PASS Claude Code connected, Codex found 13 tools and both unregistered")


if __name__ == "__main__":
    main()
