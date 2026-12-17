# Mapa do código

## Da solicitação ao resultado

1. [main.go](main.go) chama a CLI. [cmd/root.go](cmd/root.go) interpreta o pedido, o modo, os limites e a sessão. Os demais comandos ficam em [cmd](cmd/).
2. [internal/app](internal/app/) conecta armazenamento, modelo, ferramentas e permissões. A execução sem interface produz um [resultado estruturado](internal/format/format.go).
3. [internal/llm/agent](internal/llm/agent/) prepara o histórico, recebe a geração, agenda ferramentas e processa instruções enfileiradas. [internal/llm/provider](internal/llm/provider/) adapta cada protocolo.
4. [internal/permission](internal/permission/) trata aprovações. [internal/llm/tools](internal/llm/tools/) implementa operações em arquivos, processos e índices. A configuração do isolamento fica em [shell](internal/llm/tools/shell/).
5. [internal/workflow](internal/workflow/) registra o modo, o plano, os arquivos e as verificações. [internal/review](internal/review/) guarda as alterações usadas na revisão e reversão.

## Estado e interfaces

O [banco SQLite](internal/db/connect.go) usa migrações em [internal/db/migrations](internal/db/migrations/). As tabelas de sessões e mensagens guardam a conversa. A tabela `agent_workflows` associa o estado da tarefa à raiz do projeto. As preferências de sessão ficam em um [catálogo local](internal/session/catalog.go).

O [desktop](internal/desktop/) serve a interface em loopback. A [API de sessões](internal/server/) atende os comandos `serve` e `attach`. As duas interfaces compartilham serviços da aplicação e têm rotas e autenticação próprias.

## Delegação MCP

O [serviço de delegação](internal/delegation/service.go) recebe o contrato, mantém a fila e registra o estado de cada tarefa. O [executor](internal/delegation/worker.go) inicia outro processo do Opcode em uma worktree. O host exporta a revisão para executar cada verificação separadamente.

A [aplicação local](internal/delegation/local.go) confere a base antes de aplicar o diff. A [publicação Git](internal/delegation/approval.go) exige autorização local para cada etapa. O [transporte](internal/delegation/transport.go) atende stdio ou HTTP. Os arquivos da instalação dedicada ficam em [deploy/mcp](deploy/mcp/).
