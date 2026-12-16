# Usar o Opcode com ChatGPT, Claude e Codex

Em novos contratos peça a versão 2 com escopo explícito. Use `task_result`
com `round` para histórico e `get_diff` com `from_round` para comparar correções.
Veja [evidências por critério](plugin-reliability.md#3-revisar-o-contrato).

Peça ao planejador exemplos com saídas esperadas e um controle negativo.
Confira `validation_checks` e `auto_repair_rounds` em `list_projects`. Só envie
`request_changes` ao final, com o critério, a entrada e a divergência observada.
Revise as asserções realmente executadas, mesmo se o modelo declarar sucesso.

Para usar o diretório do seu computador, comece pelo [plugin local](local-plugin.md).
O Codex e o Claude Code podem compartilhar a tarefa pelo ID. A instalação
do plugin nas CLIs não habilita automaticamente o acesso dos sites ao disco.

Para conectar remotamente, prepare o [servidor](mcp-server.md) e escolha o endereço conforme o cliente.
Para o ChatGPT e o Claude na web, neste guia usaremos
`https://opcode.example.com/mcp`. Substitua pelo domínio real, inclusive
no recurso OAuth. Uma conta de chat não configura o modelo executor. O servidor
pode usar Ollama ou um provedor configurado separadamente.

A [instalação automática](installation-server.md#4-conectar-chatgpt-e-claude)
cria `opcode-chatgpt` e `opcode-claude`. Selecione um cliente já registrado
e configure seu segredo na tela de autenticação de cada plataforma. Faça login
com `operator`. O cliente `opcode-resource` é reservado à introspecção.
O Claude exige a porta pública **443**. Use a URL sem porta explícita.

## ChatGPT na web

Consulte a [disponibilidade e as permissões do workspace](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt).
A documentação da OpenAI descreve o suporte completo a MCP para Business,
Enterprise e Edu. Você precisa de permissão para cadastrar o servidor e usar
ações de escrita. Acesso somente de leitura permite inspeção, mas impede
`create_task` e novas rodadas.

1. Em **Plugins**, use **+** e **Add custom MCP server**. Dê o nome Opcode.
2. Em **Connection**, informe a URL pública completa. Selecione OAuth e configure
   o cliente no seu provedor de identidade conforme a tela de conexão.
   Se a URL de retorno informada diferir da inicial, execute
   `sudo python3 scripts/install_opcode.py --set-chatgpt-redirect URL`
   no servidor instalado antes de iniciar a autorização.
3. Autentique o operador mapeado em `oauth.subject`. Revise as ferramentas
   descobertas e mantenha as confirmações de escrita. Teste em conversa privada
   antes de decidir a distribuição.
4. Selecione o Opcode na conversa. Comece com o [teste de acesso](#teste-de-acesso).
   Restrinja o acesso ao operador dessa instalação.

## Claude na web ou no Desktop com conector remoto

Na página **Connectors**, escolha **+ Add** e **Add custom connector**.
Informe o endereço HTTPS completo, selecione OAuth e escolha uma forma de
registro aceita pelo provedor de identidade. Conclua a conexão com a conta do
operador. Em organizações pode ser necessário habilitar o conector no espaço
de trabalho. Siga o [guia da Anthropic](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)
para configurar o retorno e o registro do cliente. O conector remoto precisa
alcançar o servidor a partir da infraestrutura do Claude.

## Claude Code

Se já instalou o [plugin local](local-plugin.md), pule o cadastro manual para evitar conexões duplicadas.

Os comandos de terminal a seguir pressupõem um cliente OAuth compatível
com o provedor configurado. O instalador provisiona retornos para os dois
chats web. Para Claude Code e Codex, registre clientes apropriados no provedor
ou use as alternativas locais descritas abaixo.

Com o [cliente MCP do Claude Code](https://code.claude.com/docs/en/mcp),
cadastre o servidor HTTPS e conclua a autorização em `/mcp`.

```sh
claude mcp add --transport http opcode https://opcode.example.com/mcp
claude mcp list
```

Como alternativa local, numa máquina Linux com o Opcode e as permissões
necessárias, delegue ao processo stdio.

```sh
claude mcp add --transport stdio opcode -- /usr/local/bin/opcode mcp serve --stdio --config /etc/opcode/server.json
```

Para um cliente que leia `mcpServers` e inicie processos locais, adapte
[este exemplo stdio](../examples/mcp-stdio.json). Não compartilhe `stateDir`
entre processos stdio e um serviço HTTP simultaneamente.

## Codex

Se já instalou o [plugin local](local-plugin.md), pule o cadastro manual para evitar conexões duplicadas.

Para OAuth, adicione a seção do [exemplo TOML](../examples/codex-mcp.toml)
a `~/.codex/config.toml` e atualize a URL. Execute `codex mcp login opcode`
e confira `codex mcp list`. Para uma instância HTTP local independente, use a seção abaixo no lugar da
remota e forneça ao Codex a mesma variável de ambiente do servidor.

```toml
[mcp_servers.opcode]
url = "http://127.0.0.1:4097/mcp"
bearer_token_env_var = "OPCODE_MCP_TOKEN"
```

Consulte a [referência MCP do Codex](https://developers.openai.com/codex/mcp/)
para configurar stdio ou restringir as ferramentas disponíveis.

## Teste de acesso

Peça primeiro uma operação sem edição.

> Use o Opcode para listar projetos. Inspecione demo e leia o README, se
> existir. Informe a base Git e as verificações exigidas. Aguarde meu pedido
> antes de criar uma tarefa.

Depois, em um projeto de teste, use as [instruções de planejamento](../examples/mcp-planner.md)
e um pedido delimitado.

> Planeje e delegue ao Opcode a criação de uma seção de instalação no README.
> Ela deve incluir os requisitos e o comando de teste do projeto. Confira o
> diff e os resultados. Se faltar algum requisito, peça uma correção na mesma
> tarefa. Deixe a mudança em revisão, sem commit ou push.

Guarde o `task_id`. A tarefa HTTP continua no servidor entre mensagens.
Confira `round`, `revision`, `feedback` e `evidence` no resultado de cada
correção. Após um cancelamento, aguarde uma nova orientação do usuário.
Para arquivos do projeto, reutilize `base` entre as leituras. Para arquivos
da implementação, use `task_id` sem `base`.

Quando voltar, peça para retomar pelo ID ou consultar `list_tasks`. A
atualização automática da conversa depende do cliente.

## Diagnóstico

| Sintoma | O que conferir |
| --- | --- |
| Nenhuma ferramenta | URL com `/mcp`, certificado, descoberta OAuth, autorização e atualização do catálogo do cliente |
| HTTP 401 | Histórico de login, segredo de introspecção, `iss`, `sub`, `aud`, `scope` e relógio do servidor |
| HTTP 403 | Host público, presença de Origin ou parâmetros na URL |
| HTTP 429 | Diminua consultas simultâneas e aguarde antes de repetir |
| `create_task` indisponível | Permissão de escrita do cliente e política do workspace |
| Tarefa em `failed` | Leia `task_result`, confirme o modelo, as ferramentas, o isolamento e as dependências offline |
| Publicação recusada | Verifique `publish`, estado, ID, SHA, validade da aprovação e o único destino de `origin` |
