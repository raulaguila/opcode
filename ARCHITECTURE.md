# Arquitetura das integrações e ferramentas deste fork

Este documento descreve os limites alterados na modernização. A visão geral do restante do aplicativo permanece no README.

## Instalação do servidor

O [instalador](scripts/install_opcode.py) valida a máquina, prepara os
serviços nativos e delega o provisionamento do realm ao
[módulo de identidade](scripts/opcode_identity.py). Nginx termina o HTTPS
público em 443 e valida novamente o certificado do Opcode em 4097. O segundo
domínio atende login e descoberta do Keycloak, pela porta local 18080. O
PostgreSQL permanece na rede do Compose. O Ollama atende em loopback.

A criação do realm precede a inclusão do escopo `opcode` para preservar o
escopo padrão `basic` e o identificador `sub`. A audiência inclui a URL do
recurso e o cliente confidencial de introspecção. A manutenção da identidade
usa a API administrativa por loopback. O [guia operacional](docs/installation-server.md)
cobre o estado privado, a renovação do certificado e a retomada.

## Delegação por MCP

`cmd/plugin.go` escreve um catálogo local para Codex e Claude Code. Cada
cliente cria uma sessão stdio e `internal/delegation/plugin.go` encaminha
as chamadas ao mesmo processo por socket Unix privado. `local.go` prepara
um índice temporário para snapshots opcionais e permite aplicar a árvore
revisada sem staging, por comando exclusivo do operador. A skill não controla
as permissões das outras ferramentas do cliente.

O [painel local](docs/operations.md) usa um listener de loopback com token
próprio. A seleção de perfis, os limites por projeto, as notas, a revisão
opcional e os webhooks ficam no supervisor. A CLI administrativa incorpora
os scripts Python da instalação dedicada. O plugin comum dispensa systemd.

`cmd/mcp_serve.go` inicia [o servidor](docs/mcp-server.md). O pacote
`internal/delegation` registra no mcp-go ferramentas tipadas de inspeção,
execução e revisão. O transporte HTTP valida o token local ou consulta
o servidor OAuth externo e remove a credencial antes de despachar a chamada.
`internal/llm/mcp` continua responsável pelas conexões de saída do agente.

A fila tem cancelamento por tarefa, limite de concorrência e gravação atômica
de metadados por UUID. O processo detém um lock do diretório de estado.
A restauração confere a configuração do projeto e marca trabalhos interrompidos.
A sessão SQLite, o HOME e a worktree pertencem à tarefa. O processo filho usa
a mesma CLI e o relatório JSON v1, com configuração de agente definida pelo
operador e sem mesclar o JSON do checkout.

O servidor gerencia worktrees destacadas e lê objetos Git por SHA. Cada
validação compara a árvore antes e depois dos checks em Bubblewrap.
`protection.go` lê exclusões da raiz, prepara o índice sem materializar arquivos
privados e audita o diretório. Cada verificação recebe uma exportação nova.
`criteria.go` aplica o escopo v2, produz evidências por requisito e consulta
rodadas. `recovery.go` mantém pontos de recuperação e limpeza offline.
O host e as ferramentas nativas do executor usam `workflow.WithinTargets` para
aplicar o mesmo escopo v2 antes da escrita e ao revisar o diff.
O host combina `checks` e `validationChecks` somente na validação. O executor
recebe comandos do primeiro grupo. Em `internal/delegation/repair.go`, a mesma
vaga de execução cobre a sequência de rodadas, com um novo prazo por rodada e
cancelamento comum. A transição registra a tentativa anterior, limpa a evidência,
mantém a sessão e verifica a árvore antes de editar. A política de validação
integra o vínculo do projeto. O limite de correções é uma opção operacional.
Uma reprovação pelo revisor de modelo continua exigindo o planejador.

`cmd/plugin_maintenance.go` controla o catálogo e o diagnóstico.
Consulte [limites do plugin](docs/plugin-reliability.md). A revisão
corresponde à árvore, enquanto `commit` identifica o commit produzido depois.
O comando local de aprovação vincula a operação ao estado, revisão e destino.
Somente a branch `opcode/<task_id>` pode ser criada e enviada ao origin.

- `attempt.go` define o contrato da rodada usado tanto pelo executor quanto
  pelo revisor. `evidence` é o SHA-256 de ID, contrato com rodada e feedback e
  revisão. É um vínculo de consistência, sem função de assinatura. A autorização
  local continua independente. Uma nova rodada conserva a sessão e arquiva o
  relatório disponível em `history/round-NN.json`.
- `catalog.go` mantém índices por ID, projeto e chave de requisição. Listas
  ordenadas por atualização atendem a paginação. O host valida os arquivos
  na inicialização, retém metadados e lê os detalhes sob demanda. A identidade
  da raiz e a política de validação têm hashes próprios. Limites, notas e
  roteamento do modelo ficam fora do vínculo de validação.
- `snapshots.go` mantém até 16 bases emitidas pelo host, segregadas por
  projeto, com até 512 KiB estimados de caminhos por base. A admissão repete a
  consulta de idempotência dentro do mutex depois de executar o Git fora dele.
  Na retomada, compara o estado anterior antes de reenfileirar.
- `notices.go` isola o envio assinado numa fila de 32 posições. A fila do
  executor não aguarda a resposta do webhook. Consulte [operação](docs/operations.md)
  para o tratamento de falhas, recuperação e limites.
- `cmd/application.go` controla configuração, conexão, sinais e encerramento
  comuns a `app` e `serve`. Cada comando cuida de sua interface e autenticação.
  A aplicação guarda a raiz inicial. Configurações dinâmicas continuam no
  serviço de configuração, separado em carregamento, padrões e validação.

## Limites e dependências

O agente consome a interface `provider.Provider`. Adaptadores privados convertem mensagens, ferramentas e streams de cada protocolo; `apiTransport` concentra HTTP e reenvios. Os SDKs de geração foram removidos. Bibliotecas de autenticação/assinatura de nuvem e a biblioteca MCP permanecem.

Modelos locais podem selecionar `api: "ollama"` para usar `/api/chat` com NDJSON e contexto aplicado por requisição. O adaptador traduz a função interna `final_answer` em conteúdo de resposta, descarta respostas prematuras em lotes mistos e mantém todas as ferramentas reais no caminho normal de autorização. O protocolo local compatível com OpenAI permanece disponível.

As fábricas de ferramentas dos agentes aplicam `tools.SecureTool` a cada entrada. A política de acesso é propagada pelo contexto e usa o serviço de permissões. O agente de pesquisa recebe somente ferramentas de leitura. O executor `tools/shell` é usado por comandos, inspeção Git, verificações, processos, LSP e MCP stdio. Configurações de segurança vêm da configuração global do usuário; opções do repositório não podem enfraquecê-las.

A leitura e a gravação de arquivos usam raízes `os.Root`. A instalação de edições pertence a `tools/transaction.go`, com staging, revalidação e restauração após falhas de execução. A persistência de mensagens e histórico continua em SQLite, sem migração de schema para o estado opaco de continuação dos provedores.

A navegação LSP utiliza os clientes existentes. Alterações no registro de clientes passam por `lsp.SetClient`/`DeleteClient`, e consumidores de ferramentas usam snapshots protegidos. As gravações do protocolo são serializadas e chamadas aguardam resposta com cancelamento.

O aplicativo é dono de um `ProcessManager` compartilhado por shell, verificações,
processos e PTYs de `serve`. O cliente consulta snapshots limitados; não
consome nem remove a saída que as ferramentas recebem. PTYs usam `creack/pty` e
uma tela VT limitada de `hinshun/vt10x`, sem suas sequências de controle chegarem
ao terminal externo. São duas dependências focadas, sem novos serviços. Ferramentas que recebem esse
manager apenas o emprestam: fechar um agente para trocar conexão não o encerra.
`App.Shutdown` encerra os processos compartilhados; fábricas independentes
atribuem um único dono ao manager que criam.

`agent.Submit` usa um único worker por sessão. Instruções durante uma geração
ficam em uma fila limitada e aguardam o fim do trabalho atual. O worker é o
único escritor das mensagens, mantendo chamadas/resultados de ferramentas antes
da próxima mensagem do usuário. Os canais de conclusão são bufferizados para
que a interface não precise drená-los para liberar o worker.

O worker mantém o modo e o catálogo de ferramentas por execução. Perguntar e
Planejar usam listas explícitas de capacidades; o executor recusa ferramentas
ocultas ou proibidas, independentemente das instruções do modelo. Contexto inicial
usa as ferramentas protegidas de leitura e gera chamadas/resultados reais.

`workflow.Store` guarda plano, modo, revisão e recibos de verificações na tabela
aditiva `agent_workflows`, pertencente à sessão e à raiz do workspace. Não guarda
permissões. Commits de arquivos notificam a invalidação; hashes limitados do
workspace detectam mudanças externas. Recibos vinculam checks ao hash do comando
configurado e à revisão atual. A migração pode ser revertida sem remover o
histórico da conversa.

`interaction.Questions` pertence ao aplicativo e mantém no máximo uma pergunta
pendente por sessão. O app consulta snapshots, recebe uma escolha/texto real e
devolve o resultado pelo protocolo de ferramentas. Cancelamento libera a espera;
respostas não alteram o serviço de permissões.

A paleta do app usa a lista de ações de `internal/desktop/web/screens.js`.
O diálogo ativo recebe as teclas antes da conversa. Falhas de envio e recusa
da fila preservam o rascunho.

Limites de etapas, duração e resultados pertencem ao worker. Um wrapper da
interface Provider limita a primeira resposta e o silêncio entre eventos, sem
contar a execução local das ferramentas. Não há reenvio por timeout. Falhas
reparam chamadas incompletas no histórico e preservam instruções já aceitas,
exceto no cancelamento explícito. Veja `docs/agent-runtime.md` para configuração,
exclusões da impressão de arquivos e limites de garantia.

O inventário estático `RegisteredLanguageSupport` é compartilhado pela ferramenta
de suporte e pelo gerador `scripts/language-docs`; fixtures de declarações/chunks
cobrem cada perfil e um teste de drift mantém a matriz Markdown atualizada. O
gerador não consulta configuração, PATH, fontes ou servidores instalados.

## Contratos e falhas

Resultados de ferramentas preservam `ToolResponse`, `IsError` e metadados JSON. Comandos retornam exit code, timeout, cancelamento, truncamento e timestamps. Inspeção Git e navegação LSP retornam estruturas limitadas. Processos têm identificadores e propriedade por sessão, prazo de expiração e encerramento no cancelamento da sessão ou do aplicativo.

Permissões de arquivos têm escopo de caminho resolvido; as de navegação externa usam origem de rede. Sem aprovação, acesso sensível/externo e operações mutáveis falham. Uma sessão autoaprovada é uma exceção explícita do usuário, não uma mudança no isolamento do processo.

Bubblewrap é o isolamento padrão no Linux. Ausência do binário ou recusa de namespaces causa falha; execução sem sandbox exige opção global explícita. Chamadas de geração aos provedores continuam no processo do aplicativo e não dependem da liberação de rede dos comandos.

Edições não fornecem transação distribuída entre SQLite e filesystem nem garantia de commit conjunto após falha de energia. Backups que não possam ser restaurados são mantidos e a falha é exposta. Estado em memória de processos não sobrevive ao encerramento do aplicativo.

## Observabilidade e credenciais

A captura de comandos e processos é limitada em memória. A fronteira das ferramentas remove valores conhecidos de credenciais de conteúdo, metadados e erros, preservando causas de erro para checagem de permissão. Isso não substitui controle de acesso a arquivos nem identifica segredos arbitrários escritos no código. O ambiente dos subprocessos é mínimo, com inclusões explícitas por configuração global. Payloads completos de mensagens LSP não são registrados pelo transporte.

A suíte real dos provedores exige tag de build e opt-in por ambiente; seu relatório omite credenciais, cabeçalhos e corpos. Não há métricas ou objetivos de latência/custo adicionais definidos por esta mudança.

Credenciais de provedores podem usar referências opcionais ao cofre nativo via
`go-keyring`. A lista e o diagnóstico offline permanecem em metadados; operações
autenticadas resolvem somente a conexão usada. Ao salvar no cofre, o app aguarda o resultado nativo antes de persistir a referência.
Falhas removem apenas a entrada nova; não há fallback para chave literal. O backend
injetável separa testes do cofre real. Limites e recuperação: [cofre nativo](docs/native-vault.md).

## Entrega e verificação

Go 1.27 ou posterior. O build continua sendo `go build .`; o módulo recomenda a toolchain Go 1.27.5 e os workflows acompanham os patches `1.27.x`. A verificação comum é `go test -race -p 1 ./...`, `make test-desktop`, `make test-integration` e `make vet`. Testes de sandbox usam dados temporários e indicam quando o ambiente não suporta namespaces. Testes externos de geração são separados e optativos.

`scripts/build-release` gera tar.gz (Linux/macOS), ZIP (Windows) e SHA256 locais com metadados fixos, trimpath,
CGO desativado e versão explícita. `make release-local` e o workflow de build
usam esse caminho; geração de artefatos não publica releases. O CI preserva a
suíte completa Linux e acrescenta smoke nativo limitado de CLI/config/render/permissões
em Linux/macOS/Windows, com cofre falso e startup sem inferência. O runner
`scripts/platform-smoke` isola ambiente e verifica preservação no segundo startup;
Windows continua recusando PTY, e sandbox de comandos continua Linux/Bubblewrap. O índice FTS5/BM25
pertence a um SQLite privado separado, incremental e limitado, sem migração do
banco principal. A consulta revalida acesso e conteúdo antes de retornar trechos;
não concede evidência de leitura para edição.

## Servidor local e autenticação MCP

`internal/server` oferece API autenticada somente em loopback. Seu ciclo de vida
é dono do cancelamento de workers, assinaturas de permissão e sessões anexadas.
Clientes desconectados não cancelam trabalhos aceitos, e snapshots não executam
operações. Requests de prompts podem ser deduplicados por ID; resultados usam
identidade da execução para não sobrescrever uma execução posterior. O encerramento
revoga permissões e cancela processos. Não há persistência do servidor ou dos PTYs
após encerramento, nem serviço web multiusuário. `cmd/attach.go` mantém instruções
em ordem e aprovações/respostas independentes para não bloquear um PTY.

OAuth MCP reutiliza o cliente existente, com PKCE/estado e vínculo de emissor e
recurso. Credenciais são documentos privados globais separados da configuração;
uma geração de login impede que um refresh antigo restaure tokens removidos.
Os transportes de dados e de autenticação recusam redirects. Tokens registrados
em memória participam da redação de ferramentas e snapshots. As APIs e os limites
operacionais estão em `docs/server-and-auth.md`.

Consulte `docs/tools.md` para configuração, limites e diferenças entre rede de subprocessos, navegação web e serviços MCP. Consulte `internal/llm/provider/integration/README.md` para testar contas reais dos provedores.

## Provedores, perfis e primeiro acesso

O caminho global padrão é `~/.opcode/config.json`; overrides de projeto usam
`.opcode/config.json`. A resolução central em `config/migration.go` mantém os
JSONs anteriores como fallback, atualizados no próprio caminho. A primeira
inicialização normal sem arquivo global compatível publica o template embutido
com arquivo 0600 e pastas novas 0700. Um link atômico impede substituição por
inicializações concorrentes; nenhuma chave resolvida entra no template.
Diagnósticos offline e configurações explícitas não o criam. Criar a pasta nova
apenas para configuração não muda um banco existente na pasta anterior.

`models.DiscoverProviderModels` consulta catálogos HTTP limitados e canceláveis,
sem mutar o registro. `config.ModelCatalog`/`ProfileModelCatalog` capturam snapshots
no chamador e preservam definições explícitas. Perfis distinguem ID, nome e
backend; `Model.ProviderProfile` seleciona a conexão enquanto `Model.Provider`
continua selecionando o adaptador. `ProviderForModel` fornece credenciais e
endpoint da mesma conexão usada para a descoberta. `LOCAL_ENDPOINT` sobrescreve
somente a conexão local legada. Variáveis de ambiente não são serializadas.

O app consulta o catálogo ao abrir o seletor (`Ctrl+O`), permite filtrar
e definir o modelo por função (`Ctrl+A`). As escolhas de modelo para as
funções coder/task/title/summarizer persistem no JSON. Modelos sem contexto
informado identificam seu limite conservador como estimativa. Metadados
persistidos permitem reconhecer uma escolha mesmo sem catálogo disponível.

`app.configurableCoder` mantém identidade de serviço e broker estáveis antes do
primeiro modelo. `App.ConfigureCoderAgent` só troca o delegate ocioso, encerra o
anterior e mantém um único encaminhador de eventos. Pedidos sem setup retornam
um erro explícito; endpoint ou credenciais alterados sem reconstrução bem-sucedida
não continuam usando o cliente anterior. O primeiro acesso interativo abre o
cadastro; `--prompt` exige configuração válida antecipadamente.

O teste de conexão consulta o catálogo. A prova de chamada de ferramenta em
`opcode doctor --probe-model` requer inferência. Servidores MCP são cadastrados
pela CLI ou no arquivo global. A configuração de LSP vale no próximo início.
Escritas JSON preservam campos desconhecidos, usam temp privado e rename
atômico; alterações de settings são recusadas durante a execução do agente.
Veja `docs/model-selection.md` e `docs/integrations-settings.md`.

## Contexto preventivo e extensões explícitas

O pacote `internal/llm/agent` estima o payload completo antes da rede: prompt de
sistema efetivo, histórico/anexos/continuação, schemas e reserva de saída, com
margem de segurança. Usa tokenizer compatível em famílias reconhecidas e heurística nas demais;
JSON/overhead ainda são aproximações calibradas por uso real. Compactação
preventiva mantém instruções humanas e troca mais recente e substitui lotes
concluídos integralmente por recibos recuperáveis, inclusive no turno atual. Se o pedido
ainda não couber, o agente pode chamar o modelo de resumo e continuar com
o histórico reduzido. Títulos e resumos também têm orçamento.
`ContextControl` e `QueueControl` são capacidades opcionais; editar a fila retira
atomicamente o item sob o lock do worker e volta pelo Submit/ACK normal.

Conversas recuperadas e findings com SHA256 são dados históricos, sem evidência
atual de leitura nem autorização. Findings privados usam `internal/localstate`,
separados por workspace/sessão, com limites de 32 registros e 128 KiB; cada fonte
é lida com a política de acesso existente e limite de 16 MiB. Alterações nas
fontes são marcadas como stale. O log de depuração pode incluir pedidos e saídas de ferramentas.
Trate esse arquivo como privado.

`internal/extensions` lê somente diretórios de skills explicitamente configurados
no JSON global (até 64 skills de 16 KiB). `ExtensionControl.InvokeSkill` aceita
invocação explícita do usuário via Submit, sem ferramenta equivalente para o
modelo. Hooks globais before/after-tool reutilizam bash, aprovação e sandbox,
sem interpolar texto do modelo; são bloqueados em Ask/Plan e limitados a 16
execuções de até 30s por turno. Falha ou recusa interrompe o turno, não concede
permissões nem reverte efeitos de comandos. Contratos e exemplos estão em
`docs/context-and-extensions.md`.


## Avaliações reproduzíveis

`internal/evaluation` e `opcode evaluate` validam offline 16 fixtures com
contratos limitados; resultados não executados são null, sem nota de modelo.
`--live --provider-config` usa um subprocesso real por caso com HOME/workspace/DB
privados, descartados no final. Execute exige opt-in adicional e grants únicos
somente dentro da fixture; sandbox, bloqueio de rede e credenciais continuam
protegidos. Relatórios contêm resultados por critério, identificação do modelo e
contagem de chamadas, sem respostas/payloads. O contrato e o teste Ollama opt-in
estão em `docs/evaluation.md`.


## Workspace da interface e estado local

`session.Catalog` persiste a última conversa e o arquivamento por projeto.
`configurableCoder` registra a sessão após aceitar pedidos, inclusive skills e
auditorias. A CLI verifica o marcador antes de retomar. Na ausência de um alvo
válido, escolhe a conversa principal mais recente com mensagens, excluindo as
arquivadas. Um UUID solicitado explicitamente é consultado diretamente.

`internal/desktop/web/app.js` associa cada envio à conversa de origem. A
confirmação libera o editor independentemente da atualização do histórico.
Uma edição posterior ou a troca de conversa prevalece sobre a confirmação.
O cliente consulta a fila do agente e evita exibir uma resposta provisória
quando já há uma resposta posterior no mesmo turno.

## Interfaces: terminal e app

O desktop separa rotas, sessões, modelos, conexões, preferências e busca de
arquivos. No navegador, `screens.js` fornece a estrutura dos diálogos e o
contexto de tela. Cada componente expõe os controles públicos necessários.
`startup.js` inicia a consulta ao servidor depois que todas as telas carregam.
O teste JavaScript segue a ordem dos scripts em `index.html`.

- A CLI (`cmd/root.go`, `internal/app/console.go`) separa o resultado em stdout
  do progresso em stderr. Com `-f json` reconhecido, falhas de inicialização
  também produzem um relatório v1. Depois que a execução entrega o relatório,
  o comando propaga o código de saída sem repetir o JSON.
- `internal/app` observa o custo da sessão e relê o valor persistido ao
  encerrar. Se o total passar de `--max-cost`, o resultado é `cost_limit`
  (saída 3), mesmo se o evento final ainda não tiver sido entregue.
- `opcode app` serve a página embutida em loopback. O bilhete de abertura
  é trocado uma vez por uma chave da instância. O navegador e a janela Wails
  usam o mesmo backend. Veja [interfaces](docs/interfaces.md).
- A API aceita mensagens com HTTP 202 e `queued` retornado por `Submit`.
  Reaplicar o mesmo modo preserva permissões e processos. Uma mudança real
  de modo ou política requer o agente ocioso. O backend resolve o ID de uma
  aprovação em uma única lista de pendências. A ordem de apresentação não
  determina a qual operação a decisão se aplica.
- `serve` e `attach` têm autenticação própria e dão acesso a processos
  persistentes. `watch` observa o histórico salvo em modo de leitura.

Uma conexão cuja variável de chave não está definida carrega desligada e
marcada (`config.KeyMissing`), em vez de impedir o carregamento; a chave literal
do arquivo nunca a substitui. As perguntas do agente podem trazer uma nota curta
por opção (`notes`), validada como as opções.

## Revisão e undo/redo de arquivos

Com `runtime.checkpoints`, a conclusão de etapas pode gerar um commit Git.
O agente revalida os recibos e ignora arquivos sem diferença. Se um dos
caminhos da tarefa tiver alterações no índice, o checkpoint é recusado.
`git commit --only` recebe caminhos literais e deixa alterações preparadas de
outros arquivos fora do commit. Consulte os [limites](docs/agent-runtime.md).

Commits bem-sucedidos das ferramentas notificam um observador com conteúdo
anterior/posterior e identificador do turno. `review.Store` guarda snapshots
privados por workspace/sessão. Falhar ao registrar causa rollback da edição.
A interface mostra diffs e recibos de verificações, e prepara uma reversão antes
de solicitar aprovação por arquivo. Antes de aplicar, compara o conteúdo atual
com o esperado; alterações externas ou fora de ordem causam conflito.

Aplicar undo/redo reutiliza a transação protegida de arquivos e invalida os
recibos de verificações. Aprovação não elimina a revalidação de conteúdo. Os
locks de revisão não ficam retidos enquanto o usuário decide a permissão.
Arquivos, estado de revisão e SQLite não formam uma transação distribuída nem
uma garantia contra falha de energia. Comandos, serviços externos e modificações
manuais não são desfeitos por esse recurso.

## Ferramentas de código, artefatos e MCP sob demanda

`get_project_map`, outline e leitura de símbolos reutilizam a política de acesso;
leituras parciais não autorizam edição integral. Hierarquia, rename e substituição
LSP usam os clientes existentes, limites de resposta e transações com diffs.
`discover_checks` apenas sugere comandos; somente uma verificação executada para
a revisão/digest atuais produz recibo válido.

Saídas extensas podem gerar artefatos privados, redigidos e vinculados à sessão,
com cotas por página, arquivo, sessão e armazenamento total. O identificador
opaco permite consultar informação, páginas e ocorrências sem repetir comandos.
Artefatos continuam sendo snapshots históricos, sujeitos ao truncamento anterior
do buffer de processo; não concedem permissões nem evidência de leitura atual.

MCP registra despachantes nativos, sem iniciar processos ou rede na abertura.
`list_mcp_tools` consulta uma página de schemas após aprovação;
`call_mcp_tool` executa somente em Executar, também após aprovação. Nomes externos
não podem imitar uma capacidade nativa para mudar sua classificação. Recursos
MCP são páginas/textos não confiáveis, limitados e sujeitos à política de leitura.
Cada chamada captura o cadastro e fecha seu cliente; não há cache de credenciais
ou conexões antigas após uma edição. Uma chamada aprovada em andamento conserva
seu snapshot até concluir ou ser cancelada. Veja `docs/code-tools.md` para cotas.


## Identidade e publicação

O módulo público é `github.com/raulaguila/opcode`, com binário `opcode` e branch
`develop`. README e scripts instalam o código desta origem, sem presumir pacotes
Homebrew/AUR ou releases já existentes. O workflow de build usa permissões de
leitura. Uma tag de versão dispara testes, vet, auditoria, o builder local e atestações de origem via GitHub Actions. O script local de release apenas prepara uma tag, sem push.
A licença original e a proveniência são preservadas. `autoCompact` prepara o
contexto local da mesma sessão; a UI não dispara resumo remoto ou sessão nova
por esse limiar.

## Conclusão, calibração e exploração limitada

O worker registra o digest inicial para pedidos explícitos de implementação em
Executar. `workflow.Store` persiste `requires_changes`, `start_digest` e
`no_change_reason` no documento JSON existente, sem nova migração. A conclusão
exige alteração verificável ou justificativa explícita; reparos são limitados a
duas tentativas, com resultados `partial`/`blocked` preservados no evento final.
Nenhuma dessas informações constitui uma autorização.

A calibração pertence ao runtime do agente. `provider.ContextWindowController`
reconstrói uma conexão com janela menor sem realizar chamadas. Somente falhas
reconhecidas antes de conteúdo/chamadas permitem até dois novos pedidos de
geração. O histórico e ferramentas já executadas não são repetidos. A pasta de
dados recebe documento privado limitado com chaves hash e validade de 24 horas;
falha de leitura/gravação gera aviso e o ajuste permanece possível em memória.

`explore_code` e o alias legado `agent` usam outro histórico, sem outro worker,
com lista explícita de ferramentas locais de leitura. Não recebem MCP, comandos,
escritas, hooks ou agentes aninhados. Limites locais de etapas/tempo/resultados
somam-se ao orçamento principal; uso do modelo é contabilizado na sessão pai.
Cancelamento e erros propagam-se pelo mesmo contexto. Não existe serviço extra
nem dependência adicional para essas capacidades.

A manutenção offline de configuração fica em `internal/config/manage.go`; a
versão do documento é aditiva. `workflow.Contract` persiste o resultado esperado
definido pelo usuário, e o runtime filtra suas capacidades na exposição e na
execução. `plan_arguments.go` mantém o binding plano de Ollama separado da
validação do Store. `models.InspectOllama` consulta somente metadados. Para isolar outra
worktree, execute o Opcode com `--cwd` apontando para ela.

## Recuperação estrutural e projeções derivadas

`tools` possui descoberta/exclusão compartilhada e índice FTS5. `.opcodeignore`
é aditivo às exclusões Git/fixas; nunca libera credenciais, links, dependências
ou estado privado. O cache de regras é limitado e invalida com metadados do SO.
Listagem fornece snapshot e leitura paginada verifica SHA256 antes de continuar.
O mapa estrutural é bounded e lê fontes/manifests somente sob acesso normal.

Go usa go/parser; nove gramáticas selecionadas de gotreesitter adicionam parsing
local sem CGO. As nove gramáticas têm prazo, cancelamento e teto de memória; todas as fontes estruturais são limitadas a 256 KiB. Falhas mantêm recuperação textual. O inventário distingue
fixtures sintáticas de resolução semântica pelo LSP. LSP registra inicializadores
lazy por mapa de clientes, selecionados por tipos/marcadores/presets; Shutdown
remove o registro, cancela inicialização e fecha clientes/watchers.

`App` é dono do IndexWatcher: debounce de 150 ms, reconciliação a cada 60 s,
atualizações incrementais de até oito arquivos, prazo configurável, até 2.048
observadores de diretório e cancelamento/join em Shutdown. Falha na observação
mantém reconciliação e refresh por busca. Arquivos lidos/recentes têm prioridade.
SQLite mantém a transação anterior em falhas de refresh/rebuild; pause é estado
privado, sem alterar a configuração do usuário. `opcode index` não faz inferência.
Limites de cache SQLite/parser não são uma promessa de RSS total do processo.

`memoryindex` é dono de outra projeção privada SQLite/FTS5, por hash do projeto.
`message.Service` projeta texto finalizado/resultados redigidos; `agent` projeta
findings com fontes/hashes. Falha da projeção é diagnosticada sem apagar o dado
original. Buscas de conversa confirmam que a mensagem original existe e findings
revalidam fontes. Não são evidência de leitura atual nem autorização.

Embeddings são opt-in global, por HTTP para IP loopback `/api/embed`, sem proxy,
redirect ou download de pesos; texto é redigido. Respostas, dimensões, tempo,
pool e cache são limitados. RRF combina ranks com BM25 e conserva fallback
lexical. A configuração do projeto não pode habilitar esse fluxo de dados.

Prompts têm versão, identidade única e perfis por janela/modo/protocolo. Guidance
é relido com limites por pedido. O catálogo pagina metadados; schemas opcionais
expiram, MCP/skills têm instruções/schemas lazy. Chamadas explicitamente pedidas
pelo usuário exigem recibos antes de conclusão. Isso não prova critérios semânticos.

O avaliador oferece contrato JSON comum para executáveis adapters explícitos
Opcode/Codaro/Crush. Modelo, contexto manual, modo e hash de fixture precisam
coincidir; métricas externas são identificadas como declaradas. O worker nativo
mede uso do runtime, chamadas, arquivos e recibos. Nenhum código/prompt FSL do
Crush foi incorporado. Novas dependências de produção: gotreesitter (gramáticas
selecionadas), go-gitignore e tokenizer com vocabulários embarcados. Build
CGO_ENABLED=0 continua suportado.


## Evolução comparativa, fontes e decisões

As ferramentas de leitura emitem `SourceReadReceipt` com snapshot/hash/faixa. O
runtime preserva os metadados inclusive no contexto inicial e restringe recibos
ao conteúdo realmente entregue. Citações são orientação do prompt: o runtime não
as valida nem bloqueia a resposta.

`interaction.Questions` mantém uma decisão pendente por sessão; lotes de até
cinco itens têm IDs e validação por tipo. A CLI e o app
coletam respostas sem alterar autorizações. Os diálogos e as teclas em uso
estão no [guia de interfaces](docs/interfaces.md).

A avaliação compara relatórios limitados por hash/condições/versões, com null
para métricas ausentes. Drivers Codaro/Crush usam workspaces descartáveis e
capacidades declaradas, sem inventar recibos externos. O worker de ranking
reutiliza a ferramenta protegida de busca, mede cache frio/quente e informa
a estratégia efetiva inclusive fallback lexical. Não há instalação automática
nem serviço adicional. A política `parser-v5` invalida blocos de parsers antigos.
O [inventário gerado](docs/language-support.md) registra os 42 perfis atuais e
suas fixtures de extração local.


A recuperação de protocolo reconhece uma resposta final Ollama malformada por
`ErrInvalidFinalAnswer`. Há no máximo uma regeneração por turno, sem texto
parcial/calls publicados e sem reenviar operações concluídas. Parsers e permissões
continuam exigidos. A avaliação inclui temperatura
observada; o driver Codaro fixa zero apenas no codec público, preservando seu
transporte e execução. Comparação distingue zero de observação ausente.

## Processos LSP

O observador separa registro, pré-carga, padrões e entrega de eventos. O
matcher usa `doublestar`, restringe padrões relativos à raiz registrada e
une as máscaras de todos os registros correspondentes antes do despacho.

O cliente LSP drena stderr com buffer fixo de 4 KiB, inclusive linhas enormes, sem reter
ou registrar o conteúdo. `StderrStatus()` contém apenas bytes/estado em memória.
O executável é verificado antes do wrapper de sandbox; avisos de ausência são
localizados e deduplicados por fingerprint da configuração. O fechamento é
idempotente e aguarda o processo, o transporte e o dreno.

## Responsabilidades nos caminhos de streaming e busca

A geração é dona do `message.StreamBuffer`, que acumula texto e raciocínio sem
copiar o prefixo a cada fragmento. O worker publica snapshots imutáveis em até
50 ms quando recebe novos eventos, ou a cada 4 KiB. Checkpoints duráveis ocorrem
em até 1 s quando há eventos, ou 16 KiB, e nas fronteiras de conclusão, tools,
erro e cancelamento. Não há timer independente que grave em silêncio durante
um provedor parado. O serviço de mensagens mantém o último snapshot publicado
como overlay de `Get/List`, para uma reconciliação não regredir ao checkpoint.
Uma gravação durável bem-sucedida ou exclusão remove o overlay. Se a gravação
final falhar, o progresso continua em memória; isso não é promessa de recuperação
após encerrar o processo. Snapshots não compartilham partes mutáveis com o worker.

O orçamento do provedor mede um `PreparedRequest` imutável, e o mesmo envelope é
enviado. Compactação e mudanças de histórico/ferramentas/opções exigem nova
preparação. Título, resumo e exploração seguem o mesmo contrato. Transportes e
autenticação pertencem à conexão; clones de prompt/contexto preservam
esse proprietário sem misturar conexões, credenciais ou políticas TLS.

O broker mantém uma fila limitada por assinante. Saturação preserva a cauda e
marca `ReconcileRequired`; não oferece entrega ilimitada de todo evento.
Forwarders usam `PublishEvent` para preservar a marca. Mensagens e sessões
recarregam estado autoritativo; permissões consultam pedidos ainda pendentes e
continuam exigindo resposta explícita para o escopo original. O servidor já
consulta snapshots vivos em seu polling. Encerrar o broker também encerra seus
waiters de assinatura, mesmo se o contexto do assinante permanecer ativo.

A busca captura candidatos e escopo sob o semáforo do índice e o libera antes
do HTTP de embeddings. O refresh possui statements preparados por transação.
Snapshots de ignore pertencem a uma operação, validam seus stamps antes do
commit/resultado e rejeitam a operação ao exceder 65.536 políticas observadas.
Caminhos sensíveis, symlinks e autorização continuam verificados por caminho.
Embeddings usam até 16 misses/64 KiB em um lote e podam o cache uma vez por lote;
resultados revalidam política e hash antes de sair. O índice continua navegação,
sem fornecer evidência de leitura para edição ou citação. Redatores preparados
pertencem à operação; a saída de `SecureTool` captura credenciais novamente.

O app edita conexões em `internal/desktop/web/connections.js` e usa a API local.
A persistência da configuração e o acesso ao cofre ficam no backend.

## Correções da auditoria de integridade

Inspeções Git neutralizam drivers externos e programas de assinatura antes de
consultar arquivos, inclusive durante `status` e listagem de nomes. A capacidade
de inspeção monta a workspace somente leitura no sandbox; a capacidade de
mutação de worktrees continua separada e dependente de aprovação.

`localstate.LockFile` protege o catálogo de sessões e o registro de revisão
entre processos. Usa um arquivo de trava estável e privado, separado do JSON
substituído por rename, valida os handles e falha explicitamente após cinco
segundos de disputa. O kernel libera a trava ao fechar o handle ou encerrar o
processo. Os sidecars `.nome.json.lock` permanecem no diretório privado. O
`Lock` anterior continua sendo uma exclusão local ao processo para outros usos.

O orçamento visual separa os bytes enviados do texto tokenizado e acrescenta
uma reserva por imagem. O envelope aprovado continua sendo o enviado, com o
limite HTTP existente. Anexos incompatíveis são recusados antes do ACK. Corpos
HTTP e IDs de resposta não são mensagens públicas; a classificação interna de
contexto continua disponível sem expor esses dados em logs.

A indexação mantém cotas separadas de texto e leitura total. A retenção da busca
de conversas só roda quando ultrapassa o limite e remove apenas os registros
excedentes, na mesma transação para metadados e FTS. Essas projeções continuam
sem conceder permissões ou constituir prova para citações.

## Atualização incremental e propriedade das projeções

O watcher do índice mantém, apenas durante seu ciclo de vida, um conjunto limitado
de caminhos alterados e a cobertura dos diretórios observados. Uma busca usa
deltas somente após snapshot completo e cobertura conhecida. Perda de eventos,
falha de cobertura, troca de credenciais/limites ou política de ignore forçam
descoberta completa; há reconciliação periódica em 60 segundos. Sem watcher,
as consultas conservam a descoberta completa. Atualizações explícitas e rebuild
continuam completos. Resultados ainda revalidam autorização, política e hash.

O lote em segundo plano prioriza arquivos inéditos/alterados e depois a
verificação mais antiga. Isso permite avançar mesmo quando entradas do começo
expiram. Transações limitam texto armazenado, leitura por refresh e quantidade
de arquivos também nas atualizações parciais.

O app recebe avisos de mudança e relê a conversa por página ou por delta.
O histórico em SQLite é independente do limite de apresentação. A visualização
da conversa não concede evidência de leitura às ferramentas.

A projeção de busca de mensagens pertence ao serviço de mensagens, com uma
conexão SQLite preguiçosa e limitada. Cada uso revalida diretório/arquivo
privados e sua identidade; substituições provocam reabertura. Shutdown cancela
operações antes de fechar a conexão. Chamadas avulsas de busca/findings
preservam seu ciclo de abrir/fechar; nenhum cache global de conexões foi criado.

Citações usam buffer limitado para hash/linhas e observações de no máximo 32
caminhos pertencentes a uma única fase de validação. Cada intervalo conserva
sua checagem própria; nova validação, reparo ou turno faz nova leitura. Essa
projeção não concede acesso. A decisão de contexto continua usando o envelope
serializado aprovado, sem reconstruí-lo no envio; somente os pesos visuais dos
componentes deixam de exigir serializações redundantes do histórico.

Veja [medição de desempenho](docs/performance.md) para fixtures e comparação de
alocações, separadas de inferência e da aceitação em PTY.


## Continuação limitada, páginas de apresentação e contagens exatas

A indexação em segundo plano mantém uma fila limitada de continuação. Pendências
de descoberta/alteração são separadas da revalidação por expiração; o TTL não
reinicia um passe em andamento. Cada lote de produção lê até 128 arquivos e cede
antes da próxima leitura ao atingir aproximadamente 1 MiB ou 200 ms, depois de
realizar pelo menos uma leitura. Esses orçamentos são cooperativos: não interrompem
um parser no meio; o contexto externo e as cotas duras continuam valendo. Eventos,
política, credenciais e cobertura ainda invalidam a confiança. A verificação dos
hits usa hash em fluxo com o limite por arquivo do índice; candidatos que cresceram
além dele são descartados, sem ignorar falhas de autorização ou leitura.

`message.HistoryPager` é opcional e serve somente à apresentação. A implementação
SQLite usa páginas por `(created_at,rowid)` e retira dados binários e continuação
opaca do provedor antes de decodificar o JSON no Go. `List`/`Get` permanecem
completos para o agente. O app consulta até
100 mensagens por página e limita a apresentação a 300 mensagens. A versão da
conversa permite reaproveitar conteúdo estável e atualizar apenas a parte recente.
O servidor mantém um cache limitado de Markdown renderizado.

O payload dos provedores é serializado uma vez para o envio. A projeção de imagens
para orçamento usa os nós tipados já construídos, sem decodificar novamente o
Base64 do envelope; não altera os bytes congelados nem o histórico do usuário.
Cada conexão possui seu tokenizer privado, compartilhado por clones compatíveis,
com uso sincronizado. Até duas contagens exatas por digest/tamanho são retidas,
sem guardar texto de prompt ou credenciais. Modelo/encoding diferente não reutiliza
o contador; payload diferente é contado novamente.
