# Integrações MCP e LSP

Para expor o Opcode a outro agente, siga o [plugin de delegação](local-plugin.md).
As configurações de cliente abaixo são usadas quando o próprio Opcode consome ferramentas.

Este guia cobre o Opcode como cliente. Para **oferecer o agente** ao
ChatGPT, Claude ou Codex, configure [`opcode mcp serve`](mcp-server.md)
e cadastre o endereço no [cliente planejador](mcp-clients.md). Em servidor
dedicado, o [instalador](installation-server.md) já prepara os clientes OAuth.

No [app](interfaces.md), abra Configurações › Integrações para consultar os
serviços configurados e ativar servidores de linguagem detectados. Para
gerenciar MCP, use `opcode mcp` ou edite o arquivo global.

Quando vários padrões LSP correspondem ao mesmo arquivo, o observador
combina os eventos solicitados. `**/go.mod` exige o nome completo e um
padrão relativo só se aplica dentro da raiz registrada.

## Servidores encontrados

Configurações › Integrações lista em **Encontrados neste computador** os
servidores de linguagem conhecidos (gopls, pyright, rust-analyzer, clangd,
typescript-language-server e outros) que estão instalados no `PATH`, cujo
arquivo de projeto (`go.mod`, `pyproject.toml`, `Cargo.toml`…) existe na raiz e
cuja linguagem nenhum servidor configurado já atende. O botão **Ativar** salva o servidor com o comando e os argumentos do preset; ele liga ao
abrir o primeiro arquivo da linguagem, sem reiniciar. Projetos com o arquivo de
projeto só em subpastas podem definir `lsp` manualmente no JSON global.

## Cadastro de MCP

```sh
opcode mcp add arquivos -- npx -y @modelcontextprotocol/server-filesystem ~/docs
opcode mcp add docs --url https://mcp.example/mcp --header-env Authorization=MCP_AUTHORIZATION
opcode mcp list
opcode mcp remove arquivos
```

Substitua o endereço de exemplo pelo servidor escolhido. Em stdio, use
`--env-from` para credenciais. Consulte `opcode mcp add --help`.

Salvar configurações não inicia automaticamente uma integração nova. As chamadas
MCP seguintes consultam o cadastro atualizado: `list_mcp_tools` enumera os
schemas sob aprovação e `call_mcp_tool` chama somente uma ferramenta descoberta.
Reinicie o aplicativo para aplicar alterações aos servidores LSP ativos.
O cadastro permite desativar uma integração sem apagar sua configuração.
Servidores LSP desativados não são iniciados.

Para chaves de provedores, o formulário também oferece [cofre nativo opcional](native-vault.md),
chave direta e variável de ambiente. O cofre não altera as permissões das ferramentas.

## Credenciais por ambiente

Para MCP HTTP/SSE, cada entrada de `headersEnv` aponta para uma variável contendo
o valor completo do cabeçalho. Para stdio, `envVars` mapeia o nome recebido pelo
processo filho para a variável de origem do ambiente:

```json
{
  "mcpServers": {
    "documentacao": {
      "type": "http",
      "url": "https://mcp.example/mcp",
      "headersEnv": {"Authorization": "MCP_AUTHORIZATION"}
    },
    "servidor-local": {
      "type": "stdio",
      "command": "meu-servidor-mcp",
      "args": ["--stdio"],
      "envVars": {"SERVICE_API_KEY": "MINHA_CHAVE_SERVICO"},
      "disabled": true
    }
  },
  "lsp": {
    "go": {"command": "gopls", "args": [], "disabled": false}
  }
}
```

Defina `MCP_AUTHORIZATION` com o valor completo esperado, como `Bearer …`, fora
do arquivo. As referências são resolvidas em cópias em memória; seus valores não
são gravados ao editar a integração. URLs com credenciais, query string ou
fragmento são rejeitadas. Os campos legados `headers` e `env` continuam válidos,
mas referências de ambiente evitam persistir o segredo no JSON.

Integrações ficam só no arquivo global: um repositório clonado não inicia
processos nem troca credenciais. `lsp`, `mcpServers`, `shell`, `providers`,
`providerProfiles` e `data` em `.opcode/config.json` são ignorados, com aviso no
log. A escrita é atômica, preserva campos desconhecidos e usa permissão `0600`.

## OAuth MCP explícito

Para um servidor HTTP ou SSE configurado com OAuth, use os comandos abaixo.
Evite combinar OAuth com um cabeçalho Authorization manual.

```sh
opcode mcp login NOME
opcode mcp status NOME
opcode mcp logout NOME
```

`status` consulta as credenciais locais e `logout` as remove. Para configurar
o cliente e o retorno local, veja [OAuth MCP](server-and-auth.md).

Nenhum navegador, login ou conexão é iniciado pela simples abertura da lista.
O fluxo usa PKCE/estado e retorno local com prazo; tokens ficam no armazenamento
privado de autenticação, separados do JSON de configurações. A autenticação não
concede permissão para ferramentas MCP nem restaura aprovações de sessões antigas.
