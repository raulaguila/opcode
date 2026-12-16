# Use "make mcp-image" at the repository root.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    bash util-linux bubblewrap ca-certificates git openssh-client ripgrep \
    && apt-get clean && rm -rf /var/lib/apt/lists/*
RUN useradd --uid 10001 --create-home opcode
COPY --chmod=0755 opcode-mcp /usr/local/bin/opcode
USER 10001:10001
WORKDIR /home/opcode
EXPOSE 4097
ENTRYPOINT ["/usr/local/bin/opcode"]
CMD ["mcp", "serve", "--config", "/etc/opcode/server.json"]
