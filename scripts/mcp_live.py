"""Explicit live test with a throwaway repository and a local Ollama model."""
import argparse
import json
import os
from pathlib import Path
import runpy
import subprocess
import tempfile
import time

stdio = runpy.run_path(str(Path(__file__).with_name("mcp-smoke.py")))["stdio_rpc"]


def test(proc, repo):
    rpc = stdio(proc)
    rpc("initialize", dict(protocolVersion="2025-06-18", capabilities={},
                           clientInfo=dict(name="opcode-live", version="1")))
    rpc("notifications/initialized", {})

    def call(name, **args):
        result = rpc("tools/call", dict(name=name, arguments=args))
        if result.get("isError"):
            raise RuntimeError(result["content"][0]["text"])
        return json.loads(result["content"][0]["text"])

    base = call("inspect_project", project="demo")["base"]
    job = call("create_task", project="demo", request_id="live", base=base, targets=["double.py"],
               objective="Create double.py containing only the Python function def double(x): return x * 2",
               plan=["Write double.py with the write tool", "Run run_checks with test", "Complete the plan and finish_task"],
               acceptance=["double(3) returns 6 and double(-2) returns -4"])
    task = dict(task_id=job["task_id"])
    while call("task_status", **task)["state"] in ("queued", "running"):
        time.sleep(3)
    result = call("task_result", **task)
    print(result["state"], result.get("error"), result.get("agent", {}).get("outcome"), result.get("checks"))
    if result.get("peer_review"):
        print(result["peer_review"])
    if result.get("revision"):
        print(call("get_diff", **task)["text"][:800])
    if result["state"] != "review" or (repo / "double.py").exists():
        raise RuntimeError("Live coding did not reach verified review")
    print("PASS real Ollama, MCP, isolated Python edit and check")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("model")
    parser.add_argument("--reviewer", default="")
    parser.add_argument("--binary", default="bin/opcode", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        repo = root / "demo"
        repo.mkdir()
        env = dict(PATH=os.environ["PATH"], HOME=str(root), GIT_CONFIG_NOSYSTEM="1")
        for command in (["init", "-q", "-b", "main"],
                        ["-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "test"]):
            subprocess.run(["git", *command], cwd=repo, env=env, check=True)
        check = "python3 -B -c 'from double import double; assert double(3)==6 and double(-2)==-4'"
        subprocess.run([args.binary.resolve(), "plugin", "install", "--client", "files", "--project", "demo",
                        "--model", args.model, "--check", check, "--include-local"], cwd=repo, env=env, check=True)
        config = root / ".local/share/opcode/delegation/demo/server.json"
        settings = json.loads(config.read_text())
        settings.update(maxSteps=18, timeoutSeconds=240)
        settings["projects"]["demo"]["reviewer"] = args.reviewer
        config.write_text(json.dumps(settings))
        with subprocess.Popen([args.binary.resolve(), "plugin", "connect", "--config", config],
                              cwd=root, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env=env) as proc:
            try:
                test(proc, repo)
            finally:
                proc.stdin.close()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()


if __name__ == "__main__":
    main()
