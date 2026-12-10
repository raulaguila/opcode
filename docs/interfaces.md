# Terminal e app

O opcode é um comando que recebe um pedido e devolve o resultado; a interface
visual é o app. Os dois usam o mesmo agente, as mesmas conversas, as mesmas
permissões e a mesma configuração: uma conversa começada no app continua com
`opcode continue ID "pedido"`, e vice-versa.

```sh
opcode "pedido"   # no terminal, em scripts, CI ou chamado por outro agente
opcode app        # numa janela própria: conexões, modelos e conversas
```

No terminal, cada passo aparece numa linha em stderr, e aprovações e perguntas
são respondidas ali mesmo quando há uma pessoa nele (`[s/N]`, escolhas
numeradas ou texto livre). O resultado sai em stdout, como texto ou, com
`-f json`, como relatório versionado; veja [Automação](../README.md#automação).

O app segue a proposta visual dos protótipos: um cabeçalho com `◆ opcode`,
pasta, branch, conversa, modelo, contexto e o modo num selo colorido
(Perguntar azul, Planejar âmbar, Executar laranja); a sua mensagem com `›`
violeta, os passos das ferramentas recuados e agrupados por resultado
(`✓ editou store.go +14 −1`, `● go test ./... executando · 12s`); o campo de
mensagem com a borda na cor do modo e as teclas logo abaixo; e um rodapé com a
política de aprovação, a atividade e a fila. Com 1000 px ou mais, um painel à
direita (440 px a partir de 1200 px) reúne o plano com o objetivo, alterações,
verificações (com a duração de cada uma), fila e processos. Os diálogos têm
título no topo e teclas no rodapé; o seletor de modelos lista os provedores à
esquerda.
Perguntas e aprovações ficam acima do campo de mensagem.

Os protótipos estão em [docs/prototipos](prototipos/README.md).

## Primeiro uso

Sem modelo configurado, `opcode app` abre em **Nova conexão**: escolha um ponto
de partida (Ollama, LM Studio, OpenAI, Anthropic, Gemini, OpenRouter ou
compatível com OpenAI), revise, teste o catálogo com `Ctrl+T` e salve com
`Ctrl+S`. Depois escolha o modelo com `Ctrl+O`. O comando `opcode` usa o que
for salvo ali.

## Telas

- **Conversa**: passos agrupados (`✓ view store.go · main.go`,
  `✗ edit store.go ×3 · 3 falhas`, `edit main.go · +12 −0`), o card
  **Parado** com Retomar, Detalhes e Trocar modelo quando uma execução falha, e
  a faixa do plano acima do campo de mensagem.
- **Aprovação**: arquivo e `+N −M` no topo, prévia do diff com números de linha
  e três escolhas: permitir uma vez, permitir este escopo na sessão ou recusar.
  As teclas `1`, `2` e `3` (ou `a`, `s`, `d`) só respondem com o campo de
  mensagem vazio, e `Enter` nunca aprova: um card que chega enquanto você
  digita não leva a próxima tecla como consentimento.
- **Pergunta do agente**: opções numeradas, com uma nota curta ao lado quando o
  agente a envia; a última opção é a sua própria resposta, escrita na linha.
- **Plano**: barra de progresso, etapas com `✓ ● ○` e o resultado esperado.
- **Painel de trabalho** (terminal com 120 colunas ou mais): coluna à direita
  da conversa com Plano, Alterações (arquivos editados nesta conversa com
  `+N −M`), Verificações, Fila e Processos em execução. Aparece quando há algo
  a mostrar; em telas mais estreitas o plano continua acima do campo de
  mensagem.
- **Comandos** (`Ctrl+K`): busca, grupos e o atalho de cada comando.
- **Escolher modelo** (`Ctrl+O`): abas por conexão, grupos Locais e Nuvem;
  `Ctrl+D` abre os detalhes (contexto, saída, onde o modelo está carregado,
  velocidade da última resposta).
- **Conversas** (`Ctrl+S`): por dia, com estado (`● ✓ ◐ ■ ○`) e prévia;
  renomear, exportar em Markdown e arquivar.
- **Alterações** (`/changes`): as interações que editaram arquivos, a mais
  recente primeiro, com o diff que `Enter` aplicaria. `Enter` desfaz uma
  interação aplicada ou refaz uma desfeita; `/undo` e `/redo` agem direto na
  última. Cada arquivo pede aprovação no card de sempre; se o arquivo mudou
  depois da interação, nada é escrito. Comandos (`bash`), serviços externos e
  edições suas fora do opcode não são desfeitos: o git continua sendo a rede de
  segurança.
- **Contexto** (`/context`) e **Compactar conversa** (`/compact`): quanto da
  janela do modelo o próximo pedido ocupa; compactar resume saídas antigas de
  ferramentas sem chamar o modelo. O card **Parado** aponta para `/compact`
  quando a conversa não cabe mais.
- **Verificações** (`/checks`), **Fila** (`/queue`) e **Skills** (`/skills`) no
  terminal: recibos de checks da tarefa; mensagens enviadas durante a execução,
  com `Enter` para editar e `Delete` para remover; e as skills configuradas,
  com `Enter` iniciando `/skill NOME` no campo.
- **Configurações**: menu lateral com Conexões, Interface, Trabalho, Aprovação,
  Atalhos, Integrações e Avançado. Conexões aparecem como cards com estado
  (em uso, chave ausente, desativada), endereço, autenticação e o resultado do
  último teste.

## Teclas

| Tecla | App |
|---|---|
| `Enter` | envia |
| `Alt+Enter`, `Shift+Enter` | nova linha |
| `Shift+Tab` | alterna o modo |
| `↑` `↓` no campo | mensagens que você enviou nesta conversa; depois da mais recente, volta o rascunho |
| `Ctrl+A` no seletor de modelos | modelo de tarefas, títulos ou resumos |
| `Ctrl+K`, `/` com o campo vazio | comandos |
| `Ctrl+O` | escolher modelo |
| `Ctrl+S` | conversas |
| `Ctrl+N` | nova conversa |
| `Esc` | cancela a execução |
| `1` `2` `3` | responde a aprovação |
| `T` | mostra o diff inteiro na aprovação |
| `@` | lista os arquivos do projeto para citar |
| `C` `R` nos detalhes do modelo em uso | seletores |
| `PgUp` `PgDn` / `Alt+↑↓` | rolam a conversa |
| `Ctrl+R` `Ctrl+E` no card Parado | botões do card |

Nas janelas, `↑↓` andam pelos itens e `Enter` escolhe. Em Configurações, `↑↓`
escolhem a seção, `→` entra nela e `←` volta ao menu; dentro, `→` ou `Espaço`
mudam o valor. Em Conversas, `→` vai da lista para as ações e `←` volta. No
app, botões lado a lado aceitam `←→` e `Enter`.

Na pergunta do agente, os números marcam, `Espaço` alterna numa pergunta de
várias respostas e `Enter` responde. `Esc` guarda a pergunta para depois: o
agente continua esperando e o rodapé mostra *aguardando sua resposta*, que `Enter`
com o campo vazio reabre.

No terminal, a pergunta e a resposta enviada continuam na transcrição, também
ao reabrir a conversa. Para copiar texto, arraste o mouse no chat e pressione
`Ctrl+C`; `Esc` limpa a seleção. Enquanto houver seleção, a transcrição fica
estável para copiar; o agente continua trabalhando. A cópia usa o clipboard
local ou OSC 52 via SSH, conforme o suporte do terminal, com limite de 64 KiB.

Os comandos `bash` e `process_start` mostram o texto completo, com quebra de
linha, estado e código de saída quando disponível. Durante a execução, as
últimas seis linhas da saída aparecem no chat, atualizadas a cada segundo.
`Ctrl+P` abre a saída capturada: `←→` troca de comando, `↑↓` e `PgUp/PgDn`
rolam, `C` copia o comando preservando espaços e quebras de linha, `O` copia
a saída e `Ctrl+X` interrompe o processo selecionado, se ainda estiver ativo.
`Esc` fecha o painel. O limite de captura existente continua valendo; o painel
avisa quando a saída está parcial. Execuções de checks também aparecem enquanto
estiverem disponíveis no gerenciador de processos. Comandos `bash` e suas saídas
persistidas podem ser consultados ao reabrir a conversa.

Nas duas:

- **@ arquivos**: digite `@` e parte do nome; a lista respeita o `.gitignore`.
- **Contexto e Raciocínio** nos detalhes do modelo em uso. Contexto é salvo com
  o modelo (ou *automático*); Raciocínio aparece quando o provedor aceita o
  ajuste. Com Ollama, os detalhes mostram se o modelo está carregado e onde.
- **Largura de leitura** limita a largura das mensagens e **Mostrar processo**
  lista cada ferramenta numa linha.

## Só no app

- **Tema** claro, escuro (o da proposta) ou o do sistema, em Configurações ›
  Interface. A escolha fica só no navegador desta janela.

## Janela nativa ou do navegador

O binário comum não depende de bibliotecas gráficas, para rodar também em
servidores. Nele, `opcode app` abre uma janela de app do Chrome, Chromium, Edge
ou Brave, com um perfil próprio, ou o navegador padrão.

Compilado com a tag `desktop`, o app abre numa janela nativa (Wails) que usa a
web view do sistema:

```sh
make build-desktop            # Linux; precisa de libgtk-3-dev e libwebkit2gtk-4.1-dev
make app                      # compila e abre
sh ./install --desktop        # instala com a janela nativa
```

No macOS e no Windows use `DESKTOP_TAGS=desktop,production`. As releases trazem
os dois tipos de arquivo: `opcode-<versão>-…` (comum) e `opcode-desktop-<versão>-…`
(com a janela nativa).

## Segurança do app

A janela e o processo do opcode conversam por HTTP local, e só eles:

- o processo escuta em `127.0.0.1`, numa porta escolhida ao abrir;
- cada abertura gera uma chave nova; a janela a recebe no fragmento do endereço
  (que o navegador nunca envia) e a manda num cabeçalho em cada pedido;
- pedidos com outro `Host` (proteção contra DNS rebinding) ou de outra origem
  são recusados;
- a página não carrega nada da rede: as fontes vêm embutidas e a política de
  conteúdo só admite os próprios arquivos;
- respostas do modelo são renderizadas em Markdown sem HTML cru;
- chaves de API nunca saem do processo: as telas só sabem como cada chave está
  guardada; uma chave deixada em branco no formulário mantém a já guardada;
- mudanças de configuração esperam a tarefa em andamento terminar.

## Onde está no código

- `internal/app/console.go`: o progresso, as aprovações e as perguntas do
  comando no terminal.
- `internal/desktop`: o servidor local do app e a página (`web/`), embutida no
  binário.
- `cmd/app.go`: o comando `opcode app`; `cmd/app_native.go` (tag `desktop`)
  abre a janela Wails e `cmd/app_browser.go` o substituto sem a tag.
