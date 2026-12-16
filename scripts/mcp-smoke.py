"""Offline MCP client and local Ollama fixture for a production Opcode binary."""
import http.client
import json
import socket
import ssl
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Model(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'{"data":[{"id":"fixture"}],"models":[{"name":"fixture"}]}')

    def do_POST(self):
        data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.path != "/api/chat":
            self.do_GET()
            return
        step = self.server.step
        self.server.step += 1
        content = "hello again" if step >= 6 else "hello"
        plan = dict(objective="Create hello.txt", steps_text="in_progress|Write file",
                    criteria_text="Contains hello", checks_text="unit")
        actions = [
            ("update_plan", plan),
            ("write", dict(file_path="hello.txt", content=content + "\n")),
            ("run_checks", dict(names=["unit"])),
            ("update_plan", dict(plan, steps_text="completed|Write file")),
            ("finish_task", dict(status="completed", summary="File created and checked")),
        ]
        actions = getattr(self.server, "actions", actions)
        if getattr(self.server, "inactive_test", False) and step < len(actions):
            name, arguments = actions[step]
            if name == "write" and arguments["file_path"] == "test_app.py":
                actions = list(actions)
                actions[step] = (name, dict(arguments, content="def never_called():\n    assert False\n"))
        if b"private-canary-7F421" in json.dumps(data).encode():
            self.server.exposed = True
        step %= len(actions)+1
        message = dict(role="assistant", content="Done")
        if step < len(actions):
            name, args = actions[step]
            message = dict(role="assistant", content="", tool_calls=[dict(function=dict(name=name, arguments=args))])
        if os.environ.get("MCP_SMOKE_VERBOSE"):
            print(step, data["messages"][-1]["content"][-450:], file=sys.stderr)
        self.send_response(200)
        self.send_header("Content-Type", "application/x-ndjson")
        self.end_headers()
        self.wfile.write((json.dumps(dict(model="fixture", message=message, done=True,
                                          done_reason="stop", prompt_eval_count=100, eval_count=5)) + "\n").encode())


def stdio_rpc(proc):
    seq = 0

    def rpc(method, params):
        nonlocal seq
        seq += 1
        request = dict(jsonrpc="2.0", method=method, params=params)
        if not method.startswith("notifications/"):
            request["id"] = seq
        proc.stdin.write(json.dumps(request) + "\n")
        proc.stdin.flush()
        if "id" not in request:
            return None
        reply = json.loads(proc.stdout.readline())
        assert reply.get("id") == seq and "result" in reply, reply
        return reply["result"]

    return rpc


def exercise(rpc, repo, reviewer=None):
    def call(name, **args):
        result = rpc("tools/call", dict(name=name, arguments=args))
        assert not result.get("isError"), result
        return json.loads(result["content"][0]["text"])

    rpc("initialize", dict(protocolVersion="2025-06-18", capabilities={},
                           clientInfo=dict(name="opcode-smoke", version="1")))
    rpc("notifications/initialized", {})
    tools = rpc("tools/list", {})["tools"]
    assert len(tools) == 13, tools
    assert call("list_projects")["projects"][0]["project"] == "demo"
    base = call("inspect_project", project="demo")["base"]
    task = call("create_task", project="demo", request_id="one", base=base, contract_version=2, criterion_checks={"REQ-001":["unit"]},
                objective="Create hello.txt", plan=["Write the file and test it"],
                acceptance=["Contains hello"], targets=["hello.txt"])
    args = dict(task_id=task["task_id"])
    if reviewer:
        rpc = reviewer
        rpc("initialize", dict(protocolVersion="2025-06-18", capabilities={},
                               clientInfo=dict(name="second-client", version="1")))
        rpc("notifications/initialized", {})
        assert task.get("client") == "opcode-smoke", task
        assert call("read_file", project="demo", path="local.txt", base=base)["text"] == "working"
        assert call("list_tasks", project="demo")["tasks"][0]["task_id"] == task["task_id"]
    deadline = time.monotonic() + 60
    while call("task_status", **args)["state"] in ("queued", "running"):
        assert time.monotonic() < deadline, "task timed out"
        time.sleep(0.2)
    result = call("task_result", **args)
    assert result["state"] == "review", result
    assert result["checks"][0]["passed"] and result["checks"][0]["name"] == "unit", result
    assert "+hello" in call("get_diff", **args)["text"]
    assert call("read_file", project="demo", path="hello.txt", **args)["text"] == "hello\n"
    call("request_changes", revision=result["revision"], feedback="Add the word again", **args)
    while call("task_status", **args)["state"] in ("queued", "running"):
        assert time.monotonic() < deadline, "review timed out"
        time.sleep(0.2)
    revised = call("task_result", **args)
    assert revised["state"] == "review" and revised["round"] == 2, revised
    assert revised["agent"]["session_id"] == result["agent"]["session_id"], revised
    assert revised["evidence"] != result["evidence"] and revised["feedback"] == "Add the word again"
    assert revised["metrics"]["checks_passed"] == 1 and revised["metrics"]["worker_peak_rss_kib"] > 0
    assert revised["acceptance"][0]["status"]=="checks_passed"
    assert call("task_result", round=1, **args)["revision"]==result["revision"]
    assert call("get_diff", from_round=1, **args)["base"]==result["revision"]
    call("run_checks", revision=revised["revision"], **args)
    while call("task_status", **args)["state"] in ("queued", "running"):
        assert time.monotonic() < deadline, "recheck timed out"
        time.sleep(0.2)
    checked = call("task_result", **args)
    assert checked["state"] == "review" and checked["evidence"] == revised["evidence"], checked
    assert revised["revision"] != result["revision"] and "+hello again" in call("get_diff", **args)["text"]
    assert not (repo / "hello.txt").exists()
    return revised


class Issuer(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        active = ("token=fixture&" in body and self.headers.get("Authorization") == "Basic aWQ6c2VjcmV0")
        self.send_response(200)
        self.end_headers()
        self.wfile.write(json.dumps(dict(active=active, sub="operator", scope="opcode",
            aud=self.server.resource, iss=self.server.issuer, exp=int(time.time()) + 60)).encode())


def https_rpc(port, cert):
    trust = ssl.create_default_context(cafile=str(cert))
    seq = 0

    def send(path, body=None, token=None):
        headers = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}
        if token:
            headers["Authorization"] = "Bearer " + token
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=trust, timeout=5)
        try:
            conn.request("GET" if body is None else "POST", path, body, headers)
            reply = conn.getresponse()
            return reply.status, reply.read()
        finally:
            conn.close()

    for _ in range(100):
        try:
            code, data = send("/.well-known/oauth-protected-resource/mcp")
            break
        except ConnectionRefusedError:
            time.sleep(0.05)
    else:
        raise AssertionError("HTTPS server unavailable")
    assert code == 200 and json.loads(data)["resource"] == f"https://127.0.0.1:{port}/mcp"
    assert send("/mcp")[0] == 401 and send("/mcp", "{}", "invalid")[0] == 401

    def rpc(method, params):
        nonlocal seq
        seq += 1
        request = dict(jsonrpc="2.0", method=method, params=params)
        if not method.startswith("notifications/"):
            request["id"] = seq
        code, data = send("/mcp", json.dumps(request), "fixture")
        if "id" not in request:
            assert code in (200, 202), code
            return None
        assert code == 200, (code, data[:120])
        reply = json.loads(data)
        assert reply.get("id") == seq and "result" in reply, reply
        return reply["result"]

    return rpc


def remote(binary, root, config, repo, env):
    cert, key = root / "cert.pem", root / "key.pem"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-subj", "/CN=fixture", "-addext", "subjectAltName=IP:127.0.0.1",
                    "-keyout", key, "-out", cert], check=True, stderr=subprocess.DEVNULL)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(cert, key)
    with ThreadingHTTPServer(("127.0.0.1", 0), Issuer) as auth:
        auth.socket = tls.wrap_socket(auth.socket, server_side=True)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        auth.issuer = f"https://127.0.0.1:{auth.server_port}"
        auth.resource = f"https://127.0.0.1:{port}/mcp"
        settings = json.loads(config.read_text())
        settings.update(stateDir=str(root / "https-tasks"), listen=f"127.0.0.1:{port}",
                        tlsCert=str(cert), tlsKey=str(key), oauth=dict(resource=auth.resource,
                        issuer=auth.issuer, introspection=auth.issuer + "/introspect",
                        clientId="id", subject="operator"))
        config.write_text(json.dumps(settings))
        env = dict(env, SSL_CERT_FILE=str(cert), OPCODE_MCP_CLIENT_SECRET="secret")
        threading.Thread(target=auth.serve_forever, daemon=True).start()
        try:
            with subprocess.Popen([binary, "mcp", "serve", "--config", config], cwd=root, env=env) as proc:
                try:
                    exercise(https_rpc(port, cert), repo)
                finally:
                    proc.terminate()
                    proc.wait(timeout=5)
        finally:
            auth.shutdown()
    print("PASS HTTPS MCP, OAuth discovery, introspection, isolated edit and resumed review")


def smoke(binary, root, fixture):
    endpoint = f'http://127.0.0.1:{fixture.server_port}'
    repo = root / "repo"
    repo.mkdir()
    env = dict(PATH=os.environ["PATH"], HOME=str(root), GIT_CONFIG_NOSYSTEM="1")
    subprocess.run(["git", "init", "-q", "-b", "main"], cwd=repo, env=env, check=True)
    (repo / ".opcode.json").write_text(json.dumps(dict(agents=dict(coder=dict(model="local.invalid")))))
    subprocess.run(["git", "add", ".opcode.json"], cwd=repo, env=env, check=True)
    subprocess.run(["git", "-c", "user.name=Test", "-c", "user.email=test@localhost",
                    "commit", "--allow-empty", "-qm", "start"], cwd=repo, env=env, check=True)
    agent = root / "agent.json"
    agent.write_text(json.dumps(dict(providers=dict(local=dict(baseURL=endpoint + "/v1")),
        models={"local.fixture": dict(provider="local", api="ollama", api_model="fixture",
                                      context_window=65536, default_max_tokens=2048)},
        agents=dict(coder=dict(model="local.fixture")))))
    config = root / "server.json"
    config.write_text(json.dumps(dict(stateDir=str(root / "tasks"), agentConfig=str(agent),
        projects=dict(demo=dict(root=str(repo), checks=dict(unit=dict(command="grep -q hello hello.txt")))))))
    with subprocess.Popen([binary, "mcp", "serve", "--stdio", "--config", config], cwd=root,
                          env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as proc:
        try:
            exercise(stdio_rpc(proc), repo)
        finally:
            proc.stdin.close()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
    print("PASS stdio MCP, CLI worker, isolated edit, independent checks and resumed review")
    fixture.step = 0
    remote(binary, root, config, repo, env)
    fixture.step = 0
    plugin(binary, root, config, repo, env)


def plugin(binary, root, config, repo, env):
    def run(*args):
        subprocess.run(args, env=env, cwd=repo, check=True)

    # Exercise the long-path socket fallback without changing the demo contract.
    project_id = "d" * 64
    run(binary, "plugin", "install", "--client", "files", "--project", project_id,
        "--include-local", "--model", "fixture", "--check", "grep -q hello hello.txt")
    path = root / ".local/share/opcode/delegation" / project_id / "server.json"
    settings = json.loads(path.read_text())
    project = settings["projects"]["demo"] = settings["projects"].pop(project_id)
    assert project["root"] == str(repo) and project["includeLocal"] and not project["publish"]
    assert path.stat().st_mode & 0o077 == 0
    # Match the fixture's named check and local test port.
    project["checks"]["unit"] = project["checks"].pop("test")
    settings["agentConfig"] = json.loads(config.read_text())["agentConfig"]
    path.write_text(json.dumps(settings))
    other = root / "other"
    run("git", "clone", "-q", "--local", repo, other)
    subprocess.run([binary, "plugin", "add", "--config", path, "--project", "other",
                    "--check", "git --version"], cwd=other, env=env, check=True)
    run(binary, "mcp", "validate", "--config", path)
    assert len(json.loads(path.read_text())["projects"]) == 2
    (repo / "local.txt").write_text("index")
    run("git", "add", "local.txt")
    (repo / "local.txt").write_text("working")
    (repo / ".env").write_text("secret")
    catalog = root / ".opcode/plugins/opcode-local/plugins/opcode"
    spec = json.loads((catalog / ".mcp.json").read_text())["mcpServers"]["opcode"]
    assert (catalog / "skills/delegate/SKILL.md").is_file()

    def client():
        return subprocess.Popen([spec["command"], *spec["args"]], cwd=root, env=env,
                                stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)

    with client() as first, client() as second:
        try:
            task = exercise(stdio_rpc(first), repo, stdio_rpc(second))
            cmd = [binary, "mcp", "apply", task["task_id"], task["revision"], "--config", path]
            run(*cmd, "--dry-run")
            assert not (repo / "hello.txt").exists()
            run(*cmd)
            assert (repo / "hello.txt").read_text() == "hello again\n"
            assert (repo / "local.txt").read_text() == "working"
            assert subprocess.check_output(["git", "show", ":local.txt"], cwd=repo, env=env) == b"index"
        finally:
            for proc in (first, second):
                proc.stdin.close()
                try:
                    proc.wait(timeout=4)
                except subprocess.TimeoutExpired:
                    proc.kill()
    print("PASS shared plugin, two clients, feedback, local apply and index preservation")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp, ThreadingHTTPServer(("127.0.0.1", 0), Model) as fixture:
        fixture.step = 0
        threading.Thread(target=fixture.serve_forever, daemon=True).start()
        try:
            smoke(Path(sys.argv[1]).resolve(), Path(tmp).resolve(), fixture)
        finally:
            fixture.shutdown()
