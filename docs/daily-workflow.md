# Configurar e trabalhar com o Opcode

Para planejar com Codex ou Claude Code e deixar o Opcode executar as edições,
use o [plugin local](local-plugin.md). Para continuar uma entrega em outra
conversa, informe o `task_id` e peça uma revisão contra os critérios originais.

Em projetos com [autocorreção](plugin-reliability.md#autocorreção-limitada),
aguarde as tentativas automáticas. Confira `task_result` com cada `round`, o
resultado dos testes independentes e o diff final antes de aplicar.

Para [delegar a partir do chat](mcp-clients.md), guarde o `task_id`. Use
`task_status` para acompanhar e `task_result` com `get_diff` para revisar.
Se a conversa mudar, `list_tasks` recupera os IDs em páginas de 50. Para
cada correção, compare o último feedback, a rodada, o diff e os checks. Um
cancelamento encerra a tentativa e não autoriza aplicar um resultado antigo.

## Primeiro acesso

Ao iniciar, o Opcode cria `~/.opcode/config.json` quando ausente: preserva o JSON
global antigo no novo arquivo privado, mantendo o original, ou usa um template
se nenhuma configuração global existir. Não sobrescreve o destino nem baixa modelos. A configuração opcional do projeto fica em
`.opcode/config.json`; os formatos anteriores continuam funcionando no próprio
caminho. `doctor` e os comandos de leitura de configuração não criam o template.

A cada abertura normal, `~/opcode/config.example.json` é criado se estiver
ausente, como referência independente da configuração ativa. Ele contém apenas
exemplos, sem copiar seus ajustes ou suas chaves; alterações que você fizer nele
são preservadas. Para aplicar uma opção, edite `~/.opcode/config.json` ou use
`/settings` — o arquivo de exemplo não é carregado pelo aplicativo.

`opcode --reset` guarda o JSON global anterior em `~/.opcode/config-backups/`,
recria a configuração ativa com os padrões e, sem pedido, termina. Funciona mesmo
com JSON inválido. O caminho do backup é informado no terminal; para desfazer,
feche a aplicação e restaure essa cópia em `~/.opcode/config.json`. O backup pode
conter credenciais e tem permissão 0600. Encerre outras instâncias antes do reset.
Configurações de projeto e variáveis de ambiente continuam se aplicando;
histórico, bancos e arquivos de trabalho são preservados. `--help` e `--version`
não fazem o reset, mesmo quando combinados com a flag.

Sem modelo, `opcode app` abre em **Nova conexão**: escolha um ponto de partida,
teste o catálogo com `Ctrl+T`, salve com `Ctrl+S` e escolha o modelo com
`Ctrl+O`. O comando `opcode` usa o que for salvo ali. O comando e o app estão
descritos em [Terminal e app](interfaces.md).

No dia a dia, peça pelo comando:

```sh
opcode "corrija o teste que falha em internal/app"
opcode continue "agora rode o lint e corrija o que ele apontar"
opcode continue ID "revise o que mudou"     # uma conversa específica
opcode --mode ask "explique como a fila de mensagens funciona"
```

Num terminal, cada passo aparece numa linha, e aprovações (`[s/N]`) e perguntas
do agente (escolha numerada ou texto livre; `Enter` aceita a primeira opção)
são respondidas ali. Num pipe, em CI ou chamado por outro agente, ninguém
responde: as alterações exigem `--approval sandbox` ou `--approval auto`, e as
perguntas viram suposições registradas pelo agente. `continue` não repete ações
nem restaura aprovações; sem conversa anterior, começa uma nova.

No app, o modo e o modelo ficam na barra inferior e abrem seus seletores ao
clicar; `/` oferece as ações mais usadas e `Ctrl+K` a busca por todas. Perguntas
usam painel destacado, aguardam seleção ou texto explícito e não concedem
autorização para ferramentas.

Confira os serviços de linguagem com `opcode doctor --languages --json` e
consulte [integrações](integrations-settings.md) para configurar um servidor.
`opcode doctor --check-provider` consulta o catálogo. `--probe-model` faz uma
inferência com uma ferramenta inerte e pode consumir tokens.

Quando quiser complementar um pedido em andamento no app, mantenha o modo e
a aprovação atuais. Com o editor vazio, `↑` recupera o último item da fila
para edição e `Delete` o remove. Um texto novo digitado durante o envio é
preservado. Veja [atalhos e limites](interfaces.md).

## Resultado esperado da tarefa

Defina o contrato com `--task-kind explain|plan|change|verify`, arquivos relativos
em `--target`, critérios em `--accept` e verificações configuradas em `--check`.
O contrato fica salvo na tarefa e respeita o modo e as permissões atuais.
No app, `/task` exibe o plano. Explicar restringe as ferramentas à leitura; Verificar
recusa edição, shell livre e integrações opacas, mantendo `run_checks` com suas
aprovações normais. Os checks do contrato exigem recibos da revisão atual.
Arquivos e critérios são orientações, não uma prova automática de correção
semântica nem uma lista adicional de caminhos autorizados.

Na CLI:

```sh
opcode -p 'Corrija a soma em counter.py' --task-kind change \
  --target counter.py --accept 'Preservar a assinatura da função'
opcode -p 'Execute a verificação configurada' --task-kind verify --check test
```

`--target`, `--accept` e `--check` são repetíveis. `--check` recebe um nome de
`checks` no JSON, nunca um comando arbitrário. Aprovações continuam necessárias;
`--task-kind` não equivale a `--auto-approve`.

Uma alteração sem checks configurados é trabalho parcial: os arquivos podem
estar corrigidos, mas não há validação aprovada. A interface informa isso em vez
de declarar conclusão ou exigir que o modelo invente uma verificação.

## Configuração e diagnóstico

```sh
opcode config path
opcode config validate
opcode config validate --file /caminho/config.json
opcode config show --redacted
opcode config migrate --file /caminho/config.json
opcode doctor
opcode doctor --ollama-status
```

`validate` verifica JSON e campos conhecidos sem rede nem credenciais. Erros de
tipo apontam o campo; erros de sintaxe apontam linha/coluna, sem imprimir valores.
Campos desconhecidos são preservados. `show` exporta somente valores permitidos
e suas origens, omitindo chaves, URLs, comandos e campos arbitrários.

`migrate` é explícito, adiciona `schemaVersion: 1` no mesmo arquivo e cria antes
um backup exato, privado, em `.opcode/config-backups` ao lado dele (ou
`config-backups` dentro da pasta `.opcode` existente). O backup pode conter
credenciais antigas: permanece na área privada protegida das ferramentas. Para
reverter, restaure esse arquivo no caminho original. Repetir a migração não cria
outra cópia; configurações sem versão continuam aceitas. Versões futuras são
recusadas em vez de regravadas. Não há migração automática destrutiva.

`opcode doctor --ollama-status` consulta a alocação do Ollama sem carregar
modelos. No app, `/context` mostra o orçamento efetivo. Um limite temporário
aprendido após falta de memória pode reduzir o contexto do próximo pedido.

## Git e projetos isolados

Confira `git status` e `git diff --cached` antes de executar uma tarefa.
Para trabalhar em uma worktree já existente, use `opcode -c /caminho "pedido"`.
As aprovações da sessão anterior não acompanham esse novo processo.

`/changes`, `/undo` e `/redo` atuam nas edições registradas pelo agente.
`git diff` também mostra alterações manuais. Se ativar `runtime.checkpoints`,
um arquivo da tarefa já preparado no índice impede o checkpoint. Outros
arquivos preparados ficam fora do commit. Veja [limites](agent-runtime.md).

## Auditar o projeto

`opcode -p /auditoria` (ou `opcode -p /audit`) percorre os arquivos
elegíveis das linguagens atendidas pela auditoria. O programa divide arquivos
grandes em partes e mantém a versão lida para a revisão. Testes e código gerado
ficam de fora. Confira a cobertura e as falhas de leitura no relatório.

As etapas, em ordem:

1. **Verificações e analisadores:** no modo Executar, roda os checks configurados
   e, se instalados, `go vet`, `golangci-lint`, `ruff` e `eslint`, com a aprovação
   de sempre.
2. **Varredura:** três passadas por arquivo, cada uma atrás de um tipo de defeito:
   crashes, erros perdidos, segurança e concorrência. Cada achado precisa citar o
   trecho e a linha; o programa confere no arquivo e descarta o que não estiver
   lá, além de alegações de erro de compilação.
3. **Revisão** de cada achado de severidade alta produzido pelo modelo. Uma
   confirmação o mantém como médio e revisado. Uma refutação o retira da lista.
   Sem veredito válido, o achado permanece como médio e sem revisão, e a
   auditoria fica parcial. Só achados de analisadores mantêm severidade alta.

Para revisar com um modelo mais forte que o da varredura, configure
`agents.review`.

Repetir a auditoria só pergunta ao modelo sobre o que mudou. O relatório resumido
fica na conversa, com repetições agrupadas; o completo e os dados ficam em
`.opcode/audit/` (`report.md`, `findings.json`, `refused.json`). Para dispensar um
achado de vez, copie a chave dele, listada no fim de `report.md`, para
`.opcode/audit/ignored.txt`.

Respostas ausentes podem deixar a auditoria parcial (saída 2).
Use `Ctrl+C` para interromper a CLI. Pedir "analise o código" em texto livre não dispara a auditoria.

Para medir uma mudança na auditoria, `scripts/audit-bench` roda tudo sobre um
projeto com bugs plantados e dá acertos e achados errados:

```bash
go run ./scripts/audit-bench -bin ./opcode -config .opcode.json -v
```
