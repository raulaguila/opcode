# Documentação do Opcode

Comece pela [instalação](../README.md#instalar-e-executar) e pelo
[primeiro acesso](daily-workflow.md#primeiro-acesso). Para verificar quais
opções o seu binário aceita, execute `opcode --help` e `opcode help run`.

## Uso diário

| Objetivo | Guias |
| --- | --- |
| Executar, continuar ou auditar uma tarefa | [Fluxo diário](daily-workflow.md) e [modos, contrato e limites](agent-runtime.md) |
| Trabalhar na janela | [Telas e atalhos](interfaces.md) e [raciocínio e cópia](model-and-clipboard.md) |
| Avaliar a delegação com o modelo local | [Nemotron, validação e autocorreção em 100 tarefas](nemotron-plugin.md) |
| Auditar o acesso e manter o plugin | [Proteções, critérios, métricas, atualização e recuperação](plugin-reliability.md) |
| Delegar no projeto local pelo Codex ou Claude Code | [Plugin local e aplicação do diff](local-plugin.md) |
| Administrar fila, modelos, alertas e backups | [Operação da delegação](operations.md) |
| Instalar o servidor completo | [Ollama, Keycloak e HTTPS com o instalador](installation-server.md) |
| Planejar e revisar pelo ChatGPT, Claude ou Codex | [Servidor MCP](mcp-server.md), [clientes](mcp-clients.md) e [instruções para o planejador](../examples/mcp-planner.md) |
| Automatizar | [Saída JSON e códigos de saída](../README.md#automação) |
| Escolher um provedor | [Modelos e perfis](model-selection.md) e [cofre nativo](native-vault.md) |
| Reutilizar uma instalação | [Configuração, migração e histórico](migration.md) e [schema JSON](../cmd/schema/README.md) |
| Acompanhar outra instância | [Observador somente leitura](shared-observer.md) e [servidor e reconexão](server-and-auth.md) |

## Ferramentas e contexto

- [Ferramentas, permissões, processos e rede](tools.md)
- [Navegação, verificações e artefatos](code-tools.md)
- [Contexto, fila, skills e hooks](context-and-extensions.md)
- [Configuração MCP e LSP](integrations-settings.md)
- [Índice e recuperação](retrieval-runtime.md) e [inventário de linguagens](language-support.md)
- [Perguntas e fontes](question-and-evidence-recovery.md)

## Desenvolvimento e validação

- [Produto](../PRODUCT.md), [contrato](../CONTRACT.md), [arquitetura](../ARCHITECTURE.md) e [entrega de eventos](../internal/pubsub/README.md)
- [Dependências](dependencies.md) e [distribuição local](local-release.md)
- [Validação](validation.md), [avaliações](evaluation.md), [integração com APIs reais](../internal/llm/provider/integration/README.md) e [desempenho](performance.md)
- [Correções dos 12 achados e novas medições](correcoes-auditoria.md) e [auditoria original de 4dc6c22](auditoria-4dc6c22.md)
- [Histórico de mudanças](../CHANGELOG.md)

## Registros históricos

Os documentos abaixo preservam as condições e decisões da época. Alguns
comandos e painéis dependiam da antiga interface de terminal. Para trabalhar
hoje, use os guias acima.

- [Evolução de outubro](comparative-evolution.md), [comparação de 29/10](comparison-2026-10-29.md) e [implementação da recuperação](implementation-2026-10.md)
- [Revisão de provedores](provider-ui-review.md) e [protótipos](prototipos/README.md)
- [Ensaios com Ollama](ollama-live-tests.md) e [evidências originais](evidence/)
