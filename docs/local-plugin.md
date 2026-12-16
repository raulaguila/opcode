# Delegar a implementação no próprio computador

Use o [plugin do Codex](https://developers.openai.com/plugins/build/plugins) ou do
[Claude Code](https://code.claude.com/docs/en/plugins-reference) com o mesmo
projeto local. Um cliente pode fazer todo o planejamento e a revisão. Para uma
segunda opinião, passe o ID da tarefa ao outro cliente. As conversas são separadas.

O plugin combina [instruções de delegação](../cmd/plugin/SKILL.md) e as
[13 ferramentas MCP](mcp-server.md#3-planejar-e-revisar). As instruções orientam
o planejador. Para impedir edições diretas por outras ferramentas, restrinja
as permissões do cliente também. O plugin não intercepta comandos do terminal.

Antes do cadastro, revise a [política de arquivos, critérios e manutenção](plugin-reliability.md).
Use `.opcodeignore` na raiz inclusive para arquivos privados já versionados.
O contrato v2 delimita o diff e associa os critérios a checks conhecidos.

## Instalar uma vez

O executor requer Linux, Git, Bash, ripgrep, `setsid` e `prlimit` do util-linux, Bubblewrap
com namespaces de usuário e, no modo padrão, Ollama ativo em `127.0.0.1:11434`. Instale as CLIs
que pretende usar e confirme que suportam plugins e marketplaces locais.
O modelo de execução deve aceitar ferramentas. A assinatura do planejador não
fornece o modelo do executor. Não são necessários domínio, certificado ou Keycloak.

Por padrão, o cadastro local seleciona Ollama. Para manter o plugin no
computador e executar a inferência pela [API da NVIDIA](model-selection.md),
use o [perfil remoto](../examples/mcp-agent-nvidia.json) no arquivo privado
do agente. Nesse caso, o conteúdo fornecido ao modelo sai da máquina.
O host e a validação continuam locais.

No checkout do Opcode, com [Go 1.27+](dependencies.md), execute como usuário comum.

```sh
make build
install -Dm755 bin/opcode "$HOME/.local/bin/opcode"
export PATH="$HOME/.local/bin:$PATH"
bwrap --unshare-all --ro-bind / / -- /bin/true
ollama list
```

Escolha um modelo instalado ou baixe um com `ollama pull qwen2.5-coder:14b`
se houver recursos suficientes. Na **raiz Git do projeto a programar**, com ao
menos um commit, substitua o teste pelo comando offline que valida esse projeto.

```sh
cd /caminho/do/projeto
opcode plugin install --client both --model qwen2.5-coder:14b \
  --check 'bash scripts/test.sh' --include-local
```

Use `--client codex` ou `--client claude` se quiser só um. Com `--client files`
o Opcode apenas gera os arquivos. As outras opções executam os comandos de
marketplace e instalação das CLIs selecionadas no escopo do usuário. Revise os
arquivos antes de confiar no plugin. Não coloque credenciais no comando de teste.
As verificações usam Bubblewrap sem rede. Instale as dependências acessíveis no
ambiente isolado ou use dependências vendorizadas.

- O catálogo `~/.opcode/plugins/opcode-local` contém os manifestos,
  `plugins/opcode/.mcp.json` com caminhos absolutos e `skills/delegate/SKILL.md`
  sob o diretório do plugin. Mantenha o executável nesse caminho.
- `~/.local/share/opcode/delegation/local/server.json` registra a raiz, o teste `test` e o
  diretório de tarefas. `agent.json` seleciona o perfil de modelo `local.coder`.
  `--project ID` muda o nome inicial e o diretório de registro. Mantenha os
  arquivos privados e fora dos projetos. Evite diretórios protegidos como
  `.opcode` ou `.config` para as worktrees do executor.
- Reinicie os clientes. Confira `codex plugin list --json`, `claude plugin list`
  e `claude mcp list` conforme a CLI instalada. Procure `opcode@opcode-local`.
  Se o cliente pedir autorização para iniciar o MCP, confira binário e argumentos.
  Peça “Use o Opcode para listar os projetos e leia o README de local sem alterar nada”.
- Para reutilizar um registro criado por `opcode mcp init --check 'bash scripts/test.sh'`,
  migrar de `files` ou concluir uma instalação parcial, use `opcode plugin install
  --client claude --config "$HOME/.local/share/opcode/delegation/local/server.json"`
  escolhendo só o cliente pendente. Se o marketplace já foi registrado, finalize
  com `claude plugin install opcode@opcode-local` ou `codex plugin add opcode@opcode-local`.
- Para o segundo projeto, entre na outra raiz e use `opcode plugin add --project api
  --check 'python3 -B -m unittest'`. Se o registro inicial tiver outro nome, passe
  também `--config CAMINHO`. Todos os clientes ligados ao registro podem acessar
  **todos os projetos cadastrados**. Só cadastre repositórios confiáveis.

## Validação independente

No primeiro cadastro, use dois comandos offline que verifiquem comportamentos
diferentes. No exemplo, o segundo testa os limites de paginação e deve falhar
com código 1 quando o resultado estiver incorreto. Ajuste os caminhos para
scripts já existentes, versionados e revisados. O modelo deve estar instalado.

```sh
opcode plugin install --client both --model nemotron-3.5-bolt:e4b \
  --check 'bash scripts/test.sh' \
  --validation-check 'bash tests/acceptance/pages.sh' \
  --validation-hint 'Verifique a página vazia, a ordem estável e o máximo de 100 itens.' \
  --auto-repair-rounds 2
```

Essas três últimas opções também funcionam em `opcode init`, `opcode mcp init`
e `opcode plugin add`. O primeiro comando é registrado como `test` e o segundo
como `acceptance`. Ambos têm prazo de 120 s nessa forma de cadastro. A dica é
opcional e requer o segundo comando. A autocorreção fica desligada por padrão.
Inclua `--include-local` para capturar edições locais elegíveis.

Se o projeto já estiver cadastrado, edite o bloco de projeto no
[`server.json`](plugin-reliability.md#verificações-exclusivas-do-host) privado.
Feche os clientes, aguarde o encerramento do host e valide a configuração.

```sh
opcode mcp validate --config "$HOME/.local/share/opcode/delegation/local/server.json"
opcode plugin update
opcode doctor --plugin
```

Reabra o cliente. Peça que consulte `list_projects` e associe os critérios aos
nomes disponíveis. Mudar a política de validação arquiva as tarefas anteriores.
Se não houver uma suíte independente, peça revisão explícita dos casos ausentes.

## Pedir uma feature

Exemplo de pedido no cliente com a skill `delegate` habilitada.

> Use o Opcode no projeto local. Planeje a inclusão de paginação em GET /pedidos.
> Defina os testes de aceitação antes de delegar. Preserve a ordenação e o formato
> dos itens. A página padrão deve ter 20 itens e o limite máximo é 100.
> Delegue todas as edições, inclusive testes, ao Opcode. Revise o diff, repita
> as verificações e informe evidências para cada critério. Não publique nada.

1. O planejador lê a base e entrega objetivo, passos, critérios, alvos e limites
   por `create_task`. Registre o `task_id`.
2. O Opcode cria uma worktree destacada, implementa e testa. Depois executa
   os checks cadastrados fora da sessão do modelo e confere a árvore resultante.
3. Em `review`, o planejador compara o contrato com arquivos, diff completo e
   resultados. `run_checks` repete os mesmos testes. O planejador deve conferir
   também cenários ausentes e testes enfraquecidos. Solicite correções pela
   revisão exata com `request_changes`. Uma nova rodada invalida o resultado
   anterior, mesmo se for cancelada sem editar nada. Verifique o feedback e
   o diff da rodada concluída antes de autorizar a aplicação.
4. Para trocar de cliente, peça “Revise a tarefa ID do Opcode contra o contrato
   original, sem criar outra tarefa”. Use `list_tasks` se tiver perdido o ID.
   Não envie duas implementações idênticas. Não há sincronização automática de chats.

## Incluir edições e aplicar o resultado

Ao inspecionar o projeto, reutilize `base` de `inspect_project` em `read_file`
e nas próximas páginas de `inspect_project`. Para atualizar a visão do disco,
omita `base`. Para consultar a tarefa, use `task_id` sem `base`.

O padrão lê `HEAD`. `--include-local` usa os arquivos atuais, inclusive edições,
remoções e arquivos novos elegíveis. Vale o conteúdo em disco, mesmo que o índice
contenha outra versão. Arquivos novos ignorados pelas regras do projeto ficam
de fora. A configuração Git global é desativada. Não dependa de exclusões globais.
A filtragem de caminhos sensíveis é parcial. Links, binários e alterações grandes
podem bloquear o snapshot. O índice temporário gera objetos Git no repositório,
sem mover o HEAD ou o índice do usuário. Esses objetos podem persistir após a tarefa.
Evite segredos até em arquivos temporários. O cliente de IA pode receber trechos
de código, diff e resultados ainda que o executor rode no Ollama local.

Depois de revisar o resultado, informe o ID e o SHA completo de `revision`.

```sh
CONFIG="$HOME/.local/share/opcode/delegation/local/server.json"
opcode mcp apply "$TASK_ID" "$REVISION" --config "$CONFIG" --dry-run
opcode mcp apply "$TASK_ID" "$REVISION" --config "$CONFIG"
git status --short
git diff
```

A aplicação exige `review`, checks aprovados, publicação desligada e a mesma base
local. Se os arquivos mudaram, inspecione e delegue de novo. Sem `--include-local`,
comece com a árvore limpa. O patch fica sem staging. Confira arquivos novos em
`git status`. O plugin não faz commit nem push. `includeLocal` é incompatível com
`publish`. Testes, relatório e aprovação do planejador não substituem sua decisão.

## Operar e remover

Cada sessão abre `opcode plugin connect` por stdio. Um processo por diretório de
estado atende ambas as CLIs através de `tasks/plugin.sock` privado. Ele verifica
ociosidade a cada minuto sem novas conexões e só encerra quando não há clientes ou
trabalhos. Para recarregar configurações, conclua as tarefas, feche os clientes,
aguarde o fim do host e reabra. Não execute `mcp serve` no mesmo estado ao mesmo
tempo. Para caminhos a partir de 108 bytes, o plugin usa
`~/.opcode/sockets/<hash>.sock` no mesmo usuário. O diretório deve ser privado
(0700). Se esse caminho também exceder 107 bytes, cadastre um diretório de
estado mais curto com `opcode mcp init --directory` e instale com `--config`.
Veja o arquivo `.log` ao lado do socket para falhas de inicialização e use
`opcode mcp validate --config "$CONFIG"` para conferir o registro. Consulte
[limites, revisão adicional e painel](operations.md) para opções avançadas.

Execute `opcode plugin uninstall --client both` ou indique apenas a CLI instalada.
A remoção preserva o catálogo, as configurações, o estado, os objetos Git e as
worktrees. Depois de substituir o binário, use `opcode plugin update` e `opcode doctor --plugin`.
Se o cliente conservar uma cópia antiga, reinstale o registro com `--config`. Os [conectores web](mcp-clients.md) usam outra configuração. Esse
comando local não conecta automaticamente os sites ChatGPT e Claude ao disco.
