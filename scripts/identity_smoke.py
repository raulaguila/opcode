"""Disposable Keycloak + Postgres. Exercise the same PKCE flow as the planners."""
import base64
import hashlib
import html
import http.client
import json
from pathlib import Path
import re
import secrets
import socket
import subprocess
import tempfile
from urllib.parse import parse_qs, urlencode, urlsplit

import server_admin as admin
from install_opcode import render_nginx
from opcode_identity import CHATGPT, CLAUDE, RESOURCE, Keycloak, compose_env, new_secrets

DEPLOY = Path(__file__).resolve().parents[1] / "deploy/mcp"
SETTINGS = dict(domain="opcode.example.test", auth="id.example.test", email="user@example.test", callback=CHATGPT)


def check_client(kc, keys, subject, client, redirect):
    verifier = secrets.token_urlsafe(48)
    challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).decode().rstrip("=")
    resource = "https://" + SETTINGS["domain"] + "/mcp"
    params = dict(response_type="code", client_id=client, redirect_uri=redirect, scope="openid opcode",
                  state="fixture", resource=resource, code_challenge=challenge, code_challenge_method="S256")
    oidc = "/realms/opcode/protocol/openid-connect/"
    conn = http.client.HTTPConnection(urlsplit(kc.base).netloc, timeout=20)
    headers = {k: v for k, v in kc.headers.items() if k.startswith("X-Forwarded-")}
    conn.request("GET", oidc + "auth?" + urlencode(params), headers=headers)
    r = conn.getresponse()
    content = r.read().decode()
    assert r.status == 200, r.status
    action = urlsplit(html.unescape(re.search(r'<form[^>]*action="([^"]+)"', content).group(1)))
    headers["Cookie"] = "; ".join(v.split(";")[0] for v in r.headers.get_all("Set-Cookie"))
    headers["Content-Type"] = "application/x-www-form-urlencoded"
    form = urlencode(dict(username="operator", password=keys["operator_initial_password"]))
    conn.request("POST", action.path + "?" + action.query, form, headers)
    r = conn.getresponse()
    r.read()
    assert r.status in (302, 303), r.status
    code = parse_qs(urlsplit(r.headers["Location"]).query)["code"][0]
    conn.close()
    api = Keycloak(kc.host, urlsplit(kc.base).port)
    form = urlencode(dict(client_id=client, client_secret=keys[client], grant_type="authorization_code",
                          code=code, resource=resource, code_verifier=verifier, redirect_uri=redirect))
    token = api.request(oidc + "token", "POST", form.encode())["access_token"]
    api.headers["Authorization"] = "Basic " + base64.b64encode(f"{RESOURCE}:{keys[RESOURCE]}".encode()).decode()
    claims = api.request(oidc + "token/introspect", "POST", urlencode({"token": token}).encode())
    assert claims["active"] and claims["sub"] == subject and "opcode" in claims["scope"].split()
    assert claims["iss"] == "https://" + kc.host + "/realms/opcode"
    assert resource in claims["aud"] and RESOURCE in claims["aud"] and claims["exp"]
    print("PASS", client, "PKCE and token introspection")


def check_nginx(folder):
    cert = Path(folder) / "fullchain.pem"
    key = Path(folder) / "privkey.pem"
    conf = Path(folder) / "nginx.conf"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-subj", "/CN=fixture", "-keyout", key, "-out", cert], check=True, stderr=subprocess.DEVNULL)
    for tls in (False, True):
        conf.write_text(render_nginx(SETTINGS, tls))
        subprocess.run(["docker", "run", "--rm", "--network", "none",
                        "-v", f"{folder}:/etc/letsencrypt/live/opcode-mcp:ro",
                        "-v", f"{conf}:/etc/nginx/conf.d/default.conf:ro",
                        "--entrypoint", "nginx", "nginx:stable", "-t"], check=True)
    print("PASS Nginx HTTP-01 and TLS configurations")


def main():
    with tempfile.TemporaryDirectory() as folder, socket.socket() as sock:
        check_nginx(folder)
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
        sock.close()
        keys = new_secrets()
        env = Path(folder) / ".env"
        env.write_text(compose_env(SETTINGS["auth"], keys, port))
        compose = ["docker", "compose", "-p", "opcode-test-" + secrets.token_hex(6), "--env-file", str(env),
                   "-f", str(DEPLOY / "identity.yaml")]
        try:
            subprocess.run(compose + ["up", "-d"], check=True)
            kc = Keycloak(SETTINGS["auth"], port)
            subject = kc.provision(SETTINGS, keys)
            assert kc.provision(SETTINGS, keys) == subject
            # The real first login asks the operator for a new password interactively.
            kc.request("/admin/realms/opcode/users/" + subject + "/reset-password", "PUT",
                       dict(type="password", temporary=False, value=keys["operator_initial_password"]))
            redirect = "https://chatgpt.com/connector/oauth/fixture"
            kc.update_callback(redirect, keys)
            check_client(kc, keys, subject, "opcode-chatgpt", redirect)
            check_client(kc, keys, subject, "opcode-claude", CLAUDE)
            admin.PRIVATE = admin.ETC = Path(folder)
            admin.Keycloak = lambda host: Keycloak(host, port)
            (admin.ETC / "mcp.env").write_text("OPCODE_MCP_CLIENT_SECRET=" + keys[RESOURCE] + "\n")
            (admin.PRIVATE / "settings.json").write_text(json.dumps(SETTINGS))
            (admin.PRIVATE / "credentials.json").write_text(json.dumps(keys))
            for name in (RESOURCE, "opcode-chatgpt", "opcode-claude"):
                admin.rotate(name)
                new = admin.read(admin.PRIVATE / "credentials.json")
                assert new[name] != keys[name]
                keys = new
            assert keys[RESOURCE] in (admin.ETC / "mcp.env").read_text()
            check_client(kc, keys, subject, "opcode-chatgpt", redirect)
            check_client(kc, keys, subject, "opcode-claude", CLAUDE)
        finally:
            subprocess.run(compose + ["down", "-v"], check=True)


if __name__ == "__main__":
    main()
