#!/usr/bin/env bash
set -euo pipefail
if ! command -v rg >/dev/null 2>&1 || ! command -v bwrap >/dev/null 2>&1 || [ ! -x /usr/bin/prlimit ]; then
  sudo apt-get update
  sudo apt-get install -y --no-install-recommends ripgrep bubblewrap util-linux
fi
# Ubuntu 24.04 restricts capabilities in unprivileged user namespaces.
# Permit the root-owned sandbox executable, not every runner process.
# Do not disable AppArmor, switch sandbox=none, or share the network.
if ! bwrap --unshare-all --ro-bind / / --die-with-parent -- /bin/true 2>/dev/null &&
   [ -r /proc/sys/kernel/apparmor_restrict_unprivileged_userns ] &&
   [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)" = 1 ]; then
  sudo tee /etc/apparmor.d/opcode-ci-bwrap >/dev/null <<'PROFILE'
abi <abi/4.0>,
include <tunables/global>
profile opcode-ci-bwrap /usr/bin/bwrap flags=(unconfined) {
  userns,
}
PROFILE
  sudo apparmor_parser -r /etc/apparmor.d/opcode-ci-bwrap
fi
bwrap --unshare-all --ro-bind / / --proc /proc --dev /dev --die-with-parent -- /bin/true
