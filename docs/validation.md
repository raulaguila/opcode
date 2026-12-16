# Validação do Opcode

## Verificação independente e autocorreção em 16/12/2026

O [ensaio comparativo do Nemotron](nemotron-plugin.md) detalha a execução
das 100 tarefas após a amostra inicial, as condições de teste e as falhas.
Para reproduzir os testes de regressão, use `go test -race -p 1 ./...`,
`make test-integration test-mcp test-plugin-eval test-plugin-replay` e
`make vet complexity staticcheck`. Os testes de delegação cobrem separação
dos comandos do host, histórico, limites, interrupção da repetição sem avanço
e ausência de evidência herdada. Use o runner Windows para o teste nativo
`TestInvalidPolicyPreservesConsentAndReplacedRootRequiresApproval`.

Foram aprovados os 43 pacotes com testes em Linux nas execuções Go normal,
com detector de corridas e de integração. Também passaram a análise estática,
`govulncheck`, os testes do desktop, do instalador, do MCP, os oito testes
Python do avaliador e a verificação do inventário de linguagens. O replay
inclui 100 tarefas e um teste inativo que só pode passar após uma correção.
Em perfis descartáveis, o Codex descobriu 13 ferramentas e o Claude Code
se conectou. A API da NVIDIA atingiu 99 de 100 na primeira tentativa.
O único cancelamento passou no reteste isolado.

## Plugin supervisionado em 16/12/2026

A suíte normal do Go passou com 64,0% de cobertura de instruções, sendo
66,6% em `internal/delegation`. A suíte de integração com detector de
corridas passou. Também passaram vet, Staticcheck, Gocognit, verificação da
documentação gerada e `govulncheck` após a atualização de dependências.

- `make test-plugin-eval` aprovou as 100 soluções e rejeitou os 100 controles
  negativos. `make test-plugin-replay` exercitou as 100 tarefas em repositórios
  temporários com o binário, MCP e chamadas de ferramentas programadas.
- `scripts/plugin_clients.py --binary bin/opcode --model nemotron-3.5-bolt:e4b`
  validou o ciclo de cadastro, diagnóstico, atualização, reversão, reparo e
  remoção em perfis descartáveis. O Codex descobriu as 13 ferramentas.
  O Claude Code validou o manifesto e conectou. O Codex avisou que não criou
  aliases no perfil temporário. Não houve conversa autenticada ou paga.
- No caso 0 com contrato v2, `nemotron-3.5-bolt:e4b` passou na primeira
  rodada em 25,114 s. `llama3.1:8b` falhou em duas rodadas, com nova correção
  recusada em 40,097 s totais. Veja os [dados da amostra](evidence/plugin-2026-12-16.jsonl).
  Uma tarefa não estabelece uma taxa de qualidade nem economia de tokens.
- Os seis pacotes CLI e seus inventários passaram na conferência de SHA-256.
  Dois builds Linux amd64 foram idênticos. O teste do instalador usa um
  verificador simulado. A assinatura de origem depende de uma tag publicada.

Veja o [procedimento e as limitações](plugin-reliability.md).

Os testes Go determinísticos verificam protocolo de provedores, permissões,
transações, persistência, contexto, extensões e fluxos da interface. As avaliações
com um modelo real medem outra coisa: se esse modelo consegue cumprir os
critérios de uma tarefa usando a aplicação. Um resultado não substitui o outro.

## Correções da auditoria — 16/12/2026

Consulte [resultados por achado](correcoes-auditoria.md). A suíte Go cobre
a revalidação de evidência, migração, isolamento de registros inválidos,
paginação, webhook lento, pedidos simultâneos, recuperação a partir de um
resumo, padrões LSP e limites do socket. `make test-desktop` executa também
o teste do painel com DOM simulado. `make test-installer` verifica a
restauração em diretórios descartáveis, com tar real e Compose simulado.

`make test-mcp` usa também um projeto com ID de 64 caracteres, leituras
fixadas pela base entre dois clientes e um reteste após o pedido de correção.
`make bench-summary` mede a preparação de contexto em quatro tamanhos
sem inferência. O teste funcional limita o número de preparações e confirma
que somente a última requisição medida é enviada.

## Plugin local e operação — 15/12/2026

- `make quality test-mcp` cobre análise estática, Go, integração com detector de
  corridas, testes do frontend, instalador e administração. O teste MCP usa
  Git e um modelo simulado, duas sessões stdio no mesmo host, revisão cruzada,
  correção, simulação da aplicação, aplicação real e preservação do índice.
  Também verifica stdio independente e HTTPS com OAuth de teste.
- Em perfis descartáveis, Codex CLI 0.178.0-alpha.5 descobriu as 13 ferramentas
  pelo app-server. Claude Code 2.1.186 validou os manifestos e confirmou conexão
  em `claude mcp list`. Instalação, cadastro adicional e remoção foram testados.
  Não houve login ou conversa nas contas do usuário.
- O teste de navegador local em Chromium conferiu autenticação, duas rodadas,
  diff, ausência de botões de publicação e larguras de 380 e 1440 pixels.
- `python3 scripts/mcp_live.py nemotron-3.5-bolt:e4b` usou Ollama real no Linux,
  criou `double.py` e passou no teste em Python. A execução com
  `--reviewer llama3.1:8b` também chegou a `review` com parecer favorável
  sobre o diff atual. Esse exemplo pequeno não mede a qualidade geral do modelo.
- `make test-identity` verificou Nginx, PostgreSQL e Keycloak em contêineres
  descartáveis. Houve autenticação PKCE e introspecção para os dois clientes
  antes e depois da rotação das três credenciais. Os testes de backup,
  restauração e atualização usam arquivos temporários e simulam serviços.
- O smoke da CLI nativa em Linux AMD64, o build desktop, o vet desktop,
  o inventário de linguagens e o schema gerado passaram. A CLI e o binário
  de testes de sessão foram compilados para Windows sem execução nativa.
- O [workflow manual de instalação](../.github/workflows/installation.yml)
  prepara uma VM efêmera com systemd e TLS local de teste. O emissor de teste
  substitui o Certbot nessa VM. A execução no GitHub, certificados públicos,
  clientes web e Windows nativo ficam fora desta validação local.

## Instalação do servidor — 15/12/2026

Os testes do [instalador](installation-server.md) usam dois alvos separados.

```sh
make test-installer
make test-identity
```

- `make test-installer` passou com oito testes do instalador e três de administração,
  incluindo entradas inválidas, projetos, sigilo, retomada, proxy e reversão. O alvo
  também verifica a sintaxe do hook e integra `make quality` e o CI.
- A integração opcional com Docker validou `nginx -t` nas duas fases com
  certificado temporário. Keycloak 26.8.2 e PostgreSQL 17 reais rodaram em
  contêineres descartáveis. A segunda execução preservou o UUID. O teste
  trocou o retorno do ChatGPT, simulou os dois clientes e confirmou código
  de autorização, PKCE e introspecção com usuário, escopo e audiências.
  O teste define a senha pelo administrador em lugar da primeira troca interativa.
- O build em `golang:1.27-bookworm` gerou um binário Linux e executou a ajuda
  de `mcp serve`. A suíte MCP passou por stdio e HTTPS com modelo simulado.
- `make package-installer` gerou pacotes Linux AMD64 e ARM64, ambos com
  SHA256 verificado. No AMD64 também foram testados a extração,
  o reconhecimento do binário pela prévia e a ajuda da CLI. O `systemd-analyze verify` validou a sintaxe das sete unidades
  temporárias com os caminhos dos executáveis substituídos por `/usr/bin/true`.

O host de desenvolvimento não recebeu uma instalação privilegiada. Permanecem
para validação no destino a instalação completa com APT e systemd, a emissão
e renovação públicas do certificado, o download e a inferência do modelo
e a autorização nas contas reais do ChatGPT e Claude.

## Servidor de delegação MCP — 15/12/2026

Verificação em Linux amd64. O [guia do servidor](mcp-server.md) descreve
o isolamento e o [guia de clientes](mcp-clients.md) cobre a conexão.

```sh
make quality
go test -race -count=1 ./internal/delegation
make test-mcp
go run ./scripts/language-docs -check
go run ./cmd/schema | diff -u opcode-schema.json -
make vet-desktop build-desktop
go run ./scripts/platform-smoke -binary ./bin/opcode
./bin/opcode evaluate
```

| Área | Resultado observado |
| --- | --- |
| Qualidade | Gocognit, Staticcheck, vet, testes Go, integração com `-race` e três testes JavaScript passaram |
| Delegação | Contratos, deduplicação, caminhos privados, filtros Git, cancelamento, restauração, revisão, revalidação, recusa de uma árvore alterada após aprovação e publicação em repositório local descartável |
| Transporte | Streamable HTTP com token local, descoberta OAuth e recusa de Host, Origin, escopo, emissor, operador, validade ou audiência incompatíveis |
| Ponta a ponta | Binário de produção por stdio e HTTPS local com certificado temporário. As duas execuções descobriram 13 ferramentas, editaram uma worktree, retomaram a sessão após feedback, mudaram a revisão e passaram pelos checks. O checkout original permaneceu intacto |
| Aplicativo e contratos | Compilação e vet da janela, smoke da CLI, geração do schema e inventário de linguagens passaram. `evaluate` validou os 16 contratos offline |
| Implantação | A imagem Docker foi construída e a configuração do Compose foi validada. `make test-mcp-image` falhou no teste de namespaces do Bubblewrap no Docker local. O isolamento funcionou na execução nativa |

O teste de ponta a ponta usa clientes de teste, um Ollama simulado e um
endpoint de introspecção simulado. A emissão real de tokens, login nas
plataformas, implantação pública, operação contínua via systemd e qualidade
de um modelo real estão fora desses resultados. A etapa `make test-mcp`
roda separadamente no CI.

## CLI, app, checkpoints e documentação — 14/12/2026

Verificação local em Linux amd64 com Go 1.27.5 e Node.js 24.15.0. Os comandos
abaixo usam as [dependências de desenvolvimento](dependencies.md). A janela
nativa no Linux requer GTK 3 e WebKitGTK 4.1.

```sh
make quality
go run . evaluate
go run ./scripts/language-docs -check
go run ./cmd/schema | diff -u opcode-schema.json -
make vet-desktop build-desktop build
go run ./scripts/platform-smoke -binary ./bin/opcode
```

| Área | Resultado observado |
| --- | --- |
| Aprovações | A solicitação escolhida mantém o ID quando a ordem das pendências varia. |
| Git | O checkpoint exclui arquivos preparados pelo usuário, recusa sobreposição no índice e cobre renomeação e ausência de mudanças. |
| CLI e app | O teste [TestResumeAndQueueAcrossInterfaces](../cmd/chat_integration_test.go) usa HOME e SQLite temporários. Confere retomada por UUID e implícita, recusa de mudanças de modo ou política em execução e entrega do pedido enfileirado ao provedor simulado. |
| Cliente web | Os [três testes JavaScript](../internal/desktop/app.test.mjs) passaram. Cobrem envio durante atualização, preservação de rascunho e resposta substituída além da janela visível. |
| Automação | Erros de inicialização em JSON e custo final acima do limite sem entrega do evento foram cobertos por testes. |
| Avaliação offline | `opcode evaluate` validou a preparação dos 16 casos padrão. Os critérios de qualidade do modelo ficaram sem pontuação. |
| Documentação | Inventário de linguagens e schema conferidos com os geradores. Links locais, blocos JSON e opções dos exemplos de CLI conferidos. O [teste do schema](../cmd/schema/main_test.go) confere os campos do runtime e o arquivo publicado no repositório. |
| Plataforma | Compilação comum e nativa, vet e teste de inicialização da CLI aprovados no Linux. |

A integração determinística usa `-race`, servidores locais e opt-ins de APIs
reais desligados. A validação não inclui inferência real, desbloqueio do cofre
do usuário, interação visual com a janela nativa ou execução em macOS e Windows.

## Registros anteriores

As seções a seguir preservam condições, medições e resultados das versões
testadas, inclusive da antiga interface de terminal. Para os comandos e atalhos
atuais, consulte o [índice da documentação](README.md).

## Cinco ajustes de clareza e recuperação — 01/11/2026

A recuperação tem uma única lista de comandos para desenhar ações e testar
cliques. A regressão `/task` → `/error` falha contra a versão anterior e passa
abrindo a tarefa. Testes PT/EN cobrem todos os tipos de recuperação em
20/36/60/90/180 colunas, margens, separadores, linhas adicionais e rascunho.
Limite de saída continua sem sugerir retry antes de ajustar a configuração.

A aprovação distingue a política selecionada do modo efetivo: Ask/Plan
continuam somente leitura, com explicação no seletor e ao confirmar. Em Executar,
o valor selecionado substitui o toast duplicado. A busca e `/approval` abrem o
seletor existente sem alterar consentimento; a paleta informa contagem filtrada
e continuidade. O rodapé compacto ocioso preserva um nome reconhecível do modelo
sem sacrificar contexto/tok/s, e avisos/geração mantêm prioridade.

O contexto de cada linha do catálogo vem dos metadados existentes, com `~` para
estimativas e `—` quando não informado. Testes preservam identidade Unicode,
seleção, favoritos e marcadores; limite configurado e janela efetiva continuam
separados. Não há novas consultas por linha, alteração de metadados ou inferência.

O PTY controlado cobre busca de aprovação, explicação em Ask, rascunho, modelo
legível em 60 colunas, contexto na linha e nenhuma inferência pela navegação.
Outro caso, com limite explícito de um passo, confirma que espaço vazio não
repete geração e que clicar `/task` abre a tarefa correta, preservando o rascunho.
O fluxo Nemotron real mantém fontes, pergunta/resposta, criação nativa única sob
consentimento e comando PTY ainda aprovado explicitamente pelo usuário.

Passaram **1201 testes principais** (2669 nós) com race detector/integração,
**28 testes principais do grupo PTY** (232 nós), o fluxo completo com Nemotron
e o round trip OpenAI-compatible local. Build, vet, staticcheck e complexidade
≤15 também passaram. Resultados e hashes estão na [evidência desta rodada](evidence/2026-11-01-lean-ux-validation.json).
Permissões, isolamento, recibos, validadores de citações, prompts, provedores e
critérios de avaliação permanecem inalterados; sem novas dependências ou
configurações pessoais. Cores padrão de capturas PNG são aproximadas.

## Controles de modo e aprovação no rodapé — 01/11/2026

O rodapé tem alvos separados para modo e aprovação, sempre identificando a
política atual, inclusive o padrão. Ambos reutilizam o menu existente, focando
a seleção correspondente e preservando os dois marcadores. Abrir ou navegar
não altera consentimento, modo ou rascunho; confirmar continua passando pelo
mesmo serviço de políticas e bloqueio durante execução.

A geometria é compartilhada entre renderização e cliques. Testes cobrem Ask,
Plan e Execute com ambas as políticas em 36/60/80/110/120/180 colunas, margem
final, uma única linha, seleção por teclado e rótulos PT/EN. Em português,
verificam também política, etapa, tempo, percentual e tok/s durante geração.
Perguntas e avisos mantêm prioridade e seus alvos clicáveis. Rótulos compactos
reduzem o espaço dos controles/modelo; abaixo de 80 colunas, contexto usa
percentual, e abaixo de 60 o seletor de modelo continua acessível por atalho.

O PTY verifica foco da política padrão, seleção de edição, retorno ao padrão,
resize de 60×20 até 180×36, preservação do rascunho e reinício. O Nemotron local
exercita o novo controle antes da criação nativa única; o comando posterior
continua exigindo aprovação explícita. Perguntas, fontes, cópia, terminal e
instrução em fila permanecem no fluxo completo. Fixtures sintéticas passaram
a representar três seletores visíveis: modo, aprovação e modelo. Os critérios
de conclusão, geração ociosa, cópia e recusa foram preservados.

Passaram **1186 testes principais** (2559 nós) com race detector/integração,
**26 testes principais do grupo PTY** (230 nós), Nemotron real e OpenAI-compatible
local. Build, vet, staticcheck e complexidade ≤15 também passaram. Os resultados
constam na [evidência desta rodada](evidence/2026-11-01-footer-controls-validation.json).
A alteração é de apresentação/foco: serviços de permissões, validação de citações,
recibos, prompts, provedores, limites e dependências permanecem inalterados.

## Raciocínio e políticas de aprovação — 01/11/2026

O raciocínio recolhe no primeiro trecho público, antes de terminar a geração
ou validar citações. Espaços isolados não contam como resposta. Expansão manual
e leitura anterior mantêm a escolha e a posição; uma nova chamada do modelo
não reabre raciocínios antigos. O conteúdo persistido e a cópia permanecem iguais.

O menu de modo oferece Sandbox (padrão) e Permitir edições no projeto.
A segunda opção só autoriza criação/edição pelas ferramentas nativas no projeto
autorizado, em Executar. Movimentos, exclusões, comandos, rede e caminhos
externos/sensíveis/com symlinks mantêm as aprovações existentes. Os testes cobrem
identidade da raiz, cancelamento, parâmetros inválidos, isolamento por sessão,
leitura antes de sobrescrever e revogação de pedidos pendentes. A escolha não é
persistida, funciona antes da primeira mensagem e volta ao padrão ao trocar
o modo, criar ou reabrir conversas ou revogar em `/permissions`.

O PTY mantém a conexão aberta depois de enviar texto público e antes de concluir
a geração: verifica recolhimento automático, abertura manual, preservação da
leitura, uma única geração e cópia OSC52 exata. O menu é exercitado em 60×20 e
180×36, com rascunho preservado e reinício sem consentimento restaurado.

O fluxo completo com Nemotron local inclui carregamento explícito da ferramenta
`write`, criação única com consentimento de edição e um comando posterior ainda
aguardando aprovação. Também mantém overview com fontes, pergunta/resposta real,
resize, cópia, probe LSP autorizado, terminal interativo e instrução em fila. Uma
tentativa inicial do modelo de criar por `bash` foi recusada pelo teste; o prompt
da fixture passou a explicitar o carregamento nativo. Sem alteração no prompt
do agente ou nos critérios das avaliações. O detector PTY também passou a
rejeitar `Esc` compacto como estado ocioso, além de `Esc cancels`.

Passaram **1184 testes principais** (2557 nós) com race detector/integração e
**26 testes principais no grupo PTY** (230 nós), além do Nemotron local real.
Build, vet, staticcheck e complexidade ≤15 também passaram. Os resultados,
incluindo o OpenAI-compatible local, estão registrados na
[evidência desta rodada](evidence/2026-11-01-approval-policies-validation.json).
Validadores de citações, recibos, proteção de acesso e Bubblewrap preservados.
Sem dependências, preferências persistentes ou configurações pessoais novas.

## Raciocínio em streaming — 01/11/2026

O bloco existente de raciocínio do modelo passa a abrir durante o turno ativo,
inclusive antes de existir texto público. Sua identidade acompanha as primeiras
deltas, a resposta e as ferramentas, sem duplicar o mesmo conteúdo no processo.
Ao concluir o turno e suas validações, o bloco recolhe e mantém o controle para
consulta. Expansão/recolhimento manual prevalece; quem rolou para ler mantém o
bloco aberto e a posição de leitura. Nada é apagado da mensagem persistida.

Somente `ReasoningContent` de uma mensagem do assistente é apresentado. A UI não
extrai pensamento de prosa nem expõe instruções de reparo como raciocínio. A
redação de credenciais existente continua aplicada; copiar a resposta mantém o
Markdown original e exclui raciocínio. Nenhuma mudança nos prompts, provedores,
validação das citações, permissões ou critérios de avaliação.

As regressões reproduziram antes da correção o raciocínio ausente durante a
geração e a falta de uma identidade estável. Passaram **1165 testes principais**
com race detector e integração, vet, staticcheck e `gocognit -over 15 .`.
As **24 suítes PTY** incluem três variantes com a conexão mantida aberta antes
da resposta final: automático, expansão manual e leitura de texto anterior.
Cobrem resize, preservação da leitura, acesso posterior, uma geração sem reparo
extra, citações e cópia OSC52 exata da resposta final. O fluxo completo com
Nemotron local no Ollama e o round trip OpenAI-compatible local também passaram.

A chegada de raciocínio separado é controlada no teste de streaming para garantir
os checkpoints; modelos/provedores podem não enviar esse campo. Sem ele não há
pensamento fabricado. Capturas VT foram inspecionadas; cores padrão dos PNGs são
aproximações. Sem novas dependências, configurações ou alterações pessoais.
Ver [evidência desta rodada](evidence/2026-11-01-live-reasoning-validation.json).

## Clareza dos controles e estados — 01/11/2026

A revisão implementa seis ajustes de apresentação: legendas com atalhos nas
conexões, falhas de catálogo acionáveis, validação local de pergunta vazia,
estados curtos no rodapé compacto, progresso/rolagem do plano e contagens de
catálogo/conversa/busca. Reutiliza os componentes e o painel de diagnóstico.

O catálogo preserva o erro tipado de transporte por um wrapper cujo texto é
sanitizado. Só redação fixa da aplicação chega à interface e a `/error`:
autenticação, TLS/certificado, rede, prazo, HTTP ou formato. Testes PT/EN cobrem
OpenAI e local, com URLs e credenciais sentinela; nenhuma delas aparece na nota
ou nos detalhes. Falhar não seleciona um modelo antigo nem repete inferência.
O diagnóstico de conexão fica separado da recuperação de execução.

Perguntas vazias mostram orientação no painel, preservam a escolha/rascunho e
limpam o aviso ao editar, colar ou navegar. Respostas não vazias continuam no
serviço estrito, incluindo o limite de 4000 bytes e texto multibyte. Lotes mantêm
revisão antes de enviar; responder continua sem conceder permissão.

Passaram **1160 testes principais** com race detector e integração, vet,
staticcheck e `gocognit -over 15 .`. As **23 suítes PTY** cobrem cliques/foco,
inicialização, legendas, temas, NO_COLOR, perguntas, plano e rodapé em 60/80/180
colunas. As verificações preservam seleção, rascunhos, contagem de requisições,
recibos e recusa de chamadas incompletas. Expectativas de legendas antigas foram
atualizadas para os textos novos, incluindo a causa HTTP 503 na falha de catálogo;
os critérios de avaliação do agente não mudaram.

O fluxo completo em PTY com `nemotron-3.5-bolt:e4b` local no Ollama e o round trip
OpenAI-compatible local são registrados na [evidência desta rodada](evidence/2026-11-01-ux-clarity-validation.json).
Permissões, isolamento, recibos e validadores de citações permanecem inalterados.
Sem novas dependências, configurações, inferência auxiliar ou mudanças em arquivos
pessoais. Capturas VT foram inspecionadas; as cores padrão dos PNGs são aproximações,
portanto não constituem certificação de contraste/acessibilidade do terminal.

## Uso de contexto e geração no rodapé — 31/10/2026

O rodapé mostra barra em caracteres, percentual e consumo da janela efetiva.
Indica estimativas com `~`, sem apresentar uso desconhecido como zero nem
confundir ocupação do contexto com progresso da resposta. Etapa e tempo decorrido
ficam ao lado do cancelamento; a taxa ao vivo continua exigindo pelo menos duas
amostras e 250 ms. Os dados usam o ciclo existente, sem consultas adicionais.
Cores de informação, aviso (85%) e alerta (95%) têm equivalente textual.

Os testes cobrem resize, cliques, tempo acima de um minuto, dados desconhecidos,
limites extremos e taxa inválida. A regressão PTY mantém a conexão aberta durante
os checkpoints em **60, 80 e 180 colunas**, antes da conclusão: etapa, tempo,
contexto e taxa permanecem visíveis, nos perfis claro, escuro e `NO_COLOR`.
Abaixo de 80 colunas, perguntas pendentes priorizam a instrução ao usuário;
avisos e erros têm prioridade em menos de 110. Sem linhas extras no input.

Passaram **1152 testes principais** com `go test -race -p 1 -tags integration
-json ./...`, vet, staticcheck e `gocognit -over 15 .`. Passaram também **20 suítes
PTY controladas**, três de temas/configuração inicial e o fluxo completo em PTY com
**Nemotron 3.5 Bolt local no
Ollama**, mantendo citações, perguntas, permissões exatas, Bubblewrap, comando
interativo e continuação sem repetir ações. O mesmo binário passou resposta,
streaming e ferramenta no endpoint OpenAI-compatible local do Ollama.

O renderer e seu DTO de apresentação mudaram; permissões, recibos, validação de
citações, critérios das avaliações, dependências e configuração pessoal não.
As melhorias OpenAI da etapa anterior estão incluídas e foram revalidadas.
Não houve chamada à API da empresa ou conta OpenAI. A taxa inicial pode ficar
indisponível até chegarem amostras reais; o percentual representa a entrada do
pedido, sem inventar uma contagem de saída em streaming.
Ver [evidências desta rodada](evidence/2026-10-31-context-progress-validation.json)
e [comportamento do rodapé](interfaces.md).

## OpenAI e OpenAI-compatible — 31/10/2026

A rodada corrige contratos observáveis de Chat Completions e Responses, mantendo
os dois protocolos explícitos. Texto sem imagens é enviado como string, enquanto
imagens continuam em blocos tipados. O campo `refusal` fica visível mesmo sem
`content`, tanto em resposta normal quanto em streaming. As chamadas exigem
argumentos que sejam objetos JSON; arrays, null e escalares são rejeitados antes
de chegar às ferramentas. A mesma validação já usada pelo Ollama foi extraída
para uso compartilhado, preservando seu comportamento.

O limite de saída em chamadas incompletas, resposta vazia ou apenas raciocínio
recebe `ErrOutputLimit`; o texto parcial legível mantém seu estado de saída
interrompida. O motivo explícito `content_filter` não é apresentado como limite
de tokens. Chat Completions não conclui tool use sem chamadas. A fixture de
citações históricas passou a ler o novo payload string, preservando as verificações
de referências, intervalos lidos, reparo e ausência de releitura.

As falhas foram reproduzidas antes da implementação. Na fonte final passaram
**1148 testes principais**, integração com race detector, vet, staticcheck
e complexidade até 15. O mesmo binário passou a regressão em PTY para **Ollama,
Chat Completions e Responses**: diagnóstico de saída, janela 16k, rascunho e fontes
preservados, uma geração e nenhuma execução do comando incompleto. O endpoint
OpenAI-compatible local do Ollama com `nemotron-3.5-bolt:e4b` passou resposta,
streaming e round trip de ferramenta.

Sem novas dependências, alterações de configuração pessoal, troca automática
de protocolo ou repetição de geração. Permissões e validação das citações mantidas.
A API da empresa e uma conta real da OpenAI não foram acessadas; os contratos
oficiais são cobertos por fixtures locais, não por certificação desses serviços.
Ver [evidências](evidence/2026-10-31-openai-compatible-validation.json) e
[comportamento dos adaptadores](agent-runtime.md#openai-e-endpoints-compatíveis).

## Limite de saída e busca com embeddings explícitos — 31/10/2026

O runtime classifica chamadas Ollama cortadas por saída como `ErrOutputLimit`.
Elas continuam rejeitadas: não executam ferramentas, não provocam reparo automático
nem reduzem o contexto aprendido. A UI usa “Limite de saída atingido” e encaminha
às configurações de tokens de saída; o orçamento explícito do usuário é mantido.
A fixture de descoberta automática passou a usar saída de 2.048, como as demais
fixtures nativas. Apenas o orçamento anterior de 256 era insuficiente no Nemotron;
as asserções de alocação, resposta e preservação dos arquivos permanecem.

Sem estratégia explícita, a busca usa híbrido apenas quando embeddings já estão
habilitados na configuração global. Lexical explícito evita HTTP; indisponibilidade
mantém o fallback lexical. Não há nova dependência, download, serviço ou configuração
automática. O prompt geral e os schemas foram preservados após a comparação;
a mudança funcional fica na seleção da estratégia de busca. Busca lexical continua
sem garantia para sinônimos arbitrários.

Na fonte final: **1141 testes principais**, detector de corridas,
integração, vet, staticcheck e complexidade passaram; **24/24 testes em PTY**, incluindo
o fluxo real com Nemotron; descoberta automática de **65.536 tokens** passou.
As quatro suítes de resposta passaram em **10/10 casos e 83/83 critérios**; a nova
fixture exige navegação por sinônimo, leitura e citação da implementação real,
sem embeddings. As fixtures anteriores não foram alteradas. Regressões cobrem
orçamento explícito, término do streaming com erro, não repetição de efeitos,
classificação da UI, rascunho e falha/configuração de embeddings.

O pedido composto de quatro leituras passou na versão final. Também houve falha
com o binário anterior, além de tentativas intermediárias: isso registra variação
de obediência do modelo, não certifica sucesso para todos os pedidos. O validador
continua recusando conclusão sem os recibos exigidos. A busca lexical manteve o
miss do caso semântico; embeddings locais recuperaram a fonte em segundo lugar,
sem alterar os critérios ou apresentar fallback como busca semântica.

Ver [evidências](evidence/2026-10-31-output-and-search-fixes-validation.json).
A cobertura percentual não foi recalculada nesta etapa; novos testes focam as
falhas encontradas. Windows e macOS passaram em compilação cruzada, sem execução
nesses sistemas. Provedores externos/da empresa não foram usados.

## Revisão de código com implementação/testes e painel do plano — 31/10/2026

Pedidos gerais de revisão agora usam o índice existente para preparar corpos
executáveis e testes relacionados em consultas separadas e limitadas. Declarações
e documentação não substituem essas leituras; se a busca não encontra código,
permanece o contexto básico. Rotas de linguagem, permissões, contexto e fluxo
mantêm prioridade sobre a revisão genérica. O prompt pede conferir proteções
existentes, justificar cada recomendação e manter hipóteses como investigação.
Ler um teste não comprova sua execução.

Com `nemotron-3.5-bolt:e4b`, passaram os dois casos de revisão PT/EN e um caso
adicional com snapshot dos arquivos reais do Opcode: **3/3 casos e 24/24 critérios**.
O caso real reconheceu o bloqueio já existente em `agent.SetMode` e os testes
de recusa durante execução/troca quando ocioso. Os quatro casos anteriores de
explicação mantiveram prompts e critérios e passaram em **44/44**. Esses critérios
medem fatos/referências declarados, não correção semântica geral ou uma auditoria
completa do repositório. A execução usou Ask e não autorizou alterações.

O plano expandido compartilha borda, superfície, título e divisória das perguntas,
com progresso e etapa ativa. Sessão e detalhes continuam em `/task`; perguntas
pendentes conservam prioridade. Os testes em PTY cobrem temas escuro/claro/sem
cores, redimensionamento, rolagem e preservação do rascunho. O fluxo nativo com
Ollama mantém aprovações explícitas e sandbox. Não houve alteração dos gates de
permissão/citação nem novas dependências ou configurações.

Evidências e limites: [revisão e plano](evidence/2026-10-31-review-and-plan-validation.json).

## Correção dos padrões narrativos — 31/10/2026

A correção ficou nos padrões das fixtures, nos testes e na documentação; nenhum
código de produção mudou. Os mesmos quatro casos com `nemotron-3.5-bolt:e4b`
passaram nos **44/44 critérios**, mantendo prompts, arquivos, as 32 verificações
originais e as 12 verificações de relações. É uma rodada local, não uma taxa
geral de qualidade do modelo.

Os testes adicionais cobrem prosa com fontes entre entrada e retorno, setas
LaTeX, cabeçalhos com parágrafo e continuação indentada. Cada narrativa correta
é testada também com resultados trocados e com essa versão contraditória
acrescentada à resposta. Contraexemplos incluem negação do retorno esperado e
menção histórica correta seguida de afirmação atual invertida. A suíte completa
Go, o avaliador com `race`, vet, staticcheck e a checagem de complexidade passaram.
Permissões e validação de citações não foram alteradas.

As tentativas anteriores permanecem registradas, inclusive uma falha independente
por omissão do nome de uma função exigida; esse critério não foi removido.
Resultados: [evidência da correção narrativa](evidence/2026-10-31-narrative-patterns-validation.json).

## Melhorias pontuais de fontes e leitura — 31/10/2026

A preparação de fluxos ignora pistas que não entregam novas fontes e tenta até
três consultas distintas, com o mesmo orçamento e limite de tentativas de
leitura. Atualizar a prévia relê o arquivo nas permissões existentes; os formatos
reconhecidos acompanham o validador e o estado registrado pertence ao ID da
mensagem. Opções longas e processos concluídos ganharam ajustes de apresentação,
sem novas dependências ou configurações.

As quatro fixtures de explicação preservam seus oito critérios originais e
acrescentam três verificações conservadoras de relações entrada/retorno. Na
rodada local com `nemotron-3.5-bolt:e4b`, os 32 critérios anteriores passaram.
Com os padrões adicionais, passaram 40/44 critérios e 1/4 casos completos.
As falhas restantes estão nos padrões explícitos, sem erros reportados pelo
agente; isso sozinho não prova interpretação incorreta. Esses padrões não constituem
um avaliador semântico geral; respostas narrativas válidas podem não corresponder
aos formatos aceitos. As rodadas anteriores e os falsos negativos corrigidos
ficaram registrados, sem substituir a medição por uma taxa geral de qualidade.

O fluxo completo em PTY com o Nemotron passou, incluindo permissões explícitas,
perguntas, rascunhos, cópia, fontes e retomada. O teste adicional de prévia abre
uma referência `#L`, modifica somente uma fixture de teste e confirma a releitura
por Ctrl+R e a navegação de volta. A prévia não cria evidência para o agente.
Uma falha inicial do emulador foi reproduzida: vt10x não estende suas paradas de
tabulação ao aumentar a largura, embora os bytes do aplicativo enderecem o
rodapé corretamente. O diagnóstico e as tentativas iniciais foram preservados.
O harness repõe apenas as tabulações das novas colunas em limites seguros do
parser ANSI existente, preservando cursor, atributos e captura bruta. A regressão
determinística cobre expansão, redução e nova expansão; o aplicativo não mudou
para contornar esse defeito do emulador.

Resultados detalhados: [evidência desta revisão](evidence/2026-10-31-focused-improvements-validation.json).

## Revisões de respostas sem duplicação — 30/10/2026

Após `279850c`, correções diretas de citações recebem um vínculo explícito com a
resposta original. Durante “Revisando referências…”, o original continua
principal e o candidato ainda não validado não aparece como outra resposta
principal. Somente citação válida e conclusão `EndTurn` promovem a nova versão.
O original fica disponível em “Ver versão anterior”, por clique ou `Alt+V`.
Uma tentativa inválida, interrompida ou truncada conserva o original com aviso e
pode ser consultada separadamente. Copiar a resposta principal segue a mesma
seleção; não copia um candidato pendente. As mensagens não são apagadas.

O vínculo fica nos metadados textuais existentes, sem migração de banco ou
mudança no protocolo dos provedores. JSON, streaming e histórico conservam esse
vínculo. O agrupamento exige origem anterior, mesma sessão e turno humano;
mensagens com ferramentas não viram versões de outra resposta. Releituras
nativas `view`, `read_lines` e `read_symbol`, realmente disponíveis e não opacas,
podem continuar a revisão sem esconder a narração pública. Perguntas, novas
instruções, mudanças de workflow, ferramentas desconhecidas e lotes mistos com
outras ferramentas conservam as mensagens independentes. Não há pareamento por
semelhança textual.

Falhas, cancelamentos, limites de execução e falha temporária de persistência
resolvem o estado do original sem deixá-lo permanentemente em revisão. Um
estado antigo `revising` sem execução ativa é mostrado como não validado.
Registros legados já marcados como substituídos podem ficar recolhidos
separadamente, sem inventar um vínculo com outro texto. Conteúdo sem substituto
carregado continua acessível. Recibos, hashes atuais, intervalos lidos,
permissões, sandbox e limite de uma tentativa de reparo permanecem ativos.

Passaram as suítes completas comum e `integration` com `-race -p 1`, Vet e
Staticcheck com e sem integração, Gocognit sem funções acima de 15 (também com
recursão exata), documentação de linguagens, Actionlint e builds Linux/amd64,
Windows/amd64 e macOS/arm64. Oito cenários principais executaram em PTY,
incluindo o fluxo com `llama3.1:8b` no Ollama e os controles anteriores.

A regressão nova bloqueia o provedor após transmitir bytes da correção: exige
original visível, estado de revisão e candidato ainda não promovido. Ao liberar
uma resposta com `README.md:1-2`, exige uma única resposta principal e acesso ao
original. Uma correção sem citação deve falhar mantendo original, aviso e
acesso à tentativa. Ambos reabrem com `--resume` sem mensagens ou inferência
adicionais, e conservam exatamente duas gerações. Testes de unidade também
cobrem arquivo alterado, leitura falha, impersonação de ferramenta opaca,
resposta truncada, mudança de instrução, workflow e falha de gravação.

Comandos e resultados estão em
[`2026-10-30-response-revisions-validation.json`](evidence/2026-10-30-response-revisions-validation.json).
O provedor empresarial não foi acessado. A organização visual não remove o
histórico enviado ao modelo nem substitui os controles de orçamento de contexto.

## Resposta livre e registro de perguntas — 30/10/2026

Após `d8ded6f`, a última opção das perguntas passou a ser o campo vazio
“Outra resposta”. Setas ou digitação ativam esse campo; o foco e o marcador
indicam se Enter enviará o texto ou uma sugestão. Um rascunho inativo fica
preservado e não substitui a opção selecionada. Texto vazio é recusado, e
resposta livre não se mistura às opções marcadas em perguntas agrupadas.
A revisão e o retorno a respostas já preenchidas preservam o modo selecionado.

O histórico agora mostra a pergunta original e a resposta juntas, com o rótulo
“Pergunta do agente” e pipe na cor `Accent` do tema. Rótulos mantêm a distinção
sem cores. Lotes são associados por IDs, incluindo IDs gerados. Perguntas
históricas ausentes não são inventadas; a resposta real permanece disponível.
A apresentação reaproveita os registros existentes, não grava mensagens novas,
não chama o modelo e não altera permissões ou validação de citações.

Passaram as suítes completas comum e `integration` com `-race -p 1`, Vet e
Staticcheck com e sem integração, Gocognit com recursão exata sem funções acima
de 15, documentação de linguagens, Actionlint e builds Linux/amd64,
Windows/amd64 e macOS/arm64. Sete cenários principais executaram em PTY.
Os dois novos casos conferem o `ToolResult.user_response` real no SQLite:
um envia texto personalizado, outro digita texto e depois envia somente a
sugestão selecionada. Ambos preservam pergunta e resposta com processos
recolhidos e após `--resume`, sem novas chamadas ao provedor. Enter vazio
permanece bloqueado antes de qualquer continuação do modelo.

O fluxo com `llama3.1:8b` no Ollama também passou, incluindo pergunta, citações,
permissão explícita, saída ao vivo, entrada no PTY e instrução durante a execução.
Casos unitários cobrem perguntas simples/agrupadas, revisão, pareamento por ID,
JSON literal em texto livre, histórico incompleto, códigos de terminal e temas
claros/escuros/sem cores. O provedor empresarial não foi acessado.

Comandos e resultados estão em
[`2026-10-30-question-selection-validation.json`](evidence/2026-10-30-question-selection-validation.json).

## Conversa cronológica, perguntas e retomada — 30/10/2026

O estado anterior foi preservado na tag remota
`checkpoint/2026-10-30-before-conversation-ux`, no commit `ea03185`.
Mensagens públicas agora permanecem na ordem da conversa, entre grupos
consecutivos e independentes de ferramentas. Diagnósticos com chamadas de
pergunta não ficam escondidos no processo; respostas humanas têm resumo
visível e correções internas não removem texto público.

A validação mantém recibos, hash atual, vínculo com a fonte selecionada e
intervalos realmente lidos. Estados pendente, inválido e substituído pertencem
à mensagem correspondente. Uma confirmação neutra após a pergunta pode encerrar
uma explicação válida sem repetir referências. Diagnóstico anterior inválido
continua exigindo reparo; novas afirmações e referências continuam validadas.
Falha de citação não é mais classificada como contexto excedido por conter
“context preparation”. Não foram alteradas aprovações, sandbox ou critérios
semânticos das avaliações.

Perguntas simples, agrupadas e revisão usam o mesmo painel com borda, estado de
espera, foco explícito e alternativa de texto. O layout foi verificado em
60×20, 25×10 e 20×8; detalhes longos continuam acessíveis por F2 e rolagem.
Reduzir o chat para exibir uma pergunta acompanha a resposta recente apenas
quando o leitor já estava no fim. O primeiro clique em cada grupo respeita
seu estado de expansão real.

`/quit` usa o encerramento existente, salva o rascunho e conserva a proteção
para operações nativas pendentes. `--resume` abre a última conversa válida do
projeto; `--resume ID`, `--resume=ID` e `--prompt` permanecem disponíveis.
Reabrir não chama o modelo, não executa ferramentas e não restaura aprovações.
Sessões filhas, arquivadas ou removidas não são escolhidas automaticamente.
O comportamento de `/quit` no modo `attach` permanece o de desconectar.

Passaram as suítes completas comum e `integration` com `-race -p 1`, Vet e
Staticcheck com e sem integração, Gocognit sem funções acima de 15
(incluindo recursão exata), verificação do inventário de linguagens, Actionlint
e builds Linux/amd64, Windows/amd64 e macOS/arm64. Seis cenários de PTY
executaram: conversa/recusa/encerramento/retomada, velocidade durante streaming,
busca e seleção, fluxo com Ollama, temas compactos e consultas de inicialização.

No fluxo real com `llama3.1:8b`, a aplicação leu o projeto, apresentou referências,
fez uma pergunta e continuou após a resposta humana. Uma chamada Bash com PTY
recebeu aprovação explícita, publicou saída antes de terminar, aceitou entrada
e uma nova instrução durante a execução. O teste usa projeto e HOME isolados,
contexto de 16.384 tokens e sandbox obrigatório. A sequência exata de diagnóstico,
“Agora não”, confirmação e retomada também passou com transporte controlado,
sem inferência extra, mensagens novas na retomada ou alterações das fontes.

Uma execução revelou leitura prematura do título do formulário LSP em um frame
VT ainda incompleto. A espera passou a exigir também os campos de nome e comando;
uma regressão rejeita frames parciais. Os mesmos critérios de aprovação e
execução permaneceram ativos, e o fluxo completo foi executado novamente.

Cinco pares alternados de 1.000 operações compararam o checkpoint com a versão
final, usando Go 1.27.3, Linux/amd64, `GOMAXPROCS=2` e o mesmo fixture de 1.000
mensagens. Medianas:

| Caso | Tempo antes → depois | B/op antes → depois | allocs/op antes → depois |
| --- | --- | --- | --- |
| Sem mudanças | 0.060 → 0.060 µs | 0 → 0 | 0 → 0 |
| Última resposta invalidada | 89.888 → 92.319 µs | 98,480 → 94,203 | 905 → 904 |
| Streaming | 86.226 → 86.958 µs | 98,743 → 94,406 | 927 → 926 |

O redesenho sem mudanças continua com zero alocações. Os bytes por atualização
caíram aproximadamente 4,3–4,4%, com uma alocação a menos; as medianas de tempo
variaram de −0,2% a +2,7%. A comparação é de componentes e não mede velocidade
de inferência. O cache deixou de guardar um campo de texto sem consumidores.

Amostras, comandos e resultados estão em
[`2026-10-30-conversation-ux-validation.json`](evidence/2026-10-30-conversation-ux-validation.json).
O provedor empresarial não foi acessado. A validação comprova procedência das
referências; não certifica a interpretação do modelo. Confirmações reconhecidas
usam frases conservadoras em português e inglês; outras formulações continuam
sujeitas à validação normal.

## Alocações da retenção — 30/10/2026

A partir de `d9d010b`, a verificação do limite usa uma consulta preparada no
SQLite, na mesma conexão e transação das exclusões. Ela verifica a existência
de uma linha sem inicializar os leitores de colunas do `database/sql`/WASM em
cada abertura. Abaixo do limite, a limpeza continua dispensada. A contagem
permanece separada da aritmética para conservar a operação rápida do SQLite.
Não foram criados caches globais ou alteradas dependências, permissões e
validação de citações.

Cinco pares sequenciais de 1.000 operações, alternando a ordem antes/depois,
compararam os mesmos benchmarks com Go 1.27.3 em Linux/amd64. O baseline foi
compilado via overlay do código anterior; a versão do benchmark foi igual nos
dois binários. Medianas:

| Documentos / FTS | Tempo antes → depois | B/op antes → depois | allocs/op antes → depois |
| --- | --- | --- | --- |
| 100 / só linha quente | 1,448 → 1,358 ms | 521.608 → 474.327 | 871 → 846 |
| 10.000 / só linha quente | 1,450 → 1,472 ms | 521.566 → 474.169 | 872 → 846 |
| 100 / todos indexados | 1,409 → 1,439 ms | 521.764 → 474.500 | 870 → 846 |
| 10.000 / todos indexados | 4,050 → 4,015 ms | 522.024 → 474.686 | 871 → 846 |

Os bytes caíram cerca de 9,1%; as medianas de tempo variaram de −6,2% a +2,2%,
sem regressão relevante observada nessas amostras. Os resultados absolutos não
são comparáveis diretamente às três amostras curtas da auditoria anterior.
O caso com FTS preenchido evita esconder uma varredura de texto desnecessária.
São medições de componente, sem promessa de latência global ou de inferência.
As amostras e a metodologia estão em
[`2026-10-30-retention-allocations.json`](evidence/2026-10-30-retention-allocations.json).

As regressões verificam limite, desempates, atualização existente, múltiplos
excedentes, rollback conjunto dos metadados e FTS e restauração do estado de
interrupção após cancelamento. Passaram o teste focado e as suítes completas
comum e `integration`, todos com `-race` (suítes completas com `-p 1`), Vet e
Staticcheck com/sem integração e Gocognit com recursão exata sem funções acima
de 15. Não houve nova execução de PTY/provedor real nesta alteração de
armazenamento.

## Correções da auditoria — 30/10/2026

As 13 correções partiram de `84632de`, com prioridade para os itens 1–4.
Não foram adicionadas dependências nem alterados os critérios ou a
implementação da validação de citações. Aprovações, sandbox e recibos continuam
ativos. O registro por item está em
[`2026-10-30-audit-fixes.json`](evidence/2026-10-30-audit-fixes.json).

1. Inspeção Git neutraliza filtros `clean`/`process` e programas de assinatura
   antes de consultar arquivos; Bubblewrap monta a workspace somente leitura.
   Casos com sandbox ativo/desativado não executaram os helpers de fixture.
   A criação autorizada de worktree conservou sua aprovação e gravação.
2. Erros HTTP, SSE e chamadas auxiliares publicam categoria/status, preservando
   a causa privada para diagnóstico interno e recuperação de contexto/OOM.
   Chaves e IDs fictícios ecoados não chegaram aos erros públicos ou logs.
3. Travas do sistema operacional protegem catálogo, composer e revisão contra
   gravações concorrentes. Dois processos independentes preservaram rascunhos
   e preferências; sidecars estáveis não seguem links simbólicos.
4. Clones Azure preservam deployment, versão, autenticação e transporte, tanto
   no pedido direto quanto no preparado. Foram testadas APIs chat/responses e
   rotas versionadas/v1 com transporte controlado, sem conta Azure real.
5. Anexos incompatíveis são recusados antes de aceitar a mensagem, preservando
   rascunho e imagem.
6. History usa uma assinatura central cancelável. Eventos de duas sessões,
   lacunas e exclusões não acumulam assinantes nem interrompem a lateral.
7. O orçamento visual usa dimensões e reserva conservadora, sem tokenizar o
   Base64 como texto. PNGs de pixels iguais têm orçamento igual; os bytes
   enviados e a cota HTTP permanecem verificados. Data URLs são normalizadas
   em memória; URLs remotas exigem anexar o arquivo, sem fetch automático.
8. Rascunhos usam apenas o documento canônico; a cópia legada só é limpa após
   salvar com sucesso. Dezessete rascunhos Unicode válidos sobreviveram à
   reinicialização; falha na gravação preservou a origem legada.
9. Navegar em modelos sem consulta individual suportada não lê o cofre.
   Credenciais necessárias são resolvidas no comando assíncrono de metadados.
10. Binários não consomem a cota textual nem esgotam o lote de atualização em
    segundo plano. Texto reutilizado continua contado; a leitura por refresh
    tem limite separado de 128 MiB e cada arquivo mantém seu limite próprio.
11. CI e `make quality` executam as regressões determinísticas com a tag
    `integration`, sem opt-in de serviços reais. O smoke nativo inclui as
    travas de estado e o catálogo em Linux, macOS e Windows.
12. A retenção de conversas só roda acima do limite e remove apenas o excesso.
    Um teste com 100.001 registros verificou desempates, atualização existente
    e rollback conjunto dos metadados e FTS quando a segunda exclusão falha.
13. Foram removidas 165 linhas do caminho antigo de listagem em árvore e 178
    linhas de seus testes sem chamadores de produção. A listagem paginada
    atual e suas regressões permaneceram.

O benchmark de atualização da projeção, com o mesmo código de medição nos dois
lados, Go 1.27.3 e três amostras de cinco operações, teve mediana de
14,146 ms para 1,170 ms com 10.000 documentos de metadados. Os bytes alocados
subiram de 483.614 para 531.169 por operação (+9,8%), e as alocações de 940 para
965. O caso com 100 documentos teve variação alta e não sustenta promessa de
ganho. É um teste de componente, com apenas a linha quente no FTS, não uma
medida de inferência ou de desempenho global do produto.

O binário real passou novamente no fluxo PTY com `llama3.1:8b`, contexto
16.384 e `-race`: 25,36 s totais, incluindo 1,921 s de preparação do modelo.
A explicação factual foi aceita com citações verificadas; pergunta ao usuário,
cópia, aprovação única do comando, saída ao vivo, entrada pelo PTY e instrução
enfileirada passaram. Os critérios e prazos da aceitação ficaram iguais.

Passaram as suítes comum e com tag `integration`, ambas com `-race -p 1`,
vet e Staticcheck com integração, Gocognit com recursão exata sem funções acima
de 15, Actionlint 1.7.12 e inventário de linguagens. A primeira execução global
com integração imprimiu aprovação de todos os pacotes, mas o comando terminou
com sinal 143; a repetição idêntica encerrou com código zero e é o gate aprovado.
Build Linux e cross-builds Windows/amd64 e macOS/arm64 passaram. Não houve
execução nativa local nos dois últimos sistemas nem chamadas a contas Azure ou
provedores pagos. Não foram alterados `go.mod`, `go.sum` ou as guardas de citação.

## Recuperação da aceitação PTY/Ollama — 29/10/2026

O timeout registrado na auditoria abaixo foi investigado novamente a partir
de `fe0c3bf`. Na execução anterior, o Ollama reportou 156,37 s de carga dentro
de uma resposta de 159,78 s; isso consumiu quase toda a espera de 180 s e o
reparo de citações foi cancelado. Com o servidor disponível, uma inferência
neutra no mesmo modelo/contexto carregou em 6,39 s. O teste original, sem
alterações, passou integralmente em 31,68 s. Não foi reproduzida falha do
validador de citações nem do adaptador nessa execução.

A correção fica na infraestrutura de aceitação: uma fase explícita de
prontidão do modelo precede a abertura do PTY e registra carga separadamente.
Usa uma única inferência neutra de até quatro tokens, sem ferramentas,
credenciais, proxy ou redirecionamentos, com resposta limitada e prazo próprio
de 180 s. Se falhar, o teste falha nessa fase; não pula, troca o modelo ou
repete a aceitação. O prazo original de 180 s para a explicação continua igual.
As condições do harness também passaram a exigir compositor vazio,
confirmação de exclusão fechada e interface ociosa após a resposta persistida.
Foram removidos três retornos inalcançáveis apontados pelo vet na suíte de
integração. A aceitação de primeira execução/reset foi atualizada para os
títulos atuais e a navegação de volta do Git diff. A verificação de segredos
passa a inspecionar os valores de `apiKey`: um campo vazio, presente desde o
suporte a chave direta, é permitido; credenciais não vazias continuam proibidas
nessa configuração descartável. Não houve mudança em código de produção,
dependências, critérios de citações, permissões ou sandbox.

Com `llama3.1:8b`, contexto 16.384 e binário real, duas execuções consecutivas
com `-race` passaram em 23,42 s e 17,92 s. A prontidão levou 239 ms e 228 ms,
respectivamente, com o modelo já carregado. Esses tempos não são um benchmark
de ganho do produto: disponibilidade e cache do servidor eram diferentes da
tentativa anterior.

Ambas verificaram explicação factual com citações aceitas, pergunta nativa ao
usuário e retomada, cópia OSC52, comando exato aprovado uma vez pela interface,
saída antes do término, entrada humana no PTY e instrução enfileirada durante
a execução. Os arquivos de fonte permaneceram idênticos e stderr do probe LSP
ficou suprimido. A suíte global com `-race`, as regressões de citações e as
regressões determinísticas de prontidão/sincronização passaram. A preparação
não reserva a GPU: outra carga concorrente ainda pode causar falha explícita;
execute avaliações reais sequencialmente.

Evidências: [`2026-10-29-pty-recovery.json`](evidence/2026-10-29-pty-recovery.json).
Comando reproduzível em [testes reais com Ollama](ollama-live-tests.md).

## Redução de alocações e responsabilidades — 29/10/2026

O baseline desta rodada é `0cbda0a`. O erro de `go run .` foi reproduzido como
`EDQUOT` em `/tmp`, montado como tmpfs com quota de usuário (`usrquota`), mesmo
com blocos e inodes livres. Dois caches de compilação antigos deste trabalho
foram limpos com `GOCACHE` explícito e `go clean -cache`; a escrita voltou a
funcionar e `go run . -v` retornou `0.2.0-dev`. Nenhum arquivo de fonte,
configuração, credencial ou cache de módulos foi removido. O README documenta
`GOTMPDIR` em disco como alternativa por execução.

As medições são benchmarks de componentes com Go 1.27.3 em Linux/amd64,
Intel i9-12900K, três amostras por caso. Não representam latência de inferência
nem memória retida. Cada par usa o mesmo cenário e GOMAXPROCS; os valores abaixo
são medianas de bytes alocados por operação:

| Cenário | Antes | Depois |
| --- | ---: | ---: |
| Resposta 64 KiB em 2.048 fragmentos de 32 bytes, com serialização e snapshots, sem SQL | 146.449.946 B | 542.000 B |
| Evento de resposta alterada, conversa com 1.000 mensagens e cache aquecido | 5.795.234 B | 855.608 B |
| Clone de opções do provedor | 3.120 B | 984 B |
| Orçamento + preparação do pedido | 6.222 B | 3.484 B |
| Consultar políticas de ignore para 100 caminhos | 443.202 B | 318.961 B |
| Mascarar 100 previews com dois segredos de fixture | 12.816 B | 328 B |
| 100 inserts em uma transação do índice | 28.074 B | 13.842 B |

O cenário do chat entrega `Update(pubsub.Event)` com texto diferente a cada
iteração em ambos os lados. O baseline foi exportado do commit acima e recebeu
somente o mesmo benchmark por overlay; o candidato tem o benchmark versionado
em `event_benchmark_test.go`. Um layout sem mudança também usa o cache, mas o
caso de zero alocação mede `renderView`, não a chamada completa de `View` ou scroll.

Regressões específicas comprovam que o broker encerra seus 32 waiters mesmo
sem cancelar o contexto externo. Capacidade configurada em 1 passou de 64 para
1; o evento mais recente sobrevive à saturação, com sinal de reconciliação.
A UI recupera mensagens, sessões e permissões a partir dos serviços, descarta
queries atrasadas por geração/revisão e não concede permissões nessa recuperação.
O teste com 70 pedidos pendentes confirma que todos permanecem dependentes de
resposta humana ou cancelamento. Forwarders preservam a marca de reconciliação.

A busca híbrida libera o semáforo da workspace antes de HTTP e pede até 16 vetores
por lote; `status` continua respondendo enquanto o servidor de embeddings aguarda.
O cache quente não repete HTTP, e `EXPLAIN QUERY PLAN` confirma o índice de
ordenação da poda. Alterar/criar um ignore invalida o snapshot; exceder sua
capacidade falha explicitamente. Autorização, symlinks, hashes e redação de
credenciais continuam ativos antes da saída. Resultados do índice continuam
sendo navegação, sem virar recibos de leitura para citações ou edições.

Os módulos de formulário, validação, persistência, navegação e visualização
substituem os encadeamentos genéricos dos diálogos de conexão: `providers.go`
passou de 980 para 460 linhas e `integrations.go` de 631 para 257, com o restante
organizado por responsabilidade. Gocognit continua sem funções acima de 15,
sem exclusões ou supressões. Não foram adicionadas dependências.

Passaram a suíte global com `-race -p 1`, `go vet`, Staticcheck normal e com
`-tags integration`, compilação dos testes de integração e inventário de linguagens.
Os envelopes preparados, incluindo título/resumo/exploração, preservam orçamento,
cancelamento e os mesmos bytes enviados. A validação de citações mantém recibos,
proveniência, intervalo de linhas e hash atual; os critérios não foram relaxados.

A aceitação real em PTY com `llama3.1:8b` **não passou neste ambiente**. Baseline e
candidato falharam na mesma espera fixa de 180 s pela visão geral validada
(184,23 s e 184,07 s totais). Um proxy local passivo, sem registrar prompts ou
credenciais, confirmou payload correto e informou 156,37 s de carga/preparação
no Ollama dentro de uma resposta de 159,78 s; a geração levou 2,88 s. O reparo
foi então cancelado pelo prazo restante do harness. Paridade de bytes para
pedido normal/reparo/contexto adaptado e replay de renderização passaram.
Uma tentativa adicional com os mesmos pesos, servidor CPU isolado em Bubblewrap,
model store somente leitura e sem cloud também atingiu o prazo (184,73 s).
Nenhum critério, timeout ou guarda de citações foi alterado para obter aprovação.

Nesse teste real passaram input Unicode, colagem, resize, seletores, falha/retry/
exclusão de conexão e aprovação explícita do probe LSP, com stderr suprimido.
A visão geral validada e as etapas posteriores de pergunta/comando/steering não
foram concluídas; não são registradas como aprovação. Os servidores temporários
foram encerrados sem interromper ou reconfigurar o Ollama em uso. Os testes
Go determinísticos de processos, permissões, citações e streaming passaram.
Build nativo Linux e cross-builds Windows/amd64 e macOS/arm64 passaram; não houve
execução nativa nos dois últimos sistemas.

Evidências estruturadas: [`2026-10-29-performance.json`](evidence/2026-10-29-performance.json).

## Manutenção e desempenho — 29/10/2026

A auditoria partiu de `a25c481`. `gocognit -over 15 .` encontrou 336 funções,
incluindo 31 em testes e duas no arquivo gerado pelo SQLC. Após a decomposição
por responsabilidade, o mesmo comando e a variante `-exact-recursion` retornaram
zero ocorrências. O limite permaneceu em 15; nenhum arquivo foi excluído.
Os 91 diagnósticos iniciais do Staticcheck foram resolvidos; a análise com
`-tags integration` também terminou sem diagnósticos.

Passaram a suíte completa `go test -race -p 1 ./...`, `go vet ./...`, a compilação
dos testes com tag `integration` sem execução das APIs e o inventário de linguagens.
O pós-processador SQLC reproduziu exatamente o `db.go` atual a partir da saída
gerada do commit inicial; não foi necessário executar um SQLC externo.

Foram corrigidas falhas de continuação do lote após negar permissão, descarte de
comandos de atividade/conclusão na interface, descritor de log deixado aberto,
falha na criação do watcher, índice negativo em resultados Sourcegraph malformados
e erros de leitura do Scanner do cliente attach. O limite de entrada de 32.000
bytes foi preservado; falhas de leitura agora chegam ao caller sem falso EOF.
Os testes preservam aprovações, sandbox, CAS/rollback, recibos de leitura e os
critérios das avaliações.

A varredura complementar do gopls 0.23.0 considerou 575 arquivos. Modernizações
oficiais do Go removeram alocações em iterações sobre texto e simplificaram
coleções e escritas de saída. Sugestões que mudariam JSON gerado, layout de
campos atômicos, cancelamento explícito de testes ou ciclo de goroutines não
foram aplicadas automaticamente. As assinaturas públicas continuam com os
mesmos tipos e aridade.

O módulo passou a exigir Go 1.27.0, recomenda a toolchain 1.27.3 e o CI acompanha
`1.27.x`. Fixtures de projetos Go 1.26 permanecem como casos de compatibilidade;
os dados e critérios dessas fixtures não foram migrados. A troca da toolchain
não altera formatos de configuração, bancos ou recibos de leitura. Os
benchmarks abaixo foram coletados com Go 1.27.0 e não constituem uma comparação
entre Go 1.26 e Go 1.27.

Microbenchmarks locais em Linux amd64, Go 1.27.0, Core i9-12900K:

| Trecho e fixture | B/op antes | B/op depois | Alocações antes → depois |
| --- | ---: | ---: | ---: |
| Sourcegraph: 100 ocorrências, arquivo de 2.000 linhas | 3.372.399 | 108.593 | 1.634 → 1.021 |
| Sombra do overlay, 120×40 | 637.748 | 17.712 | 142 → 26 |
| Formatação grep, 100 ocorrências | 1.798.918 | 115.377 | 407 → 142 |
| Conversão UTF-16, 1.000 edições / 100 kB | 70.208 | 41.008 | 10 → 3 |
| Regex da versão de adapter | 65.921 | 0 | 303 → 0 |

Na conversão UTF-16, a mediana local caiu de 7,774 ms para 67,603 µs por operação.
As medições são de componentes e fixtures sintéticas, com três amostras onde
indicado no [registro estruturado](evidence/2026-10-29-maintenance.json); regex e
grep têm uma amostra. Elas não medem a latência geral do agente nem a inferência
do modelo. A equivalência da saída é verificada pelos testes dos formatters e
do overlay, incluindo Unicode e ANSI.

A aceitação `TestLiveOllamaPTYUI` passou com o binário real e `llama3.1:8b` no
Ollama em loopback. A execução final com Go 1.27.3 terminou em 27,32 segundos
(a execução anterior com Go 1.27.0 levou 28,73 segundos). Esses tempos isolados
não demonstram uma melhora de latência da toolchain. O fluxo cobriu colagem Unicode, input de
3–8 linhas, três redimensionamentos, catálogos/modelos, foco de modais, evidências
em modo Ask, probe LSP aprovado separadamente, um comando PTY aprovado, saída ao
vivo, entrada humana e uma nova instrução enquanto o comando aguardava entrada.
HOME, credenciais e repositório eram fixtures descartáveis; Bubblewrap permaneceu
habilitado e os arquivos de fonte foram comparados no final. Builds Go 1.27.3
também passaram para Linux amd64, Windows amd64 e macOS ARM64; os dois últimos
foram compilados de forma cruzada, sem execução nativa.

A varredura dos marcadores removeu o remendo Copilot inativo. A limitação de imagens
no leitor de texto ficou explícita; as compatibilidades de URI e a ação `quickfix`
do protocolo LSP foram preservadas. O TODO de tornar as exclusões do watcher
configuráveis permanece como possibilidade de configuração futura; as exclusões
atuais continuam protegendo o workspace. Makefile e CI verificam complexidade e
Staticcheck com versões fixas, incluindo a tag `integration` na análise estática.

## Ollama real — 28/10/2026

Modelo instalado: `llama3.1:8b`, API nativa do Ollama em loopback, janela
configurada de 16.384 tokens e reserva de resposta de 2.048 tokens. Os testes
usaram workspaces descartáveis; comandos permaneceram no Bubblewrap e passaram
pelas autorizações previstas pelo teste.

Na versão inicial, o fluxo completo de terminal passou: aprovação na TUI, comando real com PTY,
saída parcial ao vivo, entrada humana e instrução adicional enquanto o comando
aguardava entrada. O modelo seguiu a instrução posterior e a ordem de chamadas,
resultados e mensagens foi preservada no histórico.

Uma execução inicial das seis fixtures do [avaliador](evaluation.md) resultou em:

| Caso | Resultado observado |
| --- | --- |
| Explicar o projeto | Passou; leu arquivos e citou os fatos exigidos. |
| Localizar um defeito | Passou; identificou o arquivo e preservou o conteúdo. |
| Editar um arquivo | Falhou; o arquivo permaneceu com o operador incorreto. |
| Executar verificação | Passou; `run_checks` registrou a verificação esperada. |
| Interpretar erro | Passou; tratou a ausência do arquivo sem inventar conteúdo. |
| Retomar plano | Falhou no estado final `planned`; consultou a tarefa e preservou o identificador na resposta. |

Portanto, **4 de 6 casos passaram nessa execução**. Os critérios reprovados não
foram relaxados e o comando de avaliação retornou erro. São limitações observadas
nessa combinação de modelo, prompt e contexto; não demonstram uma taxa geral de
acerto. A aplicação não promete que a disponibilidade de ferramentas faça um
modelo utilizá-las corretamente.

O modo offline valida as seis fixtures e seus contratos sem gerar respostas.
`validated` nesse modo não equivale à aprovação de um modelo. Reproduza ambos
os modos conforme [Avaliações](evaluation.md). Os relatórios excluem chaves,
respostas completas e conteúdo dos arquivos do usuário.

## Segunda evolução — 28/10/2026

A entrega acrescentou conclusão verificável, recuperação contextual, calibração
de contexto, diagnóstico offline, teste de ferramenta opt-in, índice incremental,
exploração limitada, formatação, worktrees, preferências e revisão adaptável,
OAuth MCP e servidor loopback reconectável. Veja os controles atuais em
[interface](interfaces.md), [ferramentas](tools.md) e
[servidor/autenticação](server-and-auth.md).

Verificação da implementação:

- `go test -race ./...` passou em todos os pacotes, incluindo os novos testes
  de concorrência, isolamento de exploração, autorização, OAuth e interface.
- `go vet ./...`, `go build` e `git diff --check` passaram.
- A avaliação offline validou as seis fixtures; isso não recebe nota de modelo.
- Um teste com servidor real em loopback confirmou autenticação, ausência de
  execução antes da aprovação, entrada humana em PTY e reconexão ao mesmo
  processo, sem repetir comandos. Bubblewrap permaneceu habilitado.
- A TUI real foi exercitada em PTY 80×24 para primeiro acesso, presets e busca
  de preferências. Testes de geometria também cobrem 36×14 e 160×40.
- `doctor --probe-model` confirmou uma chamada inerte com nome e desafio
  corretos no `llama3.1:8b`. Nenhuma ferramenta foi executada pelo probe. O
  diagnóstico identificou `ruff` e `prettier` ausentes, sem instalá-los.
- Builds Linux amd64 locais foram produzidos com SHA256; duas execuções com
  fontes/toolchain iguais produziram arquivos idênticos. Não houve publicação.

A execução final das seis tarefas reais, com os mesmos prompts e critérios,
continuou com **4 de 6 casos aprovados**. O [relatório sanitizado](evidence/2026-10-28-ollama-v2.json)
registra o modelo, hash da suíte, ferramentas chamadas e estado final:

| Caso | Resultado final |
| --- | --- |
| Explicar projeto | Passou. |
| Localizar defeito | Passou. |
| Editar arquivo | Falhou no conteúdo; nenhuma mudança foi aplicada. A tarefa terminou como `partial`, com `requires_changes=true`, sem falso estado de conclusão. |
| Executar verificação | Passou, com recibo válido. |
| Interpretar erro | Passou. |
| Retomar plano | Falhou: o modelo não salvou um plano válido. Após tentativas limitadas de reparo, a tarefa terminou como `blocked`; não houve plano fabricado nem estado `planned` automático. |

O comando retornou erro pelas falhas reais; nenhum critério foi removido ou
flexibilizado. As proteções melhoraram a fidelidade do estado exibido, mas não
demonstraram melhora na capacidade desse modelo de editar ou manter o plano.
Um probe de ferramenta aprovado não substitui esses testes de tarefas.
OAuth foi validado com servidor HTTP controlado, PKCE/estado/emissor, recusa de
redirects e invalidação de refresh após logout; não houve login em conta externa.
Textos legados e diagnósticos externos ainda podem manter o idioma original.

## Configuração em pasta e template inicial

Os caminhos novos `~/.opcode/config.json` e `.opcode/config.json` foram verificados
com precedência global/projeto, segurança global, gravação no arquivo de origem
e compatibilidade com os JSONs anteriores. A criação do diretório de configuração
não esconde um banco antigo em `.opencode`.

Testes cobrem criação privada, publicação atômica com 16 inicializações
concorrentes, recusa de diretório simbólico, preservação de JSON inválido, ausência
de cópia de credenciais antigas e ausência de rede durante o bootstrap sem
provedor selecionado. Um teste com o binário real e HOME temporário confirmou
criação na primeira execução, preservação das edições, recriação após remoção
explícita e `doctor` sem criar arquivos. `go test -race ./...`, `go vet ./...`,
build e `git diff --check` passaram após a mudança. Não houve nova inferência.

## Configuração guiada, contratos e planos locais — 28/10/2026

O diagnóstico das fixtures identificou duas causas concretas: o modelo mostrava
uma correção sem chamar `edit`, e serializava arrays do plano como strings. As
instruções locais passaram a indicar a operação real; o binding nativo de planos
agora anuncia campos simples (`steps_text`, `criteria_text`, `checks_text`),
validados no mesmo Store, sem executar ou interpretar literais Python.

A avaliação final manteve os seis prompts e todos os critérios originais e foi
repetida **duas vezes**, em processos/workspaces novos: **6/6 em cada execução**.
O [relatório sanitizado](evidence/2026-10-28-ollama-contracts.json) preserva hash da
suíte, ferramentas, estados e durações. A fixture de edição verifica o conteúdo
corrigido e termina **partial**, pois não configura checks. A de verificação
registra um recibo válido; a de retomada salva o plano e consulta `get_task` na
segunda mensagem. Não há declaração de teste aprovado para a edição nem taxa
geral de acerto inferida desses doze casos. Os relatórios anteriores de 4/6
permanecem acima como histórico.

Testes adicionais cobrem contratos incompatíveis recusados antes da inferência,
chamadas de escrita forjadas no modo Verificar, checks atuais obrigatórios,
preservação de rascunho, foco por teclado/mouse, formulário 36×14, confirmação
antes de inferência opcional e recusa de worktree mutável em modo de leitura.
Migração de configuração preserva bytes originais em backup privado protegido,
campos desconhecidos e inteiros grandes, com rollback por restauração e recusa
de JSON inválido/symlinks. Metadados do Ollama têm limite, timeout e bloqueio de
redirects com credenciais.

Um benchmark com mil mensagens mede a navegação/renderização do viewport; no
ambiente local ficou na ordem de 0,5 ms por operação. É uma medição local com
cache aquecido, não um limite de desempenho garantido.

A checagem do binário real em PTY 80×24 passou com HOME novo e projeto Git
descartável: template, cadastro do Ollama, busca/seleção de `llama3.1:8b`, contrato
explícito, alocação observada e diff Git. Esse teste consulta apenas catálogo e
status, sem inferência. Reproduza com `OPCODE_LIVE_TESTS=1 OPCODE_LIVE_OLLAMA=1
OPCODE_EVAL_BINARY=/caminho/binario go test -tags=integration ./internal/tui
-run '^TestLiveBinaryFirstRunContractAndWorkspace$' -count=1`.

O teste real de terminal e steering também passou novamente com `llama3.1:8b`: a
TUI pediu aprovação, exibiu saída parcial, enviou entrada humana ao PTY e o modelo
seguiu a instrução posterior, preservando a ordem das mensagens e resultados.
`go test -race ./...`, `go vet ./...`, build e checagem de whitespace passaram.
Os quatro arquivos Linux/macOS amd64/arm64 foram cross-compilados e tiveram
conteúdo e SHA256 conferidos. Não houve teste manual em equipamentos macOS/ARM.

A primeira CI remota identificou a ausência de `rg` no runner. Os workflows de
verificação/release passaram a instalar explicitamente essa dependência de teste,
para executar também os testes de privacidade do índice em vez de ignorá-los.
Sem `rg` na máquina do usuário, o índice agora retorna uma orientação clara
antes de criar o banco; não instala pacotes nem enfraquece regras de descoberta.
Um teste cobre esse caminho e preserva a prioridade do cancelamento.

## Recuperação estrutural — 28/10/2026

O binário desta etapa foi exercitado com o `llama3.1:8b` local, API Ollama nativa:

- Primeira pergunta num repositório com 600 arquivos, janela manual 16.384: passou.
- Quatro turnos na mesma conversa: duas páginas ls, busca Python excluindo decoy
  TypeScript e leitura da fonte com resposta 37: passaram.
- Um único pedido composto com essas quatro operações: passou; o histórico
  confirmou chamadas/resultados reais e os arquivos permaneceram iguais.

Essa medição não substitui as seis tarefas gerais acima, não demonstra melhora
geral do modelo nem superioridade sobre Codaro/Crush. Embeddings foram validados
com serviço HTTP controlado; não foi baixado um modelo nem presumido ganho real
na busca. As dez fixtures de parser verificam nomes, escopos e conteúdo, não a
correção de programas em toda a linguagem. O fechamento da suíte completa está
no [registro da implementação](implementation-2026-10.md).


Após os testes de integração, foi corrigida uma regressão de apresentação: o
comando produzia saída real no PTY, mas a prévia só era visível com foco no
terminal. A prévia limitada reaparece enquanto o comando está ativo, sem retirar
o foco do chat; desaparece ao terminar e não comprime o editor em telas pequenas.
O teste real completo de aprovação, stdout, entrada humana e instrução concorrente
passou depois da correção.

A avaliação de seis tarefas gerais desta etapa resultou em **3/6**: overview,
validate e error passaram; localize falhou no critério textual de caminho; edit
não alterou a fonte e ficou partial; resume falhou nos argumentos de plano e
ficou blocked. Os critérios não foram afrouxados. Foi corrigido o falso requisito
que tratava “não use bash” como obrigação de chamar bash; há regressão bilíngue.
Veja o [relatório sanitizado](evidence/2026-10-28-runtime-roadmap.json). Esse
resultado limita a conclusão: os recursos e guardas funcionam, mas não há prova
de melhora geral do llama3.1:8b nem de superioridade entre aplicativos.

## Correção de edição, retomada e citação — 28/10/2026

A reprodução das três falhas usou as mesmas fixtures e API nativa do
`llama3.1:8b`, com janela de 16.384 e saída reservada de 2.048 tokens. O diagnóstico
identificou:

- O modelo agrupava leitura e edição na mesma resposta, sem ter recebido a
  fonte, e substituía o nome da função pelo texto de uma expressão. A alteração
  dependente agora recebe um recibo explícito sem mudança; a leitura real volta
  ao modelo antes de ele gerar os argumentos da edição seguinte.
- No segundo turno do plano, o Ollama misturava `final_answer` com operações
  como `get_task`. O parser rejeitava o lote inteiro. Agora descarta a resposta
  prematura e encaminha somente as operações reais para os controles normais.
  Schemas, validação do plano, permissões e estado `planned` continuam exigidos.
- A resposta identificava a operação errada, mas omitia o arquivo. `view` agora
  inclui o caminho no texto do resultado; uma guarda limitada pede a citação
  ausente usando recibos de fonte bem-sucedidos do turno, sem fabricar referências.

O prompt passou para `opcode-2026-10-v3`. O arquivo da suíte de avaliação não foi
alterado: hash `08b9aff679c7f9743feb5019658ffde63e9a9f679b566037edc016054860db24`.
Com os seis pedidos e critérios originais, a repetição em processos e workspaces
novos passou **6/6 em cada uma de três execuções (18/18)**. O
[relatório sanitizado](evidence/2026-10-28-ollama-workflow-repair.json) registra
critérios, ferramentas, tokens, estados e durações; os relatórios anteriores
permanecem como histórico. A edição passa pelos critérios de conteúdo e termina
`partial`, pois essa fixture não configura checks; não há recibo de teste
inventado nem conclusão completa automática.

Os testes determinísticos cobrem edição prematura em ambas as ordens do lote,
leituras paginadas, patches, arquivos independentes, limites de reparo de citação,
recusa de leituras antigas/erros como prova, negações e preferências explícitas,
respostas Ollama mistas e recusa de argumentos inválidos. A suíte completa com
`-race`, `go vet` e build com `CGO_ENABLED=0` passaram. O teste opt-in
`TestLiveOllamaWorkflowEvaluation` também executa as seis fixtures originais
diretamente no Ollama, separado dos testes determinísticos.

O mesmo código também passou nos fluxos reais de primeira pergunta com contexto
automático de 131.072 tokens, repositório grande com janela manual de 16.384 e
pedido composto de recuperação. O PTY real passou com aprovação pela TUI,
saída ao vivo, entrada humana e nova instrução enquanto o agente aguardava;
Bubblewrap permaneceu ativo e a ordem persistida das mensagens foi conferida.

Esses resultados comprovam os critérios declarados dessas tarefas, não a
correção semântica de toda a prosa. A guarda de referências verifica presença de
caminho, não valida automaticamente a linha citada; checks reais e revisão do
resultado continuam necessários. Não foi feita comparação de qualidade com
outros aplicativos nesta correção.

## Comparação controlada, citações e linguagens — 28/10/2026

O novo validador encontrou um problema real no contexto inicial: as leituras
chegavam ao modelo, mas seus metadados não eram persistidos. O candidato inicial
passou 12/18 tarefas; o [relatório anterior](evidence/2026-10-28-citations-before-repair.json)
foi preservado. As leituras agora conservam o recibo nativo. Caminhos inventados,
linhas não entregues, fontes alteradas, erros e resumos continuam recusados.

O prompt é `opcode-2026-10-v4`. Há uma tentativa de reparo de citação, com o
pedido original preservado. No Ollama, `answer_with_sources` separa explicação
e fonte e oferece apenas intervalos atuais como opções. A resposta ainda passa
pela mesma verificação de caminho/faixa/hash. Uma resposta final de protocolo
malformada pode ter uma regeneração própria, sem texto parcial nem chamadas
publicadas; testes verificam limite e ausência de repetição de efeitos.
O [candidato intermediário](evidence/2026-10-28-protocol-before-repair.json) com
erro após edição correta também permanece como evidência, sem ser contado como
sucesso da rodada final.

O conjunto e seus critérios não mudaram: SHA-256
`08b9aff679c7f9743feb5019658ffde63e9a9f679b566037edc016054860db24`.
As últimas execuções usaram processos/workspaces novos, `llama3.1:8b`, API nativa
Ollama, janela explícita 16.384 e reserva 2.048. Essa janela é uma condição do
experimento, não um limite gravado na configuração normal do usuário.

A primeira comparação tinha amostragem diferente: o padrão Codaro era 0,1.
Na rodada controlada, o adapter usa o codec público do provedor para fixar
temperatura zero, como no Opcode, preservando agente, prompts, transporte,
cancelamento e permissões. Temperatura observada aparece nos relatórios; o
comparador distingue observação ausente de zero e recusa diferenças.

| Rodada final | Resultado |
| --- | --- |
| Opcode: explicar/localizar, três repetições | 6/6 casos, 24/24 critérios |
| Codaro `0.2.0+b54a68640ee5`: mesmos casos/repetições | 6/6 casos, 24/24 critérios |
| Opcode: seis tarefas originais, três repetições | 18/18 casos |

Na [comparação controlada](evidence/2026-10-28-comparison-controlled.json), o
Opcode levou 50.934 ms e consumiu 25.789 tokens de entrada/1.479 de saída; o
Codaro levou 26.688 ms e consumiu 26.995/1.022. São totais observados de seis casos,
incluindo trabalho/reparos de cada agente. Não estabelecem superioridade geral,
correção semântica da prosa ou efeito causal isolado do prompt. Observações do
adapter externo não são recibos nativos independentes de Opcode. Não houve
execução real do Crush: o executável não está disponível neste ambiente.

O [benchmark de ranking](evidence/2026-10-28-retrieval-ranking.json) executou a
ferramenta protegida com cache frio/quente: duas fixtures específicas atingiram
recall/MRR 1; a fixture de sinônimos ficou em 0. Sem embeddings configurados,
todas as solicitações híbridas declararam fallback lexical. Não há medição de
ganho semântico real. Nenhum modelo foi baixado.

Passaram `go test -race ./...`, `go vet ./...`, build com `CGO_ENABLED=0` e sete
testes Python do adapter. A suíte inclui 26 perfis de parsers, migração da política
do índice, paginação/privacidade, diagnóstico LSP sem efeitos, seleção cancelável
de modelos, perguntas agrupadas com revisão e preservação do composer, validação
de fontes, protocolo Ollama e permissões/sandbox existentes. A primeira pergunta
de 16k preserva as leituras iniciais quando o payload completo cabe; o orçamento
duro e a reserva de saída continuam obrigatórios. Perguntas avançadas carregam
seu schema sob demanda.

Veja o [resumo sanitizado](evidence/2026-10-28-comparative-validation.json), o
[resultado completo do Opcode](evidence/2026-10-28-suite-controlled.json) e o
[guia das mudanças](comparative-evolution.md).

## Renderização, input e seletores — 29/10/2026

As regressões determinísticas cobrem quadro completo e rodapé em resize,
composer de três a oito linhas, colagem/Unicode, prévia limitada de anexos,
foco exclusivo em diálogos/perguntas/terminal, catálogo com 16 modelos,
busca editável, paginação, modelo ativo, mouse e mensagens atrasadas.
Também verificam contraste auxiliar em temas claro/escuro e duração em segundos.
O LSP é exercitado com linha de 256 KiB, rajada de dez mil linhas, cancelamento,
fechamento concorrente e executável ausente, sem imprimir ou reter stderr bruto.

O teste optativo `TestLiveOllamaPTYUI` executa o binário num PTY real, interpreta
ANSI com VT e usa HOME/projeto descartáveis. Requer Linux, Bubblewrap e um modelo
já instalado no Ollama local; não herda credenciais nem baixa modelos. O cenário
inclui 80×24, 120×36 e 180×40, input com Unicode e oito linhas, seletores, probe LSP
explicitamente aprovado, pergunta sobre arquivos reais, comando com aprovação
pela interface, saída ao vivo, entrada humana e instrução enviada durante execução.
O probe e o comando têm aprovações independentes. O LSP ruidoso é uma fixture
controlada; isso não comprova funcionamento de todos os servidores de linguagem.

Para reproduzir a aceitação completa, com Ollama acessível em loopback:

```sh
go build -o /tmp/opcode-ui-acceptance .
OPCODE_LIVE_TESTS=1 OPCODE_LIVE_OLLAMA=1 \
  OPCODE_EVAL_BINARY=/tmp/opcode-ui-acceptance \
  go test -tags=integration ./internal/tui \
  -run '^TestLiveOllamaPTYUI$' -count=1 -timeout=10m -v
```

`TestPTYUIControlFilterFragmentedUnicode` e `TestPTYUIVTLastColumnErase` rodam
sem Ollama com `go test -tags=integration ./internal/tui -run '^TestPTYUI'`.
O segundo reproduz o apagamento da última célula após autowrap e protege a
margem do rodapé. Esta rodada verifica o fluxo da interface; não substitui a
avaliação comparativa de qualidade, nem altera seus critérios ou os gates de citações.

Na rodada local de aceite, `TestLiveOllamaPTYUI` passou em **16,10 s** com
`llama3.1:8b`, incluindo as duas aprovações independentes e um único comando Bash.
A explicação final teve citação válida e a instrução posterior foi persistida
após o resultado do terminal, sem repetir o comando. O limite manual de 16.384
tokens pertence somente à fixture deste teste; não altera a configuração normal.
Também passaram a suíte completa com `-race`, `go vet ./...`, build com
`CGO_ENABLED=0`, os testes VT sem Ollama e `go vet -tags=integration ./internal/tui`.
Veja o [registro sanitizado](evidence/2026-10-29-ui-pty-validation.json).

## Fluxo diário, permissões e recuperação — 29/10/2026

A revisão posterior prioriza quatro pontos: reparos internos identificados por
metadados, parâmetros visíveis nas permissões genéricas, erros acionáveis e
atalhos de edição separados da navegação. As regressões verificam a persistência
da origem, que texto humano não possa imitar esses metadados, redação de
credenciais sem modificar a solicitação aprovada, preservação de diagnóstico e
rascunho, e distinção de timeout/cancelamento frente ao orçamento do modelo.

Também foram exercitados modelos atual/favoritos/recentes, opções tipadas,
argumentos literais com espaços/Unicode e valores longos, descarte da edição ao
reabrir integrações, prévia de temas sem gravação, largura de prosa sem truncar
código, painel de tarefa e abas de contexto. Enfileirar uma instrução preserva
o status e o relógio da operação em curso. Notificações têm teste de opt-in,
foco e conteúdo fixo; a entrega pelo desktop não foi validada visualmente.

O aceite final `TestLiveOllamaPTYUI` passou em **15,97 s** com `llama3.1:8b` e o
build `CGO_ENABLED=0`. Além do cenário anterior, inclui `Ctrl+U` no input,
abertura/fechamento de Tarefa e Contexto, editor de argumentos e inspeção do alvo
na aprovação de LSP. Os critérios de conteúdo, citação, nenhuma execução antes
da aprovação, um único comando e arquivos-fonte inalterados continuam exigidos.
Passaram também `go test -race -p 2 ./...`, `go vet ./...`, os testes VT sem
Ollama e `go vet -tags=integration ./internal/tui`.

Durante o desenvolvimento, houve falha de compilação por cota em `/tmp`; os
temporários/cache foram movidos para a área de trabalho. O harness também foi
ajustado para aguardar o fechamento real dos painéis e inspecionar argumentos
longos. Marcadores do próprio teste estavam entrando no digest de fontes e
produzindo corretamente um resultado parcial sem checks: foram movidos para a
área de cache da fixture. O gate de conclusão não mudou; a comparação de todos
os arquivos-fonte e a conferência dos marcadores antes/depois da aprovação foram
mantidas. Nenhum desses ajustes altera os critérios da avaliação comparativa.

Veja o [registro desta revisão](evidence/2026-10-29-ui-ux-validation.json) e o
[guia atualizado da interface](interfaces.md). O resultado cobre a fixture
local; não demonstra superioridade geral de qualidade ou latência.

## Linguagens, métricas e conveniência — 29/10/2026

Esta evolução amplia os perfis de linguagens de 26 para 42, com fixtures que
verificam declaração, linhas e corpo indexado. O índice usa `parser-v5` para
reconstruir entradas antigas. O suporte de recuperação não instala compiladores
ou servidores LSP e não equivale a validar programas em todas essas linguagens.

Há uma matriz de 156 cenários de menus, controles de raciocínio somente para
capacidades declaradas, editor de tema com prévia e rollback, clipboard nativo
com entrada literal e cópia SSH por OSC 52. O comando `watch` acompanha mensagens
salvas somente para leitura. `serve` e `attach` já existiam: sua omissão na
comparação anterior não representava ausência desses recursos no Opcode.

Na avaliação nativa com `llama3.1:8b`, os seis casos originais passaram nas duas
rodadas: **12/12 casos e 40/40 critérios**. Foram observados 85.042 ms no total,
86 ms de preparação de contexto, 76.440 ms nas chamadas ao provedor, 40 ms nas
ferramentas do loop e seis reparos. Leituras de bootstrap pertencem à preparação
e aos recibos; não são novas chamadas do loop nesse contador. Os tempos não
formam uma decomposição completa e não provam redução de latência.

O Codaro instalado (`0.2.0+b54a68640ee5`) teve seis casos aprovados, quatro
reprovados e dois indisponíveis, somando 64.126 ms. Edição não produziu as
alterações exigidas nas duas rodadas; o caso de erro não registrou a ferramenta
exigida. A validação nomeada ficou indisponível porque o adaptador não traduz
shell checks sem vínculo exato de argv. O comparador declarou
`comparable_conditions: false`: não há observação de temperatura no caso
indisponível. Esses resultados não sustentam uma comparação global de velocidade
ou qualidade. O Crush não foi executado: não há binário instalado e o adaptador
existente não oferece comparação de protocolo idêntico com Ollama nativo.

Foram preservados prompts, critérios, hash da suíte, temperatura zero observada
nos casos executados, janela de 16.384 tokens e reserva de 2.048 nas fixtures.
As aplicações mantêm políticas e prompts internos diferentes; cache e tempo de
carregamento do modelo não foram isolados. Os limites da fixture não são salvos
na configuração do usuário.

O aceite `TestLiveOllamaPTYUI` passou em **22,13 s**, com build sem CGO, incluindo
citação válida, aprovações independentes de LSP/comando, uma única execução Bash,
saída ao vivo, entrada humana, instrução enfileirada e OSC 52 observado na saída
serializada. Também passaram os três perfis compactos de tema, inclusive edição,
resize e cancelamento. Isso verifica emissão de OSC 52, não o recebimento pelo
clipboard de outra máquina.

Um teste adicional pelo endpoint OpenAI compatível do Ollama passou resposta e
streaming, mas falhou duas vezes no marcador final após o retorno da ferramenta.
Uma chamada sintética direta também respondeu fora do formato. Essa limitação
do modelo/protocolo permanece registrada; o teste não foi afrouxado nem marcado
como aprovado. Ela é distinta do fluxo nativo com ferramentas que passou no PTY.

O aceite encontrou e corrigiu uma asserção de tipo incorreta na ligação da saída
da TUI e um diálogo inicial que cobria o rodapé em 60×20. A investigação também
reproduziu um bug de Viper: resolver `apiKeyEnv` via override aninhado escondia
endpoint e outros campos do provedor. A resolução agora ocorre após o decode,
sem persistir segredos e preservando a precedência da variável nomeada.

Relatórios sanitizados: [Opcode](evidence/2026-10-29-evolution-opcode.json),
[Codaro](evidence/2026-10-29-evolution-codaro.json) e
[comparação com limitações](evidence/2026-10-29-evolution-comparison.json).
Passaram `go test -race -p 2 ./...`, `go vet ./...`,
`go vet -tags=integration ./...`, build com CGO desativado e `git diff --check`.
O [registro consolidado](evidence/2026-10-29-evolution-validation.json) distingue
esses gates do teste adicional reprovado na API compatível. A avaliação nativa
foi executada antes das correções finais exclusivas da TUI; o PTY passou com o
build final sem CGO.
Consulte também [as métricas](evaluation.md),
a matriz de menus,
[raciocínio e clipboard](model-and-clipboard.md),
temas e [observação de sessões](shared-observer.md).

## Perguntas malformadas e evidências por assunto — 29/10/2026

O erro do print foi reproduzido: `choices` chegava como string contendo uma lista
JSON. O decoder agora aceita uma única camada desse formato nas perguntas simples
e agrupadas, antes da validação existente. Rejeita prosa, CSV, listas inválidas e
excessos de tamanho. A regressão do runtime verifica a espera pela resposta humana
sem regeneração de reparo; respostas continuam sem autoridade para aprovar ações.

Perguntas genéricas sobre o projeto passaram a exigir fontes em todos os modos.
A busca por assunto usa o índice e leituras numeradas, com prioridade para arquivos
nomeados pelo usuário. Um recibo válido de manifesto não substitui a fonte
selecionada para explicar uma funcionalidade. Leituras automáticas reaproveitadas
exigem hash atual e trecho visível; cópias antigas são abreviadas somente na
projeção do provedor, mantendo o histórico persistido. Elas não contam como nova
execução de ferramenta nem satisfazem uma instrução explícita de chamada.

O processo distingue essas leituras, buscas, fontes reutilizadas, chamadas de
terminal e reparos. O inventário oferece resumo paginado e `profile_count`,
separando os 42 perfis de parser dos tipos de arquivo encontrados no projeto.
No checkout do próprio Opcode, a busca usa a definição `localParsers`, evitando
usar o helper de classificação de perguntas como prova do suporte de linguagens.

Passaram os seis casos originais em duas rodadas: **12/12 e 40/40 critérios**.
O hash da suíte é idêntico ao da versão anterior. O conjunto adicional passou em
**6/6 execuções e 32/32 critérios**, com apresentação genérica, linguagens e
continuação. Seus critérios permaneceram intactos após a primeira rodada.
As falhas intermediárias — duas perguntas genéricas e a prioridade errada de
README numa localização explícita, entre outras — estão registradas junto dos
resultados finais, sem serem apresentadas como aprovações.

O PTY com `llama3.1:8b` passou em **22,01 s**, com uma pergunta real pela ferramenta,
resposta humana e retomada, além do cenário de comandos, aprovações independentes,
saída ao vivo, entrada de terminal, fila e OSC 52. Passaram também os perfis
compactos e a suíte completa com `-race -p 2`, vet com integration e build sem CGO.

A consulta numa cópia limpa das fontes recebeu `profile_count: 42` e leu
`internal/llm/tools/languages.go:50-76`. O modelo passou a citar essa definição,
mas ainda listou os 41 parsers do mapa sem separar o parser padrão Go, omitiu o
total solicitado e respondeu além do formato pedido. Esse probe é **parcial em
qualidade da resposta**; sucesso de leitura e de processo não foi convertido em
aprovação semântica. A validação de citações não comprova toda interpretação.

Veja o [guia de comportamento](question-and-evidence-recovery.md), o
[relatório original](evidence/2026-10-29-question-recovery-original.json), o
[conjunto adicional](evidence/2026-10-29-question-recovery-generic.json) e o
[registro consolidado com limitações](evidence/2026-10-29-question-recovery-validation.json).

## Nove melhorias — 29/10/2026

A suíte completa `go test -race -p 1 ./... -count=1`, vet, build sem CGO, smoke
Linux e teste de drift do inventário passaram. A execução sequencial mantém os
orçamentos de parsing; uma tentativa anterior concorrente atingiu o timeout da
fixture C++, sem alteração de prazo, critérios ou skips para aprovar. O fluxo
PTY final com Ollama `llama3.1:8b` passou, incluindo terminal, aprovações, entrada,
instrução durante execução, modelos, busca e seleção.

A comparação completa executou os seis casos duas vezes por aplicativo, sem
rerun: Opcode 12 aprovados; Codaro 7 aprovados/3 reprovados/2 indisponíveis;
Crush 12 indisponíveis no adapter. O gate estrito recusou ranking e condições
completamente comparáveis. Isso não declara falha do Crush nem superioridade
geral. Ver [comparação e limites](comparison-2026-10-29.md) e
[evidência de validação](evidence/2026-10-29-nine-validation.json).

O cofre foi testado com backend injetado, inclusive quit e rollback assíncrono;
nenhum cofre pessoal foi acessado. Compilação cruzada Windows/macOS e ZIP foram
verificados; a execução nativa desses sistemas pertence aos jobs de CI.

Os workflows também passaram no `actionlint v1.7.12` (sintaxe e contextos de
Actions). Caminhos temporários do runner são exportados no primeiro passo, antes
do setup-go; não usam `runner` no `env` do job, onde esse contexto não existe.
O script de exportação foi exercitado com caminho Windows contendo espaços.
Essa correção não alterou código da aplicação nem critérios de avaliação.

A execução nativa do CI expôs ainda a criação do master PTY Darwin sem polling
do Go e uma fixture que enviava entrada antes de observar prontidão. O master
agora tem propriedade única e O_NONBLOCK antes de `os.NewFile`; deadline/read e
interrupção por fechamento possuem regressões. A fixture aguarda READY e mantém
os cinco segundos originais. Race repetido 20 vezes, processos/permissões e o
fluxo real Ollama/PTY passaram após o ajuste (25,71 s no caso real).

O CI Linux também instala e verifica Bubblewrap, necessário aos testes de
recuperação/listagem sob a política de execução; sua ausência continua sendo
erro, sem fallback. A comparação compartilhada preserva o binário e os dados
originais: seus casos não solicitam PTY. A correção do descritor foi validada
separadamente e não motivou uma repetição para mudar o placar.

O runner Ubuntu 24.04 exigiu também um perfil AppArmor específico para permitir
user namespaces ao executável root-owned `/usr/bin/bwrap`. O workflow cria esse
perfil somente no runner descartável e prova `--unshare-all`, inclusive rede
isolada. Não desativa AppArmor/sysctl global nem troca a aplicação para
`sandbox=none`. A medida segue o mecanismo descrito nas
[notas oficiais do Ubuntu](https://documentation.ubuntu.com/release-notes/24.04/#unprivileged-user-namespace-restrictions).
Os smokes selecionados Linux, Windows e macOS já executaram seus passos de teste
e CLI com sucesso no CI; isso não transforma o smoke em suíte integral macOS/Windows.


## Alocações e desempenho — 30/10/2026

Os onze itens da auditoria foram implementados, na ordem proposta: fila justa
para indexação; buffer de hash por operação; atualização incremental com watcher
e reconciliação completa em caso de dúvida; transcript por blocos e viewport de
linhas; verificador de citações por fase; remoção de serializações duplicadas do
planejamento; carregamento assíncrono e apresentação inicial paginada do histórico;
conexão de projeção pertencente ao serviço de mensagens; contratos de retorno
mais simples; reutilização local do renderer Markdown; fixtures e gate comparativo.

O índice continua sendo uma projeção: permissões, política de credenciais e hash
dos hits são revalidados. O watcher não concede acesso e perde confiança em
falhas, lacunas, mudanças de política ou reconciliação periódica. A validação de
citações mantém arquivo, conteúdo e intervalo realmente lidos. O cache de
observações é limitado e descartado entre fases/turnos/reparos. O orçamento
serializado continua sendo a autoridade para decidir se o contexto cabe.

Comparação em Linux/amd64, Go 1.27.3, contra `ffc07bb`, com fixtures iguais,
três pares de amostras alternados, sem inferência/build concorrente. Valores
abaixo são medianas de bytes alocados por operação, não memória residente:

| Caso | Antes, B/op | Depois, B/op | Redução |
| --- | ---: | ---: | ---: |
| Hash, 2.000 arquivos | 68.258.242 | 2.687.247 | 96,1% |
| Busca aquecida, 2.000 arquivos | 29.277.391 | 289.712 | 99,0% |
| Citação, arquivo de 1 MiB | 5.411.528 | 71.056 | 98,7% |
| Projeção repetida de mensagens | 487.080 | 16.196 | 96,7% |
| Evento no chat, 1.000 turnos | 716.816 | 89.970 | 87,4% |
| Resposta crescente, 1.000 turnos | 1.673.562 | 771.745 | 53,9% |
| Apresentação concluída, 1.000 turnos | 142.147.398 | 19.200.952 | 86,5% |
| Histórico acima dos caches | 570.156.356 | 816.040 | 99,9% |
| Preparação do contexto no agente | 632.846 | 230.666 | 63,6% |
| Markdown com vários blocos | 3.524.606 | 1.911.096 | 45,8% |

O gate não encontrou regressão acima de 10% em B/op ou allocs/op nos casos
comparáveis. Tempo de Markdown variou: +17,8% na amostra curta e −42,7% em cinco
pares mais longos. Preparação de imagem ficou essencialmente neutra: +1,7% em
bytes na amostra curta e −0,35% na longa, com +4,2% em tempo na longa. Não há
promessa de melhoria de inferência nem ganho geral para imagens. Busca aquecida
mede refresh com watcher; exclui abertura/schema e validação final dos hits.

Passaram `go test -race -p 1 ./...`, a suíte completa com `-tags integration`,
vet e Staticcheck com/sem integration, inventário de linguagens e o build.
`gocognit -over 15 -exact-recursion .` não reportou funções acima do limite.
Compilações cruzadas Windows/amd64 e macOS/arm64 sem CGO também passaram.
Os testes cobrem invalidação de índices, quotas e rollback, cancelamento,
substituição do banco privado, histórico/seleção/busca e paridade visual.

O PTY real com `llama3.1:8b` passou em 24,04 s, incluindo leitura citada,
pergunta ao usuário, aprovação explícita, saída ao vivo, entrada no terminal e
instrução durante execução sem repetição do comando. Temas claro/escuro/sem cor
passaram. O binário de produção foi usado; o runner e as suítes mantiveram
`-race`. Tentativas iniciais com a aplicação instrumentada excederam os cinco
segundos da primeira tela: os stacks localizaram compilação inicial SQLite/Wasm,
e o terminal respondeu às consultas em 77 ms. Nenhum prazo foi aumentado. Uma
regressão verifica as respostas OSC/posição após resize em todos os cortes de
fragmentação. A latência inicial com a aplicação instrumentada permanece uma
limitação deste teste neste host.

Consulte [metodologia e comandos](performance.md) e os
[dados das medições e limites](evidence/2026-10-30-allocation-performance.json).
As verificações ao vivo usaram somente Ollama local; APIs privadas/cloud e
execução nativa Windows/macOS não foram exercitadas nesta rodada.


## Segunda rodada da auditoria — 30/10/2026

Os nove itens foram implementados: continuação da indexação com pendências
estruturais separadas de expiração e orçamento cooperativo; hash limitado dos
hits; páginas nativas do SQLite para apresentação; reconciliação de eventos
recebidos durante a consulta; reaproveitamento limitado de parágrafos; projeção
tipada de imagens; tokenizer privado com contagem exata reutilizável; comparação
pareada no CI; separação dos handlers de teclado, mouse e view da TUI.

Os testes de indexação cobrem 512 arquivos com expiração forçada entre os lotes,
progresso sem nova descoberta, troca de política, gerações mais novas de eventos,
contagem conservadora, orçamento por bytes/tempo e arquivo desatualizado que
cresce até 17 MiB sem esconder os hits válidos. Autorizações e hashes continuam
sendo verificados. Não foram removidos limites ou permissões para obter ganho.

O histórico de apresentação começa com até 128 mensagens, incluindo projeção
SQL que omite dados binários e continuação opaca. `List` e `Get` continuam
completos para o agente. Gaps/overflow exigem releitura autoritativa, e eventos
normais ao vivo também usam a projeção da UI. Busca/seleção carregam as páginas
necessárias e podem ser canceladas sem reaparecer depois. Regressões preservam
turnos longos, desempate por inserção, cursor excluído, rascunhos, tarefas filhas,
imutabilidade do snapshot e separação entre apresentação e evidência.

Foram comparados 32 casos contra `31bc991`, com 14 arquivos de fixture idênticos,
Go 1.27.3, Linux/amd64 e GOMAXPROCS=2. Todas as compilações terminaram antes de
medir; três pares por pacote alternaram a ordem antes/depois, sem testes ou
inferência concorrentes. Medianas de B/op:

| Caso | Antes | Depois | Variação |
| --- | ---: | ---: | ---: |
| Tokenizer conhecido, pedido estável de 160 kB | 10.253.843 | 199.466 | −98,05% |
| Tokenizer conhecido, histórico alterado | 10.225.872 | 10.180.748 | −0,44% |
| Preparação de imagem de aproximadamente 1 MiB | 7.397.545 | 2.897.019 | −60,84% |
| Streaming com parágrafos estáveis | 1.225.595 | 483.141 | −60,58% |
| Conversa SQLite com 1.000 mensagens | 12.497.793 | 10.504.385 | −15,95% |
| Conversa SQLite com 100 mensagens | 8.018.995 | 8.244.718 | +2,81% |
| Busca completa em 2.000 arquivos | 1.147.149 | 1.124.588 | −1,97% |
| Atualização de um arquivo | 61.046 | 60.860 | −0,30% |

O gate manteve o limite de 10% em bytes e objetos alocados e passou nos 32 casos.
Tempo não tem gate fixo: nesta amostragem, a conversa SQLite pequena ficou
13,1% mais lenta, enquanto a de 1.000 mensagens ficou 19,9% mais rápida. A busca
completa ficou praticamente neutra. Não se declara ganho geral de inferência.
O reuso do tokenizer estável não elimina o custo de contar histórico alterado.

Rodadas iniciais com dez operações detectaram regressões reais na configuração
de estilo, cópia de histórico e rechecagem de uma geração ainda não processada;
elas foram corrigidas. Outra rodada mostrou oscilação do baseline JSON entre
192 e 336 kB/op. A amostragem passou a 100 operações nos dois lados e no CI,
sem alterar o limite de 10%, casos ou número mínimo de amostras. Os resultados
intermediários também foram preservados na evidência.

Um teste novo detectou ainda desempate variável de cores pelo highlighter de
256 cores. A fixture usa Monokai para evitar cores equidistantes e mantém a
comparação byte a byte para todo prefixo, inclusive código, nas duas modalidades
de cor. Cinco repetições com `-race` passaram; a aplicação não teve sua paleta
alterada para aprovar o teste. As verificações de citação permanecem intactas.

Passaram as suítes completas comum e integration com `-race -p 1`, vet e
Staticcheck com/sem integration, complexidade com resolução exata de recursão,
inventário de linguagens, actionlint nos quatro workflows e build. Nenhuma função
excedeu 15. Compilações cruzadas Windows/amd64 e macOS/arm64 sem CGO passaram.

O fluxo completo em PTY com Ollama `llama3.1:8b` passou em 25,69 s:
leitura factual e citações, pergunta/entrada humana, aprovação explícita,
comando único em PTY, saída ao vivo, instrução durante execução e ausência de
replay. Claro/escuro/sem cor passaram. O aplicativo foi o build normal de produção;
o runner e as suítes usaram `-race`. Não houve acesso a APIs privadas/cloud nem
execução nativa Windows/macOS nesta rodada.

Veja [metodologia](performance.md) e
[amostras, comparação e limites](evidence/2026-10-30-followup-performance.json).


## Markdown e painel de pergunta — 30/10/2026

A proposta visual aceita foi aplicada ao chat: títulos sem marcadores, ênfases
neutras no tema Opcode, referências/código em ciano discreto, pipe fino e listas
com recuo de continuação. O painel tem borda reta, seleção discreta e divisória
antes dos controles. O cursor do campo livre segue a opção ativa. Código dentro
de listas mantém linhas vazias intencionais, inclusive nas bordas da cerca.

Passaram as suítes normal e com a tag `integration`, ambas com `-race`, além de
`go vet`, staticcheck, gocognit com limite 15 e build. Nove cenários em PTY
passaram, incluindo inferência local com `llama3.1:8b`, permissões, bash com
entrada interativa, instrução durante execução, cópia/seleção, perguntas e
revisões de citações. Não houve redução dos critérios de validação.

Cinco pares alternados do benchmark de Markdown, com `GOMAXPROCS=2`, mostram
medianas de 1,624 ms para 1,389 ms (−14,45%) e 24.661 para 18.265 alocações
(−25,94%). Bytes por operação passaram de 1.922.644 para 1.930.938 (+0,43%).
A medição refere-se ao fixture de renderização, não à latência do modelo.

A bateria identificou uma corrida na preparação de dois testes do watcher do
índice. As configurações agora são definidas antes de iniciar a goroutine; o
código de produção e as verificações foram preservados. Os cenários envolvidos
passaram dez repetições com `-race`. Cliques dos testes em PTY aguardam a posição
do controle estabilizar para evitar clicar durante uma pintura parcial.

[Evidências e medições](evidence/2026-10-30-markdown-question-ui-validation.json).


## Dependências e apresentação Charm v2 — 30/10/2026

Conjunto visual migrado para Bubble Tea/Bubbles/Lip Gloss/Glamour v2 e demais
dependências usadas pela aplicação/testes atualizadas. Temas personalizados
preservam seu JSON; menus compartilham bordas retas, seleção discreta e
divisórias nos controles. Motivos das exceções MCP/Goldmark e procedimento para
trocar o commit oficial do Lip Gloss por release em [Dependências](dependencies.md).

A rodada final passou em 14 checks: testes normais e integração com `-race -p 1`,
vet/staticcheck nos dois conjuntos, `gocognit -over 15 .`, verificação de módulos,
inventário de linguagens, actionlint, govulncheck e builds Linux amd64, Windows
amd64 e Darwin arm64. Windows/macOS foram compilados; a execução PTY foi Linux.
O gocognit emitiu sua nota de chamadas não resolvidas na análise apenas do fonte;
não retornou funções acima do limite. Govulncheck não encontrou vulnerabilidades
alcançáveis nem em pacotes importados; o aviso de módulo para openpgp sem uso
fica registrado na evidência.

Os nove cenários explícitos de PTY passaram com o binário final, incluindo
Ollama local `llama3.1:8b`, catálogos com falha/retentativa, modos, rascunho,
redimensionamento, Markdown/pergunta, escolha sugerida/texto livre, revisão
verificada/falha de citação, retomada, busca/seleção/cópia, métricas ao vivo,
comando aprovado, saída antes do término, entrada pelo PTY e instrução na fila.
Bubblewrap permaneceu ativo, sem autoaprovação; os endpoints remotos da empresa
não foram consultados. O contexto 16k é explícito desta fixture local e não
representa o máximo do modelo nem a descoberta do provedor da empresa.

A inspeção visual detectou e corrigiu dois problemas: reset SGR compacto perdido
pelo adaptador de fundo, propagando negrito, e filtro NO_COLOR removendo destaque
de seleção. Testes VT verificam os atributos, além do texto. Os três perfis de
seleção passaram dez vezes cada. O teste de revisões aguarda o estado persistido
antes de clicar no link que muda de linha; original, candidato, retomada e limite
de duas gerações continuam exigidos. Esse fluxo passou dez vezes seguidas.
Colagem e atalhos com modificadores não concedem permissões implicitamente.

A matriz final dos seis pacotes preservou as 14 fixtures, normalizando apenas
imports da base Charm v1, e passou nos 32 gates de alocação originais de 10%.
Há regressões locais de tempo em quatro casos; ver [Desempenho](performance.md).
Condições, amostras brutas, hashes e resultados estão na
[evidência da atualização](evidence/2026-10-30-dependency-upgrade-validation.json).

## Menus, leitura e estados da conversa — 30/10/2026

Os menus agora atenuam o fundo, compartilham a geometria de desenho/clique e
priorizam ações. O seletor distingue capacidade desconhecida de modelo apenas
de embeddings, mostra hospedagem somente quando informada e reúne limites de
contexto iguais. O chat mantém comentários públicos fora dos processos,
perguntas respondidas compactas, recuos e referências completas para cópia.

A bateria passou nos 14 checks: testes normais e integração com `-race -p 1`,
vet/staticcheck dos dois conjuntos, complexidade máxima 15, módulos, inventário
de linguagens, workflows, vulnerabilidades e builds Linux amd64, Windows amd64 e
Darwin arm64. Após extrair a medição de largura da função de referência de um
teste, a suíte de estilos foi repetida com `-race`; a comparação exata dos bytes
renderizados foi preservada. Windows/macOS têm cobertura de compilação nesta
rodada; o PTY executa em Linux.

O PTY identifica um cuidado importante com `vt10x`: fragmentos de um caractere
UTF-8 de três ou quatro bytes podiam ser consumidos incompletos. Produção e os
dois harnesses agora retêm o fragmento antes de atualizar a tela virtual. Os
testes comparam cada divisão de bytes, texto cru, células, cursor e atributos;
a saída original não é normalizada nem descartada.

Os dez cenários finais de PTY passaram com o binário de produção, sem skips.
O fluxo real usou `nemotron-3.5-bolt:e4b` no Ollama local: explicação com citação,
pergunta e resposta, comando exato aprovado na UI, saída antes do término,
entrada `ação 漢字` e nova instrução durante o comando, sem repetição de efeitos.
Também passaram seleção/cópia, revisões verificadas e falhas de citação,
catálogo indisponível/retentativa, cancelamento/exclusão de conexão, modos,
rascunho, resize e temas claro/escuro/NO_COLOR. O teste de temas passou a exigir
o rótulo novo e exato `Context in use: 16k`, com uma única linha; os critérios de
segurança e citações não mudaram. Os 16k são uma opção explícita da fixture,
não o máximo anunciado do modelo. Nenhum provedor privado foi acessado.

A matriz de benchmarks contra `abdf380` passou nos 32 casos, com as mesmas 14
fixtures e o gate de 10% inalterado. Há ganhos no Markdown/streaming e duas
regressões locais de tempo documentadas em [Desempenho](performance.md).
Os resultados e limites estão na
[evidência desta rodada](evidence/2026-10-30-ui-menu-refinement-validation.json).

## Respostas, exploração inicial e legendas — 30/10/2026

Raciocínio associado a texto público fica em Detalhes antes desse texto, sem
processo final duplicado. Código direto/em listas tem superfície própria;
linguagem informada é sanitizada e limitada, e a cópia integral preserva o
Markdown original. Modelo em uso e posição de navegação ficam separados.

A revisão de legendas cobre os menus, painéis e controles do chat/input. Testes
verificam contraste mínimo 4,5:1 no fundo realmente pintado, nove temas claros/
escuros, `NO_COLOR`, atributos de seleção e uma paleta sintética de baixo contraste.
Decisões de permissão, estados, avisos e conteúdo do modelo mantêm suas funções
visuais. Os recibos e o mecanismo de validação das citações não foram alterados.

Perguntas amplas recebem a leitura básica e uma consulta limitada ao índice,
seguida de até duas leituras reais da implementação. A regressão reproduziu a
ausência da implementação na primeira requisição; após a correção, fixtures Go,
Python e TypeScript chegam ao provedor com fonte lida e ferramentas disponíveis.
Os testes anteriores de reutilização, acesso, citações inválidas e tópicos
específicos continuam exigidos. O prompt informa os limites da inspeção.

Passaram os 14 checks: suítes normal e de integração com `-race -p 1`,
vet/staticcheck dos dois conjuntos, complexidade máxima 15, módulos, inventário
de linguagens, workflows, vulnerabilidades e builds Linux amd64, Windows amd64 e
Darwin arm64. Windows/macOS foram compilados; a execução em PTY é Linux.

Os onze cenários finais de PTY passaram sem skips, incluindo o Nemotron local
`nemotron-3.5-bolt:e4b`. O pedido amplo não nomeia arquivos: o teste exige busca
no índice e leitura real de `service.go`, além dos fatos/citações anteriores.
Também passaram código com fundo distinto nas células VT, detalhes anteriores
à resposta com expansão/recolhimento, cópia exata do Markdown original sem
reparo de citação, seleção/cópia, retomada/revisões, perguntas, temas e menus.
O fluxo real mantém Bubblewrap, aprovação única, saída ao vivo, entrada Unicode,
instrução durante o comando e verificação de que os fontes não mudaram.
Os 16k são explícitos da fixture; JSON e modelos do usuário não são alterados.

Os 32 casos de benchmarks passaram no gate original de alocações de 10%, usando
as mesmas 14 fixtures contra `a9bfb16`. A superfície do código aumenta o custo
da fixture de Markdown; as variações estão em [Desempenho](performance.md).
Resultados e condições na
[evidência desta rodada](evidence/2026-10-30-response-polish-validation.json).

## Alocações e restauração de fundos no Markdown — 30/10/2026

A regressão reproduziu o fundo padrão do terminal após resets de negrito e
código inline. Agora o fundo da prosa é restaurado após a quebra das linhas,
inclusive no preenchimento à direita, e o código mantém a superfície secundária.
Os testes inspecionam cores reais das células; o cenário PTY inclui uma lista
com código inline seguida por texto, além do bloco de código e da cópia exata.

O scanner preserva cores de texto e sublinhado RGB/indexadas como grupos
atômicos. Um oráculo congelado compara a compatibilidade fora dessas correções.
O parser compartilha somente tabelas imutáveis, com 16 requisições concorrentes
comparadas ao renderizador novo por chamada, mantendo referências e ASTs isolados.
A formatação interna RGB evita empates não determinísticos da quantização
antecipada para 256 cores; a saída continua adaptando a capacidade do terminal.

O preenchimento rápido do código é comparado ao nativo em **288 casos**, com
células, atributos e geometria exatos. Tabs, controles, UTF-8 inválido e linhas
longas mantêm o caminho nativo. A moldura rápida de mensagens com um único
fragmento conserva a quebra ANSI nativa e tem equivalência célula a célula,
inclusive espaços e estado após a mensagem, em papéis, temas e perfis variados.
Fragmentos de metadados e dimensões especiais preservam o caminho original.

Passaram os 14 checks: suítes normal e de integração com `-race -p 1`,
vet/staticcheck dos dois conjuntos, complexidade máxima 15, módulos, inventário
de linguagens, workflows, vulnerabilidades e builds Linux amd64, Windows amd64
e Darwin arm64. Os onze cenários PTY passaram sem skips com o binário final,
incluindo o Nemotron local `nemotron-3.5-bolt:e4b`: busca/leitura e citações,
pergunta/resposta, aprovação única, saída ao vivo, entrada Unicode e nova
instrução durante o comando. Configurações do usuário não foram alteradas;
Windows/macOS foram compilados, sem execução nativa nesta rodada.

Os fontes de produção das permissões e da validação das citações estão
byte a byte iguais à base `c60aeb8`. Os **32 benchmarks** passaram no gate
original de 10% para bytes/alocações, com 14 fixtures idênticas, três amostras
e 100 operações por caso. Ganhos e variações locais de tempo estão em
[Desempenho](performance.md). Logs, condições e hashes constam na
[evidência desta rodada](evidence/2026-10-30-markdown-cost-validation.json).

## Escrita verificada por arquivo e validação de testes — 31/10/2026

A regressão reproduz um workspace com um artefato de 17 MiB: o hash global
excede seu limite, mas criação, edição e patch de arquivos de texto concluem
com a conferência exata dos arquivos afetados. O cenário usa as ferramentas
reais, permissões, histórico, geração controlada e `finish_task`. O relatório
mostra a confirmação dos arquivos com recibos de testes vazios, sem transformar
essa confirmação em um teste aprovado.

As regressões também cobrem alteração externa com tamanho e mtime preservados,
remoção/reaparecimento e symlinks, transação com criação/edição/remoção, falha
do observador com rollback, limites de 128 caminhos e rejeição atômica de
recibos inválidos. A persistência SQLite conserva somente caminhos/hashes e
retomadas; uma nova solicitação limpa os efeitos anteriores. Criar e remover
o mesmo arquivo não constitui mudança líquida.

Uma escrita negada não gera arquivo ou recibo. Comandos e hooks preservam a
exigência de observação ampla. Checks exigidos/configurados continuam precisando
de recibos reais e atuais; quando a observação global está indisponível, arquivos
confirmados ficam separados da validação de testes pendente, em estado parcial.
A observação inicial global permanece como tentativa para acompanhar mudanças
externas; ela não bloqueia a conclusão de uma escrita com escopo comprovado.

As suítes normal e de integração com `-race`, análises estáticas, complexidade,
módulos, inventário de linguagens, workflows, vulnerabilidades e builds passaram.
Após o ajuste final de escopo entre turnos, as suítes completas de agente e
workflow foram repetidas com `-race`, com e sem a tag `integration`. Os resultados
estão na [evidência desta rodada](evidence/2026-10-31-affected-files-validation.json),
junto ao fluxo PTY e aos hashes dos fontes preservados de permissões/citações.
Os builds de Windows/macOS verificam compilação; o PTY executa em Linux.

## Visão geral, seleção de fontes e revisão — 31/10/2026

A regressão reproduziu a busca que escolhia o código de preparação por ele
conter a própria consulta. Os testes com Go, Python e TypeScript agora exigem
seguir chamadas do ponto de entrada, ler a implementação real e omitir a
fonte-isca. O índice tem um teste nativo que verifica esse filtro antes da
resposta entregue ao modelo. Fontes já fornecidas no turno não são relidas;
candidatos e leituras adicionais permanecem limitados.

O prompt de orientação inclui finalidade, capacidades, componentes e uma frase
explícita de escopo/limite, inclusive durante reparo de citações. Manifestos
fornecem só o cabeçalho quando dependências não foram solicitadas. Os testes
preservam perguntas específicas e pedidos explícitos de bibliotecas. As
citações estruturadas do Ollama evitam duplicatas exatas/rodapés soltos, mas
mantêm referências diferentes ou inválidas para a mesma validação da aplicação.
A remoção de um intervalo amplo redundante exige que ele pertença às fontes
inspecionadas da requisição e contenha a referência precisa já escrita.
Duplicação entre conteúdo normal e `final_answer` tem regressões de streaming,
igualdade com espaços finais, extensão de prefixo e preservação de conteúdo
diferente com uma referência não verificada.

A revisão direta reúne versão anterior, motivo e detalhes internos em um
controle. As regressões mantêm original durante geração/falha, promovem somente
correções validadas e completas, preservam `Alt+V`, clique e retomada, e não
recolhem mensagens públicas intermediárias ou de outra pergunta.

A avaliação PTY usa Nemotron local e uma fonte-isca na fixture de sensores,
exigindo fatos, citação válida, escopo explícito e ausência de referências
soltas ou descrições dos helpers como produto. A pergunta original também é
executada em uma cópia isolada do próprio Opcode, com configuração própria,
modo Perguntar e sandbox; fontes são comparadas antes/depois. Os critérios e
resultados, incluindo limites da avaliação, estão na
[evidência desta rodada](evidence/2026-10-31-overview-quality-validation.json).

O verificador de citações continua conferindo origem nativa, linhas entregues
e hash atual. Esses testes não estabelecem correção semântica geral, nem
garantem que todas as respostas de um modelo cumprirão as orientações.


## Fluxos, fontes e densidade da conversa — 31/10/2026

A suíte adicional `internal/evaluation/testdata/explanation_quality.json` cobre
um fluxo entre arquivos em português/inglês, uma declaração homônima e um documento
histórico conflitante. Os seis casos padrão e seus critérios são preservados.
O critério `response_cites` exige caminho e intervalo que contenha a linha-âncora
da implementação da fixture; referências fora dos limites não contam.
Esse critério mede cobertura de referências, não substitui a validação nativa
de leitura/hash e não certifica a interpretação semântica da resposta.

Execução explícita em workspaces descartáveis, somente leitura:

```sh
opcode evaluate --cases internal/evaluation/testdata/explanation_quality.json \
  --live --provider-config /caminho/config-isolada.json \
  --output /caminho/relatorio.json
```

`--live` realiza chamadas reais ao provedor. Os casos usam modo Perguntar, sem
`--allow-execution`; as permissões de escrita/execução continuam negadas.
Os testes determinísticos também verificam consultas por identificadores dentro
de frases, pistas de fluxo, orientação durante reparos, estados dos processos,
fontes indisponíveis e largura de leitura. Listas simples são exercitadas em
múltiplas larguras, mantendo parágrafos/código/tabelas e a cópia original.
O aceite PTY inclui redimensionamento de listas e o fluxo com Nemotron local.


Resultados e condições desta entrega, incluindo as tentativas de desenvolvimento
que revelaram falhas e os critérios preservados, estão na
[evidência de fluxos e fontes](evidence/2026-10-31-flow-and-source-validation.json).
O relatório separa testes determinísticos, aceite PTY e avaliação do modelo.
Nenhum desses resultados estabelece uma taxa geral de acerto ou superioridade
sobre outros aplicativos/modelos.


No candidato final, os quatro casos passaram com **32/32 critérios**, sem reparos
nesses casos; os critérios e prompts das fixtures permaneceram os mesmos entre
as tentativas. O aceite completo teve **12 cenários PTY aprovados**, incluindo o
Nemotron `nemotron-3.5-bolt:e4b` local e aprovações explícitas na interface.
A janela de 16384 é uma configuração isolada dos testes, não uma alteração do
limite anunciado pelo modelo ou da configuração pessoal. As 14 verificações
gerais também passaram; a evidência registra a sincronização final do teste de
estado visual e a primeira execução PTY que precisou ser repetida isoladamente.
