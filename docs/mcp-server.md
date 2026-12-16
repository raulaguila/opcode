# Delegar programação ao Opcode por MCP

O ChatGPT, Claude ou Codex lê o projeto, propõe o plano e revisa o resultado.
O servidor executa uma instância do Opcode com o modelo escolhido pelo operador,
em uma worktree Git por tarefa. Cada chamada de criação devolve um ID. Você
pode fechar a conversa e voltar pelo ID se o serviço HTTP continuar rodando.

| Comando | Uso |
| --- | --- |
| `opcode plugin install`, `add` e `uninstall` | [Integrar o projeto local](local-plugin.md) |
| `opcode mcp init`, `validate` e `apply` | Registrar, verificar configuração e aplicar uma revisão local |
| `opcode server` e `opcode project` | [Administrar o servidor dedicado](operations.md) |
| `opcode mcp serve` | Oferecer tarefas a clientes MCP por stdio ou Streamable HTTP |
| `opcode mcp approve` | Autorizar uma operação Git específica no servidor |
| `opcode mcp add` e `login` | [Conectar o Opcode a ferramentas de terceiros](integrations-settings.md) |
| `opcode serve` e `attach` | [Manter uma sessão interativa local](server-and-auth.md) |

Para uma máquina dedicada, o [instalador automático](installation-server.md)
prepara Ollama, Keycloak, PostgreSQL e HTTPS na porta 443. Se já instalou
por esse fluxo, passe para [planejamento e revisão](#3-planejar-e-revisar).
As etapas de preparação abaixo atendem instalações manuais.

## 1. Preparar o servidor

Use Linux com Git, Bash, util-linux, ripgrep e Bubblewrap com namespaces de usuário.
Escolha uma conta dedicada sem privilégios e um clone de confiança com ao
menos um commit. Instale as ferramentas do projeto e prepare dependências
para testes sem rede. Para compilar a partir do checkout do Opcode, use
[Go 1.27 ou superior](dependencies.md).

```sh
make build
make test-mcp
sudo install -m 0755 bin/opcode /usr/local/bin/opcode
```

O teste requer Python 3, OpenSSL e `timeout`. Ele cria um clone temporário,
simula Ollama e introspecção OAuth e usa um certificado TLS descartável.
Para reproduzir os caminhos de exemplo, crie a conta de serviço `opcode` com grupo homônimo.
Prepare um clone exclusivo dessa conta em `/srv/opcode/repos/demo`. Os comandos
abaixo são para uma instalação nova. Preserve arquivos de instalações existentes.

```sh
sudo install -d -o root -g opcode -m 0750 /etc/opcode
sudo install -d -o opcode -g opcode -m 0700 /srv/opcode/repos /srv/opcode/tasks
sudo install -o root -g opcode -m 0640 examples/mcp-agent.json /etc/opcode/agent.json
sudo install -o root -g opcode -m 0640 examples/mcp-server.json /etc/opcode/server.json
sudo -u opcode bwrap --unshare-all --ro-bind / / -- /bin/true
```

Ajuste os dois arquivos antes de iniciar o processo.

- [agent.json](../examples/mcp-agent.json) seleciona `local.coder` no Ollama
  local. Instale o modelo indicado ou substitua `api_model` pelo nome disponível.
  Escolha um modelo capaz de chamar ferramentas. O servidor copia apenas
  `agents`, `models`, `providers` e `providerProfiles`. Defina `agents.coder.model`.
  Para os provedores correspondentes, o processo filho pode receber
  `OPENAI_API_KEY` ou `ANTHROPIC_API_KEY` de acordo com o perfil do executor. O Ollama local não recebe essas variáveis.

Para a [API hospedada da NVIDIA](../examples/mcp-agent-nvidia.json), defina
`NVIDIA_API_KEY` no ambiente do processo MCP. O host só encaminha essa variável
para um perfil selecionado de backend `openai` ou `local` com `apiKeyEnv`
explícito, TLS verificado e URL exata `https://integrate.api.nvidia.com/v1`.
O exemplo usa Chat Completions. A inferência remota transmite o contexto da
tarefa e consome cota do provedor. Consulte [configuração](model-selection.md).

- [server.json local](../examples/mcp-server.json) define de 1 a 64 projetos.
  Troque `demo`, a raiz Git absoluta e `bash scripts/test.sh` por valores reais.
  Use caminhos canônicos sem links. Mantenha `stateDir` privado (0700) fora dos
  repositórios e `agentConfig` fora do conteúdo versionado. O serviço precisa
  gravar no estado e nos metadados Git dos clones.
- Cadastre pelo menos um comando em `checks`. A soma com `validationChecks`
  admite até 16 nomes distintos. Todos são obrigatórios. As
  [verificações exclusivas do host](plugin-reliability.md#verificações-exclusivas-do-host)
  admitem uma dica estática para orientar a correção. `timeout`
  usa milissegundos, com padrão de 60000 e máximo de 600000. Prefira verificações
  que falhem se os testes forem removidos. Revise também alterações nos próprios
  testes e scripts. Um comando escolhido pelo operador pode executar código
  modificado pelo agente.
- `parallel` tem padrão 2 e máximo 16. Há até 32 trabalhos ativos ou pendentes.
  `timeoutSeconds` limita cada rodada após sair da fila, incluindo a validação
  (900 por padrão, até 86400). `maxSteps` limita cada tentativa do agente
  (80 por padrão, até 500). A [CLI](agent-runtime.md) pode retomar o trabalho
  automaticamente. `maxCost` em dólares considera o custo conhecido da sessão
  após as respostas. Zero desliga esse limite. Use cotas também no provedor.
- `publish` vem desligado. Para permitir a publicação de tarefas futuras, leia
  a seção [Aprovações Git](#aprovações-git) antes de ativá-lo.

## 2. Escolher o transporte

Use um processo por diretório de estado. Todos os clientes de uma instância
compartilham os projetos, tarefas e permissões do mesmo operador.

**Stdio local.** O cliente inicia o executável como processo filho. Configure
o comando abaixo no cliente, com acesso aos arquivos da conta que o executa.
A autorização depende do acesso local. O encerramento do processo interrompe
o trabalho. Logs vão para stderr.

```sh
opcode mcp serve --stdio --config /etc/opcode/server.json
```

**HTTP local.** Rode como a conta do serviço. Compartilhe o segredo por um
gerenciador de segredos com o cliente local. O servidor aceita um endereço
numérico de loopback e um token de pelo menos 32 caracteres sem espaços.

```sh
export OPCODE_MCP_TOKEN="$(openssl rand -hex 32)"
opcode mcp serve --config /etc/opcode/server.json
```

O endereço padrão é `http://127.0.0.1:4097/mcp`. O cliente envia
`Authorization: Bearer <token>`. Não publique essa porta por túnel ou proxy
com token local. Para a nuvem use a configuração abaixo.

**HTTPS remoto.** Adapte [mcp-remote.json](../examples/mcp-remote.json) como
`/etc/opcode/server.json`. Provisione o DNS público, certificado com cadeia
completa, chave privada legível pela conta do serviço e um servidor OAuth
externo. O Opcode é o servidor de recursos. O provedor de identidade hospeda
login, autorização com PKCE, registro de clientes, emissão e renovação de tokens.
Configure os clientes e respectivos retornos conforme cada plataforma.

1. Defina `oauth.resource` como a URL HTTPS pública exata terminada em `/mcp`.
   Publique em **443** e omita a porta na URL. A porta 4097 do exemplo é
   interna. Com Nginx no mesmo host, use `listen` igual a `127.0.0.1:4097`
   e encaminhe HTTPS preservando Host e SNI, como no
   [modelo do proxy](../deploy/mcp/https.conf.in). Use `tlsCert` e `tlsKey`
   mesmo atrás do proxy. Bloqueie 4097 para acesso externo.
2. Defina `issuer`, `introspection`, `clientId` e `subject`. O `clientId` é da
   credencial de introspecção do Opcode. Armazene `OPCODE_MCP_CLIENT_SECRET`
   no ambiente do serviço. Os clientes de chat usam suas próprias credenciais.
3. Configure a [introspecção RFC 7662](https://www.rfc-editor.org/rfc/rfc7662)
   via HTTPS com autenticação Basic. Cada chamada exige `active: true`,
   `iss` exato, `sub` igual ao operador, `aud` contendo a URL do recurso
   (texto ou lista), `scope` com a palavra `opcode` e `exp` futuro em segundos
   Unix. Se presente, `nbf` já deve ter passado. Falha, redirecionamento,
   resposta maior que 64 KiB ou demora superior a cinco segundos impedem acesso.
4. Verifique a [descoberta MCP](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization)
   e o desafio HTTP antes de cadastrar os [clientes](mcp-clients.md).

```sh
curl -fsS https://opcode.example.com/.well-known/oauth-protected-resource/mcp
curl -i https://opcode.example.com/mcp
```

O primeiro retorna o recurso, emissor e escopo. O segundo deve responder
401 com `WWW-Authenticate` e `resource_metadata`. A descoberta também existe
em `/.well-known/oauth-protected-resource`. O endpoint recusa Origin de
navegador e parâmetros na URL. Use um cliente MCP que faça as chamadas pelo
servidor. Há limite de 16 requisições simultâneas e 64 KiB por corpo HTTP.

## 3. Planejar e revisar

Comece por `list_projects` e `inspect_project`. Leia os arquivos relevantes
com `read_file`. Use o valor real de `base` no lugar do SHA ilustrativo
nesta chamada de `create_task`.

```json
{
  "project": "demo",
  "request_id": "validar-email-001",
  "contract_version": 2,
  "criterion_checks": {"REQ-001": ["test"], "REQ-002": ["test"]},
  "base": "0123456789abcdef0123456789abcdef01234567",
  "objective": "Rejeitar e-mails vazios no cadastro",
  "plan": ["Reproduzir com um teste", "Corrigir a validação", "Rodar os testes"],
  "acceptance": ["Entrada vazia retorna erro", "Um endereço válido continua aceito"],
  "targets": ["src/signup.go", "src/signup_test.go"]
}
```

Por padrão, a base é o HEAD confirmado. Com [`includeLocal`](local-plugin.md),
a base é o snapshot das edições elegíveis. Confira `include_local` e use
`base` da inspeção nas próximas páginas e leituras. Use `task_id` sem `base`
para ver a árvore de uma tarefa. Sem ambos, cada chamada consulta novamente
o estado atual. O host reconhece até 16 bases recentes, sempre no projeto
que as emitiu. Se a base expirar, o host reiniciar ou a árvore mudar antes
da criação, inspecione outra vez. Repetir o mesmo contrato
com o mesmo `request_id` no projeto recupera a tarefa. Um contrato diferente
com o mesmo ID é recusado. IDs de projeto, requisição e verificação aceitam
até 64 caracteres ASCII, começando por letra ou número, com `_`, `-` e `.`
também permitidos depois. O objetivo aceita 2000 bytes, o plano de 1 a 24
passos de até 500 bytes e a aceitação de 1 a 16 linhas de até 500 bytes.
Declare também os testes que o agente deve criar. O executor v2 bloqueia
escritas nativas fora dos alvos antes de gravar. O host verifica o diff
acumulado, inclusive os efeitos dos comandos de shell.

O contrato v2 exige de 1 a 16 caminhos em `targets` e recusa a revisão se
alguma alteração sair desses arquivos ou diretórios. A versão 1 (implícita)
mantém os caminhos indicativos. Revise o diff inteiro. Veja as
[regras de exclusão e os critérios](plugin-reliability.md).

| Ferramenta | Argumentos | Retorno ou efeito |
| --- | --- | --- |
| `list_projects` | `{}` | IDs, verificações, política de publicação e `unavailable_tasks` |
| `inspect_project` | `project`, opcionais `base` ou `task_id` e `offset` | Base e até 200 caminhos por página |
| `read_file` | `project`, `path`, opcionais `base` ou `task_id` e `offset` | Texto de um arquivo versionado na base ou na revisão da tarefa |
| `create_task` | Contrato acima | Enfileira e retorna `task_id` |
| `list_tasks` | `project`, opcional `offset` | Até 50 tarefas por página, mais recentes primeiro |
| `task_status` | `task_id` | Estado, rodada, revisão e eventual erro ou commit |
| `task_result` | `task_id`, opcional `round` | Critérios, relatório, métricas, arquivos, verificações e feedback da rodada |
| `get_diff` | `task_id`, opcionais `offset` e `from_round` | Diff da base ou da rodada anterior indicada até `revision` |
| `run_checks` | `task_id`, `revision` | Repete checks da implementação concluída. O revisor opcional também pode ser chamado |
| `request_changes` | `task_id`, `revision`, `feedback` | Nova rodada na worktree e retomada da sessão disponível, até 8000 bytes de feedback |
| `cancel_task` | `task_id` | Solicita cancelamento de trabalho pendente ou em curso e preserva arquivos |
| `git_commit` | `task_id`, `revision` | Cria commit da árvore revisada após aprovação local |
| `git_push` | `task_id`, `revision` igual ao SHA do commit | Envia a branch após a segunda aprovação |

Use `next_offset` até esgotar as páginas. Texto e diff usam até 32000 bytes
por página. Confira o identificador de revisão em cada página. O Git tem
limite de 8 MiB de saída por comando. São aceitas mudanças de até 500 caminhos
de 500 bytes, com arquivos regulares de texto de até 8 MiB. Caminhos privados
conhecidos são filtrados. Links e binários não são entregues como texto.

Enquanto estiver `queued` ou `running`, aguarde entre consultas. O servidor
gera uma árvore Git e executa cada check numa nova cópia do índice filtrado, sem o cache de comandos do agente. Configure `protected` com padrões para scripts e fixtures indiretos.
Compare `files`, `checks` e `get_diff` com os critérios. `agent` registra a avaliação do
modelo. As saídas dos comandos do primeiro grupo têm limite de 8192 bytes.
Os recibos com `independent: true` mostram apenas a dica configurada quando há
falha. Confira o código de saída quando disponível.

Em `list_projects`, use os nomes de `checks` e `validation_checks` para montar
`criterion_checks`. O campo `auto_repair_rounds` informa o limite de correções
iniciais. O servidor pode avançar de rodada enquanto a tarefa estiver em
execução. Consulte `task_result(round=N)` para ver cada tentativa, incluindo as
marcadas com `auto_repair`. Aguarde o término antes de pedir outra edição.

- `review` indica conclusão pelo agente, mudanças e verificações aprovadas.
  Ainda falta a revisão do planejador. Compare `task_result.round`, `feedback`,
  `revision` e `evidence` com o pedido. A evidência identifica a implementação
  da rodada e não substitui a avaliação dos critérios. Um reteste conserva
  a evidência se a implementação e a árvore permanecerem as mesmas.
- `needs_changes` indica trabalho parcial, bloqueado, sem alterações ou rejeitado pelo revisor opcional.
  `failed` inclui teste com falha, violação de escopo v2 ou divergência da árvore revisada. Repita `run_checks` somente se a implementação foi concluída
  nessa rodada e a árvore continua igual. Caso contrário, peça nova
  implementação com `request_changes` na revisão atual. Uma worktree
  divergente exige inspeção local.
- `cancelled` cobre cancelamento e tempo esgotado. `interrupted` identifica
  trabalhos pendentes encontrados após interrupção do servidor. Inspecione
  o diff no [painel de operação](operations.md) antes de autorizar a retomada.
  Não há repetição automática.
- `archived` permite consultar o histórico quando a política de validação
  mudou. Crie outra tarefa com novo ID para trabalhar sob a nova política.
- `committed` e `pushed` encerram as edições dessa tarefa.

## Aprovações Git

Os exemplos usam `publish: false`. Para o fluxo opcional de publicação,
configure `publish: true` antes de criar a tarefa. Verifique o destino único
de push de `origin` e o acesso da conta do serviço. Revise o diff no clone
com os valores de `base` e `revision` da tarefa. Cada aprovação deve partir
do operador em um terminal confiável do servidor.

```sh
git -C /srv/opcode/repos/demo remote get-url --push --all origin
git -C /srv/opcode/repos/demo diff --no-ext-diff --no-textconv "$BASE" "$REVISION"
opcode mcp approve "$TASK_ID" commit "$REVISION" --config /etc/opcode/server.json
```

Chame `git_commit` pelo MCP com o mesmo `task_id` e `revision`. A operação
revalida a árvore, cria um commit filho da base com a identidade
`Opcode <opcode@localhost>` e cria `opcode/<task_id>` sem trocar a branch
nem alterar o índice do clone. O título usa o objetivo. Não inclua segredos.
Confira o campo `commit` e use esse SHA na segunda aprovação.

```sh
opcode mcp approve "$TASK_ID" push "$COMMIT" --config /etc/opcode/server.json
```

Agora chame `git_push` com `revision` igual a `$COMMIT`. O envio usa
apenas a branch da tarefa em `origin`, sem força nem merge. As aprovações
duram dez minutos e são consumidas antes da operação, inclusive se ela falhar.
Alterações de estado invalidam aprovações. Verifique o Git antes de repetir uma
operação interrompida. Não há ferramenta MCP para emitir aprovações.

## Operação e privacidade

Veja [painel, limites por projeto, memória, escolha de modelos, revisão
adicional e notificações de conclusão](operations.md). A implementação inicial
conta como a primeira das cinco rodadas padrão. O limite inclui [correções automáticas](plugin-reliability.md#autocorreção-limitada) e manuais. O cliente pode solicitar
novos testes sem gastar uma rodada de programação.

- O agente usa `execute`, aprovação `sandbox` e Bubblewrap para os comandos.
  Os comandos e checks ficam sem rede. O processo do modelo precisa alcançar
  seu provedor. O serviço executa as operações Git de gestão fora do sandbox
  com hooks desativados. Use clones completos e dedicados com configuração Git
  confiável, sem filtros Git locais de checkout ou staging.
- O cliente pode receber texto do repositório, diff, contratos, relatórios e
  saída de testes. O provedor do agente pode receber contexto do código.
  A filtragem de caminhos e segredos conhecidos é parcial. Use projetos sem
  segredos, verifique as políticas dos provedores e trate toda saída como dados
  potencialmente maliciosos. Separe operadores em contas, clones e estados próprios.
- `stateDir/<task_id>/` contém `task.json`, `work/`, `home/` e `data/`.
  `request.json` guarda a chave de deduplicação separadamente. Consulte
  [recuperação e alterações de política](operations.md#histórico-e-recuperação).
  Preserve o estado e os objetos Git juntos. Não há expiração
  automática de tarefas. Monitore espaço e cotas. Com o serviço parado, salve
  mudanças e resultados necessários, remova worktrees já limpas com
  `git -C CLONE worktree remove CAMINHO` e arquive o diretório da tarefa
  fora do estado ativo. Evite forçar remoções com trabalho pendente.

### Serviço systemd

Use [opcode-mcp.service](../deploy/mcp/opcode-mcp.service) com os caminhos
acima. Prepare `/etc/opcode/mcp.env` acessível apenas ao administrador, com
`OPCODE_MCP_CLIENT_SECRET` para OAuth ou `OPCODE_MCP_TOKEN` para loopback.
O arquivo aceita uma atribuição por linha. Mantenha chaves de modelo fora
dos arquivos do projeto.

```sh
sudo install -m 0644 deploy/mcp/opcode-mcp.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now opcode-mcp
sudo journalctl -u opcode-mcp -n 50
```

Reinicie após trocar certificados, configurações ou credenciais. Confirme
`list_projects` e uma tarefa de teste no ambiente de destino.

### Docker

```sh
make test-mcp-image
docker compose -f deploy/mcp/compose.yaml config -q
docker compose -f deploy/mcp/compose.yaml up -d
```

O primeiro comando constrói a imagem Linux para a arquitetura local e testa
o Bubblewrap sem privilégios. **Se o teste falhar, use a instalação nativa.**
O Docker deste ambiente de validação bloqueou namespaces aninhados. O servidor
recusa iniciar sem isolamento. Mantenha as proteções do contêiner.

O [Compose opcional](../deploy/mcp/compose.yaml) publica a porta 443 do
host na 4097 do contêiner. É uma alternativa para o executor em um host sem
Nginx em 443. O instalador usa outro [Compose](../deploy/mcp/identity.yaml),
específico para a identidade. O executor em contêiner exige configuração remota com TLS,
`OPCODE_MCP_CLIENT_SECRET` disponível no ambiente e acesso aos volumes pelos
UID/GID configurados (10001 por padrão). Preserve os caminhos absolutos das
worktrees. O [Dockerfile](../deploy/mcp/Dockerfile) inclui Git, Bash, ripgrep,
OpenSSH, certificados e Bubblewrap. Acrescente as ferramentas e dependências
do projeto. Ajuste o endereço do Ollama para um serviço acessível a partir
do contêiner. O loopback interno aponta para o próprio contêiner.
