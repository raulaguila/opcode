# Arquivos de distribuição locais

## Verificar a origem

Para uma tag explícita `vMAJOR.MINOR.PATCH`, o CI compila os pacotes com o
mesmo builder local, confere SHA-256 e gera
[atestações de origem do GitHub](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations)
antes do upload. É necessário suporte a atestações no repositório. A CLI e seus
inventários, os arquivos desktop e os pacotes do servidor recebem atestação.
Ela vincula os arquivos ao workflow, sem assinatura embutida nos executáveis.
Não aplique essa garantia a versões publicadas antes desta mudança.

No Linux com GitHub CLI, selecione uma tag publicada com atestação e use
`scripts/install-verified "$TAG"` a partir de uma cópia confiável deste projeto.
O script valida o repositório, workflow e tag com
[gh attestation verify](https://cli.github.com/manual/gh_attestation_verify).
Se falhar, a instalação existente fica intacta. O destino é
`~/.local/bin/opcode` e a versão anterior fica em `opcode.previous`.
Para voltar, instale novamente uma tag anterior verificada ou restaure a cópia
local confiável. Execute `opcode plugin update` depois de trocar o executável.
O [rollback do catálogo](plugin-reliability.md) afeta somente os arquivos do plugin.

O binário inclui o [plugin local](local-plugin.md) e a [administração](operations.md).
O [fluxo de release](../.github/workflows/release.yml) para tags `v*` também
anexa pacotes `opcode-server-linux-{amd64,arm64}.tar.gz` com SHA256 individual.
Use `make package-installer INSTALL_ARCH=arm64` para gerar o pacote ARM64.

O binário comum inclui `opcode mcp serve`. Para um servidor Linux, veja
o [instalador com HTTPS](installation-server.md), a [instalação nativa](mcp-server.md#serviço-systemd) e a
[imagem Docker](mcp-server.md#docker). `make mcp-image` gera a imagem local.
`make test-mcp-image` verifica também os namespaces necessários.

O alvo `make package-installer` usa GNU tar para gerar o pacote Linux
AMD64 em `bin/opcode-server-linux-amd64.tar.gz` e seu SHA256. Use
`INSTALL_ARCH=arm64` para o pacote ARM64. O pacote contém binário, scripts,
modelos de configuração e guias. As credenciais são geradas no destino.
Veja [transferência e instalação](installation-server.md#transferir-o-pacote-opcional).

O build normal é `go build -trimpath -o bin/opcode .`. Para gerar arquivos de
distribuição e SHA256 sem tags, push ou publicação:

```sh
go run ./scripts/build-release -version dev
# Somente a plataforma escolhida, com destino explícito:
go run ./scripts/build-release -version dev -targets linux/amd64 -output dist/local
# Equivalente pelo Makefile:
make release-local VERSION=dev TARGETS=linux/amd64
```

Os alvos de compilação são Linux, macOS e Windows, amd64/arm64. Linux/macOS usam
tar.gz com `opcode`; Windows usa ZIP com `opcode.exe`. Todos incluem somente
`LICENSE`, `README.md` e o binário. Ao lado de cada pacote, `.cdx.json` lista os módulos Go do executável e a biblioteca padrão em CycloneDX 1.5. `checksums.txt` cobre pacotes e inventários.
O builder usa CGO desativado, `-trimpath`, `-buildvcs=false` e build ID vazio,
normaliza metadados/timestamps do tar/gzip/ZIP e não inclui configurações privadas.
Com os mesmos fontes, dependências, versão e toolchain Go, duas execuções para
o mesmo alvo devem produzir arquivos idênticos. Mudanças em README/LICENSE
também alteram o checksum, como esperado.

O workflow `build` gera os seis arquivos e os guarda como artefatos do CI.
`release.yml` continua separado, disparado somente pelo push explícito de uma
tag `v*`; o builder local não o aciona. `scripts/release` prepara uma tag local
mediante chamada explícita e não é necessário para validar estes arquivos.

Após extrair, valide `sha256sum -c checksums.txt` (ou a ferramenta SHA256 da sua
plataforma) no diretório dos arquivos. Execute `./opcode --version` e
`./opcode doctor --cwd /seu/projeto`. O diagnóstico não instala ferramentas nem
altera a exigência de sandbox. O binário Windows oferece CLI/configuração e
renderização testadas pelo smoke nativo do CI; PTY Windows continua indisponível.

## App com janela nativa

Os arquivos acima são o binário comum: `opcode app` neles abre a janela de um
navegador. A janela nativa (Wails) usa a web view de cada sistema e, no Linux e
no macOS, cgo; não há compilação cruzada. Compile em cada plataforma:

```sh
make build-desktop                                   # Linux: libgtk-3-dev, libwebkit2gtk-4.1-dev
make build-desktop DESKTOP_TAGS=desktop,production   # macOS, Windows
```

Na release, o job `desktop` de `release.yml` compila no Linux (amd64), no macOS
(arm64) e no Windows (amd64) e anexa `opcode-desktop-<versão>-<alvo>` à mesma
release. Esses arquivos recebem atestação de origem por pacote. Ficam fora de `checksums.txt` da CLI. A atestação não é assinatura nativa do Windows ou macOS.

## Versão consolidada

A versão 0.2.0 reúne configuração guiada, contratos de tarefa, diagnóstico do
Ollama e Git/worktrees, além da evolução anterior. O [changelog](../CHANGELOG.md)
e [validação](validation.md) registram comportamento e evidências. Builds de
fontes usam a versão do build info (ou `0.2.0-dev`), com revisão/estado quando disponíveis; arquivos de
release recebem a versão exata via `-ldflags`.

A tag `v0.2.0` aciona o workflow de release: race tests e vet precedem o
builder reproduzível. Não acrescente arquivos de configuração, backups, bancos, logs nem
relatórios privados aos artefatos. Os arquivos locais incluem somente binário,
README e licença. macOS/ARM são cross-compilados; isso não equivale a executar
testes manuais em cada equipamento.


## Smoke nativo e limites por plataforma

O [workflow de testes](../.github/workflows/test.yml) executa no Linux
`go test -race -p 1 ./...`, a suíte com a tag `integration`, `go vet` nas duas
configurações, análise estática e conferência do inventário de linguagens.
O job `desktop` executa `make test-desktop` com Node.js e verifica e compila
a janela Wails no Ubuntu.

A matriz `native-smoke` usa `CGO_ENABLED=0` no Linux, macOS e Windows. Cobre
cofre com backend falso, estado local, sessões, permissões, shell e distribuição.
No pacote `internal/desktop`, verifica a decisão por ID, a renderização de
tabelas sem HTML cru e a atualização incremental da conversa. Essa seleção
não abre uma janela gráfica.
No Unix, uma fixture inerte verifica a primitiva PTY; isso não altera a política
de execução da aplicação. No Windows o smoke exige recusa clara do PTY.

O binário nativo também passa por `--help`, `--version`, `config path`, `config
validate` e `config show --redacted`; o startup com prompt e sem modelo precisa
criar JSON/template e parar **antes de inferência**. O segundo startup restaura
o exemplo sem sobrescrever a configuração-sentinela do usuário. HOME,
USERPROFILE, APPDATA, LOCALAPPDATA e XDG são isolados; o runner não herda chaves,
URLs de descoberta ou endereços de sessão de cofre.

Para reproduzir o smoke do binário:

```sh
go build -trimpath -o bin/opcode .
go run ./scripts/platform-smoke -binary ./bin/opcode
# Windows: compile para bin/opcode.exe e passe esse caminho em -binary.
go test ./internal/llm/tools/shell -run '^TestNativeSmoke'
```

O smoke não usa Ollama, acessa cofre real, instala ferramentas ou publica nada.
As [avaliações reais com Ollama](evaluation.md) são optativas e separadas. Execuções macOS e
Windows precisam ocorrer nos respectivos runners; compilar esses alvos em Linux
não equivale a executá-los. O CI testa a arquitetura do runner, não todos os
pares amd64/arm64 dos arquivos de distribuição.

O executor ainda usa shell POSIX (`/bin/bash` por padrão) e Bubblewrap Linux.
Fora do Linux, o sandbox padrão recusa comandos com explicação; não é desativado
automaticamente. Execução sem sandbox exige configuração global explícita e um
shell compatível instalado; não prometemos PowerShell/ConPTY nem testes completos
Windows. Fixtures POSIX de processos, fake executáveis sem `.exe` e alguns testes
de symlinks ainda precisam ser portados antes de uma suíte integral nativa nesses
sistemas. Não há skips genéricos que convertam essa limitação em suporte.

As tags usam o mesmo builder da CLI local, com ZIP para Windows.
A configuração de release continua restrita a tags explícitas; esta evolução
não cria tags nem publica releases.
