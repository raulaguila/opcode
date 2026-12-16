# Histórico de versões

## Em desenvolvimento — 2026-12-16

- Avaliação local e [pela API da NVIDIA](docs/nemotron-plugin.md) em perfis
  separados. O executor delegado limita o repasse da variável da NVIDIA ao
  endpoint HTTPS do perfil ativo.

- [Validação independente e autocorreção](docs/plugin-reliability.md#verificações-exclusivas-do-host)
  com critérios, exemplos, dicas do operador, histórico e até duas novas rodadas opcionais.
  A [avaliação com Nemotron](docs/nemotron-plugin.md) registra todas as tentativas.
- O executor v2 verifica alvos de escrita antes da edição nativa. Comandos
  delegados desativam a criação automática de bytecode Python.
- Permissões capturam a identidade do diretório no Windows durante o consentimento.
  A resposta do histórico evita cópias desnecessárias ao ocultar credenciais.
  A toolchain recomendada passou a Go 1.27.5 e a CI procura o patch mais recente.

- [Confiabilidade do plugin](docs/plugin-reliability.md) com exclusões no checkout,
  validação em cópias independentes, contrato v2, histórico e limites por comando.
- Diagnóstico, atualização e reversão do catálogo, retomada e limpeza offline.
  Avaliação reproduzível de 100 tarefas e métricas por rodada.
- Dependências HTTP e MCP atualizadas. Releases com inventários CycloneDX e atestação do GitHub.

- [Correções dos 12 achados da auditoria](docs/correcoes-auditoria.md). Nova
  evidência por rodada, feedback comum ao executor e ao revisor e validação
  de retestes, aplicação e publicação.
- [Histórico MCP](docs/migration.md) indexado e paginado com recuperação
  isolada, deduplicação persistente e leitura de relatórios sob demanda.
- Bases reutilizáveis durante a inspeção, redução das cópias no resumo,
  notificações assíncronas e correções de LSP, painel, backup e socket do plugin.
- Separação dos módulos de configuração, interface, observação de arquivos
  e ciclo de vida dos comandos. Testes de regressão e `make bench-summary`.

## Desenvolvimento — 2026-12-15

- [Plugin para Codex e Claude Code](docs/local-plugin.md) com catálogo local,
  sessões compartilhadas por ID, inclusão opcional de alterações locais e
  aplicação de revisão sem staging.
- [Painel, limites, modelos e administração do servidor](docs/operations.md),
  revisão adicional no Ollama, webhooks, monitoramento e backups.
- Correções de caminhos SQLite em Windows e verificação do isolamento no CI.
  Pacotes de servidor Linux e respectivos SHA256 no fluxo de release.
- [Instalador do servidor](docs/installation-server.md) com prévia, retomada,
  validação, Ollama local, Keycloak, PostgreSQL e HTTPS na porta 443.
  Configuração dos dois clientes OAuth e renovação automática do certificado.
- [Servidor MCP](docs/mcp-server.md) com 13 ferramentas para inspecionar,
  delegar, verificar e revisar tarefas assíncronas. Cada tarefa tem uma
  worktree Git, uma sessão e um contrato de aceitação.
- Stdio, HTTP local com token e HTTPS com OAuth externo para um operador.
  A publicação opcional exige aprovações separadas para commit e push.
- [Configuração de clientes](docs/mcp-clients.md), exemplos de implantação
  nativa e Docker e teste offline de duas rodadas no CI.

## Desenvolvimento — 2026-12-14

- O app aplica aprovações pelo ID correto, aceita instruções na fila no mesmo
  modo e preserva o rascunho durante o envio e a troca de conversa.
- A atualização do histórico deixou de bloquear novos envios e de repetir
  respostas provisórias substituídas em conversas longas.
- Checkpoints Git verificam os arquivos e isolam mudanças preparadas pelo usuário.
- `continue` e `--resume` voltam à última conversa elegível, inclusive em
  projetos antigos sem marcador de sessão.
- A CLI informa erros de inicialização em JSON e verifica o custo final da
  sessão antes de decidir o código de saída.
- O schema de configuração documenta `checkpoints`, `autoChecks`, `maxCost`,
  `embeddingModel`, `modelTitles` e `ownModel`. Um teste confere a geração.
- O CI cobre a interface atual, testes JavaScript e fluxos de CLI e app com
  provedor local simulado. Os [guias](docs/README.md) distinguem uso atual
  dos registros históricos.

## Desenvolvimento — 2026-11-03

- Sem provedor utilizável, a interface abre em **Nova conexão** em vez de sair com
  erro na partida, inclusive quando o agente aponta para um modelo `local.*` sem
  URL. `opcode -p` continua recusando e diz o que configurar.
- Conexões: saíram os botões sem clique e a linha "+ Nova conexão"; `M` (modelos)
  e `A` (ligar/desligar) entraram na legenda, que agora quebra linha quando não
  cabe, sem esconder teclas.
- Formulário de conexão: o cursor dos presets começa no fim do texto, o que
  impedia apagar parte do nome, e o traço do campo acompanha o cursor real.
- Segurança: `.opcode.json` de um repositório não redefine mais `providers`,
  `providerProfiles`, `data`, `lsp`, `mcpServers` nem `shell`; esses campos valem
  só na configuração global e o log avisa quando foram ignorados. Salvar provedor
  ou integração nunca grava no arquivo do projeto. **Quem usava LSP ou MCP por
  projeto precisa movê-los para a configuração global.**
- `SensitivePath` cobre `.netrc`, `.git-credentials`, `.pgpass`, `id_ecdsa`,
  `id_dsa`, `*.p12`, `*.pfx` e a pasta `.docker`.
- `web_fetch` e afins usam o proxy do ambiente, sem abrir mão de recusar destinos
  privados ou de metadados; `100.64.0.0/10` conta como rede privada.
- Projeto aberto por link simbólico não pede aprovação a cada escrita.
- Escrita de arquivo mantém o original no lugar até a troca, com link físico, e o
  desfazer restaura em um passo. Histórico de arquivos desempata versões criadas
  no mesmo segundo: antes a leitura podia devolver a versão mais antiga.
- `/auditoria`: cancelar não apaga o cache e ele é salvo a cada 50 respostas;
  achado só do modelo fica em média mesmo depois da revisão; saiu a prova por
  teste escrito pelo modelo, que não distinguia bug real de teste ruim.
- Ollama: `final_answer` escrito como texto não aparece mais na resposta, e uma
  resposta final diferente do texto já enviado não se repete nem cola nele.
- `.config` de um projeto, ou projeto dentro de `~/.config`, deixa de ser
  mascarado; o `~/.config` da pasta pessoal continua protegido.
- `maskCache` tem limite, `docs/tools.md` traz o limite real de inspeção e
  `GrantPersistent` e `Subscriber` têm a grafia corrigida.
- Sandbox: numa máquina que recusa o Bubblewrap, a busca e a listagem continuam
  dentro do processo, com as mesmas regras de caminho, e cada comando recusado
  explica a causa e a correção, também em `opcode doctor`. O teste roda ao abrir:
  a interface avisa, o modelo planeja sem comandos e diz que nada foi executado,
  a auditoria informa o que não rodou e `/sandbox` testa de novo sem reiniciar.
- `/auditoria` também usa analisadores instalados, três passadas por tipo de
  defeito, chamadores e definições na revisão,
  modelo de revisão próprio (`agents.review`), cache por conteúdo, relatório
  agrupado em `.opcode/audit/` e achados dispensados. `scripts/audit-bench` mede
  tudo com bugs plantados.
- Sandbox: `security.registries` configura mirrors num lugar só, `opcode doctor`
  testa os domínios permitidos e pastas `bin` do `PATH` entram somente leitura.
- `/auditoria` (ou `/audit`, também na paleta e em `-p /auditoria`) revisa todo
  o projeto: o programa entrega ao modelo um arquivo por vez, sem ferramentas e
  sem raciocínio, com verificações configuradas antes. Achado só entra se o
  trecho citado estiver na linha indicada; cada achado de severidade alta volta
  ao modelo, com raciocínio, para ser confirmado ou recusado; o relatório diz o
  que ficou de fora. Testes e código gerado não entram. Modelo pequeno não pula arquivos.
- Sandbox: gerenciadores de pacotes baixam dependências sem liberar a rede, por
  um proxy do Opcode com lista de domínios (`security.allowedDomains`), que usa
  o proxy corporativo e a CA da máquina.
- Sandbox: comandos Go usam os módulos já baixados na máquina, sem rede e sem
  proxy; o cache do host entra somente para leitura.
- Interface clássica removida (`--ui classico`, `internal/tui`): `opcode` abre
  a interface atual. `internal/ui/{theme,styles,dialog,layout,util}` guardam o
  que ainda era compartilhado.
- Pedidos não são mais lidos por palavras-chave: a guarda de citações, o
  reparo com `answer_with_sources` e a exigência de alteração inferida do texto
  saíram. Ferramentas de escrita ficam sempre disponíveis em Executar; só um
  contrato `change` exige alteração. Citar segue como orientação do prompt.
- Trocar de conversa não apaga mais a aprovação pendente de outra, e o app não
  nega o pedido em espera ao reenviar a mesma política. SQLite espera 10 s por
  outro processo em vez de falhar. `.opcode/command-cache` é esvaziado ao abrir
  acima de 4 GiB e aparece em `opcode doctor`. A seleção não congela mais a
  conversa. O catálogo de conversas esquece a mais antiga sem rascunho ao passar
  de 500, em vez de falhar.
- `-c` com caminho relativo não nega mais edições no próprio projeto, e uma
  operação recusada em `-p` encerra com código 2 e aviso, não 0 e silêncio.
- Saída de comandos compacta, sempre ligada: cores, progresso, repetições e
  linhas de sucesso de `go`, `cargo`, `pytest`, `npm`, `pip`, `git`, `docker`,
  `make`, `apt` e `ls -l` ficam fora do contexto; `go test` resume em contagem
  de pacotes, `git status`, `git log` e `git diff` ficam curtos, `grep` e linters
  agrupam por arquivo, `find` agrupa por pasta, JSON perde a indentação, tabelas
  perdem o preenchimento e logs juntam linhas iguais;
  erros ficam, e a saída completa é guardada em artefato.
- `finish_task` não trava mais em projetos com binários grandes ou cache de
  comandos: arquivos acima de 16 MiB entram na verificação por tamanho e data,
  e `.opcode/command-cache` fica fora. Quando a verificação falha de fato, o
  modelo é orientado a concluir como parcial em vez de repetir a chamada.
- Leitura automática removida: antes da primeira resposta só são lidos arquivos
  citados por nome ou com `@`; o resto o modelo busca sozinho. A busca ignora
  palavras comuns (`com`, `entao`, `codigo`), com ou sem acento, e `modelo`
  procura `model` e `provider`.
- Chat: `$\rightarrow$` e símbolos simples aparecem como `→`; respostas ficam
  no fundo da aplicação em todas as linhas, definido em um só lugar
  (`theme.Ground`).
- Título no topo abre as conversas; Ctrl+L limpa as que não estão abertas,
  arquivadas ou em execução, pedindo confirmação.
- `--resume` abre a última conversa da interface nova; se ela foi apagada ou
  arquivada, abre a mais recente que restou.
- `finish_task`: fecha a única etapa em andamento ao concluir, e o erro de etapas
  abertas agora nomeia quais são e o próximo passo.
- Tarefa parcial ou bloqueada agora aparece acima do campo de mensagem, com o
  resumo.
- Plano: check não configurado não recusa mais o plano inteiro; plano aparece ao
  abrir ou retomar conversa e logo após cada ferramenta, sem esperar o relógio.
- Plano: aparece aberto por padrão, com seta para recolher no canto superior
  direito; plano longo mostra só as etapas em torno da atual, e plano concluído
  vira uma faixa que a seta reabre.
- Aprovação: três níveis com fronteira no sandbox. **Pedir aprovação** libera
  edições do projeto e comandos no sandbox e pede internet e arquivos fora do
  projeto; **Aprovar por mim** também restaura dependências declaradas; **Acesso
  total** tira sandbox e pedidos, exige segundo Enter, vale só na conversa e só
  no terminal. Sem sandbox, todo comando volta a pedir. `--approval` agora
  aceita `sandbox` e `auto`; `project-edits` saiu para não ampliar scripts.
- Plano: passos atrás do atual ficam concluídos e passos terminados não somem
  quando o modelo reescreve o plano; um plano reenviado sem mudança não conta
  como progresso e pede a próxima ação.
- Sandbox: `awk`, `which` e outros comandos de `/etc/alternatives` funcionam;
  `HOME` é uma pasta vazia e temporária; pacotes `credentials` de módulos
  compilam; `go test` dentro da sandbox passa neste projeto.
- Executar já traz `edit`, evitando edições por `sed`.
- `runtime.toolBudget` padrão sobe de 96 mil para 384 mil bytes; o card
  **Parado** explica esse limite.

- Automação: `-p` aceita o pedido pela entrada padrão; `-f json` traz
  `outcome`, `session_id`, `files_changed` e `checks`; saída 2 para tarefa
  parcial ou bloqueada, 3 para limite de custo e 130 para cancelada. Sem
  terminal e sem `-p`, uma mensagem diz como usar.
- Automação: `--approval project-edits` edita o projeto sem perguntar e segue
  recusando comandos; `--max-cost` cancela a execução ao passar do custo.
- `--debug` grava `debug.log` (0600) na pasta de dados e mostra o caminho.
- Terminal e app: **Contexto** (`/context`) e **Compactar conversa**
  (`/compact`); o card **Parado** indica `/compact` quando a conversa não cabe.
- Terminal: **Verificações** (`/checks`), **Fila** (`/queue`, editar ou remover
  mensagens enviadas durante a execução) e **Skills** (`/skills`, `/skill NOME`).
- Provedores: novas tentativas aparecem no rodapé com o motivo e a contagem;
  conexão recusada é tentada de novo duas vezes; esperas ganham variação para
  execuções paralelas não baterem juntas.
- Memória: o log em memória guarda só as linhas recentes; o app não guarda em
  cache cada pedaço de resposta em streaming.
- Avaliações: oito casos novos (plano sem editar, pergunta sem editar, pedido
  em inglês, renomear em vários arquivos, busca, check que falha, corrigir e
  verificar, escrita fora do projeto).

- **Duas interfaces, a mesma proposta visual.** `opcode` abre a nova interface
  de terminal; `opcode app` abre o app numa janela própria. As duas
  compartilham agente, conversas e configuração. A interface anterior fica por
  um tempo em `opcode --ui classico`. Guia em [Terminal e app](docs/interfaces.md).
- App: janela nativa com Wails quando compilado com `-tags desktop`
  (`make build-desktop`, `sh ./install --desktop`); sem a tag, abre a janela de
  um navegador. Releases trazem também `opcode-desktop-*` para Linux, macOS e
  Windows.
- App: tema claro, escuro ou do sistema; `@` para citar arquivos; contexto e
  raciocínio ajustáveis nos detalhes do modelo; setas em todas as janelas, com
  menu e seção em dois níveis nas configurações; JetBrains Mono embutida.
- Perguntas do agente podem trazer uma nota curta por opção; a resposta própria
  é a última opção numerada; `Esc` guarda a pergunta para depois.
- Conexões: uma variável de chave não definida não impede mais o início; a
  conexão aparece como **chave ausente** e pode ser editada ou desativada.
- Conversas mostram estado (em execução, plano pendente, falha), modo, modelo e
  progresso do plano; passos de edição mostram `+N −M`; respostas citam a
  primeira fonte; o rodapé mostra a etapa em curso e a velocidade.
- Na primeira execução sem modelo, as duas interfaces novas abrem em **Nova
  conexão**.
- Terminal ganha o que o app já tinha: `@` para citar arquivos; `C` e `R`
  ajustam contexto e raciocínio nos detalhes do modelo, que mostram também
  carregado e velocidade; `Esc` guarda a pergunta para depois; `T` mostra o
  diff inteiro na aprovação, com o campo de mensagem em cinza guardando o
  rascunho; configurações em dois níveis com as setas; `→` nas ações de
  Conversas; card **Parado** com a causa em uma frase; paleta com Recentes e
  comandos novos; largura de leitura e mostrar processo aplicados.
- Agente: o prompt traz o resumo do README, para responder sobre um arquivo
  sabendo o que é o projeto. Um arquivo citado com `@` é lido antes da primeira
  etapa do modelo, com os arquivos Go que importam o seu pacote. Modelos de até
  8B (pelo tamanho no nome, como `qwen3:4b`) recebem as regras em versão curta,
  com cerca de metade do tamanho. As ferramentas de uma resposta ficam estáveis:
  uma nova entra no fim da lista e só janelas pequenas devolvem as alugadas.
  O log registra como cada pedido foi lido e quando o modelo buscou sozinho o
  que nada preparou.
- Busca semântica opcional em Configurações › Trabalho: o nome de um modelo de
  embeddings do Ollama local liga a busca híbrida; vazio desliga. Só vale na
  configuração global.
- Respostas mostram os arquivos lidos no turno (`lido: main.go, cmd/root.go`),
  no lugar da primeira citação. `Ctrl+A` no seletor de modelos, nas duas
  interfaces, escolhe o modelo de tarefas, títulos ou resumos.
- Integrações mostram os servidores de linguagem instalados que servem ao
  projeto (pelo `go.mod`, `pyproject.toml`, `Cargo.toml`…); `Enter` ou
  **Ativar** liga um com o comando do preset. Terminal e app.
- **Alterações** (`/changes`) lista as interações que editaram arquivos, com o
  diff ao lado; `Enter` desfaz uma aplicada ou refaz uma desfeita. `/undo` e
  `/redo` agem na última. Cada arquivo passa pelo card de aprovação, e um
  arquivo mudado depois é recusado. Comandos executados não são desfeitos.
  Terminal e app.
- Sair pelo `Ctrl+C` ou pelo comando **Sair** pede confirmação no terminal.
- Enquanto o modelo pensa, o raciocínio aparece ao vivo (últimas linhas) no terminal e no app; ao responder, fica só a resposta.
- Terminal: uma linha de respiro entre a legenda do campo de mensagem e o rodapé; nas Configurações, cada preferência é separada por um traço e a lista rola quando não cabe.
- Terminal mais fiel ao protótipo: o modo vai para o rodapé durante aprovação e pergunta; etapa em andamento conta os segundos; plano marca a etapa atual com "agora"; pergunta em lote mostra "→ próxima pergunta"; detalhes do modelo avisam quando a janela é pequena; conexões desativadas ocupam uma linha; rótulos do formulário de conexão alinhados à direita, sem cortar "Connection active".
- Nova linha: o rodapé do campo mostra `Shift+Enter` quando o terminal distingue a tecla (kitty, Ghostty, WezTerm, foot); nos outros continua `Alt+Enter`, e as duas funcionam onde podem. O app passa a indicar `Shift+Enter`.
- `ls` de uma árvore maior que uma página mostra as subpastas com a contagem
  de arquivos e depois os arquivos da pasta, em vez dos 60 primeiros caminhos
  em ordem alfabética; `recursive: true` mantém a lista plana.
- `↑` na primeira linha do campo traz a mensagem enviada anterior, como num
  shell; `↓` na última volta, até o rascunho. Terminal e app.

## Em desenvolvimento — 2026-11-01

- Novo visual da TUI: molduras arredondadas com título, posição e teclas na
  borda; barra superior com caminho, branch e conversa; entrada com a cor do
  modo e as teclas na borda; cartão de erro com as ações de recuperação.
- Paleta agrupada com descrições e atalhos; seletor de modelos com ícone de
  busca, etiqueta Nuvem e detalhes ao lado; conversas com prévia ao lado;
  configurações com seções, cartões de conexão e campos em uma linha.
- Perguntas e aprovações numeradas (1–9 e 1/2/3); a aprovação aparece logo
  acima da entrada; o plano mostra o progresso na borda.

- Linha do tempo mais limpa: cada processo usa `✓`/`✗`/`■`/`●`, junta chamadas
  repetidas (`edit store.go ×3`) e guarda o raciocínio das chamadas dentro dele.
  O agente para quando a mesma chamada falha três vezes do mesmo jeito.
- `Shift+Tab` alterna o modo; mensagens suas usam barra grossa; a legenda de
  seleção aparece só na primeira resposta.
- Rodapé usa blocos (`██░░░`) no contexto e cede o espaço das métricas a avisos;
  durante a geração, a taxa tem prioridade sobre a fração de tokens.
- Paleta mostra o atalho de cada comando; ajuda usa `Ctrl+L` como o resto da
  interface; plano vazio não ocupa a tela; nova conversa e estados finais
  respeitam o idioma; formulário de provedor destaca rótulos e não acusa
  "alterações não salvas" em uma conexão nova.

- Correções da auditoria: edições pedidas por servidores LSP
  (`workspace/applyEdit`) são recusadas; o servidor local libera vagas de
  sessões ociosas e não trava outras sessões durante um envio; o sandbox
  reutiliza as máscaras de credenciais enquanto nenhum diretório muda; a saída
  parcial do bash é indicada como tal; `write` cria arquivos vazios; o consentimento
  de edição funciona com projetos atrás de symlinks; logs de depuração são privados.
- MCP passa a ter pacote próprio (`internal/llm/mcp`), código morto foi removido e
  o limite do `gocognit` subiu para 30 para evitar divisões mecânicas.

- Recuperação usa os mesmos comandos no desenho e nos cliques; Revisar tarefa
  abre a tarefa, espaços não executam ações e rótulos compactos evitam cortes.
- Aprovação explica o efeito somente leitura em Ask/Plan, é pesquisável por
  `/approval` e deixa de repetir confirmações rotineiras em Executar.
- Paleta informa posição e continuidade; modelo fica legível no rodapé compacto
  ocioso e cada linha do catálogo informa o contexto disponível, sem nova consulta.

- Rodapé separa modo e aprovação em dois controles. A política selecionada,
  inclusive o padrão, permanece visível; cada clique destaca a seleção
  correspondente no mesmo menu. Rótulos compactos preservam o espaço da geração.

- Seletor de modo inclui políticas de aprovação: solicitar (padrão) ou permitir
  criação/edição nativa dentro do projeto, somente nesta sessão. Comandos, rede,
  exclusões, movimentações e caminhos externos/sensíveis continuam protegidos.
  Ask/Plan, validação das citações e isolamento permanecem preservados.

- Raciocínio fornecido pelo modelo aparece durante a geração em bloco próprio,
  recolhendo ao começar o texto público da resposta. Expansão manual e leitura
  preservam o bloco; conteúdo e cópia da resposta final continuam separados.

- Conexões mostram atalhos de salvar, catálogo e opções avançadas com cliques
  alinhados. Falhas de catálogo distinguem autenticação, TLS, rede, tempo e
  formato, com diagnóstico sanitizado em `/error`, separado da recuperação.
- Pergunta vazia oferece orientação no painel e limpa o aviso ao corrigir a
  resposta; rascunhos, seleção e validação de tamanho continuam preservados.
- Rodapé compacto usa estados curtos completos, preservando tempo e tok/s;
  preenchimento integral da barra de contexto ocorre apenas em 100%.
- Plano informa etapas concluídas e conteúdo oculto acima/abaixo. O catálogo
  distingue total, modelos de conversa e resultados de busca.

## Em desenvolvimento — 2026-10-31

- Rodapé apresenta barra e percentual de uso da janela efetiva, mantendo estimativas
  identificadas e estado desconhecido explícito. Durante a geração, etapa, tempo
  e tok/s são compactados para terminais estreitos; perguntas e avisos preservam
  prioridade. Sem novas consultas, dependências ou mudanças nas validações.

- OpenAI/compatíveis enviam texto simples sem blocos multimodais desnecessários,
  exibem recusas do provedor e validam objetos JSON antes de encaminhar ferramentas.
  Chat Completions e Responses distinguem limite de saída e filtragem de conteúdo,
  preservando texto parcial e sem repetir gerações ou alterar os protocolos.

- Chamadas Ollama interrompidas por limite de saída são rejeitadas com diagnóstico
  próprio e acesso às configurações, sem repetição automática ou redução do contexto.
- A busca usa o híbrido existente por padrão quando embeddings locais já estão
  explicitamente configurados; a opção lexical evita essas requisições.

- Pedidos de revisão preparam implementações e testes relacionados em consultas
  limitadas, favorecendo corpos executáveis e preservando identificadores.
  O prompt pede conferir proteções existentes e separar achados de hipóteses.
- Plano usa a superfície, borda e divisória das perguntas, com progresso e etapa
  ativa destacados; a identidade da sessão continua nos detalhes de `/task`.

- Padrões das avaliações aceitam prosa, setas LaTeX e parágrafos de cabeçalhos,
  preservando rejeição de inversões, negações e contradições explícitas. O motor
  de avaliação, o agente e a validação de citações permanecem inalterados.

- Preparação de fluxos tenta até três pistas distintas quando a primeira não
  entrega uma nova fonte, mantendo o limite de leituras e orçamento existentes.
- Prévia de fontes atualiza o mesmo intervalo com Ctrl+R; formatos de referências
  acompanham o validador e o estado registrado pertence ao ID da resposta.
- Avaliações de explicação detectam pares entrada/retorno invertidos, mantendo
  os critérios de citações e sem chamadas adicionais ao modelo na conversa.
- Processos concluídos com sucesso ficam em segundo plano; opções longas de
  perguntas mostram início/final e identificam o atalho F2 para detalhes.

- Investigação de fluxos usa pistas da tarefa e orienta leitura de implementações,
  relações e resultados, preservando limites, recibos e validação de citações.
- Busca favorece identificadores dentro de perguntas naturais; avaliações
  adicionais cobrem fluxos distribuídos, homônimos e documentação conflitante.
- Listas simples permanecem compactas mesmo após quebra visual ou resize.
- Processos e fontes apresentam resultados mais claros; ações da resposta expõem
  a largura de leitura existente e o raciocínio tem rótulo explícito.

- Visões gerais usam chamadas do ponto de entrada como pistas e ranking próprio
  do índice para priorizar símbolos/caminhos, reduzindo resultados que só repetem
  uma consulta no corpo do código. Leituras adicionais continuam limitadas.
- Respostas gerais priorizam finalidade, funcionalidades e limites da inspeção,
  com referências junto às afirmações. O Ollama evita rodapés de fontes repetidas.
- Correções diretas reúnem versão anterior, motivo e detalhes internos em um
  controle de revisão, preservando avisos de falha e mensagens públicas.

- Criação, edição e patch verificam os conteúdos instalados e registram recibos
  dos arquivos afetados, separados dos recibos de testes. A conclusão de uma
  escrita simples não depende do limite global do workspace.
- Alterações externas nos arquivos gravados impedem a confirmação; comandos,
  hooks, integrações opacas e testes mantêm a verificação ampla. Testes
  indisponíveis resultam em estado parcial, sem apagar a confirmação da escrita.

## Em desenvolvimento — 2026-10-30

- Corrigido o vazamento do fundo padrão do terminal após negrito/código inline;
  prosa e blocos de código preservam seus fundos distintos.
- Conversão de cores usa um único buffer e preserva grupos RGB completos;
  parser Markdown compartilha tabelas imutáveis, mantendo árvores por chamada.
- Raciocínio da resposta fica em Detalhes antes da mensagem correspondente,
  sem criar um processo final duplicado. Blocos de código têm superfície própria.
- Perguntas amplas recebem uma busca limitada na implementação além dos arquivos
  básicos; prompt distingue documentação e comportamento confirmado no código.
- Legendas de navegação usam estilo secundário com contraste; modelo em uso é
  identificado somente na sua linha, separado da posição na lista.
- Prosa usa a largura interna exata, mantém percentuais decimais na mesma
  palavra e apresenta ênfase incompleta de streaming provisoriamente.
- Rodapé distingue espera, geração, validação e conclusão; histórico interno
  informa finalização. Perguntas respondidas ficam compactas e legíveis.
- Seletor distingue embeddings informados, hospedagem e limites de contexto;
  paleta e conexões têm ações consistentes e cliques alinhados ao desenho.
- Fontes citadas são agrupadas por arquivo, preservando intervalos e cópia
  integral; a prévia continua protegida pelas permissões normais.
- UTF-8 fragmentado é preservado no painel de terminal e nos simuladores PTY.
- Interface migrada para Bubble Tea/Bubbles/Lip Gloss/Glamour v2, com eventos
  nativos de teclado, mouse e colagem e compatibilidade dos temas existentes.
- Menus e formulários alinhados ao painel de pergunta: bordas retas, seleção
  discreta e divisórias nos controles, preservando cores de avisos/permissões.
- Seleção preservada em `NO_COLOR` e resets compactos do Markdown tratados
  corretamente, mantendo o peso normal dos parágrafos após títulos e ênfases.
- Dependências de runtime e testes atualizadas; FTS5 registrado por conexão
  dos índices de código/memória e conversão HTML migrada para a API v2.
- Lip Gloss fixado em commit oficial que reduz alocações de escrita. Motivo,
  hash e procedimento para trocar por release em [Dependências](docs/dependencies.md).

## 0.2.0 — 2026-10-28

- Configuração em `~/.opcode/config.json` e `.opcode/config.json`, com template
  inicial privado, compatibilidade com caminhos antigos, schema versionado,
  validação offline, exportação redigida e migração com backup protegido.
- Primeiro uso guiado, catálogo e seleção de modelos, presets, testes opcionais,
  preferências pesquisáveis, atalhos, idioma e recuperação contextual de erros.
- Contratos de tarefa definidos pelo usuário: explicar, planejar, alterar e
  verificar, preservando modos, permissões e recibos da revisão atual.
- Planos locais com argumentos simples e validação estrita, instruções de edição
  claras e trabalho parcial quando não existem checks configurados.
- Contexto adaptável após erros reais de contexto/memória e consulta da alocação
  observada do Ollama sem geração nem download.
- Índice de código incremental, exploração limitada, formatação protegida,
  painel Git/worktrees, revisão adaptável e ações sobre respostas.
- OAuth MCP com PKCE, servidor loopback autenticado e cliente de reconexão.
- Aprovações vinculadas aos argumentos exatos e testes de concorrência,
  persistência, sandbox, configuração, UI e protocolo.
- Builds Linux/macOS amd64/arm64, arquivos locais determinísticos e SHA256.

Validação: testes Go com race detector, vet, build e avaliações reais opt-in.
As seis fixtures com `llama3.1:8b` passaram em duas execuções consecutivas; a
fixture de edição confirma a correção do arquivo e permanece parcial por não
possuir checks. Esses resultados não são uma taxa geral de qualidade do modelo.
Detalhes e evidências em [Validação](docs/validation.md).
