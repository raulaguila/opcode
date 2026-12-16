# Opcode

Agente em Go para trabalhar em repositórios locais. Execute uma tarefa no
terminal ou use `opcode app` para conversar, acompanhar o plano e enfileirar
instruções. A CLI e o app compartilham configuração e histórico do projeto.
Veja o [índice da documentação](docs/README.md).

Para usar o Opcode como **plugin local do Codex e do Claude Code**, instale
o [plugin de delegação](docs/local-plugin.md). O cliente planeja e define
os critérios. O Opcode implementa em uma worktree isolada e executa os testes.
O cliente confere o diff e os resultados, pede correções ou entrega um parecer.
Você decide quando aplicar. Os [clientes web](docs/mcp-clients.md) também
podem usar o servidor remoto opcional.

Em projetos com testes de aceitação separados, configure
[`--validation-check` e `--auto-repair-rounds`](docs/local-plugin.md#validação-independente).
O host pode pedir até duas correções antes da revisão do cliente. O padrão é zero.
Veja a [avaliação com Nemotron local e pela API da NVIDIA](docs/nemotron-plugin.md).

Cada correção recebe uma nova rodada. Confira o feedback, a revisão e a
evidência da rodada antes de aplicar. Se já usa o plugin, leia o
[guia de atualização do histórico](docs/migration.md#atualizar-o-histórico-de-delegação)
antes de alterar o cadastro do projeto. Consulte também o
[resultado da auditoria e das correções](docs/correcoes-auditoria.md).

O suporte a Ollama inclui o protocolo nativo e APIs compatíveis com OpenAI.
Servidores compatíveis personalizados usam uma conexão própria, com TLS inseguro
opcional por conexão. Veja [a configuração](docs/model-selection.md#servidor-openai-compatible-e-tls).

O código deste fork é desenvolvido em
[github.com/raulaguila/opcode](https://github.com/raulaguila/opcode), na branch
`develop`. A qualidade das respostas depende do modelo, do contexto e das
verificações executadas; os recursos disponíveis não garantem correção geral.

## Instalar o plugin local

Em Linux, use o binário da [instalação comum](#instalar-e-executar), Git,
Bubblewrap, util-linux (`setsid` e `prlimit`), Ollama ativo com um modelo que aceite ferramentas e as CLIs
escolhidas. Na raiz do projeto Git, adapte o modelo e o teste offline.

```sh
opcode plugin install --client both --model qwen2.5-coder:14b \
  --check 'bash scripts/test.sh' --include-local
```

Depois rode `opcode doctor --plugin`. Sem `--check`, o instalador pede confirmação
do comando detectado. Para preparar o projeto antes de instalar, use `opcode init`.
Revise as [proteções, contrato v2 e limitações](docs/plugin-reliability.md),
incluindo `.opcodeignore`, antes de disponibilizar o código a um cliente.

Use `--client codex` ou `--client claude` para instalar em apenas um.
Retire `--include-local` para delegar somente o último commit. Reabra o
cliente e peça “Use o Opcode para planejar, delegar e revisar esta feature.
Compare cada requisito com o diff e os testes”. Consulte o [passo a passo](docs/local-plugin.md)
para cadastrar mais projetos e aplicar a revisão sem alterar o índice Git.

## Instalar o servidor para ChatGPT e Claude

Em um servidor Linux dedicado com dois domínios e portas 80 e 443 disponíveis,
siga o [guia de instalação](docs/installation-server.md). A prévia abaixo
funciona sem privilégios. Substitua os valores, confira o plano e use `sudo`
sem `--dry-run` para instalar.

```sh
python3 scripts/install_opcode.py --dry-run \
  --domain opcode.example.com --auth-domain auth.example.com \
  --email operador@example.com
```

Para [transferir um pacote](docs/installation-server.md#transferir-o-pacote-opcional)
com o binário Linux já compilado, execute `make package-installer`.

O instalador configura Opcode e Ollama como serviços nativos, Keycloak e
PostgreSQL no Docker, Nginx em HTTPS 443 e renovação pelo Certbot.
Cadastre `https://opcode.example.com/mcp` nos [dois clientes](docs/mcp-clients.md).
A conta `operator` é compartilhada pelo mesmo usuário e cada cliente tem
sua própria credencial OAuth.

## Instalar e executar

Use Go 1.27 ou posterior para compilar o checkout. O módulo recomenda a toolchain
1.27.5. Com `GOTOOLCHAIN=auto`, o Go pode obtê-la automaticamente. O CI acompanha
os patches da linha 1.27.

As versões das bibliotecas estão no [guia de dependências](docs/dependencies.md).

```sh
git clone --branch develop https://github.com/raulaguila/opcode.git
cd opcode
go build -o opcode .
./opcode app  # configure uma conexão e selecione um modelo no primeiro acesso
./opcode "explique a arquitetura deste projeto"
```

Se `go run .` ou `go build` falhar com `disk quota exceeded`, confira o
armazenamento temporário e o cache do compilador. Uma quota por usuário em
`/tmp` pode impedir gravações mesmo quando `df -h` mostra espaço livre. Para
usar uma pasta temporária no disco da sua conta, apenas nessa execução:

```sh
mkdir -p "${XDG_CACHE_HOME:-$HOME/.cache}/opcode/go-tmp"
GOTMPDIR="${XDG_CACHE_HOME:-$HOME/.cache}/opcode/go-tmp" go run .
```

`go env GOCACHE GOTMPDIR` mostra os diretórios usados pelo Go. O comando
`go clean -cache` remove o cache de compilação selecionado em `GOCACHE`, que será
recriado na próxima compilação. Se houver caches antigos com caminhos explícitos,
confira cada caminho antes de executar `GOCACHE=/caminho/do/cache go clean -cache`.

Para instalar a partir da branch de desenvolvimento publicada:

```sh
go install github.com/raulaguila/opcode@develop
opcode app  # primeiro acesso
opcode "explique a arquitetura deste projeto"
```

O binário é instalado em `GOBIN`, quando definido, ou em `GOPATH/bin`; inclua esse
diretório no `PATH`. O helper local `sh ./install` usa o mesmo `go install`, sem
editar arquivos do shell. Builds de release e checksums são publicados pelo workflow de versões após
a aprovação dos testes e do vet. Veja [releases](https://github.com/raulaguila/opcode/releases). Não há distribuição Homebrew
ou AUR configurada para este fork.

### Terminal ou app

O opcode é um comando: recebe um pedido, lê o projeto, faz o trabalho e devolve
o resultado. Pessoas, scripts, CI e outros agentes (Claude, GPT…) o chamam do
mesmo jeito. A interface visual é o app, sobre o mesmo agente, as mesmas
conversas e a mesma configuração.

```sh
opcode "corrija o teste que falha"       # um pedido; o progresso aparece em stderr
opcode continue "agora rode o lint"      # continua a última conversa
opcode continue ID "agora rode o lint"   # ou uma conversa específica
opcode app                               # conexões, modelos e conversas numa janela
```

Num terminal, cada passo aparece em uma linha, e aprovações e perguntas do
agente são feitas ali mesmo (`[s/N]`, escolhas numeradas ou texto livre). Num
pipe ou chamado por outro programa, sai só o resultado, e ninguém aprova nada:
use `--approval` para permitir alterações.

`opcode --help` mostra o essencial; `opcode help run` detalha modos,
aprovações, relatório JSON, códigos de saída e todas as flags, e cada comando
tem a sua ajuda com exemplos (`opcode provider --help`, `opcode provider add --help`).

O binário comum não depende de bibliotecas gráficas, para rodar também em
servidores. Nele, `opcode app` abre uma janela de app do Chrome, Chromium, Edge
ou Brave, quando houver um instalado, e senão o navegador padrão.

Para a janela nativa (Wails), compile com a tag `desktop`. No Linux ela usa a
WebKitGTK do sistema:

```sh
sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev   # Ubuntu 24.04 ou posterior
go build -tags desktop,production,webkit2_41 -o opcode .
```

Em distribuições com a WebKitGTK 4.0, instale `libwebkit2gtk-4.0-dev` e tire
`webkit2_41` das tags. No macOS e no Windows basta `-tags desktop,production`;
o Windows precisa do WebView2, que já vem no Windows 10 e 11 atualizados.

Em qualquer janela, a página só fala com o processo local, que escuta apenas em
`127.0.0.1` com uma chave nova a cada abertura. Use `opcode app --no-open` para
só mostrar o endereço.

### Automação

`opcode -p "pedido"` roda um pedido sem interface. O pedido também pode vir pela
entrada padrão (`git diff | opcode -p "revise"` ou `opcode < pedido.txt`, até
1 MiB). Depois que a CLI reconhece `-f json`, a execução de uma tarefa
escreve um único relatório em stdout, inclusive em falhas de configuração
ou inicialização. Erros de sintaxe anteriores à leitura da opção podem sair
apenas em stderr.

| Campo | Conteúdo |
| --- | --- |
| `version` | versão do formato (`1`); muda só se um campo mudar de sentido ou sair |
| `outcome` | `completed`, `planned`, `partial`, `blocked`, `cost_limit`, `cancelled` ou `error` |
| `error` | por que parou antes, nos três últimos desfechos |
| `response` | a resposta final |
| `summary` | o resumo com que a tarefa foi fechada |
| `session_id` | a conversa, para continuar com `--resume` |
| `files_changed` | arquivos alterados |
| `checks` | último resultado de cada check (`name`, `passed`) |
| `resumes`, `compactions` | retomadas e compactações automáticas |
| `cost`, `duration_ms` | gasto em dólares e duração |

| Saída | Significado |
| --- | --- |
| `0` | tarefa concluída ou planejada |
| `1` | erro |
| `2` | tarefa parcial ou bloqueada; a resposta foi impressa |
| `3` | `--max-cost` ultrapassado; a conversa fica salva |
| `130` | cancelada |

Na CLI sem interação, operações que exigem aprovação são recusadas por padrão.
`--approval sandbox` deixa editar o projeto e rodar comandos no sandbox, e recusa
internet e arquivos fora do projeto; `--approval auto` também restaura
dependências declaradas enquanto o worktree for igual ao último commit (com
alterações locais, a rede volta a pedir permissão); `--auto-approve` aprova
tudo (inseguro).
`--max-cost 0.50` compara o custo estimado acumulado da conversa, incluindo
turnos anteriores, com US$ 0,50. O limite é verificado após respostas e de novo
ao encerrar. A última geração pode ultrapassá-lo. Zero desativa o limite.
`--debug` grava `debug.log` (0600) na
pasta de dados e mostra o caminho; o arquivo contém pedidos e saídas de
ferramentas.

## Primeiro acesso e modelos

Na inicialização normal, se `~/.opcode/config.json` não existir, o Opcode cria esse
arquivo. Se houver uma configuração global antiga, preserva seu JSON no novo
caminho e mantém o original para rollback. Caso contrário, usa um template com Ollama,
LM Studio, OpenAI e Anthropic, preferências e opções básicas. Nenhum modelo é
selecionado pelo template; exemplos remotos ficam desativados e chaves são
referenciadas por variáveis de ambiente. Criar o arquivo não consulta provedores,
não executa inferência e não baixa modelos. Arquivos existentes não são
sobrescritos. `doctor` continua sendo uma leitura sem criar o template.

Toda inicialização normal também garante um exemplo separado em
`~/opcode/config.example.json`, com provedores e referências a variáveis de
ambiente, sem copiar suas credenciais. Se você apagar esse exemplo, ele será
recriado na próxima abertura; arquivos existentes são preservados.

Para recomeçar a configuração global:

```sh
opcode --reset
```

O reset salva antes uma cópia exata em `~/.opcode/config-backups/`, informa o
caminho no terminal e recria `~/.opcode/config.json` com os padrões. Também
recupera um JSON inválido. Encerre outras instâncias antes de usar. Configurações
do projeto e variáveis de ambiente continuam valendo; conversas e dados não são
apagados.

Conexões e modelo são configurados pelo comando, no app ou no JSON:

```sh
opcode provider add ollama --preset ollama
opcode provider add nvidia --preset openai-compatible \
  --url https://integrate.api.nvidia.com/v1 --key-env NVIDIA_API_KEY
opcode provider add lab --preset openai-compatible \
  --url https://llm.lab.interno/v1 --tls-insecure   # certificado autoassinado
echo "$CHAVE" | opcode provider add nvidia --key-stdin  # chave no cofre do sistema
opcode provider list          # nunca mostra chaves
opcode provider test nvidia   # consulta o catálogo, sem inferência
opcode model list
opcode model use profile.ollama.llama3.1:8b
```

`provider add` testa o catálogo antes de salvar (`--no-test` pula) e, numa
conexão existente, muda só as flags informadas. A chave nunca vai na linha de
comando: use o nome de uma variável (`--key-env`) ou a entrada padrão
(`--key-stdin`, guardada no cofre do sistema, ou no arquivo 0600 com
`--key-in-file`). `--tls-insecure` aceita certificado não verificado só em
servidores HTTPS compatíveis com OpenAI; desfaça com `--tls-insecure=false`.

Sem modelo configurado,
`opcode app` abre em **Nova conexão**: escolha um ponto de partida, teste o
catálogo, salve e escolha o modelo. A autenticação aceita chave direta em campo
mascarado, variável de ambiente, o cofre do sistema ou nenhuma chave;
[veja como configurar](docs/model-selection.md#informar-a-api-key-diretamente).
`~/.opcode/config.json` é reutilizado entre projetos;
`./.opcode/config.json` aceita ajustes do projeto. Defina conexões e credenciais no arquivo global.
Os formatos anteriores `.opcode.json` e `.opencode.json` continuam reconhecidos
e os arquivos do projeto permanecem no próprio caminho. Veja [precedência e compatibilidade](docs/migration.md).

Para configurar Ollama uma vez, por exemplo:

```json
{
  "providerProfiles": {
    "local": {
      "name": "Ollama local",
      "backend": "local",
      "baseURL": "http://127.0.0.1:11434/v1",
      "api": "ollama"
    }
  }
}
```

O contexto é consultado no provedor, sem guardar seu tamanho no JSON.
Um `contextWindow` positivo é uma opção para definir um limite manual.
Sem `defaultMaxTokens`, um modelo local responde com até 1/4 da janela
(entre 4096 e 16384 tokens); defina-o para fixar outro limite.
O seletor identifica contexto alocado, máximo anunciado ou estimativa alternativa,
e mostra suporte a ferramentas informado pelo provedor (ou desconhecido).
A configuração básica inclui o estado ativo da conexão; salvar um perfil
desativado não o ativa silenciosamente.
Consultar o catálogo não baixa
pesos nem gera respostas. No app, o seletor de modelos busca e escolhe o modelo,
mostra onde ele está carregado e ajusta contexto e raciocínio. A escolha é salva; o contexto descoberto fica em memória, sem serializar chaves
resolvidas do ambiente.

Provedores remotos podem usar `apiKeyEnv` com o nome de uma variável. As variáveis
usuais (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY`, etc.) e o formato
`providers` continuam disponíveis. Uma assinatura de aplicativo de chat não
fornece credenciais de API a este programa. No modo `--prompt`, a configuração
válida deve existir antes da execução.

Veja [configuração de provedores/modelos](docs/model-selection.md),
[o schema JSON](opcode-schema.json) e
[integrações MCP/LSP](docs/integrations-settings.md).

O app, suas telas e sua segurança estão em [Terminal e app](docs/interfaces.md).

Veja o [guia de uso diário](docs/daily-workflow.md) para configurar, definir o
resultado esperado de tarefas e trabalhar com Git/worktrees.

Para continuar uma conversa com um novo pedido:

```sh
opcode continue "agora adicione os testes"
opcode continue ID_DA_SESSAO "agora adicione os testes"
```

Sem ID, o Opcode procura a última conversa ativa do projeto. Se o marcador
estiver ausente ou apontar para uma conversa excluída, arquivada, vazia ou
auxiliar, procura a conversa principal não arquivada com mensagens atualizada
mais recentemente. Se nenhuma servir, inicia uma nova. `--resume` e
`--resume=ID` aceitam os mesmos pedidos. Para escolher uma conversa, use o
`session_id` do relatório JSON.

## Recursos

| Objetivo | Como usar |
| --- | --- |
| Perguntar, planejar ou editar | `--mode ask`, `plan` ou `execute`. No app, use `Shift+Tab`. |
| Definir critérios de conclusão | `--task-kind`, `--target`, `--accept` e `--check`, conforme `opcode help run`. |
| Auditar o projeto | `opcode -p /auditoria`. Confira a cobertura e os achados no relatório. |
| Acompanhar uma tarefa | No app, veja o plano com `/task` e envie instruções enquanto o agente trabalha. |
| Revisar edições | `/changes`, `/undo` e `/redo` no app. |
| Retomar e exportar | `opcode continue` ou `Ctrl+S` no app para abrir, renomear, arquivar e exportar. |
| Gerenciar contexto e busca | `/context` e `/compact` no app, `opcode index` e `opcode doctor --languages --json` na CLI. |
| Delegar no computador do usuário | [`opcode plugin install`](docs/local-plugin.md) e `opcode plugin add` |
| Verificar e manter o plugin | [`opcode plugin status`, `update`, `rollback` e `repair`](docs/plugin-reliability.md) |
| Gerir a instalação dedicada | [`opcode server` e `opcode project`](docs/operations.md) |
| Delegar programação ao servidor | [`opcode mcp serve --config ARQUIVO`](docs/mcp-server.md) |
| Integrar ferramentas | `opcode mcp`, `opcode skill`, LSP e hooks opcionais. |
| Acompanhar outra instância | `opcode watch` para leitura ou `opcode serve` e `opcode attach` para interação. |
| Avaliar o agente | `opcode evaluate` com fixtures locais ou testes reais optativos. |

## Configuração pela CLI

```sh
opcode config path
opcode config validate
opcode config show --redacted
opcode config migrate  # backup privado antes de adicionar schemaVersion
```

Os JSONs antigos continuam aceitos. A migração não move arquivos nem resolve
chaves do ambiente para gravá-las no disco. Veja [compatibilidade](docs/migration.md).
`opcode doctor --ollama-status` consulta contexto e CPU/GPU
observados no Ollama, sem carregar ou baixar modelos.

## Diagnóstico, configuração e reconexão

`opcode doctor` verifica a instalação sem exigir modelo nem acessar o provedor.
`--check-provider` consulta somente o catálogo; `--probe-model` executa um teste
real e inerte de chamada de ferramenta, que pode consumir tokens. Um teste de
catálogo aprovado não certifica a capacidade de executar tarefas.

No app, `Ctrl+,` abre Preferências. O JSON global aceita
`"tui": {"language":"pt","notifications":"off"}`. Para conferir a configuração
efetiva sem exibir as chaves, use `opcode config show --redacted`.

Para manter a aplicação e os PTYs abertos enquanto um cliente desconecta, use
`opcode serve` e `opcode attach`. A autenticação vem de `OPCODE_SERVER_TOKEN`;
o servidor aceita somente loopback e nunca autoaprova ferramentas. Leia o
[guia do servidor e OAuth](docs/server-and-auth.md) antes de usar a API.

Para oferecer o Opcode como servidor MCP, adapte a [configuração do agente](examples/mcp-agent.json)
e a [configuração local](examples/mcp-server.json). Em Linux com Bubblewrap,
um cliente local pode iniciar o processo assim.

```sh
opcode mcp serve --stdio --config /etc/opcode/server.json
```

Clientes de nuvem usam [HTTPS e OAuth](docs/mcp-server.md#2-escolher-o-transporte).
Commit e push vêm desativados e exigem aprovações locais separadas.

Para usar o Opcode como cliente de outros servidores MCP e instalar skills,
use os comandos de integração abaixo.

```sh
opcode mcp add arquivos -- npx -y @modelcontextprotocol/server-filesystem ~/docs
opcode mcp add github --url https://api.githubcopilot.com/mcp/ --header-env Authorization=GITHUB_MCP_AUTH
opcode mcp list
opcode skill add ~/.claude/skills
```

Segredos vêm de variáveis (`--env-from`, `--header-env`), nunca da linha de
comando. OAuth de integrações MCP é iniciado explicitamente por
`opcode mcp login NOME`. Não concede permissão de
executar ferramentas.

Arquivos e checksums locais são gerados por `make release-local`, conforme
[builds reproduzíveis](docs/local-release.md). Isso não publica uma release.

Comece por [Terminal e app](docs/interfaces.md). Os principais controles do app:

| Controle | Ação |
| --- | --- |
| `Ctrl+K`, `/` com o campo vazio | Comandos |
| `Shift+Tab` | Alterna Perguntar, Planejar e Executar |
| `Enter` / `Alt+Enter` | Envia / nova linha |
| `Ctrl+O` | Escolher modelo |
| `Ctrl+S` | Conversas: abrir, renomear, exportar, arquivar |
| `Ctrl+N` | Nova conversa |
| `Ctrl+,` ou `/keys` | Preferências ou lista de atalhos |
| `Esc` | Fecha o diálogo ativo ou cancela a execução |
| `1` `2` `3` | Aprova uma vez, aprova na sessão ou recusa |
| `@` | Cita um arquivo do projeto |

## Permissões, contexto e limites

Perguntar e Planejar recebem somente capacidades de leitura. Executar mantém
aprovação por operação, proteção de caminhos e sandbox. Aprovações não são
restauradas do disco; skills, hooks, recursos externos e texto do modelo não
podem concedê-las. No Linux, Bubblewrap é o padrão; ausência do isolamento causa
falha. Execução sem sandbox exige configuração global explícita. No macOS e no
Windows ainda não há sandbox: comandos falham até você definir
`security.sandbox=none` na configuração global, e a partir daí rodam com as
permissões da sua conta, protegidos apenas pela aprovação de cada comando.

Undo/redo reverte edições de arquivos das ferramentas após prévia, aprovação e
revalidação. Não reverte efeitos de comandos, processos, serviços externos ou
alterações manuais. Recibos de verificações ficam vinculados à revisão/digest
atual e são invalidados quando os arquivos mudam.

O agente reserva espaço para a resposta e calcula o tamanho do pedido com o
contador disponível para o modelo ou uma estimativa. A preparação local pode
encurtar saídas antigas. Se ainda faltar espaço, o agente pode chamar o modelo
de resumo e continuar a tarefa, com custo adicional. O app oferece `/context`
e `/compact`. Veja os [limites de execução](docs/agent-runtime.md).

O cliente MCP não inicia processos ou rede ao cadastrar/abrir a aplicação. Descoberta e
chamadas acontecem sob demanda, com aprovação e prazos. Alterações no cadastro
valem para a próxima chamada. Servidores LSP ativos são atualizados no próximo
início. Credenciais conhecidas são redigidas, mas esse mecanismo não identifica
segredos arbitrários escritos em código.

Detalhes: [ciclo do agente](docs/agent-runtime.md),
[contexto e extensões](docs/context-and-extensions.md),
[ferramentas de código](docs/code-tools.md),
[ferramentas e isolamento](docs/tools.md) e [arquitetura](ARCHITECTURE.md).

## Testes e avaliações

```sh
go test -race -p 1 ./...
go vet ./...
go build .
go run . evaluate --output /tmp/opcode-fixtures.json
```

O gate de manutenção usa Gocognit 1.3.0 e Staticcheck 0.8.2. As ferramentas de
análise são instaladas separadamente; não entram nas dependências da aplicação:

```sh
go install github.com/uudashr/gocognit/cmd/gocognit@v1.3.0
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
make complexity staticcheck
```

Benchmarks de componente e comparação de alocações estão em
[medição de desempenho](docs/performance.md) (`make bench-performance` e
`make bench-compare`), com comparação pareada no CI e fixtures de SQLite,
busca completa, imagens e tokenizer reconhecido.

O limite é 30 por função, incluindo testes e código gerado, sem exclusões.
Staticcheck cobre também os arquivos com a tag `integration`, sem executar
as APIs reais. `make quality` reúne complexidade, Staticcheck, vet, a suíte comum,
`make test-desktop` (JavaScript, requer Node.js com `node --test`),
`make test-installer` (Python 3.10 ou superior) e
`make test-integration`. Este último executa as regressões determinísticas com
a tag `integration` e detector de corridas, com os opt-ins de serviços reais
desativados. O CI executa essas duas suítes e verifica o inventário de linguagens.
O CI também executa `make test-mcp` com um modelo local simulado, Git,
Bubblewrap, Python 3, OpenSSL e `timeout`. Veja [validação](docs/validation.md).
Para regenerar o código SQLC, consulte `internal/db/generate.go`: o pós-processador
reproduzível de prepared statements mantém os métodos gerados dentro do limite.

A avaliação offline verifica os contratos dos 16 casos padrão ou da suíte
escolhida, sem executar nem simular um agente. O modo real exige `--live --provider-config /caminho/provedor.json` e pode
gerar custos em provedores remotos; casos de execução exigem também
`--allow-execution`. Ele usa projetos, HOME e bancos temporários. Passar critérios
não demonstra correção semântica geral.

Consulte [avaliações repetíveis](docs/evaluation.md),
[registro histórico com Ollama](docs/ollama-live-tests.md) e
[testes das APIs dos provedores](internal/llm/provider/integration/README.md).
A suíte comum não requer credenciais nem executa inferência paga. Os resultados
observados com `llama3.1:8b`, incluindo os critérios reprovados, estão no
[registro de validação](docs/validation.md). A
[comparação de outubro com Codaro e Crush](docs/comparison-2026-10-29.md) registra também
condições ausentes e limites dos adapters.

## Recuperação e controle do contexto

O [inventário gerado de linguagens](docs/language-support.md) registra os perfis de extração local, listagem e leitura com páginas verificadas,
índice incremental e memória de projeto. `opcode index` gerencia o índice. Use
`opcode doctor` para diagnóstico e `/context` no app para consultar o orçamento.
Embeddings locais são opcionais. Veja [guia de recuperação](docs/retrieval-runtime.md)
e [o registro desta implementação](docs/implementation-2026-10.md).

[Raciocínio e clipboard](docs/model-and-clipboard.md)
descreve os controles do modelo e a cópia de respostas. O comando
[`watch`](docs/shared-observer.md) acompanha mensagens salvas em outra janela
somente para leitura; os comandos existentes `serve`/`attach` continuam disponíveis
para reconectar um cliente à instância ativa.
O [guia de perguntas e evidências](docs/question-and-evidence-recovery.md)
explica a recuperação de opções malformadas, a busca por assunto e o reaproveitamento de fontes revalidadas.

[Cofre nativo opcional](docs/native-vault.md) guarda
credenciais por referência; chave direta e ambiente continuam disponíveis.
A [busca web opcional](docs/tools.md#busca-web-opcional) começa desativada e
mantém a aprovação de rede. Para comparações, use o
[manifesto compartilhado](docs/evaluation.md), que identifica condições ausentes
ou diferentes antes de permitir um ranking.

## Proveniência e licença

Opcode deriva do [OpenCode original](https://github.com/opencode-ai/opencode).
A modernização neste repositório mantém a proveniência e a [licença MIT](LICENSE)
originais. Este fork tem identidade e desenvolvimento próprios; os binários e
métodos de distribuição do projeto original não representam esta versão.
