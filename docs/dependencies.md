# Dependências

A versão mínima do compilador está em [go.mod](../go.mod), junto da versão de ferramenta recomendada. O módulo exige Go 1.27.0 e indica Go 1.27.5. As somas de verificação ficam em [go.sum](../go.sum).

| Componente | Requisitos |
| --- | --- |
| CLI | Go e Git. Use Make para os alvos do projeto e ripgrep para a busca de código |
| Desktop nativo em Linux | GTK 3, WebKitGTK 4.1, compilador C e pkg-config. Em Debian ou Ubuntu, instale os pacotes de desenvolvimento `libgtk-3-dev` e `libwebkit2gtk-4.1-dev` |
| Plugin local | Linux com namespaces de usuário disponíveis, Git, Bash, Bubblewrap e util-linux. Os comandos de validação precisam funcionar no ambiente isolado |
| Testes | Go, Node.js com `node --test` e Python 3.10 ou superior. Para a simulação MCP também são necessários OpenSSL e `timeout` |
| Servidor dedicado | Consulte o [instalador](installation-server.md) antes de configurar Docker Compose, Nginx, TLS ou serviços do sistema |

## Conferir uma instalação de desenvolvimento

```sh
go version
go mod verify
go list -m all
make build
./bin/opcode doctor
```

Use [validação](validation.md) para testar o checkout e [desempenho](performance.md) para medir alterações.
