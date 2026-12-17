#!/bin/sh
set -eu

image=$1
policy=$2
suite=$3
set -- --rm --read-only --cap-drop ALL --security-opt no-new-privileges \
    --security-opt "seccomp=$policy" --tmpfs /tmp:size=512m
security=$(docker info --format '{{json .SecurityOptions}}')
case "$security" in
    *apparmor*) set -- "$@" --security-opt apparmor=opcode-mcp ;;
esac
if ! docker run "$@" --entrypoint /usr/bin/bwrap "$image" --unshare-all --ro-bind / / -- /bin/true; then
    case "$security" in
        *apparmor*) echo 'Check that the host loaded deploy/mcp/opcode-mcp.apparmor with apparmor_parser -r.' >&2 ;;
    esac
    exit 1
fi
docker run "$@" --init --network none --mount "type=bind,source=$suite,target=/opt/shell.test,readonly" \
    --entrypoint /opt/shell.test "$image" -test.v -test.run '^TestMCPImageIsolation$' -test.timeout 30s
