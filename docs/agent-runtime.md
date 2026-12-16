# Modos, planejamento e limites do agente

O [executor delegado](plugin-reliability.md) dispensa a orientação automática
do checkout e o cache persistente de comandos. Os campos opcionais do relatório
JSON v1 incluem `model`, `input_tokens`, `output_tokens` e `provider_requests`.
O supervisor acrescenta `worker_cpu_ms` e, no Linux, `worker_peak_rss_kib`.

Em [tarefas MCP](mcp-server.md), o cliente fornece o plano e os critérios.
O servidor cria um contrato `change` em `execute` com aprovação `sandbox`.
`request_changes` retoma a sessão disponível com o feedback da nova rodada.
`run_checks` exige uma implementação concluída na árvore atual. O reteste
dispensa o executor de código e volta a consultar o revisor opcional quando
os checks passam. Uma correção cancelada não pode herdar o resultado anterior.

O host pode iniciar [correções v2](plugin-reliability.md#autocorreção-limitada)
após uma falha de verificação. Ele envia os critérios associados e as dicas
estáticas dos verificadores exclusivos. O processo de edição só recebe os
comandos de `checks`. Cada nova implementação exige evidência própria.

## Uso

```sh
opcode --mode ask "explique como o plano é salvo"
opcode --mode plan "planeje a migração do cache"
opcode --mode execute "aplique o plano e valide"
opcode continue "continue a tarefa e valide os arquivos atuais"
opcode continue ID_DA_SESSAO "continue a tarefa"
```

`continue` sem ID segue a última conversa disponível do projeto atual; sem
conversa, começa uma nova. Com ID, escolhe uma sessão específica, e um ID
inexistente é erro (`--resume ID -p "..."` faz o mesmo). O novo pedido é
executado na sessão escolhida, sujeito ao modo, às permissões e às verificações
atuais; ferramentas anteriores não são repetidas e aprovações não são
restauradas.

No [app](interfaces.md), abra a paleta com `Ctrl+K` ou `/` no campo vazio.
`/ask`, `/plan` e `/execute` escolhem um modo. `/task` mostra ou recolhe o
plano e `/resume` abre a última conversa. A troca efetiva de modo exige
ociosidade, revoga aprovações lembradas e encerra processos da sessão.
Reenviar o modo atual preserva esses recursos e permite enfileirar outro pedido.
A política de aprovação também precisa permanecer a mesma durante o trabalho.

## Capacidades e contexto

Imagens são orçadas pelas dimensões e por uma reserva visual conservadora,
separada do texto. A compressão PNG/JPEG e o Base64 não são tokens de texto;
os bytes completos continuam no pedido e o limite HTTP de 32 MiB permanece.
A reserva não é uma previsão de cobrança: segue famílias conhecidas e usa uma
margem maior nas demais. As regras de referência são as documentações de
[visão da OpenAI](https://developers.openai.com/api/docs/guides/images-vision) e
[visão da Anthropic](https://platform.claude.com/docs/en/build-with-claude/vision).
Anexos incompatíveis com o modelo escolhido são recusados antes de aceitar a
mensagem; o rascunho e a imagem ficam preservados. Data URLs válidas são
normalizadas em memória. URLs remotas de imagem exigem anexar o arquivo, sem
download automático para descobrir suas dimensões.

Perguntar disponibiliza leitura, busca, navegação e perguntas ao usuário.
Planejar acrescenta o registro do plano; não disponibiliza comandos nem edições.
Executar permite carregar ferramentas mutáveis, mantendo suas permissões e o
isolamento existentes. Integrações MCP sem garantia de leitura ficam restritas
a Executar. Essas restrições são verificadas no executor, inclusive se o modelo
inventar uma chamada para uma ferramenta ausente. LSP é iniciado sob demanda por arquivo/tipo/marcador; MCP mantém descoberta e conexão explícitas.

O conjunto inicial contém leitura/busca, catálogo e estado da tarefa. O modelo
usa `get_tools_catalog` e `request_tools` para carregar capacidades adicionais.
Pedidos de comandos disponibilizam `bash`; ferramentas de processos são
antecipadas quando há pedido de trabalho em segundo plano ou referência explícita
a essas ferramentas. Schemas opcionais inativos expiram após oito passos; também podem ser substituídos ou descarregados. Carregamento não concede permissões.

O prompt de sistema não embute a árvore de arquivos do diretório atual. Listagens
entram por ferramentas, quando necessárias. A `ls` oferece filtros e páginas de
até 60 caminhos/6.000 bytes, com `offset`, `next_offset` e `more`; `get_project_map`
permanece disponível para mapas com metadados. `search_code_index` integra o
conjunto inicial, mantém um índice local SQLite/FTS5 e retorna seis prévias por
padrão. Reaproveita metadados por até 60 segundos e verifica o conteúdo atual dos
resultados retornados. Consulte [ferramentas de código](code-tools.md) para os
limites, a atualização do cache e a comparação multilíngue com o Codaro.

Perguntas que mencionam o projeto/repositório recebem leituras iniciais reais de
até quatro arquivos existentes: README, manifesto, ponto de entrada conhecido e
AGENTS.md. Cada leitura usa `view` com suas proteções, fica no histórico e contém
até 80 linhas/2.400 bytes, respeitando o orçamento restante. Isso oferece fatos
ao modelo; não comprova que ele interpretará o projeto corretamente. Outros
arquivos e entradas incomuns ainda dependem de busca/leitura pelo agente.

As instruções de `contextPaths` também incluem AGENTS.md por padrão. A leitura
automática é limitada a 16 arquivos/16 KiB totais, no máximo 4 KiB por arquivo,
sem arquivos sensíveis ou links externos. Valores conhecidos de credenciais
são removidos. Instruções de projeto não substituem pedidos do usuário nem
autorizam ferramentas. O prompt e a orientação limitada são recompostos por requisição; leituras iniciais de projeto são renovadas em cada turno aplicável.

## Perguntas ao usuário

`ask_user_question` aceita opções e texto livre. No app, use o cartão da
pergunta. Na CLI interativa, informe o número ou digite uma resposta.
A resposta volta como resultado da ferramenta e não concede permissões.
Sem interação ou após o prazo de espera, o agente recebe a indicação de que
precisa seguir com uma suposição e registrá-la. As perguntas pendentes são
canceladas ao encerrar a geração.

## Plano e validação

`update_plan` registra objetivo, até 24 etapas, 16 critérios de aceite e nomes
de verificações de `checks`. Apenas uma etapa pode ficar em andamento.
`get_task` consulta esse estado. `finish_task` aceita `planned`, `completed`
ou `blocked`. Para concluir, todas as etapas precisam estar completas e as
verificações exigidas precisam ter passado para a revisão atual.

As verificações usam `run_checks`, com autorização normal de cada comando.
Um recibo registra nome, hash do comando configurado, revisão, impressão dos
arquivos e resultado. Falha, cancelamento, timeout e falta de metadados de exit
code não contam como aprovação. Reexecutar um check invalida seu recibo anterior;
outros checks permanecem disponíveis. Mudar seu comando configurado também
torna o recibo antigo insuficiente.

Criação, edição e patch conferem o conteúdo efetivamente instalado, antes de
confirmar a transação. Os recibos guardam somente caminho e hashes anterior/
posterior; ausência de hash representa arquivo ausente. Na conclusão e em
`finish_task`, os arquivos afetados são conferidos novamente. Mudanças externas
com tamanho/mtime preservados, substituições por links e reaparecimento de um
arquivo removido invalidam essa confirmação. Cada arquivo afetado mantém o limite
de 16 MiB para a conferência final. A conferência não registra evidência
de leitura para citações e não concede permissões.

Uma escrita exclusivamente por essas ferramentas pode concluir como arquivo
salvo/conteúdo verificado quando não há checks configurados ou exigidos.
Isso **não significa testes aprovados ou correção semântica**. Os recibos de
arquivos nunca são promovidos a recibos de testes. Se checks forem exigidos e
a impressão global estiver indisponível, o resultado fica parcial: arquivos
confirmados, validação de testes pendente. Comandos de terminal, hooks e
integrações opacas continuam exigindo a observação ampla do workspace.

Uma impressão SHA-256 detecta alterações de conteúdo, criação e remoção dentro
do workspace, inclusive mudanças externas com tamanho/mtime preservados.
Edições pelas ferramentas invalidam a validação no commit, incluindo caminhos
externos explicitamente autorizados. A preparação ainda tenta observar uma
base global para detectar mudanças externas;
a confirmação de escritas com recibos usa o escopo afetado quando não há
comandos ou checks que exijam a impressão global.
Mudanças exigem verificações atuais; comandos arbitrários de `bash` não são
automaticamente promovidos a testes aprovados. Configure os checks necessários:

```json
{
  "checks": {
    "test": {"command": "go test ./...", "timeout": 120000},
    "vet": {"command": "go vet ./...", "timeout": 120000}
  }
}
```

O hash ignora credenciais, links, armazenamento do aplicativo e diretórios de
dependências/cache/build conhecidos. `.opcode/command-cache` fica fora. Limites: 20 mil arquivos e 128 MiB no total;
arquivos acima de 16 MiB, como binários, entram por tamanho e data. Se a impressão não puder ser produzida, não é possível
declarar validação global/testes atuais. Arquivos grandes não relacionados não
bloqueiam a confirmação dos arquivos afetados. Alterações externas fora do
workspace e em diretórios
excluídos não são detectadas por esse hash. Não há snapshot atômico do filesystem.
Testes aprovados comprovam sua execução; não comprovam cobertura ou correção
semântica de todos os critérios.

O relatório `get_validation_report` apresenta `file_changes`,
`affected_files_verified`, erros de verificação de arquivos/workspace e os
recibos de testes separadamente. Há no máximo 128 caminhos afetados por tarefa;
os hashes são mesclados para preservar o estado anterior à primeira edição e
o resultado da última. Criar e remover o mesmo arquivo não prova uma mudança
líquida. Retomadas preservam os recibos; uma nova solicitação independente limpa
esse escopo para que efeitos anteriores não comprovem uma nova implementação.
Os novos campos usam o JSON de estado existente, sem migração de esquema.

O estado fica na tabela SQLite `agent_workflows`, vinculado à sessão e à raiz
do projeto, com limite de 256 KiB por sessão. A migração é aditiva e reversível:
o downgrade remove somente os planos, mantendo sessões e mensagens. Retomar
não reaplica ferramentas anteriores nem restaura autorizações de outra execução.
Processos não sobrevivem ao encerramento do aplicativo.

## Limites configuráveis

Salve uma vez na configuração do usuário ou do projeto:

```json
{
  "runtime": {
    "mode": "execute",
    "maxSteps": 0,
    "maxSeconds": 0,
    "toolBudget": 384000,
    "firstTokenTimeout": 300,
    "idleTimeout": 90
  }
}
```

Valores omitidos ou zero no JSON usam os padrões acima. A CLI aceita
`--mode`, `--max-steps`, `--max-seconds`, `--tool-budget`, `--first-token-timeout`
e `--idle-timeout`. Entre os limites numéricos, apenas os dois primeiros
aceitam zero na CLI. `--mode` também vale com `--resume`.

`maxSteps` conta requisições ao modelo por tentativa, incluindo correções,
de 0 a 500. Zero remove o teto. Mesmo sem teto, 12 lotes consecutivos sem
novas chamadas de ferramenta caracterizam falta de progresso.

Ao esgotar etapas ou bytes de ferramenta, repetir chamadas ou encontrar
falhas reiteradas de ferramenta, o agente pode retomar até três vezes por
turno. Cada retomada reinicia a contagem de etapas e bytes e informa o
motivo ao modelo. O prazo e o custo do turno continuam valendo. Cancelamento,
problemas de credenciais e erros do provedor não ativam esse mecanismo.

### Execução sem supervisão

- **Contexto cheio** pode exigir uma chamada ao modelo de resumo após a
  redução local. O agente continua a partir do resumo, até 20 compactações
  automáticas por turno. Duas ocorrências seguidas sem novas chamadas
  distintas de ferramenta interrompem essa recuperação.
- **`waitSeconds`** (0–86.400; padrão 0 espera): sem resposta nesse tempo, a
  aprovação é negada e a pergunta volta ao modelo, que escolhe, registra a
  suposição no relatório final e segue. Sem interface (headless) isso é
  imediato.
- **`runtime.maxCost`** limita o custo estimado em dólares do turno. O agente
  confere esse total antes de pedir outra geração. Zero desativa o limite.
- **`--max-cost`** compara o total estimado da sessão com um valor finito
  em dólares. Zero desativa a opção. Quando o custo ultrapassa o limite,
  inclusive na última resposta, a CLI retorna `cost_limit` e sai com código 3.
  O custo inclui os turnos anteriores de conversas retomadas.
- **`checkpoints`** vem desativado. Quando etapas terminam, o agente revalida
  recibos e tenta um commit restrito aos caminhos alterados da tarefa. Sem
  diferença não cria branch nem commit. Em `main`, `master` ou na branch padrão
  conhecida de `origin`, cria antes `opcode/<objetivo>-<sessão>`. Alterações
  preparadas em outros arquivos permanecem no índice. Se um arquivo da tarefa
  já tiver mudanças preparadas, inclusive parciais, o checkpoint é pulado.
  A unidade é o arquivo inteiro. Revise mudanças locais no mesmo arquivo antes
  de ativar. Hooks continuam valendo e recusas são registradas no log.
  Se o commit falhar, a branch criada e as marcações de intenção de adicionar
  arquivos novos (`git add -N`) podem permanecer. Confira `git status`.
- **`autoChecks`** (padrão `false`): sem checks configurados, adota na
  inicialização os detectados em `go.mod`, `package.json`, `Cargo.toml`,
  `pyproject.toml` ou `Makefile`. Não são gravados no arquivo de configuração;
  tarefas com mudanças passam a exigir que passem.
- **Relatório headless:** a saída JSON traz `resumes`, `compactions` e `cost`;
  em texto, uma linha no stderr resume as retomadas.
- **Avaliação:** `internal/evaluation/testdata/autonomy.json` tem tarefas longas
  para medir com um modelo real:
  `opcode evaluate --cases internal/evaluation/testdata/autonomy.json`. A inferência
  requer também as opções de [avaliação real](evaluation.md).

`maxSeconds` limita o turno inteiro a 0–86.400 segundos, incluindo espera por respostas/aprovações; o padrão 0 não
impõe teto (os limites de primeiro token e de inatividade continuam valendo). `toolBudget`
limita conteúdo/metadados de resultados a 4.096–1.048.576 bytes por tentativa;
resultados individuais também são limitados. Não substitui a janela de contexto
do modelo nem estabelece orçamento monetário.

Quatro interações idênticas de ferramenta, argumentos normalizados e resultado
entre as últimas dez interrompem a execução. O limite geral continua valendo
mesmo quando resultados diferentes impedem essa detecção.

O timeout inicial aceita 1–1.800 segundos; o timeout de silêncio entre eventos
aceita 1–600 segundos. Um stream ativo não expira apenas por durar mais que essa
janela. Trabalho local para consumir um evento e execução de ferramentas não
contam como silêncio do modelo. O timeout não reenvia automaticamente a chamada.

Falhas e limites preservam o plano como bloqueado e encerram processos da
sessão. Instruções aceitas ainda pendentes são salvas após resultados de
interrupção para posterior retomada; cancelamento explícito descarta a fila.
Chamadas incompletas recebem resultados de interrupção para manter o protocolo
válido. Isso não desfaz operações já aplicadas.

## Verificação

```sh
go test -race -p 1 ./...
make test-desktop test-integration vet
```

A suíte cobre restrições dos modos, carregamento progressivo, contexto real,
limites/repetição, perguntas, persistência/migração, invalidação por edição,
recusa de comandos e recuperação do protocolo.

Os [testes reais](evaluation.md) exigem configuração explícita. Os testes
da antiga interface com Ollama estão no [registro histórico](ollama-live-tests.md).

## Conclusão verificável e trabalho parcial

Pedidos diretos de implementação/edição em Executar registram a impressão dos
arquivos antes da geração. Uma resposta final sem mudança verificável provoca
até duas tentativas de correção, dentro dos mesmos limites da execução. Se o
trabalho continuar incompleto, a execução termina bloqueada em vez de informar
sucesso. Essa identificação de intenção é auxiliar e não concede autorização.
Perguntas, análises e planejamento não exigem uma alteração artificial.

`finish_task` aceita `partial` para trabalho incompleto e `no_change_reason` para
justificar explicitamente uma conclusão sem mudanças (por exemplo, comportamento
já implementado). A justificativa fica salva na tarefa. O evento final carrega
`Outcome` como `completed`, `planned`, `partial` ou `blocked`; uma resposta recebida
não significa automaticamente que a tarefa foi concluída. Uma retomada preserva
a impressão inicial; uma nova solicitação independente começa outra comparação.
Os recibos continuam vinculados à revisão e ao comando efetivamente executado.

A impressão detecta mudanças de arquivos, não a correção semântica da alteração.
Uma justificativa do modelo é um registro explícito, não uma prova independente.

## Exploração separada e limitada

`explore_code` investiga uma pergunta de até 4.000 bytes em um histórico separado.
Disponibiliza somente leitura e navegação local: arquivos, diretórios, busca,
mapa, outline, símbolos e índice textual. Não inclui comandos arbitrários,
escritas, MCP, hooks nem outras chamadas de agentes. O nome legado `agent` usa
os mesmos limites e não cria outro worker independente.

Cada exploração tem no máximo seis etapas de modelo, 120 segundos, oito leituras
por etapa, 32 KiB de resultados lidos e relatório de até 8 KiB. Etapas, resultados,
tempo e custo também pertencem ao orçamento da execução principal. Cancelar o
turno cancela a exploração. O relatório é informação auxiliar: não aprova
operações, não comprova conclusão e deve ser conferido antes de editar arquivos.

## Contrato explícito e planos locais

O usuário pode salvar um contrato com as opções
`--task-kind`, `--target`, `--accept` e `--check` de um prompt. O contrato fica no
JSON da tarefa e não pode ser configurado por ferramentas do modelo. Sem contrato,
as heurísticas de texto permanecem compatíveis. Ele não amplia o modo atual; um
contrato incompatível é recusado antes de chamar o provedor. Explicar restringe a
leitura; Verificar filtra ferramentas tanto na exposição quanto na execução,
incluindo chamadas forjadas e `request_tools`, e exige recibos válidos.

Para a API nativa do Ollama, `update_plan` anuncia `objective`, `steps_text`,
`criteria_text` e `checks_text` como strings. Etapas usam uma linha `status|title`;
critérios e checks usam uma linha por item. Esse binding evita listas
serializadas como texto por templates locais, sem avaliar literais Python ou
converter argumentos de ferramentas arbitrárias. Outros bindings mantêm arrays
JSON estruturados. Ambos passam pela mesma validação do Store e não autorizam
comandos. O modelo fornece o conteúdo; a aplicação não fabrica o plano.

Ao encerrar uma edição simples sem checks disponíveis, o runtime registra
`partial`, alterações observadas e ausência de validação. Não gera recibos nem
converte esse estado em conclusão. Tarefas com verificações ou planos ativos
continuam sujeitas aos seus critérios e ao reparo limitado.

Leitura e edição dependente do mesmo arquivo precisam estar em respostas
distintas do modelo. Se uma resposta pedir `view`/`read_lines`/`read_symbol` e
também editar esse arquivo, a leitura retorna normalmente e a alteração recebe
um erro explícito de **nenhuma mudança aplicada**, antes de pedir aprovação.
O modelo deve observar a fonte e gerar os argumentos corretos na resposta
seguinte. Leituras e edições de arquivos independentes continuam agrupáveis;
a edição posterior mantém a autorização e a verificação de conteúdo atual.
Isso cobre `edit`, `write`, patches e operações de edição LSP identificáveis
pelo arquivo de entrada.

Se a API nativa do Ollama misturar `final_answer` com operações reais, a resposta
prematura é descartada. Somente as operações seguem para o runtime, sob os modos
e permissões normais; seus resultados voltam ao modelo antes da resposta final.
Argumentos incompletos, JSON inválido e respostas finais duplicadas continuam
recusados. O conteúdo de planos permanece fornecido pelo modelo e validado pelo
Store.

Pedidos de explicação/localização no modo Perguntar têm uma tentativa limitada
de reparo quando a resposta omite todos os caminhos de fonte consultados. A
referência deve vir de leitura bem-sucedida; buscas, erros e caminhos citados
somente em prosa não servem como recibo. O runtime pede a referência ao modelo,
sem acrescentar uma citação fabricada à resposta. A guarda verifica presença
de caminho, não a correção semântica da explicação nem o número de linha.
Pedidos explícitos sem referências desativam essa preferência, inclusive quando
enviados como nova instrução durante o turno. Leituras de uma solicitação antiga
não são promovidas a evidência atual pela retomada dos requisitos de ferramentas.

## Requisitos e diagnóstico

Pedidos explícitos `use/chame/call NOME_DA_TOOL` geram requisitos observáveis de
chamadas bem-sucedidas no turno atual. O runtime tenta corrigir passos ausentes
até duas vezes e recusa concluir sem recibos; partial/blocked continuam possíveis.
Isso não interpreta automaticamente toda condição semântica em linguagem natural.
Critérios de tarefa e verificações reais continuam necessários.

`get_runtime_info` informa versão, diretório, modelo, protocolo, orçamento,
ferramentas e índice sem expor credenciais. Use `opcode index` para gerenciar
dados derivados e `opcode doctor` para diagnóstico pela CLI.
`explore_code` devolve relatório limitado com fontes/recibos observados, passos e
bytes; a prosa do modelo permanece não verificada. O orçamento auxiliar inclui
os schemas efetivamente enviados.


## OpenAI e endpoints compatíveis

Chat Completions envia mensagens humanas sem imagens como `content` string.
Mensagens com imagens mantêm os blocos de texto/imagem, e o orçamento é calculado
sobre o envelope realmente enviado. Isso evita exigir suporte a partes multimodais
em servidores que só atendem texto. O campo `refusal` é exibido quando não há
`content`, inclusive no streaming.

Chamadas de função precisam ter IDs, nomes e argumentos que sejam objetos JSON
válidos. Arrays, `null`, escalares e chamadas interrompidas não chegam à execução.
Os números e os bytes válidos dos argumentos são preservados. `finish_reason=length`
sem texto legível ou com chamadas incompletas usa `ErrOutputLimit`; texto parcial
legível mantém `FinishReasonMaxTokens`.

Responses diferencia `incomplete_details.reason=max_output_tokens` de outros
motivos de resposta incompleta. O limite sem saída visível, inclusive quando há
apenas raciocínio, recebe diagnóstico de saída esgotada. Texto parcial legível é
preservado. Filtragem de conteúdo não é apresentada como limite de tokens.

Chat Completions e Responses continuam protocolos distintos escolhidos pela
configuração. Não há tentativa automática de trocar protocolo, aumentar orçamento,
remover parâmetros ou repetir uma geração já iniciada. Autenticação, TLS, limites,
cancelamento, permissões e validação das citações continuam nos caminhos existentes.
Ollama nativo mantém seus formatos e parâmetros; apenas compartilha a mesma
validação de objeto JSON para argumentos.

Contratos oficiais: [Chat Completions](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create),
[streaming](https://developers.openai.com/api/reference/resources/chat/subresources/completions/streaming-events) e
[limites de raciocínio/saída](https://developers.openai.com/api/docs/guides/reasoning).
Suporte OpenAI-compatible não certifica todas as extensões de cada gateway.
