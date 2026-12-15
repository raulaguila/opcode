#!/bin/sh
set -eu
[ "$RENEWED_LINEAGE" = /etc/letsencrypt/live/opcode-mcp ] || exit 0
for name in privkey.pem fullchain.pem; do
    install -o root -g opcode -m 0640 "$RENEWED_LINEAGE/$name" "/etc/opcode/$name.new"
    mv -f "/etc/opcode/$name.new" "/etc/opcode/$name"
done
nginx -t
systemctl reload nginx
if systemctl is-active --quiet opcode-mcp.service; then
    systemctl restart opcode-mcp.service
fi
