#!/usr/bin/env python3
"""Install the single-operator Opcode stack on a dedicated Debian/Ubuntu host."""
import argparse
import fcntl
import grp
import hashlib
import json
import os
from pathlib import Path
import platform
import pwd
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

from opcode_identity import CHATGPT, Keycloak, compose_env, new_secrets, validate_callback

ROOT = Path(__file__).resolve().parents[1]
DEPLOY = ROOT / "deploy/mcp"
PRIVATE = Path("/etc/opcode-install")
SETTINGS = PRIVATE / "settings.json"
KEYS = PRIVATE / "credentials.json"
CONFIG = Path("/etc/opcode")
REPOS = Path("/srv/opcode/repos")
UNIT = Path("/etc/systemd/system")
NGINX = Path("/etc/nginx/conf.d/opcode-mcp.conf")
HOOK = Path("/etc/letsencrypt/renewal-hooks/deploy/opcode-mcp")
CERT = Path("/etc/letsencrypt/live/opcode-mcp")
BINARY = Path("/usr/local/bin/opcode")
OLLAMA = Path("/opt/opcode-ollama")
ADMIN_UNITS = ("opcode-maintenance.service", "opcode-maintenance.timer", "opcode-doctor.service",
               "opcode-doctor.timer", "opcode-alert.service")
OLLAMA_VERSION = "v0.40.22"
OLLAMA_HASHES = {
    "amd64": "6145ff43ff5238ad5ff4ddec271f45ab87e6f068dd6be8c288b95417e78c4bc2",
    "arm64": "4bb660af9bfc4314f88ee6645860b95c261be56a1c8eaf1614cc97330dbaad1a",
}


def args_for(argv):
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--dry-run", action="store_true", help="Validar o plano sem alterar o host")
    mode.add_argument("--resume", action="store_true", help="Retomar a instalação salva")
    mode.add_argument("--verify", action="store_true", help="Verificar os serviços instalados")
    mode.add_argument("--set-chatgpt-redirect", metavar="URL", help="Registrar o retorno do ChatGPT")
    parser.add_argument("--domain", help="Nome DNS do Opcode")
    parser.add_argument("--auth-domain", help="Nome DNS do Keycloak")
    parser.add_argument("--email", help="E-mail do operador e do Certbot")
    parser.add_argument("--model", help="Modelo Ollama com suporte a ferramentas")
    parser.add_argument("--chatgpt-redirect", help="URL de retorno exata exibida pelo ChatGPT")
    parser.add_argument("--project", help="ID de projeto adicional")
    parser.add_argument("--repo", help="URL Git pública HTTPS do projeto adicional")
    parser.add_argument("--check", help="Verificação offline obrigatória desse projeto")
    parser.add_argument("--binary", type=Path, help="Usar um binário Linux já compilado")
    args = parser.parse_args(argv)
    if args.resume or args.verify or args.set_chatgpt_redirect:
        if any((args.domain, args.auth_domain, args.email, args.model, args.chatgpt_redirect, args.binary,
                args.project, args.repo, args.check)):
            parser.error("Use as opções de manutenção separadamente.")
        if args.set_chatgpt_redirect:
            validate_callback(args.set_chatgpt_redirect)
    elif not all((args.domain, args.auth_domain, args.email)):
        parser.error("Informe --domain, --auth-domain e --email.")
    return args


def settings_for(args):
    cfg = dict(domain=args.domain.lower(), auth=args.auth_domain.lower(), email=args.email,
               model=args.model or "qwen2.5-coder:14b", callback=validate_callback(args.chatgpt_redirect or CHATGPT),
               binary=str(args.binary.resolve(strict=True)) if args.binary else "")
    for host in (cfg["domain"], cfg["auth"]):
        if len(host) > 253 or not re.fullmatch(r"(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}", host):
            raise ValueError("Use nomes DNS sem porta, caminho ou protocolo.")
    if cfg["domain"] == cfg["auth"]:
        raise ValueError("Use domínios diferentes para Opcode e Keycloak.")
    if not re.fullmatch(r"[\w.+-]+@[\w.-]+\.[a-zA-Z]{2,63}", cfg["email"]):
        raise ValueError("E-mail inválido.")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._:/-]{0,149}", cfg["model"]) or ".." in cfg["model"]:
        raise ValueError("Identificador do modelo inválido.")
    if any((args.project, args.repo, args.check)):
        if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}", args.project or "") or args.project == "demo":
            raise ValueError("Informe --project com um ID diferente de demo.")
        if not re.fullmatch(r"https://[A-Za-z0-9.-]+/[A-Za-z0-9._/-]+", args.repo or ""):
            raise ValueError("Informe --repo em HTTPS sem credencial nem parâmetros.")
        if not (args.check or "").strip() or len(args.check.encode()) > 4096 or "\x00" in args.check:
            raise ValueError("Informe --check com uma verificação local.")
        cfg["project"] = dict(name=args.project, url=args.repo, check=args.check)
    if cfg["binary"] and not args.binary.is_file():
        raise ValueError("Binário inválido.")
    if not cfg["binary"] and not (ROOT / "go.mod").exists():
        arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(platform.machine())
        bundled = ROOT / "bin" / f"opcode-server-linux-{arch}"
        if not bundled.is_file():
            raise ValueError("Use o pacote da arquitetura do host ou forneça --binary.")
        cfg["binary"] = str(bundled)
    return cfg


def run(*args, **kwargs):
    return subprocess.run([str(a) for a in args], check=True, **kwargs)


def json_text(value):
    return json.dumps(value, indent=2, ensure_ascii=False) + "\n"


def write(path, text, mode=0o600, group="root"):
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as tmp:
        try:
            tmp.write(text)
            tmp.flush()
            os.fchown(tmp.fileno(), 0, grp.getgrnam(group).gr_gid)
            os.fchmod(tmp.fileno(), mode)
            os.fsync(tmp.fileno())
            os.replace(tmp.name, path)
        finally:
            Path(tmp.name).unlink(missing_ok=True)


def settings_and_keys(cfg):
    PRIVATE.mkdir(mode=0o700, exist_ok=True)
    if PRIVATE.is_symlink() or PRIVATE.stat().st_uid != os.geteuid() or PRIVATE.stat().st_mode & 0o077:
        raise RuntimeError("Diretório de instalação deve pertencer ao root e ter modo 0700.")
    if SETTINGS.exists():
        if json.loads(SETTINGS.read_text()) != cfg:
            raise RuntimeError("Configuração diferente da instalação salva. Confira settings.json e use --resume.")
        return json.loads(KEYS.read_text())
    if not KEYS.exists():
        write(KEYS, json_text(new_secrets()))
    write(SETTINGS, json_text(cfg))
    return json.loads(KEYS.read_text())


def preflight(cfg):
    if not Path("/run/systemd/system").is_dir():
        raise RuntimeError("Execute em servidor Linux com systemd ativo.")
    release = platform.freedesktop_os_release()
    distro = release["ID"], release["VERSION_ID"]
    if distro not in (("debian", "13"), ("ubuntu", "24.04"), ("ubuntu", "26.04")):
        raise RuntimeError("Use Debian 13 ou Ubuntu 24.04/26.04.")
    if platform.machine() not in ("x86_64", "aarch64"):
        raise RuntimeError("Arquitetura esperada amd64 ou arm64.")
    for host in (cfg["domain"], cfg["auth"]):
        socket.getaddrinfo(host, 443, type=socket.SOCK_STREAM)
    if not SETTINGS.exists():
        if shutil.which("docker") and subprocess.run(["docker", "info"], stdout=subprocess.DEVNULL,
                                                      stderr=subprocess.DEVNULL).returncode == 0:
            resources = (("ps", "-aq", "--filter", "label=com.docker.compose.project=opcode-identity"),
                         ("volume", "ls", "-q", "--filter", "name=^opcode-identity_data$"))
            for query in resources:
                if run("docker", *query, capture_output=True).stdout.strip():
                    raise RuntimeError("Já existe uma instalação Docker opcode-identity.")
        for path in (CONFIG, NGINX, OLLAMA, HOOK, CERT, BINARY, Path("/srv/opcode"),
                     UNIT / "opcode-mcp.service", UNIT / "opcode-ollama.service", *(UNIT / name for name in ADMIN_UNITS)):
            if os.path.lexists(path):
                raise RuntimeError(f"{path} já existe. Use um servidor dedicado sem instalação anterior.")
        for name in ("opcode", "opcode-ollama"):
            if account_exists(name):
                raise RuntimeError(f"A conta {name} já existe.")
        for port in (80, 443, 4097, 11434, 18080):
            with socket.socket() as s:
                try:
                    s.bind(("0.0.0.0", port))
                except OSError as exc:
                    raise RuntimeError(f"Porta TCP {port} ocupada.") from exc
    return release["ID"]


def account_exists(name):
    try:
        pwd.getpwnam(name)
        return True
    except KeyError:
        return False


def dependencies(distro):
    packages = ["nginx", "certbot", "ca-certificates", "curl", "git", "bash", "util-linux", "bubblewrap", "ripgrep",
                "zstd", "openssl", "jq"]
    if not shutil.which("docker"):
        packages.append("docker.io")
    if not shutil.which("docker") or subprocess.run(["docker", "compose", "version"]).returncode:
        packages.append("docker-compose-v2" if distro == "ubuntu" else "docker-compose")
    run("apt-get", "update")
    run("apt-get", "install", "-y", *packages)
    run("systemctl", "enable", "--now", "docker")
    run("docker", "compose", "version")


def accounts():
    for name, home in (("opcode", "/srv/opcode"), ("opcode-ollama", "/var/lib/opcode-ollama")):
        if not account_exists(name):
            run("useradd", "--system", "--user-group", "--no-create-home", "--home-dir", home,
                "--shell", "/usr/sbin/nologin", name)
        user = pwd.getpwnam(name)
        if not user.pw_uid or user.pw_dir != home or user.pw_shell != "/usr/sbin/nologin":
            raise RuntimeError(f"Conta {name} incompatível.")
    for group in ("render", "video"):
        try:
            grp.getgrnam(group)
        except KeyError:
            continue
        run("usermod", "-aG", group, "opcode-ollama")
    run("install", "-d", "-m", "0750", "-o", "root", "-g", "opcode", CONFIG, REPOS.parent)
    run("install", "-d", "-m", "0700", "-o", "opcode", "-g", "opcode", REPOS, "/srv/opcode/tasks")
    probe = ["runuser", "-u", "opcode", "--", "bwrap", "--unshare-all", "--ro-bind", "/", "/", "--", "/bin/true"]
    if subprocess.run(probe, stderr=subprocess.DEVNULL).returncode:
        vendor = Path("/usr/share/apparmor/extra-profiles/bwrap-userns-restrict")
        profile = Path("/etc/apparmor.d/bwrap-userns-restrict")
        if Path("/proc/sys/kernel/apparmor_restrict_unprivileged_userns").is_file() and not profile.exists():
            run("apt-get", "install", "-y", "apparmor-profiles")
            if vendor.is_file() and not profile.exists():
                run("install", "-m", "0644", vendor, profile)
                run("apparmor_parser", "-r", profile)
        run(*probe)


def build(cfg):
    if BINARY.exists():
        run(BINARY, "mcp", "serve", "--help", stdout=subprocess.DEVNULL)
        return
    with tempfile.TemporaryDirectory(dir=BINARY.parent) as tmp:
        target = Path(tmp) / "opcode"
        if cfg["binary"]:
            shutil.copyfile(cfg["binary"], target)
        else:
            with target.open("wb") as out:
                run("docker", "run", "--rm", "-v", f"{ROOT}:/src:ro", "-w", "/src", "-e", "CGO_ENABLED=0",
                    "golang:1.27-bookworm", "sh", "-ec",
                    "go build -buildvcs=false -trimpath -o /tmp/opcode . && cat /tmp/opcode", stdout=out)
        target.chmod(0o755)
        run(target, "mcp", "serve", "--help", stdout=subprocess.DEVNULL)
        target.replace(BINARY)


def demo():
    repo = REPOS / "demo"
    if (repo / ".git").is_dir() and subprocess.run(
        ["runuser", "-u", "opcode", "--", "git", "-C", repo, "rev-parse", "--verify", "HEAD"],
        stdout=subprocess.DEVNULL,
    ).returncode == 0:
        return
    # Only the service account writes into repositories, even during recovery.
    run("runuser", "-u", "opcode", "--", "bash", "-eu", "-c", """
        cd /srv/opcode/repos
        mkdir -p demo
        cd demo
        git init -q -b main
        mkdir -p scripts
        test -e README.md || echo '# Demo' > README.md
        test -e scripts/test.sh || echo 'test -s README.md' > scripts/test.sh
        git add README.md scripts/test.sh
        git -c user.name=Opcode -c user.email=opcode@localhost commit -qm 'Initial demo'
    """)


def clone_project(project):
    path = REPOS / project["name"]
    git = ["runuser", "-u", "opcode", "--", "git", "-c", "core.hooksPath=/dev/null",
           "-c", "credential.interactive=false", "-c", "http.followRedirects=false"]
    if not path.exists():
        run(*git, "clone", "--", project["url"], path, stdin=subprocess.DEVNULL)
    if path.is_symlink() or not (path / ".git").is_dir():
        raise RuntimeError("Clone inválido. Confira o diretório do projeto.")
    origin = run(*git, "-C", path, "remote", "get-url", "origin", capture_output=True, text=True)
    if origin.stdout.strip() != project["url"]:
        raise RuntimeError("O origin do clone existente é diferente do solicitado.")
    run(*git, "-C", path, "rev-parse", "--verify", "HEAD", stdout=subprocess.DEVNULL)


def wait_json(url, attempts=30):
    for _ in range(attempts):
        try:
            with urllib.request.urlopen(url, timeout=5) as res:
                return json.load(res)
        except OSError:
            time.sleep(2)
    raise RuntimeError(f"Serviço indisponível em {url}")


def install_ollama(model):
    if not OLLAMA.exists():
        arch = "amd64" if platform.machine() == "x86_64" else "arm64"
        url = f"https://github.com/ollama/ollama/releases/download/{OLLAMA_VERSION}/ollama-linux-{arch}.tar.zst"
        with tempfile.TemporaryDirectory(dir="/opt") as tmp:
            archive = Path(tmp) / "package.tar.zst"
            run("curl", "--proto", "=https", "--proto-redir", "=https", "--retry", "3", "-fsSL", url, "-o", archive)
            digest = hashlib.sha256()
            with archive.open("rb") as f:
                for chunk in iter(lambda: f.read(1 << 20), b""):
                    digest.update(chunk)
            if digest.hexdigest() != OLLAMA_HASHES[arch]:
                raise RuntimeError("SHA256 do Ollama inválido.")
            target = Path(tmp) / "ollama"
            target.mkdir(mode=0o755)
            run("tar", "--zstd", "--no-same-owner", "-xf", archive, "-C", target)
            if not (target / "bin/ollama").is_file():
                raise RuntimeError("Pacote Ollama inesperado.")
            target.replace(OLLAMA)
    write(UNIT / "opcode-ollama.service", (DEPLOY / "ollama.service").read_text(), 0o644)
    run("systemctl", "daemon-reload")
    run("systemctl", "enable", "--now", "opcode-ollama")
    wait_json("http://127.0.0.1:11434/api/tags")
    run("runuser", "-u", "opcode-ollama", "--", OLLAMA / "bin/ollama", "pull", model)
    verify_model(model)


def verify_model(model):
    req = urllib.request.Request("http://127.0.0.1:11434/api/show", json.dumps({"model": model}).encode(),
                                 {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=30) as res:
        if "tools" not in json.load(res).get("capabilities", []):
            raise RuntimeError("O modelo selecionado não declara suporte a ferramentas.")


def server_config(cfg, subject):
    server = json.loads((ROOT / "examples/mcp-remote.json").read_text())
    issuer = "https://" + cfg["auth"] + "/realms/opcode"
    server["listen"] = "127.0.0.1:4097"
    server["oauth"].update(resource=f"https://{cfg['domain']}/mcp", issuer=issuer, subject=subject,
                           introspection=issuer + "/protocol/openid-connect/token/introspect")
    if project := cfg.get("project"):
        server["projects"][project["name"]] = {
            "root": str(REPOS / project["name"]), "publish": False,
            "checks": {"test": {"command": project["check"], "timeout": 120000}},
        }
    return server


def configure(cfg, keys, subject):
    agent = json.loads((ROOT / "examples/mcp-agent.json").read_text())
    agent["models"]["local.coder"]["api_model"] = cfg["model"]
    server = server_config(cfg, subject)
    for name, data in (("agent.json", agent), ("server.json", server)):
        path = CONFIG / name
        if not path.exists():
            write(path, json_text(data), 0o640, "opcode")
        elif name == "server.json":
            existing = json.loads(path.read_text())
            if existing["oauth"] != server["oauth"] or existing["listen"] != server["listen"]:
                raise RuntimeError("OAuth ou endereço local mudou. Revise server.json.")
    if not (CONFIG / "mcp.env").exists():
        write(CONFIG / "mcp.env", f"OPCODE_MCP_CLIENT_SECRET={keys['opcode-resource']}\n")
    for unit in ADMIN_UNITS:
        write(UNIT / unit, (DEPLOY / unit).read_text(), 0o644)
    write(UNIT / "opcode-mcp.service", (DEPLOY / "opcode-mcp.service").read_text(), 0o644)


def start_identity(cfg, keys):
    write(PRIVATE / ".env", compose_env(cfg["auth"], keys))
    write(PRIVATE / "compose.yaml", (DEPLOY / "identity.yaml").read_text())
    run("docker", "compose", "-p", "opcode-identity", "--env-file", PRIVATE / ".env",
        "-f", PRIVATE / "compose.yaml", "up", "-d")
    return Keycloak(cfg["auth"]).provision(cfg, keys)


def render_nginx(cfg, tls):
    template = (DEPLOY / "https.conf.in").read_text()
    if not tls:
        template = template.split("# TLS")[0]
    return template.replace("@DOMAIN@", cfg["domain"]).replace("@AUTH@", cfg["auth"])


def apply_nginx(text):
    before = NGINX.read_text() if NGINX.exists() else None
    write(NGINX, text, 0o644)
    try:
        run("nginx", "-t")
        run("systemctl", "enable", "--now", "nginx")
        run("systemctl", "reload", "nginx")
    except subprocess.CalledProcessError:
        if before is None:
            NGINX.unlink()
        else:
            write(NGINX, before, 0o644)
        raise


def certificates(cfg):
    webroot = Path("/var/www/opcode-acme")
    webroot.mkdir(parents=True, exist_ok=True)
    if not (CERT / "fullchain.pem").is_file():
        apply_nginx(render_nginx(cfg, False))
    run("certbot", "certonly", "--non-interactive", "--agree-tos", "--email", cfg["email"],
        "--webroot", "-w", webroot, "--keep-until-expiring", "--cert-name", "opcode-mcp",
        "-d", cfg["domain"], "-d", cfg["auth"])
    HOOK.parent.mkdir(parents=True, exist_ok=True)
    write(HOOK, (DEPLOY / "renew.sh").read_text(), 0o750)
    if any(not (CONFIG / f).exists() or (CERT / f).read_bytes() != (CONFIG / f).read_bytes()
           for f in ("privkey.pem", "fullchain.pem")):
        run(HOOK, env=dict(os.environ, RENEWED_LINEAGE=str(CERT)))
    apply_nginx(render_nginx(cfg, True))
    run("systemctl", "enable", "--now", "certbot.timer")


def verify(cfg):
    for service in ("opcode-mcp", "opcode-ollama", "nginx", "certbot.timer"):
        run("systemctl", "is-active", "--quiet", service)
    model = json.loads((CONFIG / "agent.json").read_text())["models"]["local.coder"]["api_model"]
    verify_model(model)
    base = "https://" + cfg["domain"]
    issuer = "https://" + cfg["auth"] + "/realms/opcode"
    discovery = wait_json(issuer + "/.well-known/openid-configuration")
    if discovery["issuer"] != issuer or discovery["introspection_endpoint"] != issuer + "/protocol/openid-connect/token/introspect":
        raise RuntimeError("Descoberta do Keycloak inválida.")
    metadata = wait_json(base + "/.well-known/oauth-protected-resource/mcp")
    if metadata["resource"] != base + "/mcp" or metadata["authorization_servers"] != [issuer]:
        raise RuntimeError("Descoberta MCP inválida.")
    try:
        with urllib.request.urlopen(base + "/mcp", timeout=10):
            pass
    except urllib.error.HTTPError as exc:
        if exc.code == 401 and "resource_metadata=" in exc.headers.get("WWW-Authenticate", ""):
            print("OK — Ollama, Keycloak, descoberta MCP e desafio OAuth em", base + "/mcp")
            return
        raise
    raise RuntimeError("O servidor MCP não recusou o acesso anônimo.")


def install(cfg):
    distro = preflight(cfg)
    keys = settings_and_keys(cfg)
    print("1/6  Dependências e isolamento", flush=True)
    dependencies(distro)
    accounts()
    print("2/6  Binário e projeto de demonstração", flush=True)
    build(cfg)
    demo()
    if cfg.get("project"):
        clone_project(cfg["project"])
    print("3/6  Ollama e modelo local", flush=True)
    install_ollama(cfg["model"])
    print("4/6  PostgreSQL, Keycloak e clientes OAuth", flush=True)
    subject = start_identity(cfg, keys)
    configure(cfg, keys, subject)
    print("5/6  Certificado, HTTPS e renovação", flush=True)
    certificates(cfg)
    run("systemctl", "daemon-reload")
    run("systemctl", "enable", "--now", "opcode-mcp")
    print("6/6  Verificação dos serviços", flush=True)
    verify(cfg)
    run("systemctl", "enable", "--now", "opcode-doctor.timer")
    print("Credenciais privadas em", KEYS)
    print("Conecte os clientes com o usuário operator. Troque a senha no primeiro login.")


def main(argv):
    args = args_for(argv)
    if args.dry_run:
        cfg = settings_for(args)
        print(json_text({"mcp": server_config(cfg, "UUID_DO_OPERADOR"),
                         "ollama": cfg["model"], "callback": cfg["callback"],
                         "binario": cfg["binary"] or "compilar em Docker",
                         "portas_publicas": [80, 443], "portas_locais": [4097, 11434, 18080]}))
        return
    if os.geteuid() != 0:
        raise RuntimeError("Use sudo para instalar ou administrar o serviço.")
    os.environ.clear()
    os.environ.update(PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
                      HOME="/root", LANG="C.UTF-8", DEBIAN_FRONTEND="noninteractive")
    os.umask(0o022)
    with open("/run/opcode-install.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        cfg = settings_for(args) if args.domain else json.loads(SETTINGS.read_text())
        os.chdir("/")
        if args.set_chatgpt_redirect:
            Keycloak(cfg["auth"]).update_callback(args.set_chatgpt_redirect, json.loads(KEYS.read_text()))
            cfg["callback"] = args.set_chatgpt_redirect
            write(SETTINGS, json_text(cfg))
            print("Retorno OAuth do ChatGPT atualizado.")
        elif args.verify:
            verify(cfg)
        else:
            install(cfg)


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (RuntimeError, OSError, ValueError, KeyError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Erro — {exc}")
