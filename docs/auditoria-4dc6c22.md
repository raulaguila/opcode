# Auditoria técnica do Opcode · 4dc6c22

> Registro histórico anterior às correções. Consulte as [mudanças e validações atuais](correcoes-auditoria.md). As referências de linhas abaixo dizem respeito ao commit auditado.

**Recomendação para a branch `develop`** — manter o plugin em uso supervisionado e corrigir a validade das revisões antes de ampliar a autonomia. Para quem opera o servidor dedicado, revisar os backups antes de restaurar. Os testes existentes passaram e os ensaios adicionais revelaram **4 achados de gravidade alta, 7 média e 1 baixa**.

| Prioridade imediata | Impacto confirmado | Medida provisória |
| --- | --- | --- |
| A01 · Revisão após cancelamento | A rodada 2 chegou a `review` com o resultado da rodada 1. O patch passou na simulação de aplicação. | Depois de cancelar uma correção, exigir nova implementação e comparar o diff com cada pedido antes de aplicar. |
| A02 · Backup do servidor dedicado | Um arquivo de projeto `spec.approval` desapareceu na restauração de teste. | Preservar os arquivos de projeto separadamente e verificar a restauração em destino isolado. Nunca restaurar tickets de autorização. |
| A03 · Abertura do serviço | Um `task.json` truncado impediu o início do serviço que compartilhava o diretório de estado. | Preservar o diretório, identificar o registro indicado e recuperar uma cópia íntegra antes de reiniciar. |
| A04 · Histórico em memória | Com relatórios de 32 KiB, o RSS chegou a 177,13 MiB para 3.000 tarefas. | Monitorar o RSS do host e o volume de relatórios. Evitar apagar o histórico para liberar memória, pois ele participa da deduplicação. |

[Dados das medições, resultados dos testes e evidências](../.ecc/benchmarks/opcode-4dc6c22.json) · [Achados detalhados](#achados-detalhados) · [Plano de ação](#plano-de-ação)

## Como o fluxo se comporta

O desenho de um **monólito modular com um processo de execução por tarefa** é adequado ao uso local. O principal risco está nas fronteiras entre solicitação, tentativa, resultado e autorização. Recomendo manter a distribuição atual e começar por essas fronteiras.

| Camada | Ponto forte | Onde intervir |
| --- | --- | --- |
| Planejamento e instruções | [Instruções do plugin](../cmd/plugin/SKILL.md) e contrato explícito de tarefa | As instruções orientam o cliente. Elas não impedem o próprio cliente de editar com outras ferramentas. Codex ou Claude Code ainda precisa confrontar cada requisito com o diff e os testes. |
| Contexto, memória e resumo | A estimativa inclui sistema, ferramentas e reserva de saída. Há paginação na interface. | O resumo excedente gera cópias sucessivas. O registro integral do projeto também determina se o histórico aparece após reiniciar. A06 e A11. |
| Busca e seleção de ferramentas | O snapshot permite trabalhar com edições locais, e a execução verifica a base. | As páginas podem usar bases diferentes. Corrigir o custo das leituras e as regras de correspondência do LSP. A07 e A09. |
| Execução e repetição | Processo e árvore de trabalho separados, fila limitada e deduplicação por pedido. | Uma tentativa nova precisa invalidar o resultado anterior sem perder o ID da sessão. O término também deve liberar o executor antes da notificação. A01 e A12. |
| Evidências e interpretação | [Verificação da árvore e dos comandos](../internal/delegation/worker.go#L67), [recibos de execução](../internal/llm/agent/runtime.go#L525) e [autorização de publicação](../internal/delegation/approval.go#L80) | Testes aprovados não comprovam todos os critérios. O [revisor opcional](../internal/delegation/policy.go#L141) recusa diffs acima de 32.000 bytes e não recebe a solicitação de correção. A05. |
| Formatação e interface | O relatório tem versão e limite de tamanho. O desktop atualiza o histórico por diferenças. | O painel pode exibir detalhes e ações de outra tarefa depois de filtrar. A08. |
| Persistência e instalação | A restauração verifica a integridade dos arquivos de backup e o vínculo da tarefa. | Conferir também a completude do backup, isolar registros inválidos e validar o socket antes de instalar. A02, A03, A04 e A10. |

## Memória, latência e complexidade algorítmica

### Plugin local e histórico

Com dois clientes simulados por `stdio`, um host compartilhado e dois executores sucessivos para a mesma tarefa, os picos simultâneos de **PSS** dos processos do Opcode foram 75,02, 71,55 e 69,77 MiB. Mediana de **71,55 MiB**. O PSS reparte as páginas compartilhadas entre processos. Somar os picos individuais de RSS contaria páginas repetidas e misturaria instantes diferentes.

A amostragem de `/proc/*/smaps_rollup` a cada aproximadamente 15 ms mais o tempo da varredura pode perder picos breves. O provedor simulado acrescentou 50 ms por requisição. Estão fora da soma a interface dos clientes, Git, shell, servidor de inferência, pesos e VRAM. O ensaio não dimensiona a máquina para rodar Ollama.

Em outro ensaio, cada tamanho de histórico foi aberto em três processos novos de `mcp serve --stdio`. Cada resposta tinha 32 KiB de texto ASCII e metadados mínimos. A prontidão inclui `initialize` e `list_projects`. O RSS mede as páginas residentes de um processo após a primeira listagem de tarefas.

| Tarefas | RSS mediano | Prontidão mediana |
| ---: | ---: | ---: |
| 0 | 33,64 MiB | 39,96 ms |
| 100 | 41,00 MiB | 38,03 ms |
| 1.000 | 82,06 MiB | 102,40 ms |
| 3.000 | 177,13 MiB | 251,66 ms |

Para N tarefas e tamanho médio S, a restauração lê e retém dados da ordem de **O(N × S)**. A busca por `request_id` é O(N). Para M resultados, a listagem percorre N tarefas e ordena M estados em O(M log M) antes de limitar a saída. A fila de 32 trabalhos e a janela de 80 eventos não limitam o mapa de tarefas. O RSS também inclui a memória administrada pelo runtime Go.

### Custo para encaixar o histórico no contexto

O ensaio usou o preparador real de requisições do provedor local sem chamar um modelo. Janela de 8.192 tokens, reserva de saída de 1.024, alternância usuário/assistente, 512 bytes ASCII por mensagem e nenhuma ferramenta. Restaram 21 mensagens em todos os casos.

| Mensagens | Tempo por operação | MiB alocados por operação | Alocações por operação |
| ---: | ---: | ---: | ---: |
| 64 | 4,01 ms | 2,82 | 19.917 |
| 128 | 16,20 ms | 12,12 | 79.798 |
| 256 | 63,14 ms | 48,20 | 310.495 |
| 512 | 241,33 ms | 198,77 | 1.215.339 |

**Alocação cumulativa** inclui memória que pode ser recuperada durante a operação. Os 198,77 MiB não representam o pico residente. Ao remover um turno por vez e serializar o restante, o trabalho se aproxima de O(N²) quando é preciso descartar quase toda a entrada. No perfil `alloc_space`, 92,43% dos bytes passaram por `estimateProviderContext`. `bytes.Clone` e `cleanMessages` responderam diretamente por 33,71% e 19,21%. Os percentuais cumulativos e diretos se sobrepõem.

### Leitura de arquivos, busca e interface

Repositório sintético com 2.000 arquivos de 513 bytes, uma chamada de aquecimento e 100 chamadas por método e cenário. O p95 indica o tempo dentro do qual 95% das chamadas terminaram.

| Base | `read_file` p50 / p95 | `inspect_project` primeira página p50 / p95 |
| --- | ---: | ---: |
| Último commit | 10,89 / 17,80 ms | 15,78 / 26,29 ms |
| `includeLocal` com árvore limpa | 32,19 / 52,25 ms | 40,18 / 56,83 ms |
| `includeLocal` com 50 arquivos editados | 65,14 / 94,33 ms | 75,75 / 102,73 ms |

- Com 50 edições, a leitura mediana custou cerca de 6 vezes a leitura a partir do commit. Convém reutilizar a base nas leituras e verificar novamente a árvore ao criar ou aplicar uma tarefa.
- Ao crescer de 200 para 2.000 arquivos, `WorkspaceDigest` passou de 1,07 para 11,16 ms e de 248.483 para 2.186.373 bytes por operação. `FullWarmCodeIndexSearch` foi de 2,98 para 16,76 ms e manteve as alocações perto de 0,5 MB por operação. Dois tamanhos isolados não estabelecem a classe de complexidade da busca.
- Para 1.000 mensagens e uma página de 100 sem alterações, a atualização incremental do desktop reduziu a alocação de 665.170 para 9.858 bytes por operação, cerca de 98,5%. O tempo caiu de 0,864 para 0,029 ms. Vale preservar esse comportamento quando a interface for dividida em módulos.


## Arquitetura, componentização e reutilização

Dos 593 arquivos Go versionados, 310 são de implementação manual (56.987 linhas), 276 de teste (27.686) e 7 gerados (10.595). A contagem inclui comentários e linhas em branco. Há 14 arquivos Go manuais de implementação com pelo menos 500 linhas. O grafo de compilação Linux padrão contém 48 pacotes. O tamanho orienta a inspeção. A prioridade depende das responsabilidades misturadas e da frequência com que a alteração atravessa módulos.

| Área | Evidência | Próxima divisão recomendada |
| --- | --- | --- |
| Delegação | [service.go](../internal/delegation/service.go) controla persistência, fila e estados. [policy.go](../internal/delegation/policy.go) reúne seleção de modelo, limites, retomada, revisor e webhook. | Dentro do mesmo pacote, isolar transições de tentativa, catálogo de tarefas e notificações. Cobrir transições com testes de tabela antes de mover código. |
| Configuração | [config.go](../internal/config/config.go#L186) tem 1.157 linhas. `internal/config` soma 4.671. Há 21 pacotes que importam configuração diretamente e 216 ocorrências textuais de `config.Get(` ou `config.WorkingDirectory(` em 83 arquivos. | Separar leitura de ambiente e arquivos, normalização, seleção de modelos e validação. Passar às instâncias só as opções que usam. O cache global favorece um processo por projeto e dificulta testar múltiplas raízes. Não foi demonstrada mistura de projetos em execução. |
| Agente e ferramentas | `internal/llm/agent` tem 7.418 linhas e 22 dependências internas diretas. `internal/llm/tools` soma 11.606 linhas e 14 importadores. `cmd` depende de 21 pacotes internos, `app` de 18 e `desktop` de 14. | Manter as decisões de execução no agente e delegar a preparação de contexto e consulta de evidências a componentes testáveis. Extrair interfaces pequenas no consumidor quando houver necessidade concreta de isolamento. |
| Histórico | O [desktop](../internal/desktop/history.go#L19) já aceita `HistoryPager`. Há caminhos com carga integral na [sumarização](../internal/llm/agent/agent.go#L716), na [verificação](../internal/llm/agent/runtime.go#L526) e na [retomada](../internal/app/app.go#L257). | Reutilizar cursores e consultas desde o último resumo. Consultar recibos e contagens por sessão de forma explícita. Testar chamadas e retornos que atravessam uma página. |
| LSP | [watcher.go](../internal/lsp/watcher/watcher.go#L689) tem 1.053 linhas e combina padrões, pré-carga, temporizadores e eventos. Nomes como `watchWorkspaceWorkspaceWatcher0` escondem a intenção. | Separar correspondência de padrões, agrupamento temporal e emissão de eventos. Fazer a correção A09 no primeiro componente. |
| Desktop | [screens.go](../internal/desktop/screens.go) tem 937 linhas. [screens.js](../internal/desktop/web/screens.js#L9) tem 1.098 e usa funções e estado globais de [app.js](../internal/desktop/web/app.js#L31), com 929 linhas. | Criar módulos de sessões, modelos, conexões e preferências com API e estado explícitos. Reutilizar o diálogo base e o controle de requisições pendentes. A mudança pode ser incremental com o JavaScript atual. |

### Complexidade cognitiva

O `gocognit` encontrou 111 funções com pontuação de pelo menos 15, 24 a partir de 20, 8 a partir de 25 e uma com 30, sem exceder o limite do projeto. Os grupos se sobrepõem. O analisador avisou que pode subcontar recursão. A métrica descreve o esforço de acompanhar decisões aninhadas e desvios de fluxo. Ela não mede tempo de CPU nem complexidade ciclomática.

| Função | Pontos | Primeiro corte útil |
| --- | ---: | --- |
| [RunNonInteractive](../internal/app/app.go#L132) | 30 | Separar despacho de modo, execução e tradução do resultado em saída e código de retorno. Testar a matriz de modos e erros. |
| [form.profile](../internal/desktop/screens.go#L644) | 29 | Normalizar os campos antes de validar regras específicas do provedor. |
| [newPluginAddCommand](../cmd/mcp_local.go#L129) | 28 | Construir o registro do projeto fora da definição de flags. |
| [Server.relay](../internal/desktop/desktop.go#L748) | 27 | Isolar decisão por tipo de evento e envio, preservando ordem e cancelamento. |
| [digestStream](../internal/llm/tools/command_digest.go#L101) | 27 | Separar classificação de linhas do orçamento da saída. Testar truncamento e preservação dos erros. |

### Reuso com impacto verificável

A comparação entre arquivos Go manuais de implementação usou janelas de 12 linhas, retirando espaços externos, linhas vazias e comentários iniciados por `//`. As 11 janelas idênticas entre arquivos diferentes se sobrepõem em **um único trecho** de inicialização em [cmd/app.go](../cmd/app.go#L40) e [cmd/serve.go](../cmd/serve.go#L41). A busca literal não detecta variações de nomes ou duplicação de regras.

1. Compartilhar a abertura da configuração, banco, contexto de sinais e aplicação, com fechamento em ordem inversa. Manter a autenticação e o ciclo de cada interface nos comandos.
2. Concentrar a criação dos registros locais de projeto em uma função validada pelos mesmos critérios do [catálogo](../internal/delegation/config.go#L94). Usar exemplos JSON aceitos e recusados comuns aos testes Go, do [instalador](../scripts/install_opcode.py#L74) e da [administração](../scripts/server_admin.py#L104).
3. Priorizar o contrato da rodada compartilhado entre executor e revisor. A divergência A05 tem consequência direta na entrega e merece precedência sobre a extração do trecho duplicado.

## Achados detalhados

Cada item identifica o mecanismo, a origem no código e um teste de aceitação proposto. As indicações de confiança no JSON representam julgamento técnico sobre as evidências. A gravidade considera impacto e alcance. Os ensaios usaram dados descartáveis.

### A01 · Alta · Uma correção cancelada volta à revisão com o resultado antigo

Após obter review, ocupei o único executor com outra tarefa, pedi que a primeira acrescentasse a palavra again e cancelei a nova rodada na fila. O estado mudou para cancelled, mas agent.outcome continuou completed. run_checks devolveu review na rodada 2, com o mesmo SHA e apenas hello. mcp apply --dry-run aceitou o patch. A aplicação continua exigindo uma ação humana.

**Causa** — enqueue limpa os checks e o parecer adicional, mas mantém o relatório para retomar a sessão. perform usa esse mesmo relatório como prova de conclusão quando só executa testes. A revisão identifica a árvore, sem distinguir tentativas com a mesma árvore.

**Correção proposta** — Separar o ID de sessão do resultado de execução e vincular o resultado à rodada, ao contrato e à árvore verificada. Preservar o relatório anterior apenas como histórico. Permitir reteste sem promover uma tentativa nunca executada.

**Como validar** — Repetir a sequência com cancelamento na fila e em execução. A rodada 2 deve continuar sem conclusão e recusar aplicação até uma implementação válida. Um reteste normal da rodada 1 deve continuar funcionando.

[internal/delegation/service.go:273](../internal/delegation/service.go#L273) · [internal/delegation/service.go:358](../internal/delegation/service.go#L358) · [internal/delegation/worker.go:22](../internal/delegation/worker.go#L22) · [internal/delegation/worker.go:177](../internal/delegation/worker.go#L177) · [internal/delegation/local.go:96](../internal/delegation/local.go#L96)

### A02 · Alta · O backup exclui arquivos legítimos dos projetos

Criei repos/demo/spec.approval e um controle spec.txt em um diretório temporário. backup, check_backup e restore concluíram. O arquivo .txt voltou e o .approval sumiu. A simulação usou tar e cópia reais, com a camada Docker/PostgreSQL simulada. Um arquivo sem commit pode ficar sem outra cópia.

**Causa** — O padrão global --exclude=*.approval vale para toda a árvore. O SHA256 atesta o conteúdo do arquivo gerado, sem detectar o que ficou de fora. A restauração remove a cópia anterior ao concluir.

**Correção proposta** — Excluir só os tickets de commit e push dentro do diretório de cada tarefa. Conferir a lista de arquivos de projeto e testar a restauração em destino separado. Até corrigir, guardar uma cópia independente dos arquivos de projeto que terminam em .approval.

**Como validar** — Restaurar arquivos homônimos em repos e work, inclusive arquivos sem commit, e comprovar que nenhuma autorização de publicação voltou.

[scripts/server_admin.py:189](../scripts/server_admin.py#L189) · [scripts/server_admin.py:207](../scripts/server_admin.py#L207) · [scripts/server_admin.py:221](../scripts/server_admin.py#L221) · [scripts/server_admin.py:251](../scripts/server_admin.py#L251) · [internal/delegation/approval.go:94](../internal/delegation/approval.go#L94)

### A03 · Alta · Um registro inválido impede a abertura de todos os projetos do serviço

Após validar 3.000 registros, acrescentei um task.json truncado em um diretório UUID novo. O processo encerrou antes de responder ao initialize com cannot restore task. Os registros válidos continuam no disco.

**Causa** — restore falha na primeira leitura inválida ou divergência de ID, antes de selecionar o projeto. O impacto se estende a todo o stateDir compartilhado.

**Correção proposta** — Isolar o registro afetado em modo de recuperação, preservar a evidência, mostrar o ID ao operador e bloquear publicação e reexecução ambígua. Não ignorar erros de acesso globais ao diretório.

**Como validar** — Um registro truncado e outro com ID divergente devem produzir diagnóstico sem impedir a leitura das tarefas válidas. O registro suspeito nunca deve poder ser aplicado ou publicado.

[internal/delegation/service.go:130](../internal/delegation/service.go#L130) · [internal/delegation/service.go:145](../internal/delegation/service.go#L145) · [internal/delegation/service.go:84](../internal/delegation/service.go#L84)

### A04 · Alta · O consumo de memória cresce com todo o histórico de tarefas

Com respostas sintéticas de 32 KiB, a mediana de RSS passou de 33,64 para 177,13 MiB entre zero e 3.000 registros. O custo pode continuar crescendo mesmo sem tarefas em execução. O mapa mantém referências aos relatórios. A medição não demonstra vazamento no coletor de lixo.

**Causa** — O processo mantém Task completo por ID. create percorre tudo para achar request_id. list e overview copiam e ordenam os estados antes de cortar em 50 ou 500. A retenção de 80 eventos não limita esse mapa.

**Correção proposta** — Manter índice compacto por projeto, ID, request_id e updated. Ler relatórios e saídas sob demanda. Começar com metadados e cache limitado, medindo antes de optar por outra base de dados.

**Como validar** — Repetir a medição com relatórios de 1, 32 e 256 KiB. O custo residente de dados inativos deve depender principalmente dos metadados. Preservar idempotência após reinício.

[internal/delegation/service.go:130](../internal/delegation/service.go#L130) · [internal/delegation/service.go:166](../internal/delegation/service.go#L166) · [internal/delegation/service.go:189](../internal/delegation/service.go#L189) · [internal/delegation/service.go:242](../internal/delegation/service.go#L242) · [internal/delegation/panel.go:141](../internal/delegation/panel.go#L141)

### A05 · Média · O revisor opcional não recebe o pedido de correção

Na segunda rodada, o executor recebe o texto de request_changes. O revisor local recebe apenas o contrato inicial e o diff. Um requisito novo que só conste do feedback fica fora da avaliação. A omissão é visível no código. Não foi medido o efeito no julgamento de um modelo real.

**Causa** — Feedback pertence à tarefa e fica fora de Request. O prompt de implementação o acrescenta, mas review serializa apenas t.Request e a alteração.

**Correção proposta** — Montar uma representação comum do contrato vigente para executor e revisor, com critérios, rodada e feedback aplicável como dados. Manter as instruções de cada papel separadas.

**Como validar** — Capturar o corpo enviado a um revisor simulado após request_changes e verificar que a nova exigência aparece na rodada certa. Um parecer anterior deve perder a validade.

[internal/delegation/service.go:55](../internal/delegation/service.go#L55) · [internal/delegation/service.go:366](../internal/delegation/service.go#L366) · [internal/delegation/worker.go:193](../internal/delegation/worker.go#L193) · [internal/delegation/policy.go:149](../internal/delegation/policy.go#L149)

### A06 · Média · Preparar o resumo repete trabalho quadrático

Quando a janela não comporta o histórico, dobrar a entrada de 256 para 512 mensagens aumentou as alocações de 48,2 para 198,8 MiB e a mediana de 63 para 241 ms antes da inferência. O caso sintético deixa 21 mensagens em todas as escalas.

**Causa** — A cada descarte o código clona a fatia restante, remove um turno e prepara outra representação da requisição para estimar os tokens. O caminho também busca todo o histórico antes de cortar na síntese anterior.

**Correção proposta** — Localizar o corte por blocos de turnos completos, com estimativas reutilizáveis e validação final do JSON real. Buscar desde o último resumo no armazenamento. Manter a primeira instrução, a última e cada chamada junto com seu resultado.

**Como validar** — Medir os quatro tamanhos sem inferência. Dobrar a entrada deve custar menos de 3 vezes em bytes alocados. Provar que nenhum contexto excedente ou resultado órfão segue ao provedor.

[internal/llm/agent/context.go:306](../internal/llm/agent/context.go#L306) · [internal/llm/agent/context.go:337](../internal/llm/agent/context.go#L337) · [internal/llm/agent/auxiliary_request.go:21](../internal/llm/agent/auxiliary_request.go#L21) · [internal/llm/agent/agent.go:716](../internal/llm/agent/agent.go#L716) · [internal/db/sql/messages.sql:6](../internal/db/sql/messages.sql#L6)

### A07 · Média · Leituras refazem o snapshot e a fila mantém o bloqueio durante operações Git

No repositório com 2.000 arquivos, ler um arquivo passou de 10,89 ms para 65,14 ms de mediana com 50 edições locais. Cada nova página pode observar uma base diferente. Na criação e na retomada, outras tarefas também dependem do mutex usado durante o trabalho em disco.

**Causa** — source recalcula a base por leitura sem task_id. projectBase recria o índice temporário. inspect percorre toda a árvore antes de paginar. create, resume e a inspeção do painel mantêm o mutex global durante subprocessos. A disputa do mutex foi identificada no código, sem medição de latência concorrente.

**Correção proposta** — Emitir um identificador de snapshot autorizado por projeto para leituras e páginas. Revalidar a base ao criar e aplicar. Reservar a chave de idempotência sob lock curto, executar Git fora dele e confirmar a reserva antes de enfileirar.

**Como validar** — Paginar durante uma alteração local sem misturar versões. Em dois projetos, atrasar o Git de um e verificar que o outro ainda responde a status e cancelamento. Duas criações iguais devem devolver o mesmo ID.

[internal/delegation/repository.go:90](../internal/delegation/repository.go#L90) · [internal/delegation/repository.go:106](../internal/delegation/repository.go#L106) · [internal/delegation/local.go:17](../internal/delegation/local.go#L17) · [internal/delegation/service.go:250](../internal/delegation/service.go#L250) · [internal/delegation/policy.go:112](../internal/delegation/policy.go#L112) · [internal/delegation/panel.go:81](../internal/delegation/panel.go#L81)

### A08 · Média · O painel mantém ações de uma tarefa escondida pelo filtro

Em teste de JavaScript com DOM simulado, selecionei uma tarefa em alpha e filtrei por beta. A lista passou a mostrar só B, mas o título e o botão de cancelamento continuaram ligados a A. O clique ainda pede confirmação. Nenhuma ação real foi enviada.

**Causa** — Os filtros redesenham a lista e preservam selected. O refresh busca a seleção na coleção inteira. Uma resposta assíncrona pode repor detalhes que o operador já ocultou.

**Correção proposta** — Usar uma seleção derivada da lista filtrada, limpar detalhes e ações se ela sair da página e descartar respostas anteriores por sequência. Mostrar projeto e ID na confirmação.

**Como validar** — Alternar cliente e projeto durante uma resposta lenta, com e sem tarefas visíveis. Nenhum botão deve operar um item oculto.

[internal/delegation/panel/app.js:24](../internal/delegation/panel/app.js#L24) · [internal/delegation/panel/app.js:58](../internal/delegation/panel/app.js#L58) · [internal/delegation/panel/app.js:88](../internal/delegation/panel/app.js#L88)

### A09 · Média · O observador LSP perde eventos e aceita nomes indevidos

Dois registros para **/*.go, um de criação e outro de exclusão, devolveram máscara 1 em vez de 5. O padrão **/go.mod também reconheceu /demo/notgo.mod. Confirmei no matcher com teste Go temporário, sem servidor de linguagem externo.

**Causa** — O laço retorna na primeira correspondência. O caminho especial para **/ compara o sufixo textual sem exigir fronteira de segmento. Repetir o teste com sufixos menores não corrige a comparação.

**Correção proposta** — Unir as máscaras das correspondências válidas e testar segmentos, glob relativo e extensões de forma consistente. Separar o matcher puro do envio de eventos e do pré-carregamento.

**Como validar** — Testar registros em ordem invertida, go.mod e notgo.mod, base relativa, criação, alteração e remoção. Garantir apenas uma notificação para o evento coberto.

[internal/lsp/watcher/watcher.go:243](../internal/lsp/watcher/watcher.go#L243) · [internal/lsp/watcher/watcher.go:282](../internal/lsp/watcher/watcher.go#L282) · [internal/lsp/watcher/watcher.go:337](../internal/lsp/watcher/watcher.go#L337)

### A10 · Média · Uma instalação válida pode produzir um plugin que não conecta

Em um HOME temporário, um projeto com ID válido de 64 caracteres produziu um endereço de socket de 130 bytes. plugin install --client files e mcp validate retornaram sucesso. plugin connect falhou antes de iniciar o host.

**Causa** — A restrição de 108 bytes é verificada só na conexão, depois de gravar o catálogo. O tamanho máximo útil do ID varia com HOME.

**Correção proposta** — Calcular o endereço em uma função comum e validá-lo antes da instalação. Preferir um nome curto derivado da raiz em diretório privado, com tratamento de colisão e permissões. Por ora, usar um ID curto.

**Como validar** — Cobrir 107 e 108 bytes, caminhos multibyte e HOME extenso. Não deixar um registro novo inutilizável.

[cmd/mcp_local.go:56](../cmd/mcp_local.go#L56) · [cmd/plugin.go:53](../cmd/plugin.go#L53) · [internal/delegation/plugin.go:39](../internal/delegation/plugin.go#L39)

### A11 · Média · Alterar parâmetros operacionais muda a identidade das tarefas

Uma mudança em notas, modelo ou limite pode ocultar as tarefas ao reiniciar. É um comportamento documentado. O efeito secundário é perder a consulta e a deduplicação do request_id no mapa ativo.

**Causa** — O hash de vínculo usa todo o Project. restore pula o vínculo antigo e create procura duplicatas só entre as tarefas restauradas.

**Correção proposta** — Separar a identidade estável do projeto, a versão do contrato de validação e as opções operacionais. Expor histórico antigo somente para leitura e exigir nova verificação se a política de publicação ou checks mudar.

**Como validar** — Mudar maxActive não deve permitir duplicar uma tarefa antiga. Mudar a raiz ou os checks nunca deve reaproveitar autorização anterior.

[internal/delegation/service.go:124](../internal/delegation/service.go#L124) · [internal/delegation/service.go:148](../internal/delegation/service.go#L148) · [internal/delegation/service.go:252](../internal/delegation/service.go#L252) · [internal/delegation/config.go:29](../internal/delegation/config.go#L29) · [docs/operations.md:48](../docs/operations.md#L48)

### A12 · Baixa · Notificação de término ocupa a vaga do executor

Com webhook lento e parallel igual a 1, o próximo trabalho pode esperar até o timeout de cinco segundos mesmo quando o anterior já aparece como terminado. É uma conclusão da ordem das chamadas, sem envio externo.

**Causa** — worker libera a vaga no defer, depois de finish. finish remove o job da lista e aguarda notify síncrono.

**Correção proposta** — Liberar a vaga depois de persistir o estado e antes do POST. Usar uma fila limitada para notificações, com política explícita de descarte ou repetição.

**Como validar** — Um receptor local lento não deve adiar o início da segunda tarefa. Verificar assinatura e encerramento sem goroutines pendentes.

[internal/delegation/service.go:297](../internal/delegation/service.go#L297) · [internal/delegation/service.go:336](../internal/delegation/service.go#L336) · [internal/delegation/policy.go:194](../internal/delegation/policy.go#L194)

## Plano de ação

| Ordem | Entrega | Por que agora | Resultado esperado |
| ---: | --- | --- | --- |
| 1 | Vincular revisões à rodada vigente e corrigir o backup | Dois casos reproduzidos afetam a entrega ou recuperação. O revisor também precisa conhecer o feedback. | Reteste e revisão usam o contrato vigente. A restauração preserva arquivos legítimos. |
| 2 | Isolar registros inválidos, definir a identidade do projeto e reduzir retenção | Uma tarefa impede abrir as demais e o custo cresce com os relatórios. | Abertura tolerante a falha localizada e memória proporcional ao índice. |
| 3 | Reduzir cópias e contenção | Resumo e snapshot têm custos medidos em cenários grandes. | Menores alocações e latência, preservando os limites e a validação final. |
| 4 | Corrigir painel, LSP e instalação | Existem casos funcionais reproduzíveis nas interfaces. | Filtros seguros, eventos corretos e instalação utilizável. |
| 5 | Separar responsabilidades e criar regressões no CI | As áreas de maior risco cruzam camadas e têm cobertura desigual. | Mudanças menores com comportamento verificável. |

Criar o teste de regressão de cada defeito na etapa da correção. Na última etapa, consolidar no CI os cenários entre componentes e comparar os custos no mesmo ambiente. Manter separados os testes de comportamento, que devem bloquear regressões, e as medições de latência, que dependem da máquina.

## Validação e limites

A revisão combina inspeção de código, testes existentes, medições e cenários temporários. A análise incidiu sobre o commit `4dc6c2235d7bb91d9eee5948dbb10c4d594458cd` em Linux amd64, Intel Core i9-12900K, Go 1.27.5.

| Verificação | Resultado |
| --- | --- |
| Go, execução normal com cobertura | Passou. 63,8% das instruções instrumentadas. |
| Go, integração com `-race` | Passou com provedores reais desativados. |
| `go vet`, `staticcheck` e limite de complexidade | Passaram. A análise estática e o vet incluíram a variante de integração. |
| Desktop e instalador | Passaram 3 testes JavaScript, 8 do instalador, 3 da administração e a verificação de sintaxe do script de renovação. |
| MCP | Passaram stdio, HTTPS/OAuth de teste, alteração isolada, retomada, dois clientes do plugin e aplicação local preservando o índice. |

Cobertura por pacote na execução normal, sem agregar os testes de integração e a execução externa do binário.

| Pacote | Cobertura | Pacote | Cobertura |
| --- | ---: | --- | ---: |
| `internal/lsp/watcher` | 4,4% | `internal/desktop` | 36,1% |
| `cmd` | 38,7% | `internal/app` | 52,9% |
| `internal/delegation` | 61,9% | `internal/message` | 69,0% |
| `internal/llm/tools` | 76,8% | `internal/config` | 77,6% |
| `internal/llm/agent` | 78,6% | `internal/llm/provider` | 86,4% |

### Repetir as verificações existentes

Na raiz do repositório, com as dependências de desenvolvimento e as ferramentas indicadas no [guia de validação](validation.md), executar em Bash.

```bash
go test -p 2 -count=1 -coverprofile=/tmp/opcode-audit.cover ./...
go tool cover -func=/tmp/opcode-audit.cover
make complexity staticcheck vet test-desktop test-installer
OPCODE_LIVE_TESTS= OPCODE_LIVE_OLLAMA= go test -race -p 1 -tags integration -count=1 ./...
go build -o /tmp/opcode-audit-bin .
python3 scripts/mcp-smoke.py /tmp/opcode-audit-bin
GOMAXPROCS=2 make bench-performance
GOMAXPROCS=2 go test -p 1 -run '^$' -bench 'Benchmark(HistoryReload|DistinctAuditGroups|AbsentDefinitions)' -benchmem -benchtime=30x -count=3 ./internal/desktop ./internal/llm/agent
```

Os 35 casos de benchmark existentes usam a mediana de três execuções, com 100 operações por execução no alvo do Makefile e 30 nos casos adicionais. Os quatro ensaios de contexto usaram código temporário sobreposto durante o teste Go, com três operações por execução e três execuções. O JSON contém medições e saídas resumidas. Os comandos acima cobrem a suíte versionada. Os cenários adicionais de memória, cancelamento, backup, painel, LSP e socket foram executados separadamente e ainda precisam virar testes permanentes.

O escopo não incluiu inferência real, contas de Codex ou Claude Code, implantação de produção, outros sistemas operacionais ou uma análise dedicada de vulnerabilidades de dependências. Os tempos absolutos dependem da máquina e da carga. O relatório descreve esta revisão específica, sem comparação com uma versão anterior.
