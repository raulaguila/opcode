# Terminal e app

Para delegar implementação no computador do usuário, siga o [plugin para
Codex e Claude Code](local-plugin.md). A [fila e as revisões](operations.md)
podem ser acompanhadas em um painel local separado da janela `opcode app`.

Para iniciar tarefas de outra conversa, use a [interface MCP](mcp-clients.md).
O servidor de delegação pode rodar sem janela e expõe ferramentas próprias
de inspeção, revisão e cancelamento.

## Primeiro uso

Use `opcode app` para configurar uma conexão e escolher um modelo ou siga o
[guia de configuração pela CLI](model-selection.md). A CLI executa um pedido
por chamada. Na janela, você acompanha respostas, ações e pedidos de aprovação
na mesma conversa. Ambos usam o histórico do projeto.

```sh
opcode --mode ask "Onde o cache é invalidado?"
opcode continue "Liste os testes que cobrem esse comportamento"
opcode -q -f json --mode plan "Planeje a mudança"
opcode help run
```

No terminal interativo, responda às perguntas e aprovações no próprio terminal.
Em automação, capture stdout e o código de saída. Consulte o
[contrato JSON](../README.md#automação). Para um PTY persistente, consulte
[serve e attach](server-and-auth.md). [watch](shared-observer.md) só lê.

## Telas

Na paleta do app, escolha `/ask`, `/plan` ou `/execute` para mudar de modo.
`/task` mostra ou recolhe o plano. `/resume` procura outra conversa recente não arquivada e mostra o plano
salvo quando houver. Envie uma nova instrução para continuar. `/changes`, `/undo` e `/redo`
tratam das edições de arquivos registradas pelas ferramentas.

`/context` mostra o uso da janela do modelo e `/compact` solicita compactação.
`/export` salva a conversa em Markdown. Em `/settings`, abra `/connections`,
`/preferences`, `/approval` ou `/keys`. A aparência pode seguir o sistema ou
usar o tema claro ou escuro.

Para enviar outra instrução enquanto o agente trabalha, mantenha o modo e a
política de aprovação atuais. O app aceita de 1 a 32.000 bytes por mensagem.
A fila da sessão comporta até oito itens e 1 MiB no total. O editor preserva
texto digitado durante o envio. Ao trocar de conversa, a confirmação atrasada
da anterior não apaga o novo rascunho. A fila fica em memória até o processamento.

Na política padrão do app, **Sandbox**, edições do projeto e comandos isolados
podem ser aprovados automaticamente. **Aprovar por mim** também permite
restaurar dependências declaradas nas condições do [guia de permissões](../README.md#automação).

## Teclas

| Onde | Teclas | Ação |
| --- | --- | --- |
| Conversa | `Ctrl+K` ou `/` no campo vazio | Abrir a paleta |
| Conversa | `Ctrl+O`, `Ctrl+S`, `Ctrl+N`, `Ctrl+,` | Modelos, conversas, nova conversa, preferências |
| Conversa | `Shift+Tab` | Alternar modo quando o agente estiver livre |
| Editor | `Enter`, `Shift+Enter` ou `Alt+Enter` | Enviar com Enter simples ou inserir quebra de linha com modificador |
| Editor | `@` | Citar arquivo do projeto |
| Campo vazio com fila | `↑` ou `Delete` | Trazer o último item pendente para edição ou removê-lo |
| Editor | `↑` e `↓` | Percorrer pedidos anteriores nos limites do texto |
| Conversa | `Alt+↑` e `Alt+↓` | Rolar mensagens |
| Aprovação com campo vazio | `1`, `2`, `3` e `T` | Aprovar uma vez, aprovar na sessão, recusar ou alternar o diff |
| Modelos | `Tab` ou `Shift+Tab`, `Ctrl+A`, `Ctrl+D`, `Ctrl+P` | Trocar provedor, função, detalhes ou abrir conexões |
| Conversas | `Ctrl+R`, `Ctrl+E`, `Ctrl+A`, `Ctrl+H` | Renomear, exportar, arquivar ou alternar arquivadas |
| Formulário de conexão | `Ctrl+T`, `Ctrl+S` | Consultar catálogo ou salvar |

`Esc` fecha primeiro o diálogo ativo. Diante de uma aprovação com campo vazio,
recusa a solicitação. Durante uma geração sem diálogo ou decisão pendente,
cancela o trabalho. Perguntas do agente têm controles próprios e as respostas
não autorizam ferramentas.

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

`opcode app` escuta em `127.0.0.1` em uma porta escolhida na abertura.
`--no-open` imprime o endereço de acesso. Mantenha o endereço privado.
O fragmento contém um bilhete de uso único. A página troca o bilhete por uma
chave em `POST /api/key`, guarda a chave em `sessionStorage` quando disponível
e usa `X-Opcode-Key` nas requisições. Essa chave é independente do token de
`opcode serve` e das credenciais dos provedores.

O servidor confere o host e a origem. Os recursos da página vêm no executável
e o Markdown das respostas é renderizado sem HTML cru. O formulário não recebe
de volta as chaves salvas. Aguarde o agente terminar antes de alterar o modo,
a política de aprovação ou a configuração.

## Onde está no código

- `internal/app/console.go`: o progresso, as aprovações e as perguntas do
  comando no terminal.
- `internal/desktop`: o servidor local do app e a página (`web/`), embutida no
  binário.
- `cmd/app.go`: o comando `opcode app`; `cmd/app_native.go` (tag `desktop`)
  abre a janela Wails e `cmd/app_browser.go` o substituto sem a tag.
