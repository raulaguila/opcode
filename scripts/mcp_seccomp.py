"""Build the MCP image's seccomp policy from Moby's pinned Docker allowlist."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys

# github.com/moby/profiles, seccomp/v0.3.0 (Apache-2.0). Keep Docker's
# architecture checks, capability filters, socket rules and default errno.
MODULE = "github.com/moby/profiles/seccomp@v0.3.0"
DIGEST = "6416b47770785a41ac59073cdc77d9fe98517df2799dc83ef207e622de3053f6"


def profile():
    module = json.loads(subprocess.check_output(["go", "mod", "download", "-json", MODULE]))
    raw = (Path(module["Dir"]) / "default.json").read_bytes()
    if hashlib.sha256(raw).hexdigest() != DIGEST:
        raise ValueError("Unexpected Docker seccomp baseline")
    policy = json.loads(raw)
    if policy["defaultAction"] != "SCMP_ACT_ERRNO":
        raise ValueError("Expected a deny-by-default profile")

    def allow(name, *args):
        policy["syscalls"].append(dict(names=[name], action="SCMP_ACT_ALLOW", args=args))

    def equal(index, value):
        return dict(index=index, value=value, op="SCMP_CMP_EQ")

    # Exact flags emitted by bwrap --unshare-all. Require a new user, mount,
    # cgroup, UTS, IPC, PID and network namespace in the same clone.
    allow("clone", equal(0, 0x7E020011))
    allow("unshare", equal(0, 0x10000000))  # nested CLONE_NEWUSER only
    allow("pivot_root")
    allow("umount2", equal(1, 2))  # MNT_DETACH

    # Recursive propagation, recursive bind (with/without MS_MGC_VAL),
    # tmpfs (nosuid,nodev) and devpts (nosuid,noexec).
    for flags in (0x8C000, 0x4C000, 0xD000, 0xC0EDD000, 0x6, 0xA):
        allow("mount", equal(3, flags))
    # Bind remounts must keep MS_NOSUID. Only vary read-only, device,
    # executable and access-time flags inherited from the source mount.
    variable = 0x1 | 0x4 | 0x8 | 0x400 | 0x800 | 0x200000 | 0x1000000
    allow("mount", dict(index=3, value=0xFFFFFFFF ^ variable, valueTwo=0x9022,
                        op="SCMP_CMP_MASKED_EQ"))
    return policy


if __name__ == "__main__":
    output = Path(sys.argv[1])
    data = json.dumps(profile(), indent=2) + "\n"
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(data)
