"""Provision the private Keycloak instance. Never print credentials or HTTP bodies."""
import json
import re
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request

CHATGPT = "https://chatgpt.com/connector_platform_oauth_redirect"
CLAUDE = "https://claude.ai/api/mcp/auth_callback"
RESOURCE = "opcode-resource"


def validate_callback(url):
    if url != CHATGPT and not re.fullmatch(r"https://chatgpt\.com/connector/oauth/[a-zA-Z0-9_~-][a-zA-Z0-9._~-]*", url):
        raise ValueError("Use a URL de retorno de produção exata exibida pelo ChatGPT.")
    return url


def new_secrets():
    return {name: secrets.token_hex(32) for name in (
        "db", "bootstrap", "operator_initial_password", RESOURCE, "opcode-chatgpt", "opcode-claude",
    )}


def compose_env(auth, keys, port=18080):
    return (f"AUTH_DOMAIN={auth}\nAUTH_PORT={port}\n"
            f"DB_PASSWORD={keys['db']}\nBOOTSTRAP_PASSWORD={keys['bootstrap']}\n")


def audience(name, key, value):
    return {"name": name, "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
            "config": {key: value, "access.token.claim": "true", "introspection.token.claim": "true",
                       "id.token.claim": "false"}}


def realm(domain, email, callback, keys):
    clients = []
    for name, url in [(RESOURCE, None), ("opcode-chatgpt", validate_callback(callback)),
                      ("opcode-claude", CLAUDE)]:
        clients.append({
            "clientId": name, "protocol": "openid-connect", "enabled": True,
            "clientAuthenticatorType": "client-secret", "secret": keys[name], "publicClient": False,
            "redirectUris": [url] if url else [], "standardFlowEnabled": bool(url),
            "directAccessGrantsEnabled": False, "implicitFlowEnabled": False, "serviceAccountsEnabled": False,
            "attributes": {"pkce.code.challenge.method": "S256"} if url else {},
            "defaultClientScopes": ["basic", "profile", "email", "opcode"] if url else ["basic"],
            "optionalClientScopes": ["offline_access"] if url else [],
        })
    scope = {
        "name": "opcode", "protocol": "openid-connect",
        "attributes": {"include.in.token.scope": "true", "display.on.consent.screen": "true"},
        "protocolMappers": [
            audience("MCP resource", "included.custom.audience", f"https://{domain}/mcp"),
            audience("Introspection", "included.client.audience", RESOURCE),
        ],
    }
    return {
        "realm": "opcode", "enabled": True, "registrationAllowed": False,
        "bruteForceProtected": True, "sslRequired": "external",
        "clients": clients, "clientScopes": [scope],
        "users": [{"username": "operator", "enabled": True, "email": email, "firstName": "Opcode",
                   "lastName": "Operator", "credentials": [{"type": "password", "temporary": True,
                                                            "value": keys["operator_initial_password"]}]}],
    }


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


class Keycloak:
    def __init__(self, host, port=18080):
        self.host = host
        self.base = f"http://127.0.0.1:{port}"
        self.headers = {"X-Forwarded-Proto": "https", "X-Forwarded-Host": host, "X-Forwarded-Port": "443"}
        self.http = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

    def request(self, path, method="GET", body=None, missing=False):
        headers = dict(self.headers)
        if isinstance(body, dict):
            body = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(self.base + path, body, headers, method=method)
        try:
            with self.http.open(req, timeout=20) as response:
                data = response.read()
                return json.loads(data) if data else None
        except urllib.error.HTTPError as exc:
            if missing and exc.code == 404:
                return None
            raise RuntimeError(f"Keycloak {method} {path} HTTP {exc.code}") from None

    def login(self, keys, attempts=90):
        for _ in range(attempts):
            try:
                doc = self.request("/realms/master/.well-known/openid-configuration")
                if doc["issuer"] != f"https://{self.host}/realms/master":
                    raise ValueError("Emissor inesperado no Keycloak.")
                break
            except (OSError, RuntimeError):
                time.sleep(2)
        else:
            raise RuntimeError("Keycloak indisponível. Confira o serviço de identidade.")
        form = urllib.parse.urlencode({"grant_type": "password", "client_id": "admin-cli",
                                       "username": "opcode-bootstrap", "password": keys["bootstrap"]})
        token = self.request("/realms/master/protocol/openid-connect/token", "POST", form.encode())
        self.headers["Authorization"] = "Bearer " + token["access_token"]

    def provision(self, settings, keys):
        self.login(keys)
        config = realm(settings["domain"], settings["email"], settings["callback"], keys)
        # Importing a custom clientScopes array at realm creation replaces Keycloak's
        # built-in scopes, including the basic scope that supplies the subject.
        scope = config.pop("clientScopes")[0]
        clients = config.pop("clients")
        if self.request("/admin/realms/opcode", missing=True) is None:
            self.request("/admin/realms", "POST", config)
        scopes = self.request("/admin/realms/opcode/client-scopes")
        if not any(s["name"] == "opcode" for s in scopes):
            self.request("/admin/realms/opcode/client-scopes", "POST", scope)
        for client in clients:
            name = client["clientId"]
            if not self.request("/admin/realms/opcode/clients?clientId=" + name):
                self.request("/admin/realms/opcode/clients", "POST", client)
            self.client(name, keys)
        users = self.request("/admin/realms/opcode/users?username=operator&exact=true")
        if len(users) != 1 or not users[0]["enabled"]:
            raise RuntimeError("Usuário operator indisponível.")
        return users[0]["id"]

    def client(self, name, keys):
        result = self.request("/admin/realms/opcode/clients?clientId=" + name)
        if len(result) != 1:
            raise RuntimeError("Cliente OAuth ausente ou ambíguo.")
        path = "/admin/realms/opcode/clients/" + result[0]["id"]
        secret = self.request(path + "/client-secret")
        if not secrets.compare_digest(secret["value"], keys[name]):
            raise RuntimeError("Cliente existente pertence a outra instalação ou teve seu segredo alterado.")
        return path

    def update_callback(self, url, keys):
        validate_callback(url)
        self.login(keys)
        path = self.client("opcode-chatgpt", keys)
        config = self.request(path)
        config["redirectUris"] = [url]
        self.request(path, "PUT", config)
        self.client("opcode-chatgpt", keys)
        if self.request(path)["redirectUris"] != [url]:
            raise RuntimeError("O retorno do ChatGPT não foi atualizado.")
