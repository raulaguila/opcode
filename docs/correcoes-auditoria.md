# Correções da auditoria de 4dc6c22

Em 16/12/2026, a revisão da branch `develop` tratou os 12 achados do
[relatório original](auditoria-4dc6c22.md). Para uma instalação existente,
siga a [migração](migration.md#atualizar-o-histórico-de-delegação) antes de
alterar o cadastro. Guarde uma cópia do estado e dos repositórios.

## O que mudou para quem delega

1. Peça ao Codex ou Claude Code que inspecione o projeto e reutilize `base`
   nas leituras seguintes. A base continua sendo conferida na criação.
2. Acompanhe pelo `task_id`. Para continuar em outro cliente, use
   `list_tasks` com `offset` e recupere o contrato pelo ID.
3. Cada correção abre outra rodada. Confira `round`, `feedback`, `checks`,
   `revision`, `evidence` e o diff completo. A sessão pode ser a mesma.
   Depois de cancelar uma implementação, respeite a interrupção. Se decidir
   continuar, peça outra implementação na revisão atual.
4. Para aplicar, confira a árvore local e use o [fluxo do plugin](local-plugin.md).
   Uma tarefa `archived` permite leitura. É preciso criar outra tarefa para
   trabalhar com a política alterada.

## Correções e como verificá-las

| Achado | Comportamento corrigido | Evidência de regressão |
| --- | --- | --- |
| A01 | Nova tentativa limpa o resultado e preserva a sessão. A evidência vincula contrato, rodada, ID e revisão. Reteste e publicação exigem evidência válida. | [Cancelamento na fila e durante a execução](../internal/delegation/attempt_test.go), [reteste e aplicação](../scripts/mcp-smoke.py) |
| A02 | O backup e a restauração excluem apenas os dois tickets de autorização diretamente no diretório de cada tarefa. | [Cópia e restauração em repositório e worktree](../scripts/server_admin_test.py) |
| A03 | O host reporta UUIDs inválidos e continua atendendo os registros válidos. A chave de requisição é guardada em arquivo separado. | [JSON truncado, UUID divergente e deduplicação](../internal/delegation/catalog_test.go) |
| A04 | O índice mantém metadados e ordenação. Os detalhes são recuperados do disco sob demanda. | [Paginação e leitura tardia](../internal/delegation/catalog_test.go) e medições abaixo |
| A05 | Executor e revisor recebem os mesmos critérios, rodada e feedback. | [Verificação da mensagem serializada para o revisor](../internal/delegation/attempt_test.go) |
| A06 | O SQLite consulta desde o resumo. A preparação busca o corte por blocos e confere o tamanho da requisição escolhida. | [Histórico com empates de horário](../internal/message/history_page_test.go), [limite de preparações e envio único](../internal/llm/agent/auxiliary_request_test.go) |
| A07 | A base emitida pode ser reutilizada. O Git de criação, inspeção e retomada trabalha fora do bloqueio global da fila. | [Base fixa, alterações simultâneas e pedidos duplicados](../internal/delegation/catalog_test.go) |
| A08 | Filtrar a tarefa selecionada invalida detalhes, ações e respostas atrasadas. A confirmação inclui projeto e ID. | [Painel com DOM simulado](../internal/delegation/panel.test.mjs) |
| A09 | As máscaras LSP são combinadas. Os padrões respeitam os segmentos e a raiz relativa. | [Ordem dos registros, nomes e raiz](../internal/lsp/watcher/patterns_test.go) |
| A10 | Socket longo ganha endereço abreviado em diretório privado. Se nem ele couber, a instalação recusa antes de criar o registro. | [Limites em bytes](../internal/delegation/catalog_test.go) e [plugin com ID de 64 caracteres](../scripts/mcp-smoke.py) |
| A11 | A identidade da raiz e a política de validação ficam separadas das opções operacionais. | [Migração, mudanças de limite, checks e raiz](../internal/delegation/catalog_test.go) |
| A12 | Um emissor independente entrega notificações com fila limitada. O executor fica disponível sem aguardar o POST. | [Emissor bloqueado](../internal/delegation/catalog_test.go) e [assinatura HTTPS](../internal/delegation/policy_test.go) |

## Medições após as mudanças

Linux amd64, Go 1.27.5, Intel Core i9-12900K e `GOMAXPROCS=2`. Resultados
sintéticos com o mesmo perfil de entrada da auditoria, sem custo de inferência.
Consulte as [amostras anteriores](../.ecc/benchmarks/opcode-4dc6c22.json) e
[amostras atuais](../.ecc/benchmarks/opcode-2026-12-16.json).

| Medição | Antes | Depois |
| --- | ---: | ---: |
| RSS do servidor MCP com 3.000 tarefas de 32 KiB | 177,13 MiB | 41,38 MiB |
| Prontidão mediana com as mesmas tarefas | 251,66 ms | 254,88 ms |
| Alocação cumulativa para preparar 512 mensagens | 198,77 MiB/op | 3,84 MiB/op |
| Tempo para preparar 512 mensagens | 241,33 ms | 3,34 ms |
| Mensagens retidas no cenário acima | 21 | 21 |
| `read_file` com 50 edições, após a inspeção | 65,14 ms | 2,59 ms |
| Maior complexidade cognitiva medida | 30 | 25 |
| Funções com pontuação ≥ 25 | 8 | 3 |
| Ocorrências de `config.Get(` e `config.WorkingDirectory(` | 216 | 201 |
| Cobertura Go na execução normal | 63,8% | 64,3% |

O RSS representa o servidor de delegação isolado. Foram usados três processos
novos por tamanho, medidos após a primeira listagem. Na primeira abertura
de cada tamanho, houve conversão de registros antigos adicionados desde o
tamanho anterior. Para 3.000 relatórios de 1, 32 e 256 KiB, as medianas de
RSS foram 39,55, 41,38 e 44,41 MiB. Com 256 KiB, a prontidão mediana subiu
para 1,05 s. O serviço ainda percorre os registros na abertura e o índice
cresce com a quantidade de tarefas.

`make bench-summary` executa três vezes cada entrada de 64 a 512 mensagens.
Os valores de MiB/op somam os bytes alocados durante uma operação. Não medem
memória residente. A leitura de arquivo compara 100 chamadas após aquecimento
em 2.000 arquivos. O novo cenário envia `base` da primeira inspeção. O custo
de gerar essa base permanece na inspeção inicial e na revalidação.

Os 35 benchmarks de componentes passaram na comparação com as amostras
da auditoria. Nenhum excedeu a tolerância de 10% para bytes ou número de
alocações. Os tempos variaram nos dois sentidos. Por exemplo,
`WorkspaceDigest/2000` passou de 11,16 para 14,35 ms, com 46.036 alocações
por operação nas duas medições. O comparador não impõe limite de latência.

## Manutenção e limites da validação

A inicialização de `app` e `serve` é compartilhada. O despacho da CLI e a
classificação do resultado foram separados. Configuração, telas do desktop,
observação LSP, catálogo, contratos de revisão e notificações têm módulos
próprios. Veja a [arquitetura](../ARCHITECTURE.md) e os [testes](validation.md).

As suítes locais cobrem a execução Go, integração com detector de corrida,
análise estática, painel, instalador e MCP. O teste MCP usa clientes e
provedor simulados, com Git, processos do Opcode e Bubblewrap reais. A
restauração usa arquivos reais e simula os serviços do Compose. A validação
não incluiu produção, login em contas reais, inferência Ollama, navegador
gráfico ou testes nativos em outros sistemas operacionais.
