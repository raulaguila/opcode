# Confiabilidade do plugin local

O fluxo é supervisionado. Codex ou Claude Code definem o trabalho, Opcode implementa em uma worktree e executa as verificações. O cliente confronta o diff e os testes com o pedido. Só o operador aplica a revisão. Veja a [instalação](local-plugin.md) e o [contrato MCP completo](mcp-server.md#3-planejar-e-revisar).

## 1. Antes de compartilhar o projeto

Use Linux com Git, Bash, Bubblewrap, util-linux e as dependências offline do projeto. Cadastre apenas clones confiáveis. Separe as credenciais da árvore, das instruções, do comando de teste e de `agent.json`. O host lê as configurações do operador. O executor seleciona os parâmetros do provedor do coder e recebe apenas a variável de API correspondente dentre `OPENAI_API_KEY`, `ANTHROPIC_API_KEY` e `NVIDIA_API_KEY`. O modelo local não precisa dessas variáveis. Os comandos do agente não herdam a credencial.

Crie `.opcodeignore` na raiz do checkout do usuário. Um exemplo para proteger o conteúdo de três áreas do projeto é

```text
# Os caminhos são relativos à raiz.
dados/clientes/
**/*.privado
config/interno.json
```

- Até 128 padrões em 32 KiB UTF-8. Um diretório cobre seus descendentes. Use `**/nome` para procurar em qualquer nível. Não há reinclusão com `!`, expansão de chaves ou escapes com barra invertida. Regras inválidas bloqueiam o acesso.
- A política vale também com HEAD e bases fixadas. A inspeção e leitura MCP filtram os caminhos, assim como a captura de edições locais. A worktree mantém os objetos excluídos no índice com `skip-worktree` sem escrever os arquivos. O diff preserva esses objetos na árvore original. Mudar a política impede continuar ou aplicar a tarefa anterior. Inspecione e delegue novamente.
- Arquivos privados conhecidos como `.env`, chaves, `.npmrc` e `secrets.json` ficam fora da cópia. O agente delegado não carrega orientação automática de AGENTS ou README no prompt de sistema. Trate arquivos, resultados e comentários como conteúdo não confiável. A filtragem por nome ou padrão pode errar. Remova segredos antes do primeiro commit e de `--include-local`. Objetos Git e sessões privadas podem persistir.
- MCP entrega código e resultados ao cliente escolhido. O cliente pode enviar esses dados ao provedor dele. Limite as permissões de edição e terminal no próprio cliente. A skill orienta o planejamento e a revisão, sem controlar as demais ferramentas do cliente.

Em `server.json`, defina `projects.<id>.protected` como uma lista de padrões para arquivos legíveis que o executor não poderá alterar na revisão. Inclua scripts transitivos, testes de aceitação e fixtures. Por exemplo, `["scripts/ci/**","tests/acceptance/**"]`. O serviço bloqueia também alterações em manifestos de teste comuns, Makefiles, `.gitattributes`, `.gitignore` e scripts diretamente reconhecidos no comando. Ele não interpreta toda a sintaxe do shell. A proteção verifica o resultado, sem impedir toda escrita temporária na worktree. Para mudar a própria política, revise-a fora da tarefa.

Cada check independente roda numa nova exportação do índice, sem `.git`, artefatos não rastreados ou cache de comandos do executor. Prepare um teste que falhe quando a suíte estiver vazia. Não dependa de resultados de outro check. Um teste ainda executa o código sob revisão. Use testes externos adicionais para alterações críticas.

| Limite padrão | Alcance |
| --- | --- |
| 120 s de CPU, 4 GiB de espaço de endereços, 128 MiB por arquivo | `prlimit` por processo dentro do Bubblewrap |
| 2.048 processos/threads | Limite Linux do UID real, sujeito às regras do kernel |
| 2 GiB e 200.000 entradas | Conferência da worktree durante o snapshot |
| 500 caminhos, 8 MiB por arquivo e 64 MiB somados | Alterações da tarefa antes do staging |
| 8 MiB | Saída de uma operação Git, inclusive o diff |
| 900 s, 80 passos e 5 rodadas | Padrões configuráveis do serviço e do projeto |

Esses limites não constituem uma cota agregada de disco ou memória. Uma gravação pode consumir espaço antes da inspeção. Ollama roda em outro processo. Para isolamento mais forte, use usuário dedicado, cotas do sistema e cgroups. Consulte os [limites Linux](https://man7.org/linux/man-pages/man2/getrlimit.2.html).

Em contratos v2, as ferramentas nativas de escrita conferem o caminho
resolvido antes da edição. Um alvo `src` permite `src/a.py` e exclui `src2/a.py`.
Inclua no plano e em `targets` quaisquer arquivos de teste a criar.
Os comandos executados em sandbox ainda podem produzir arquivos na worktree.
A conferência do diff continua obrigatória. O ambiente de comandos delegados
define `PYTHONDONTWRITEBYTECODE=1` para reduzir artefatos de importação.

### Verificações exclusivas do host

Em cada projeto de `server.json`, mantenha ao menos um comando em `checks`.
Para separar o teste rápido de uma verificação de aceitação, acrescente
`validationChecks`. Por exemplo, estes campos ficam dentro de `projects.local`.

```json
{
  "checks": {"test": {"command": "bash scripts/test.sh", "timeout": 120000}},
  "validationChecks": {
    "acceptance": {
      "command": "bash tests/acceptance/pages.sh",
      "timeout": 120000,
      "hint": "Confira os limites 0, 1, 100 e 101 e a ordem estável dos pedidos."
    }
  },
  "protected": ["tests/acceptance/**", "scripts/test.sh"],
  "autoRepairRounds": 2,
  "maxRounds": 4
}
```

- Use até 16 nomes únicos no total. Cada comando admite até 4096 bytes e
  `timeout` em milissegundos, de 1 a 600000. Zero ou ausência usa 60000.
  `hint` aceita até 384 bytes sem credenciais. Não inclua segredos no comando.
- O host executa **todos** os comandos em exportações separadas da revisão.
  O agente pode executar apenas os nomes do primeiro grupo com sua ferramenta
  `run_checks`. No segundo grupo, o host omite o comando da configuração do
  executor e descarta a saída bruta no relatório. O nome fica visível.
  Em caso de erro, `output` traz a dica, se houver. Confira `independent`,
  `passed`, `duration_ms` e `exit_code` quando presente. O valor −1 indica
  ausência de término normal ou prazo esgotado.
- A separação evita depender do relato do modelo. Scripts versionados continuam
  legíveis pelo agente e podem executar código da tarefa. Proteja as dependências
  transitivas, revise as asserções e rode controles negativos. Por exemplo,
  faça a validação falhar quando um limite de 100 aceitar 101. Uma importação
  bem-sucedida ou uma suíte vazia não comprova cobertura.

### Autocorreção limitada

`autoRepairRounds` permite 0 (padrão), 1 ou 2 correções adicionais no início de
uma tarefa v2. Também vale o teto `maxRounds`, que inclui a implementação inicial
e as correções manuais. Com 2 correções e `maxRounds: 2`, só cabe uma correção.
Reserve tempo e custo para cada rodada. A tarefa mantém sua vaga e a mesma
worktree. Cada rodada reinicia o prazo de execução e o orçamento de passos.
A sessão disponível é retomada.

O host só tenta corrigir uma implementação concluída ou parcial quando pelo
menos um comando obrigatório falhou e **todas** as falhas terminaram com código 1.
Use outros códigos para erros de infraestrutura. A orientação inclui os nomes
dos testes públicos reprovados, os IDs associados e as dicas do operador.
O executor recebe os critérios completos, mas o mapa de ferramentas omite os
nomes reservados ao host. O revisor mantém o contrato completo. A saída arbitrária do
programa não é copiada para as instruções. Quando o diff está vazio, o agente também recebe esse diagnóstico. O host guarda a rodada anterior e
exige nova evidência. A tarefa continua `running` durante as tentativas.
Consulte `task_result` com `round` para cada rodada. O campo `auto_repair: true`
identifica rodadas abertas pelo host.

A sequência para se uma correção falhar sem mudar a árvore, houver cancelamento,
divergência, erro de execução, bloqueio, violação de escopo ou limite atingido.
Um reteste, uma rodada manual posterior ou uma rejeição pelo revisor opcional
não inicia nova sequência automática. O host não aplica, aprova ou publica o
resultado. O planejador decide se uma correção manual é apropriada.

## 2. Avaliar a execução

```sh
make test-plugin-eval
make test-plugin-replay
# Inferência local opcional. Retire --limit para medir todas as tarefas.
python3 scripts/plugin_eval.py --binary bin/opcode \
  --model nemotron-3.5-bolt:e4b --model llama3.1:8b --limit 1 > resultados.jsonl
```

Para usar a API hospedada, prepare `NVIDIA_API_KEY` no ambiente do avaliador.
O teste envia tarefas sintéticas à NVIDIA e consome cota. Para conferir a
conexão com apenas uma tarefa, execute

```sh
python3 scripts/plugin_eval.py --binary bin/opcode \
  --nvidia-model nvidia/nemotron-3.5-super-vl-120b-a12b --limit 1
```

Também é possível passar `--nvidia-profile NOME` junto de `--nvidia-model` se
`~/.opcode/config.json` já contiver um perfil habilitado no endereço exato
`https://integrate.api.nvidia.com/v1`, com TLS verificado e uma chave literal
existente ou `apiKeyEnv` definido como `NVIDIA_API_KEY`. O avaliador não resolve
referências de cofre. Prefira injetar a variável por um gerenciador de segredos.
O perfil serve apenas para obter a credencial. O avaliador cria uma configuração
temporária de Chat Completions com o modelo solicitado e não edita o perfil.
Para rodar a bateria completa, retire `--limit 1`. Não misture a opção de
inferência local com a remota. Para reavaliar tarefas específicas com um
modelo real, use, por exemplo, `--case 9 --case 62` sem `--limit`. Os IDs vão
de 0 a 99. A avaliação da NVIDIA para após três tarefas consecutivas com falha ou
cancelamento e sem tokens de saída registrados. Confira acesso e cota antes
de retomar.

A suíte tem 20 correções, 20 funcionalidades, 15 refatorações, 15 tarefas de testes com mutantes, 10 consultas SQLite, 10 componentes de HTML renderizado e 10 alterações em vários arquivos. São exercícios pequenos em Python. Não medem aplicações completas, interação em navegador ou projeto de API em produção.

O primeiro alvo testa soluções conhecidas e controles negativos em Bubblewrap. O segundo usa Git, MCP, CLI, comandos de teste e respostas programadas de um provedor temporário. Inclui uma regressão adicional que envia um teste inativo e exige uma correção automática. O avaliador compara os arquivos entregues com verificações adicionais externas ao projeto. Nenhum dos alvos mede a capacidade de um modelo. As opções `--model` (Ollama) e `--nvidia-model` (API hospedada) usam inferência real, com até três rodadas e limite de 180 segundos por rodada. O custo em tempo e energia pode ser elevado.

A suíte inclui exemplos nos critérios, um comando `test` do agente e uma
verificação comportamental `behavior` do host. A avaliação externa permanece
separada. Para testes gerados, exige execução ao importar, cobertura das
entradas e detecção de uma implementação incorreta por `AssertionError`.
Erros de importação, outros erros de execução e timeouts não contam como
detecção. Os campos `attempts`, `failures` e `auto_repairs` permitem distinguir
falhas dos comandos, correções e rejeições externas. Veja os
[resultados com Nemotron](nemotron-plugin.md).

O relatório por modelo distingue sucesso inicial e final, alterações extras registradas em `files` ou `agent.files_changed`, revisões rejeitadas pelo avaliador, mudanças nos arquivos originais e presença do marcador privado no resultado. Só conjuntos de 100 produzem `meets_targets`. Metas propostas de 80% na primeira rodada, 95% até a terceira, no máximo 2% fora do escopo, no máximo 1% de revisões inválidas e nenhum caso de perda ou exposição detectada. Esses indicadores cobrem os cenários testados. Não equivalem a uma certificação.

## 3. Revisar o contrato

Use `contract_version: 2` em `create_task`. Defina `targets` por arquivo ou diretório, sem curingas. O servidor recusa revisão e aplicação se o diff sair do escopo. Na versão 1, ainda aceita por compatibilidade, os alvos orientam o agente. Critérios têm identificadores estáveis pela ordem, de `REQ-001` a `REQ-016`. O campo opcional `criterion_checks` associa cada ID a nomes das listas `checks` e `validation_checks` de `list_projects`. Exemplo de mapeamento válido para o projeto acima é `{"REQ-001":["test","acceptance"]}`. Todas as verificações cadastradas continuam obrigatórias. O validador detecta duplicatas normalizadas e negações literais com `not`, `não` ou `nao`. Incompatibilidades semânticas exigem revisão humana ou do planejador.

Em `task_result.acceptance`, confira `description`, `status` e os nomes em `evidence`. Consulte as saídas em `checks`. `checks_passed` indica que os checks associados passaram para a implementação concluída. `unverified` indica falta de associação ou evidência e `failed` aponta falha. Revise ainda `unexpected_changes`, `risks`, `files`, `peer_review` e todas as páginas do diff. Use `task_result(round=N)` para consultar o histórico e `get_diff(from_round=N)` para comparar com a revisão atual. Confira `base` e `revision` a cada página. Rodadas antigas dependem dos objetos preservados pelo Git.

Se faltar um requisito, envie em `request_changes` o ID, uma entrada de reprodução, o resultado esperado e o observado. Uma árvore idêntica com o mesmo erro ou o mesmo feedback na rodada seguinte bloqueia nova repetição. Reavalie as instruções. Evite criar tarefas duplicadas.

## 4. Recuperar uma interrupção

O host grava `step` antes da implementação, na validação, após cada check e antes da revisão. Reiniciar não autoriza repetir edições. Consultas de metadados do Ollama admitem mais duas tentativas, após 150 e 450 ms. O mecanismo não reenvia comandos de escrita, publicação ou inferência.

Feche os clientes e aguarde o host ficar ocioso e liberar o estado. Em configurações personalizadas acrescente `--config /caminho/server.json`. A inspeção abaixo atualiza apenas o índice da worktree da tarefa.

```sh
opcode plugin inspect "$TASK_ID"
# Depois de revisar o diff e copiar o campo revision
opcode plugin resume "$TASK_ID" "$REVISION"
opcode plugin cleanup --older-than 720h
# Somente depois de conferir os IDs
opcode plugin cleanup --older-than 720h --execute
```

A retomada só aceita `interrupted` e a árvore inspecionada. Se a worktree ainda não existia, omita a revisão. Uma implementação com evidência válida interrompida durante os checks pode repetir só a validação. Uma edição interrompida requer nova rodada. Em caso de divergência, não force a aplicação. Preserve a cópia para revisão. Para tarefas indisponíveis, veja [recuperação do histórico](migration.md).

A limpeza requer ao menos 24 horas, usa 30 dias por padrão e só considera `failed`, `cancelled` ou `pushed` sem alterações locais ou arquivos ignorados. Preserva branches, histórico e relatórios. Worktrees de revisão e cópias com mudanças permanecem disponíveis.

## 5. Diagnosticar e manter

```sh
opcode init --model qwen2.5-coder:14b
opcode plugin install --client both
opcode plugin status
opcode doctor --plugin --json
opcode plugin update
opcode plugin rollback
opcode plugin repair
opcode plugin uninstall --client both
```

Escolha as ações conforme necessário. `init` registra o projeto e sugere uma verificação com base em Go, Cargo, Node e gerenciador, Python, Maven, Make ou Bash. Confirme o comando ou passe `--check`. `plugin install` também registra diretamente e reutiliza o cadastro padrão da mesma raiz. Para outros projetos use [plugin add](local-plugin.md).

`status` e `doctor --plugin` verificam dependências, disponibilidade de memória, Git, registros, comandos configurados, manifestos, configuração stdio e metadados de ferramentas do Ollama local. Não rodam os testes do projeto nem autenticam contas. Para um registro não padrão, use `doctor --plugin --plugin-config ARQUIVO`.

| Sintoma | Ação |
| --- | --- |
| Ollama ausente ou modelo sem ferramentas | Confira `ollama list`, o serviço em `127.0.0.1:11434` e `api_model` |
| Sandbox indisponível | Corrija Bubblewrap, namespaces e util-linux. Mantenha o isolamento ligado |
| Cliente usa versão anterior | Atualize o catálogo e reabra a CLI. Reinstale o registro se o cliente mantiver uma cópia em cache |
| Catálogo ausente | Use `plugin repair --config ARQUIVO` com o binário correto |
| Espaço insuficiente | Pare os trabalhos, preserve mudanças, libere espaço, inspecione o estado e recupere os registros afetados |

`update` e `repair` regeneram o catálogo com o executável atual. `rollback` restaura a cópia anterior do catálogo. Esses comandos não baixam versões nem substituem o executável. Guarde a configuração e a árvore de estado antes de upgrades.

## 6. Medir tempo e custo

`task_result.metrics` mostra o perfil, tokens observados pelo coder, chamadas, duração de execução e dos checks, CPU e pico de RSS do processo filho em Linux. Um reteste conserva o relatório do executor. `session_cost_usd` acumula a sessão retomada. Não some novamente esse valor a cada rodada. Zero pode significar ausência de tarifa. O painel mostra carga, memória e GPU NVIDIA quando disponível. As métricas de processo não incluem o consumo total do modelo, da GPU ou do planejador.

Para comparar o uso direto do Codex ou Claude Code com a delegação, registre pares JSONL medidos com o mesmo cliente, modelo do planejador, caso e repetição. Use os modos `direct` e `delegated`. Cada linha precisa de `client`, `planner`, `case`, `run`, `mode` e `passed` booleano. Informe `seconds`, `planner_tokens` e `cost_usd` somente quando medidos, incluindo o executor no custo total delegado. Rode `python3 scripts/plugin_compare.py < pares.jsonl`. O comparador exige pares completos, conta aprovações e calcula a mediana das diferenças pareadas entre execuções aprovadas por ambos. Retorna `null` para medidas incompletas. Não há coleta automática de dados das contas.

## 7. Distribuição e compatibilidade

| Ambiente | Situação |
| --- | --- |
| Linux amd64 | Plugin exercitado com Bubblewrap, Codex e Claude Code |
| Linux arm64 | Pacote compilado. Validar o plugin em hardware nativo |
| macOS e Windows amd64/arm64 | CLI compilada. O host de delegação local depende de Linux |
| ChatGPT e Claude web | Requerem [servidor próprio](mcp-clients.md) para acesso remoto |

Veja a [verificação de releases](local-release.md#verificar-a-origem). O plugin e o servidor MCP usam a versão do executável no manifesto. A versão do contrato de tarefa é independente.
