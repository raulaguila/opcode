# Operar a delegação

Os [comandos locais de manutenção](plugin-reliability.md) incluem
`plugin inspect` e `plugin resume` com o host parado. `plugin cleanup`
simula a remoção de worktrees limpas. A lista `protected` por projeto
participa do vínculo de validação. Os checks rodam em cópias separadas.
O painel apresenta os critérios e as métricas da rodada em `task_result`.

O [plugin](local-plugin.md) funciona sem serviços públicos. As opções de
`server.json` a seguir também valem para o [servidor MCP](mcp-server.md).
A administração com `sudo` no fim deste guia é exclusiva da instalação dedicada.

## Fila, limites e revisão

Em `server.json`, `parallel` controla o número global de executores simultâneos
(padrão 2, de 1 a 16). Cada tarefa usa seu próprio processo e worktree. A fila
aceita até 32 trabalhos incluindo os ativos. Ao dividir uma feature, delegue
tarefas independentes e revise a combinação antes de integrar os resultados.
Não há merge automático. `timeoutSeconds`, `maxSteps` e `maxCost` limitam a
execução. Configure um custo quando o provedor expuser preços confiáveis.

Exemplo de entrada **dentro de projects**. Ajuste a raiz, o teste e os modelos
existentes. Omitir os dois modelos mantém o executor normal sem revisor adicional.

```json
{
  "api": {
    "root": "/srv/opcode/repos/api",
    "includeLocal": false,
    "publish": false,
    "maxActive": 2,
    "maxRounds": 4,
    "autoRepairRounds": 2,
    "protected": ["tests/acceptance/**"],
    "validationChecks": {
      "acceptance": {
        "command": "bash tests/acceptance/pages.sh",
        "hint": "Verifique páginas vazias e ordenação com limites de 1 e 100 itens."
      }
    },
    "complexModel": "local.large",
    "reviewer": "qwen2.5-coder:14b",
    "memory": "Preservar o contrato de paginação da API v1.",
    "checks": {"test": {"command": "bash scripts/test.sh", "timeout": 120000}}
  }
}
```

- `maxActive` conta tarefas em execução e na fila daquele projeto. Zero herda o
  limite global. `maxRounds` inclui a primeira implementação e as correções.
  O padrão é cinco rodadas, com máximo de 32. Repetir apenas os checks não gasta
  rodada. `memory` contém notas persistentes do operador de até 8192 bytes.
- `validationChecks` requer comandos existentes e executáveis no sandbox.
  `autoRepairRounds` admite de 0 a 2 rodadas adicionais em tarefas v2.
  O padrão é zero. Defina um orçamento que considere as chamadas adicionais.
  Consulte as [condições de parada](plugin-reliability.md#autocorreção-limitada).

- `complexModel` aponta para um perfil em `models` do `agent.json`, selecionado
  com cinco ou mais etapas ou quatro ou mais alvos. Os demais casos usam
  `agents.coder.model`. Não há download automático.
- `reviewer` é o nome de um modelo do Ollama local. Depois dos checks ele
  recebe contrato, rodada, feedback vigente e diff filtrado em uma chamada sem ferramentas. Escolha
  outro modelo para uma avaliação independente. Confira `peer_review`.
  Uma rejeição retorna `needs_changes`. Uma falha, resposta inválida ou diff
  acima de 32000 bytes impede `review`. A revisão do cliente continua necessária.
- Valide com `opcode mcp validate --config ARQUIVO` e reinicie o host.
  Antes da primeira atualização, consulte a [migração](migration.md).

## Histórico e recuperação

O host indexa estados e IDs de requisição na inicialização. Cada resposta de
`list_tasks` traz até 50 tarefas. Passe `next_offset` como `offset` para continuar.
A ordenação muda quando uma tarefa é atualizada. Use o ID para acompanhar
uma entrega específica. O relatório completo é lido sob demanda.
Ao pedir uma correção, um relatório disponível da rodada anterior é preservado
em `history/round-NN.json` dentro da tarefa. Esses arquivos são apenas
históricos e também consomem espaço em disco.

- Limites, notas e `complexModel` podem mudar sem perder o histórico e a
  deduplicação. Para registros anteriores à migração, inicie primeiro com a
  configuração original. O modelo escolhido para uma tarefa fica no registro.
- Alterar `checks`, `validationChecks`, `protected`, `reviewer`, `publish` ou `includeLocal` torna as tarefas de
  política diferente `archived`, somente para leitura. Use novo `request_id`
  para reimplementar. Uma raiz diferente não dá acesso à árvore anterior.
- Se um registro estiver ilegível, o serviço preserva o diretório e lista seu
  UUID em `list_projects.unavailable_tasks`, no painel e no log. Os demais
  registros válidos continuam disponíveis. Uma chave recuperável em
  `request.json` impede repetir o pedido danificado. Se ambos os arquivos
  estiverem ausentes ou corrompidos, confira o pedido antes de reenviar.
- Pare o host, copie o estado para um local protegido, confira o UUID e a
  configuração e recupere o diretório íntegro com os objetos Git correspondentes.
  Reinicie e confirme `task_status` e `task_result`. Não edite o estado para
  promover a tarefa a `review`.

## Painel opcional

Adicione `"adminListen": "127.0.0.1:4098"` na raiz de `server.json`. Defina
`OPCODE_ADMIN_TOKEN` no ambiente do processo com um valor aleatório exclusivo,
por exemplo gerado por `openssl rand -hex 32`. São necessários ao menos 32 bytes.
No plugin, o primeiro cliente precisa transmitir a variável ao processo. No
systemd, use `/etc/opcode/mcp.env` com permissão 0600 e reinicie o serviço.
Guarde o token fora da conversa, do repositório e das URLs.

Abra `http://127.0.0.1:4098`, informe o token e clique em **Conectar**.
Em servidor dedicado use um túnel `ssh -L 4098:127.0.0.1:4098 USUARIO@HOST`.
Não publique a porta. O painel exige Host local e rejeita origens externas.
O token fica na memória da página. Clique em **Sair** após o uso.

- Trocar de filtro limpa a seleção quando a tarefa fica oculta. Confira o projeto e o ID na confirmação da ação.
- Veja projetos, até 500 tarefas recentes, os últimos 80 eventos desta
  execução, carga, memória, GPU NVIDIA quando disponível e modelos do Ollama.
  O nome do cliente vem de `client_id` na introspecção ou da sessão MCP local.
  É uma indicação de origem, sem valor de autorização.
- Selecione o perfil para novas tarefas. A seleção sobrepõe o roteamento até
  escolher **Automático** ou reiniciar. Instale modelos separadamente no Ollama.
- Selecione uma tarefa para ver contrato, resultado, checks e diff. Cancele
  trabalho em curso ou inspecione uma tarefa interrompida antes de retomá-la.
  A retomada confere o SHA da árvore exibida. Alterações posteriores bloqueiam
  o pedido. Não há repetição automática depois de reiniciar.
- Com `publish: true`, as autorizações de commit e de push são individuais,
  duram dez minutos e dependem da revisão ou do commit exibido. A autorização
  permite a chamada correspondente, sem executá-la. Veja [aprovações Git](mcp-server.md#aprovações-git).

## Notificar conclusão

Configure `webhook` como URL HTTPS na raiz de `server.json` e defina
`OPCODE_WEBHOOK_SECRET` com pelo menos 32 bytes, diferente dos demais segredos.
Ao fim de cada execução, inclusive repetição dos testes, o Opcode envia um POST
com o status da tarefa, sem campo de erro, código, relatório ou saída de testes.
Confira `X-Opcode-Signature` contra `sha256=` seguido do HMAC-SHA256 hexadecimal
do corpo bruto. Elimine duplicatas pelo ID e pelo horário `updated`. O envio tem limite
de cinco segundos, sem redirecionamento ou repetição. Falhas aparecem no log.
Um emissor independente atende até 32 notificações em espera. Se a fila
encher, a nova notificação é descartada com aviso no log. Encerrar o serviço
pode interromper entregas pendentes. Consulte `task_status` para reconciliação.
Sem URL não há envio.

## Administrar o servidor dedicado

Os comandos abaixo usam o layout do [instalador](installation-server.md),
systemd, Python 3 e o Compose de identidade. Mantenha o binário e os arquivos
de administração sob controle do root. Não use esses comandos para instalar
o plugin no computador pessoal.

```sh
sudo opcode server status
sudo opcode server doctor
sudo opcode project list
sudo opcode project add api --repo https://github.com/ORG/REPO.git --check 'test=bash scripts/test.sh'
sudo opcode project checks api
sudo opcode project checks api --check 'test=bash scripts/test.sh' --check 'lint=bash scripts/lint.sh'
sudo opcode project sync api
sudo opcode project remove api
```

Substitua a URL pelo clone público desejado. Sem `--repo`, prepare antes o
clone em `/srv/opcode/repos/ID` para a conta `opcode`. `checks` com argumentos
substitui todas as verificações. `sync` exige clone limpo e avanço rápido.
`remove` preserva o clone e os dados. Mantenha ao menos um projeto.
`start`, `stop` e `restart` controlam o serviço MCP. Faça manutenção sem
tarefas ou novos pedidos. A verificação de ociosidade pode recusar a operação.

```sh
sudo opcode server backup
sudo opcode server cleanup --days 30
sudo opcode server cleanup --days 30 --apply
sudo opcode server update /caminho/opcode --sha256 "$SHA_BINARIO"
sudo opcode server rollback
sudo opcode server rotate opcode-claude
```

- O backup interrompe temporariamente o MCP e salva `/etc/opcode`,
  `/etc/opcode-install`, `/srv/opcode` e um dump do PostgreSQL em
  `/var/backups/opcode/ID`. Contém credenciais. Proteja e copie o conjunto
  para armazenamento seguro. Preserve separadamente binários, pesos, Certbot,
  Nginx e unidades do sistema. Apenas os tickets `commit.approval` e
  `push.approval` diretamente em `tasks/<UUID>/` são excluídos entre os
  arquivos `.approval`. Confira arquivos de projeto com esse sufixo em
  cópias antigas antes de restaurar. O manifesto não detecta omissões
  na criação de um backup antigo. A restauração no
  mesmo host com `sudo opcode server restore ID --confirm` verifica o manifesto,
  cria um backup prévio, substitui os diretórios e restaura o banco em transação.
  Confira os certificados atuais, inicie os serviços e rode `doctor`.
- `cleanup` só remove com `--apply` e considera apenas worktrees antigas
  publicadas, destacadas e compatíveis com o commit, sem arquivos extras.
- Valide o pacote com `sha256sum -c ARQUIVO.tar.gz.sha256` na pasta do download.
  Use em `update` o SHA256 do **executável extraído** de origem confiável.
  Há troca atômica, cópia do binário anterior e reversão se o serviço ativo
  falhar no teste de saúde. `rollback` troca de volta para o anterior.
- `rotate` também aceita `opcode-chatgpt` e `opcode-resource`. Atualize o
  segredo do cliente de chat correspondente e reconecte. O segredo de
  introspecção é atualizado em `mcp.env`. Se sobrar `rotation.pending` após
  falha, reconcilie o segredo no Keycloak, em `credentials.json` e no ambiente
  antes de remover o arquivo protegido.
- O instalador ativa `opcode-doctor.timer` a cada 15 minutos. Falhas de saúde
  ou manutenção acionam `opcode-alert.service` se houver uma URL HTTPS em
  `/etc/opcode-install/alert.url`, somente legível pelo root. O alerta envia
  o evento genérico `opcode_health_or_maintenance_failed`. Veja detalhes em
  `sudo journalctl -u opcode-doctor -u opcode-maintenance -u opcode-alert`.
- Para optar pela manutenção diária, use `sudo systemctl enable --now opcode-maintenance.timer`.
  Ela roda às 03h com atraso de até 15 minutos, pula ciclos ocupados, mantém os
  sete últimos backups automáticos e limpa worktrees publicadas após 30 dias.
  Somente para atualizações previamente autorizadas pelo operador, coloque em
  `/etc/opcode-install` o binário `opcode.next` e, por último, `update.json` com
  `{"sha256":"DIGEST_DO_BINARIO"}`. A próxima manutenção verifica e aplica o
  arquivo. Não há busca de versões pela rede. Para executar o ciclo manualmente,
  use `sudo opcode server maintenance --days 30`.
