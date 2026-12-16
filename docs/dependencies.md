# Dependências e migração da interface

A [delegação local](local-plugin.md) usa Linux, Git, Bash, ripgrep, Bubblewrap,
`setsid` e `prlimit` de util-linux, sockets Unix privados, Ollama e as CLIs selecionadas.
O [painel](operations.md) é incorporado ao executável. A métrica opcional de
GPU consulta `/usr/bin/nvidia-smi`. A administração do servidor dedicado
requer `/usr/bin/python3`, systemd, GNU tar e as dependências do instalador.

## Ferramentas atuais

O [módulo](../go.mod) exige Go 1.27 e indica a toolchain 1.27.5. O binário
comum incorpora o HTML, CSS e JavaScript de `internal/desktop/web` e usa
Goldmark v1.8.7 para Markdown. A [janela nativa](local-release.md#app-com-janela-nativa)
usa Wails v2.17.0. No Linux, o alvo padrão usa GTK 3 e WebKitGTK 4.1.

Os workflows solicitam o patch mais recente da série 1.27.x mesmo em runners
com versão anterior em cache. Confira `go version` e a auditoria com
`go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...` antes de distribuir.

O Node.js com `node --test` é usado por `make test-desktop` e `make quality`.
O app distribuído não exige Node.js. O CI usa Gocognit v1.3.0 com limite de
30 por função e Staticcheck v0.8.2. Consulte [validação](validation.md).

O [servidor MCP](mcp-server.md) utiliza mcp-go v1.9.0 do módulo e requer
Linux, Git, Bash, Bubblewrap e as ferramentas dos projetos. O alvo separado
`make test-mcp` também usa Python 3 com a biblioteca padrão, OpenSSL e `timeout`.
A imagem opcional usa Docker e Compose. O modo HTTPS depende de um provedor
OAuth externo com introspecção.

O [instalador](installation-server.md) exige Python 3.10+ e systemd. APT
fornece Docker com Compose, Nginx, Certbot e dependências do host. O build
usa `golang:1.27-bookworm` ou `--binary`. Ollama v0.40.22 tem verificação
SHA256 para Linux amd64 e arm64. O serviço de identidade utiliza Keycloak
26.8.2 e PostgreSQL 17. `make test-installer` é offline. `make test-identity`
também exige Docker Compose, OpenSSL e as imagens do Nginx e da identidade.

O CI verifica a árvore com `govulncheck@v1.9.0`. A atualização para `x/net v0.64.0` e `mcp-go v1.9.0` trata os avisos GO-2026-7051 e GO-2026-6911.

## Histórico da migração

> **Desde 10/12/2026 o opcode não tem interface de terminal:** ele virou um
> comando, e a interface visual é o app (`opcode app`). Bubble Tea, Bubbles,
> Glamour e Lip Gloss saíram do `go.mod`, e a pendência do Lip Gloss abaixo não
> se aplica mais. O restante desta página fica como registro da migração.

Revisão de 30/10/2026, com Go 1.27.3. `go.mod`/`go.sum` fixam as versões.
A atualização cobre as dependências diretas e transitivas usadas pela aplicação
e seus testes. Não exige alterar a configuração pessoal.

| Componente | Antes | Versão adotada |
| --- | --- | --- |
| Bubble Tea | 1.3.5 | 2.1.1 |
| Bubbles | 0.21.0 | 2.2.1 |
| Glamour | 0.9.1 | 2.0.1 |
| Lip Gloss | 1.1.0 | 2.0.7-0.20261009092946-19f011f1cc57 |
| x/ansi | 0.8.0 | 0.11.9 |
| HTML para Markdown | 1.6.0 | 2.5.2 |

Os imports visuais usam `charm.land/*/v2`. A raiz retorna `tea.View`, declarando
tela alternativa, mouse e foco. Componentes internos compõem strings pela
interface `util.Model`. Larguras do Lip Gloss v2 incluem bordas e padding; não
somar apenas o padding ao calcular a largura externa de um diálogo.

O teclado usa eventos nativos, incluindo colagem literal e modificadores.
Não há decodificador privado paralelo de CSI. Colagem em modais não chega ao
composer atrás deles nem responde a permissões. Shift+Enter ainda depende do
terminal; o rodapé informa o atalho disponível. A saída OSC52 é serializada
com a saída do terminal. `theme.AdaptiveColor` preserva o JSON com pares
`Light`/`Dark`. Alterações de fundo/perfil atualizam a apresentação sem gravar
configurações. Os caches distinguem tema, fundo, perfil e largura.
`NO_COLOR` remove as cores, preservando atributos como negrito e seleção em
vídeo reverso. Saída sem terminal (`NoTTY`) remove as sequências de estilo.
O tratamento do fundo preserva também o reset SGR compacto usado pelo Glamour
v2, evitando que o negrito de títulos continue nos parágrafos seguintes.

## Lip Gloss: substituir o commit por uma versão publicada

**Pendência de manutenção:** a versão publicada 2.0.6 escreve um byte por vez
em `WrapWriter.Write`, aumentando objetos alocados na renderização. O código
oficial agrupa essas escritas no commit
[`19f011f1cc573e5d2bf9d7a9c4f14d429647759e`](https://github.com/charmbracelet/lipgloss/blob/19f011f1cc573e5d2bf9d7a9c4f14d429647759e/wrap.go).
Fixamos esse commit pela pseudo-versão da tabela. Não há fork, `replace`,
cópia local nem alteração do cache de módulos necessária ao build.

Quando uma versão publicada contiver essa correção:

1. Conferir que a versão inclui o commit e as escritas agrupadas. Não trocar
   apenas porque o número da versão é maior.
2. Atualizar `charm.land/lipgloss/v2`, rodar `go mod tidy` e `go mod verify`,
   e retirar o comentário temporário de `go.mod`.
3. Rodar `make quality` e benchmarks pareados com as mesmas fixtures, perfil
   de cor, tema, largura, toolchain e entradas. Preservar o limite de 10% para
   bytes e quantidade de alocações.
4. Repetir PTY: Markdown/pergunta, seleção/cópia, revisões de resposta,
   redimensionamento, catálogo, comandos com aprovação e Ollama.
5. Registrar a versão publicada e os novos resultados neste guia/evidências.

A comparação inicial com a **2.0.6 publicada**, contra o checkpoint `5eb3ff5`,
encontrou +173,5% de objetos no Markdown, +185,4% no chat com o último item
invalidado e +247,1% durante streaming. Os bytes caíram 25,8%, 19,3% e 13,6%.
Esses números são anteriores ao commit oficial e não descrevem o resultado
final da dependência fixada. Tempo de renderização não mede velocidade do modelo.
Na matriz final, após as correções, as alocações caíram 47,1% no Markdown,
37,1% no chat atualizado e 35,6% durante streaming. Ganhos, regressões de tempo
e condições completas estão em [Desempenho](performance.md).

## App gráfico

| Componente | Versão | Uso |
| --- | --- | --- |
| Wails | 2.17.0 | janela nativa de `opcode app`, só com a tag `desktop` |
| Goldmark | 1.8.7 | Markdown das respostas no app, sem HTML cru (já vinha pelo Glamour) |
| JetBrains Mono | 5.0.20 (@fontsource) | fonte embutida no app, latin e latin-ext; licença SIL OFL em `internal/desktop/web/fonts/OFL.txt` |

O Wails só é compilado com `-tags desktop,production` (mais `webkit2_41` com a
WebKitGTK 4.1). Sem a tag, nenhum código dele entra no binário, que continua
sem cgo e sem bibliotecas gráficas.

## Outras atualizações e compatibilidade

SQLite, Goose, Tree-sitter, tokenizer, Chroma, Cobra/Viper, fsnotify,
autenticação AWS/Azure/Google e `golang.org/x/*` também foram atualizados às
versões compatíveis resolvidas no módulo.

SQLite 0.36.0 separa FTS5 do núcleo. Os bancos de índice de código e memória
registram a extensão em **cada conexão do pool**, inclusive após substituição
de conexão. Sessões não passam a precisar de FTS. A migração não apaga sessões,
não recria índices para contornar erros e não altera schemas.

Há duas escolhas deliberadas de linha principal:

- **MCP 1.9.0** mantém a linha principal 1. Os testes rejeitam emissor
  obrigatório ausente, parecido ou duplicado antes de consultar tokens.
  Uma futura migração deve preservar as proteções da transação OAuth e a
  validação do emissor de callback.
- **Goldmark 1.8.7:** Glamour 2 usa a AST Goldmark 1. A aplicação entrega a mesma
  AST ao renderer para preservar referências, listas e código; Goldmark 2 não
  substitui essa interface. Rever quando Glamour migrar.

`go list -m -u all` também mostra dependências de testes e drivers opcionais de
outros módulos, mesmo sem pacote usado pelo Opcode. Não adicionar pins diretos
de drivers sem uso apenas para zerar essa listagem.

Na revisão, `govulncheck` não encontrou vulnerabilidades alcançáveis nem em
pacotes importados. Registrou GO-2026-5932 para `x/crypto/openpgp`, pacote que o
Opcode não importa, sem versão corrigida indicada para esse pacote descontinuado.

Para rollback, usar o checkpoint `5eb3ff5` como revisão completa de código,
`go.mod` e `go.sum`. Downgrade isolado do conjunto visual não é compatível com
a API v2. Os arquivos pessoais de configuração permanecem compatíveis.
