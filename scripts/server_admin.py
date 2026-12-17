"""Single-host administration for the systemd installation. Embedded in opcode."""
import argparse
import contextlib
import datetime
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import time
import urllib.request
from urllib.parse import urlsplit
import shutil
import subprocess
import sys
import tempfile
import uuid

if "Keycloak" not in globals():
    from opcode_identity import Keycloak

ETC = Path("/etc/opcode")
PRIVATE = Path("/etc/opcode-install")
CONFIG = ETC / "server.json"
HOME = Path("/srv/opcode")
BACKUPS = Path("/var/backups/opcode")
BIN = Path("/usr/local/bin/opcode")
PREVIOUS = BIN.with_name("opcode.previous")
MCP = "opcode-mcp.service"
ID = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}")
SHA = re.compile(r"[0-9a-f]{64}")


def call(*args, **kw):
    return subprocess.run([str(a) for a in args], check=True, **kw)


def compose(*args, **kw):
    return call("docker", "compose", "-p", "opcode-identity", "--env-file", PRIVATE / ".env",
                "-f", PRIVATE / "compose.yaml", *args, **kw)


def service(*args):
    call("systemctl", *args, MCP)


def active():
    return subprocess.run(["systemctl", "is-active", "--quiet", MCP]).returncode == 0


def read(path):
    return json.loads(path.read_text())


def write_private(path, data):
    info = path.lstat()
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        try:
            f.write(data)
            os.fchown(f.fileno(), info.st_uid, info.st_gid)
            os.fchmod(f.fileno(), info.st_mode & 0o777)
            f.flush()
            os.fsync(f.fileno())
            os.replace(f.name, path)
        finally:
            Path(f.name).unlink(missing_ok=True)


def tasks(*, recovery=False):
    for item in (HOME / "tasks").glob("*/task.json"):
        name = item.parent.name
        try:
            if str(uuid.UUID(name)) != name:
                continue
        except ValueError:
            continue
        try:
            task = read(item)
            if task["task_id"] != name or task["state"] not in (
                    "queued", "running", "interrupted", "cancelled", "failed",
                    "review", "needs_changes", "committed", "pushed"):
                raise ValueError("registro inconsistente")
        except (OSError, ValueError, KeyError, TypeError) as exc:
            if not recovery:
                raise RuntimeError(f"Tarefa ilegível {name}. Use o backup de recuperação.") from exc
            print(f"Tarefa ilegível {name}. Preservando arquivos para recuperação.", file=sys.stderr)
            continue
        yield task


def idle(*, recovery=False):
    if any(t["state"] in ("running", "queued") for t in tasks(recovery=recovery)):
        raise RuntimeError("Há tarefas em curso. Aguarde a conclusão antes da manutenção.")


@contextlib.contextmanager
def stopped_executor():
    # Confirm the unit stopped and hold the same flock as the Go service
    # against independent workers, including an operator running a resume.
    state = call("systemctl", "show", "--property=ActiveState", "--value", MCP,
                 stdout=subprocess.PIPE, text=True).stdout.strip()
    if state not in ("inactive", "failed"):
        raise RuntimeError("Não foi possível confirmar a parada do serviço.")
    path = HOME / "tasks" / ".server.lock"
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        # A first installation may have no task directory yet.
        if (HOME / "tasks").exists():
            raise RuntimeError("Não foi possível verificar a trava dos executores.") from None
        yield
        return
    with os.fdopen(fd, "rb") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise RuntimeError("Ainda há um executor em curso.") from None
        yield


@contextlib.contextmanager
def maintenance(*, recovery=False):
    running = active()
    if running:
        idle(recovery=recovery)
        service("stop")
    try:
        with stopped_executor() if recovery else contextlib.nullcontext():
            yield
    finally:
        if running:
            service("start")


def git(path, *args):
    return call("runuser", "-u", "opcode", "--", "git", "-c", "core.hooksPath=/dev/null",
                "-c", "core.fsmonitor=false", "-c", "protocol.ext.allow=never",
                "-C", path, *args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, text=True).stdout.strip()


def checks(specs):
    values = {}
    for spec in specs:
        name, _, cmd = spec.partition("=")
        if not ID.fullmatch(name) or name in values or not cmd.strip() or len(cmd.encode()) > 4096:
            raise ValueError("Use NOME=COMANDO para cada verificação.")
        values[name] = {"command": cmd, "timeout": 120000}
    if not 1 <= len(values) <= 16:
        raise ValueError("Defina de 1 a 16 verificações.")
    return values


def project(args):
    cfg = read(CONFIG)
    projects = cfg["projects"]
    if args.action == "list":
        print(json.dumps(projects, indent=2))
        return
    if not ID.fullmatch(args.id):
        raise ValueError("ID inválido")
    if args.action != "add" and args.id not in projects:
        raise ValueError("Projeto desconhecido")
    root = HOME / "repos" / args.id
    if args.action == "checks" and not args.check:
        print(json.dumps(projects[args.id]["checks"], indent=2))
        return
    if args.action == "add":
        if args.id in projects or len(projects) >= 64:
            raise ValueError("ID ocupado ou limite de projetos atingido")
        entry = dict(root=str(root), publish=False, checks=checks(args.check))
        if args.repo:
            if root.exists() or not re.fullmatch(r"https://[A-Za-z0-9.-]+/[A-Za-z0-9._/-]+", args.repo):
                raise ValueError("Informe uma URL Git HTTPS sem credenciais e um destino novo.")
            git(root.parent, "clone", "--", args.repo, root)
        if root.resolve() != root or git(root, "rev-parse", "--show-toplevel") != str(root):
            raise ValueError("Clone dedicado obrigatório")
        git(root, "rev-parse", "--verify", "HEAD")
        projects[args.id] = entry
    elif args.action == "remove":
        if len(projects) == 1:
            raise ValueError("Mantenha pelo menos um projeto.")
        del projects[args.id]  # Never delete a checkout or task when unregistering it.
    elif args.action == "checks":
        projects[args.id]["checks"] = checks(args.check)
    elif args.action == "sync":
        if str(root) != projects[args.id]["root"] or root.resolve() != root or git(root, "status", "--porcelain"):
            raise ValueError("A sincronização exige um clone limpo e dedicado.")
        with maintenance():
            git(root, "pull", "--ff-only", "--no-rebase", "--no-recurse-submodules")
        print(git(root, "rev-parse", "HEAD"))
        return
    previous = CONFIG.read_bytes()
    running = active()
    with maintenance():
        try:
            write_private(CONFIG, json.dumps(cfg, indent=2).encode() + b"\n")
            call("runuser", "-u", "opcode", "--", BIN, "mcp", "validate", "--config", CONFIG)
        except Exception:
            write_private(CONFIG, previous)
            raise
    if running:
        try:
            check_ready()
        except Exception:
            write_private(CONFIG, previous)
            service("restart")
            raise
    print("Configuração atualizada", args.id)


def protected(directory):
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    info = directory.lstat()
    if directory.is_symlink() or info.st_uid != os.geteuid() or info.st_mode & 0o077:
        raise ValueError("Diretório privado obrigatório")


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1048576), b""):
            h.update(block)
    return h.hexdigest()


def ticket_exclusions():
    # Only the two authorizations immediately below a task UUID are transient.
    uuid_glob = "-".join("[0-9a-f]" * n for n in (8, 4, 4, 4, 12))
    directory = (HOME / "tasks" / uuid_glob).relative_to("/")
    return ["--anchored", "--no-wildcards-match-slash",
            *(f"--exclude={directory}/{action}.approval" for action in ("commit", "push"))]


def backup():
    protected(BACKUPS)
    name = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%SZ-") + secrets.token_hex(4)
    with tempfile.TemporaryDirectory(dir=BACKUPS) as tmp:
        stage = Path(tmp)
        with (stage / "keycloak.dump").open("wb") as out:
            compose("exec", "-T", "db", "pg_dump", "-U", "keycloak", "-Fc", "keycloak", stdout=out)
        call("tar", "-cpf", stage / "data.tar", "-C", "/", *ticket_exclusions(),
             "--exclude=etc/opcode-install/opcode.next", "--exclude=etc/opcode-install/update.json",
             str(ETC).lstrip("/"), str(PRIVATE).lstrip("/"), str(HOME).lstrip("/"))
        manifest = {n: digest(stage / n) for n in ("data.tar", "keycloak.dump")}
        (stage / "manifest.json").write_text(json.dumps(manifest))
        stage.rename(BACKUPS / name)
    print("Backup", name)
    return name


def check_backup(name):
    if not re.fullmatch(r"[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}", name):
        raise ValueError("ID de backup inválido")
    folder = BACKUPS / name
    if not folder.is_dir() or folder.is_symlink():
        raise ValueError("Backup inexistente")
    protected(BACKUPS)
    protected(folder)
    manifest = read(folder / "manifest.json")
    for file in ("keycloak.dump", "data.tar"):
        if (folder / file).is_symlink() or digest(folder / file) != manifest[file]:
            raise ValueError("Backup corrompido")
    return folder


def restore(folder):
    # Only accept archives created under the root-only local backup directory.
    compose("stop", "keycloak")
    try:
        with tempfile.TemporaryDirectory(dir=BACKUPS) as d:
            call("tar", "-xpf", folder / "data.tar", "-C", d, *ticket_exclusions())
            paths = [ETC, PRIVATE, HOME]
            suffix = ".old-" + secrets.token_hex(8)
            moved = []
            try:
                for dest in paths:
                    src = Path(d) / dest.relative_to("/")
                    if not src.is_dir() or src.is_symlink():
                        raise ValueError("Backup incompleto")
                    old = dest.with_name(dest.name + suffix)
                    with tempfile.TemporaryDirectory(dir=dest.parent) as parent:
                        staged = Path(parent) / "new"
                        call("cp", "-a", src, staged)
                        dest.rename(old)
                        moved.append((dest, old))
                        staged.rename(dest)
                with (folder / "keycloak.dump").open("rb") as source:
                    compose("exec", "-T", "db", "pg_restore", "--exit-on-error", "--clean", "--if-exists",
                            "--single-transaction", "-U", "keycloak", "-d", "keycloak", stdin=source)
            except Exception:
                for dest, old in reversed(moved):
                    if dest.exists():
                        shutil.rmtree(dest)
                    old.rename(dest)
                raise
            for _, old in moved:
                shutil.rmtree(old)
    finally:
        compose("start", "keycloak")


def checked_update(source, checksum):
    if not SHA.fullmatch(checksum) or not source.is_file() or source.is_symlink():
        raise ValueError("Binário e SHA256 obrigatórios.")
    with tempfile.TemporaryDirectory(dir=BIN.parent) as d:
        target = Path(d) / "opcode"
        shutil.copyfile(source, target)
        if digest(target) != checksum:
            raise ValueError("SHA256 divergente")
        target.chmod(0o755)
        call(target, "mcp", "serve", "--help", stdout=subprocess.DEVNULL)
        running = active()
        if running:
            idle()
            service("stop")
        try:
            shutil.copy2(BIN, Path(d) / "last")
            (Path(d) / "last").replace(PREVIOUS)
            target.replace(BIN)
            if running:
                service("start")
                check_ready()
        except Exception:
            if not target.exists():
                shutil.copy2(PREVIOUS, target)
                target.replace(BIN)
            if running:
                service("restart")
            raise


def check_ready():
    cfg = read(CONFIG)
    resource = cfg["oauth"]["resource"]
    metadata = resource[:-4] + "/.well-known/oauth-protected-resource/mcp"
    for _ in range(10):
        try:
            with urllib.request.urlopen(metadata, timeout=4) as response:
                if json.load(response)["resource"] == resource and active():
                    return
        except (OSError, ValueError, KeyError):
            pass
        time.sleep(1)
    raise RuntimeError("MCP não respondeu à verificação de saúde")


def rotate(name):
    path = PRIVATE / "credentials.json"
    keys = read(path)
    kc = Keycloak(read(PRIVATE / "settings.json")["auth"])
    kc.login(keys)
    client = kc.client(name, keys)
    current = kc.request(client)
    # Save the candidate before contacting the issuer for crash recovery.
    pending = PRIVATE / "rotation.pending"
    candidate = secrets.token_hex(32)
    with pending.open("x") as output:
        output.write(json.dumps({"client": name, "new": candidate, "old": keys[name]}))
    current["secret"] = candidate
    kc.request(client, "PUT", current)
    keys[name] = candidate
    kc.client(name, keys)
    write_private(path, json.dumps(keys, indent=2).encode())
    if name == "opcode-resource":
        env = ETC / "mcp.env"
        data = re.sub(r"(?m)^OPCODE_MCP_CLIENT_SECRET=.*$", "OPCODE_MCP_CLIENT_SECRET=" + candidate, env.read_text())
        write_private(env, data.encode())
    pending.unlink()
    print("Credencial atualizada em", path)


def prune(days, apply):
    if days < 1:
        raise ValueError("Retenção mínima de um dia.")
    projects = read(CONFIG)["projects"]
    for t in tasks():
        if t["state"] != "pushed" or t["project"] not in projects:
            continue
        updated = datetime.datetime.fromisoformat(t["updated"].replace("Z", "+00:00"))
        if time.time() - updated.timestamp() < days * 86400:
            continue
        work = HOME / "tasks" / t["task_id"] / "work"
        if not work.is_dir() or work.is_symlink():
            continue
        root = projects[t["project"]]["root"]
        if git(work, "rev-parse", "--show-toplevel") != str(work):
            continue
        if git(work, "rev-parse", "HEAD") not in (t["request"]["base"], t["commit"]):
            continue
        if git(work, "rev-parse", "--abbrev-ref", "HEAD") != "HEAD":
            continue
        if git(root, "rev-parse", "refs/heads/opcode/" + t["task_id"]) != t["commit"]:
            continue
        if git(work, "diff", "--no-ext-diff", "--no-textconv", "--name-only", t["commit"], "--"):
            continue
        if git(work, "ls-files", "--others") or git(work, "write-tree") != t["revision"]:
            continue
        print("Limpar" if apply else "Elegível", work)
        if apply:
            # Align only the detached HEAD to its published tree. Never force removal.
            git(work, "update-ref", "--no-deref", "HEAD", t["commit"], git(work, "rev-parse", "HEAD"))
            git(root, "worktree", "remove", "--", work)


def doctor():
    call("nginx", "-t")
    for unit in ("nginx", "opcode-ollama", "certbot.timer"):
        try:
            call("systemctl", "is-active", "--quiet", unit)
        except subprocess.CalledProcessError as exc:
            raise RuntimeError(f"Unidade inativa ou indisponível {unit}") from exc
    call("runuser", "-u", "opcode", "--", BIN, "mcp", "validate", "--config", CONFIG)
    call("runuser", "-u", "opcode", "--", "bwrap", "--unshare-all", "--ro-bind", "/", "/", "--", "/bin/true")
    call("openssl", "x509", "-in", ETC / "fullchain.pem", "-checkend", "604800", "-noout")
    check_ready()
    issuer = read(CONFIG)["oauth"]["issuer"]
    with urllib.request.urlopen(issuer + "/.well-known/openid-configuration", timeout=5) as response:
        if json.load(response)["issuer"] != issuer:
            raise RuntimeError("Emissor inválido")
    with urllib.request.urlopen("http://127.0.0.1:11434/api/tags", timeout=5) as response:
        models = [m["name"] for m in json.load(response)["models"]]
    model = read(ETC / "agent.json")["models"]["local.coder"]["api_model"]
    if (model not in models and model + ":latest" not in models) or shutil.disk_usage(HOME).free < 1024**3:
        raise RuntimeError("Confira modelos e espaço disponível")
    print("OK — MCP, isolamento, TLS, Keycloak e Ollama", models)


def automatic_backup():
    name = backup()
    (BACKUPS / name / "automatic").touch()
    saved = sorted(p.parent.name for p in BACKUPS.glob("*/automatic"))
    for old in saved[:-7]:
        shutil.rmtree(check_backup(old))


def alert():
    url = (PRIVATE / "alert.url").read_text().strip()
    parsed = urlsplit(url)
    if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.fragment:
        raise ValueError("Informe um webhook HTTPS válido.")
    req = urllib.request.Request(url, b'{"event":"opcode_health_or_maintenance_failed"}',
                                 {"Content-Type": "application/json"})

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args):
            return None

    with urllib.request.build_opener(NoRedirect).open(req, timeout=5):
        pass


def manage(args):
    action = args.action
    if action in ("start", "stop", "restart", "status"):
        if action in ("stop", "restart") and active():
            idle()
        service("--no-pager", action)
    elif action == "alert":
        alert()
    elif action == "doctor":
        doctor()
    elif action in ("backup", "restore", "rotate", "maintenance"):
        if action == "restore" and not args.confirm:
            raise ValueError("Use --confirm para substituir os dados da instalação.")
        folder = check_backup(args.backup) if action == "restore" else None
        if action == "maintenance" and any(t["state"] in ("queued", "running") for t in tasks()):
            print("Manutenção adiada até o próximo ciclo.")
            return
        with maintenance(recovery=action in ("backup", "restore")):
            if action == "maintenance":
                automatic_backup()
            else:
                backup()
            if action == "restore":
                restore(folder)
            elif action == "rotate":
                rotate(args.client)
            elif action == "maintenance":
                prune(args.days, True)
        if action == "maintenance":
            pending = PRIVATE / "update.json"
            if pending.exists():
                checked_update(PRIVATE / "opcode.next", read(pending)["sha256"])
                pending.unlink()
    elif action == "cleanup":
        with maintenance() if args.apply else contextlib.nullcontext():
            prune(args.days, args.apply)
    elif action == "update":
        checked_update(Path(args.binary), args.sha256)
    elif action == "rollback":
        checked_update(PREVIOUS, digest(PREVIOUS))


def cli():
    parser = argparse.ArgumentParser(prog="opcode")
    area = parser.add_subparsers(dest="area", required=True)
    commands = area.add_parser("server").add_subparsers(dest="action", required=True)
    for name in ("start", "stop", "restart", "status", "doctor", "alert", "backup", "rollback"):
        commands.add_parser(name)
    restore_cmd = commands.add_parser("restore")
    restore_cmd.add_argument("backup")
    restore_cmd.add_argument("--confirm", action="store_true")
    commands.add_parser("rotate").add_argument("client", choices=["opcode-resource", "opcode-claude", "opcode-chatgpt"])
    for name in ("cleanup", "maintenance"):
        sub = commands.add_parser(name)
        sub.add_argument("--days", type=int, default=30)
        if name == "cleanup":
            sub.add_argument("--apply", action="store_true")
    update = commands.add_parser("update")
    update.add_argument("binary")
    update.add_argument("--sha256", required=True)
    projects = area.add_parser("project").add_subparsers(dest="action", required=True)
    projects.add_parser("list")
    for name in ("add", "remove", "sync", "checks"):
        sub = projects.add_parser(name)
        sub.add_argument("id")
        if name in ("add", "checks"):
            sub.add_argument("--check", action="append", required=name == "add")
        if name == "add":
            sub.add_argument("--repo")
    args = parser.parse_args()
    if os.geteuid() != 0:
        raise RuntimeError("Use sudo no servidor dedicado.")
    os.umask(0o077)
    if args.action == "update":
        args.binary = str(Path(args.binary).resolve())
    os.chdir("/")
    if args.action in ("doctor", "alert", "status"):
        manage(args)
        return
    with open("/run/opcode-install.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if args.area == "project":
            project(args)
        else:
            manage(args)


if __name__ == "__main__":
    try:
        cli()
    except (ValueError, RuntimeError, KeyError, OSError, subprocess.CalledProcessError) as error:
        sys.exit(f"Erro — {error}")
