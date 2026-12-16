<!-- bridge:product-schema 1 -->
# Opcode — evolução do fork

O Opcode permite perguntar, planejar e executar tarefas em repositórios locais
com modelos locais ou remotos. O comando `opcode` atende ao terminal, scripts
e CI. `opcode app` oferece a conversa gráfica no navegador ou em janela nativa.
O histórico e a configuração são compartilhados por projeto.

## Experiência atual

A [avaliação do plugin](docs/plugin-reliability.md) distingue sucesso nos controles, desempenho de cada modelo e validação humana. O uso recomendado continua supervisionado em Linux.

O operador pode manter verificações de aceitação separadas dos comandos do
executor e permitir até duas correções iniciais. A aprovação permanece com o
usuário. Consulte o [ensaio com o Nemotron](docs/nemotron-plugin.md).

No [plugin local](docs/local-plugin.md), Codex ou Claude Code definem o
plano, delegam a implementação ao Opcode e conferem o resultado. Um segundo
cliente pode revisar a mesma tarefa pelo ID. O operador escolhe os projetos,
se inclui mudanças locais e quando aplicar o diff. O [servidor dedicado](docs/installation-server.md)
é opcional para uso remoto.

O cliente pode fixar a base para inspecionar arquivos em várias chamadas.
Cada pedido de correção invalida a conclusão anterior. O executor e o
revisor opcional recebem o mesmo contrato e feedback da rodada. O histórico
continua disponível ao ajustar limites de operação.

O usuário pode continuar uma conversa por ID ou retomar a última elegível,
enfileirar pedidos sem perder o rascunho e decidir cada aprovação pelo pedido
correspondente. Em automação, o relatório JSON inclui o custo da sessão e
distingue conclusão, trabalho parcial, cancelamento, limite e erro. Checkpoints
Git são opcionais e preservam mudanças preparadas fora da tarefa.

Consulte [Terminal e app](docs/interfaces.md) para os controles disponíveis e
[o contrato](CONTRACT.md) para as garantias de execução.

O [fluxo delegado](docs/mcp-clients.md) permite planejar e revisar na
conversa com ChatGPT, Claude ou Codex enquanto o Opcode implementa e testa
em um servidor Linux. O operador escolhe projetos, modelo, limites e
verificações. As mudanças ficam disponíveis para revisão antes de qualquer
publicação. Cada instalação atende um operador.

O [instalador de servidor](docs/installation-server.md) prepara um host
dedicado com Ollama, dois clientes OAuth e um projeto de demonstração.
O operador configura o DNS, conecta cada chat e valida a primeira tarefa.

## Histórico das propostas e entregas

Os registros abaixo preservam requisitos de etapas anteriores, inclusive
controles da antiga interface de terminal que já foi removida.

O pedido aceito é implementar as oito frentes da comparação com Codaro/Crush:
configuração acessível, chat organizado e fila editável, contexto preventivo,
revisão/undo/redo, sessões e recuperação, ferramentas avançadas, skills/hooks e
avaliações repetíveis. A implementação deve reutilizar a arquitetura existente,
preservar permissões e isolamento, e manter a suíte de testes passando.

A segunda evolução adiciona conclusão verificável, diagnóstico sem inferência,
contexto adaptativo, configurações com origem, interface compacta, diff adaptável,
índice incremental e exploração limitada. Formatação, worktrees e OAuth MCP
continuam explícitos e autorizados. Um servidor loopback optativo mantém sessões
e PTYs vivos entre conexões de clientes autenticados; permissões não são
persistidas, e encerrar o servidor encerra seus processos.

As novas configurações globais usam `~/.opcode/config.json`; o override de
projeto é `.opcode/config.json`. Sem arquivo global compatível, a primeira
inicialização normal cria um template de provedores/preferências, sem rede,
credenciais ou modelo escolhido. Arquivos antigos continuam sendo usados no
próprio caminho e nunca são sobrescritos pelo template.

Credenciais vêm de variáveis de ambiente ou configuração privada. Descobrir
modelos não executa inferência nem baixa pesos. Perguntar/Planejar não recebem
capacidades mutáveis. Executar mantém aprovação e sandbox. Aprovações não são
restauradas do disco nem concedidas por skills, hooks, MCP ou texto do modelo.

A interface deve funcionar por teclado e mouse, preservar rascunhos, manter
leitura durante streaming e comunicar carregamento, vazio, falha e recuperação.
Não há metas de latência ou paridade de qualidade entre modelos estabelecidas.

A conversa mantém a ordem das mensagens públicas e intercala grupos consecutivos
de ferramentas recolhíveis. Diagnósticos permanecem visíveis após perguntas,
respostas humanas e reparos internos.

A estabilidade visual inclui um único composer/rodapé, input de três a oito
linhas conforme o espaço, foco exclusivo dos diálogos e catálogo com busca,
modelo ativo e paginação visíveis. Redimensionar ou consultar seletores preserva
o rascunho. Erros de LSP são avisos curtos e acionáveis; stderr bruto não chega
ao terminal. Durações de respostas usam os timestamps em segundos armazenados.

Identidade pública: **Opcode**, módulo `github.com/raulaguila/opcode`, branch
`develop`. A instalação documentada usa o checkout ou `go install ...@develop`.
Distribuições e releases só são anunciadas quando publicadas. A licença original
e a referência de proveniência ao OpenCode original são preservadas.

O fluxo diário inclui `/setup`, `/contract`, `/local-status` e `/worktrees`,
com configuração offline pela CLI. Resultado parcial é distinto de conclusão.
A validação de fixtures mede seus critérios declarados, não uma taxa geral de
qualidade do modelo. Ver [guia diário](docs/daily-workflow.md).


A evolução de recuperação/contexto inclui prompts por modo/protocolo/janela,
compactação de lotes concluídos, estimativas calibradas e origem de contexto,
parsers locais em 26 perfis de linguagens, mapa estrutural, leitura/hash/páginas estáveis,
memória pesquisável por projeto, índice administrável e descoberta compartilhada.
Embeddings locais são opcionais e não baixam modelos; o LSP inicia sob demanda.
Controles avançados ficam em painéis `/index`, `/runtime` e `/context` para manter
o chat compacto. Recibos validam ações explícitas e patches podem ser pré-visualizados.
A avaliação compartilhada diferencia medidas nativas de declarações de adapters;
não há conclusão de que o Opcode supera Codaro/Crush em qualidade geral.

A evolução comparativa acrescenta drivers de avaliação Codaro/Crush, comparação
de condições e métricas ausentes explícitas, além de medição do ranking sem
inferência. Citações são conferidas contra caminho, intervalo entregue e hash
atual; leituras iniciais preservam seus recibos. Isso não comprova a interpretação
semântica da resposta. Perguntas agrupadas aceitam seleção múltipla, texto livre
e revisão antes de enviar. O seletor usa busca aproximada, preserva seleção e
catálogo e consulta metadados individuais com cancelamento, sem inferência.
`doctor --languages` orienta configuração de LSP sem instalar/iniciar servidores.

A revisão de usabilidade separa reparos da aplicação de mensagens humanas,
expõe parâmetros em permissões genéricas, reserva diagnósticos técnicos para
`/error` e separa atalhos de edição e navegação. O catálogo prioriza atual,
favoritos e recentes; a paleta usa o estado da tarefa. Formulários oferecem
opções tipadas e argumentos por linha. `/task` reúne o trabalho e `/context`
oferece acesso ao orçamento, índice, alocação e diagnóstico. A apresentação tem
prosa com largura configurável (total por padrão), ações visíveis, tempo
decorrido, prévia de temas e notificações
optativas. Essas mudanças não concedem capacidades nem alteram os gates de
citação, conclusão ou permissão. Ver [interface](docs/interfaces.md).

As aprovações começam em Recusar e aceitam Esc ou clique no botão; o escopo
continua exato. O editor externo devolve um rascunho. Conexões mostram seu estado
ativo, e catálogos não são apresentados como testes de qualidade. Planos podem
ser ajustados ou continuados após confirmação explícita de modo. Painéis têm
navegação de volta, contexto começa pelo resumo e sessões mostram recência e
prévia humana. Código e tabelas usam a largura disponível sem alargar os blocos
de prosa da mesma resposta. Temas claro/escuro e NO_COLOR mantêm marcadores de
seleção visíveis. Ver os limites e evidências em docs/evidence.

Os diagnósticos avançados registram preparação, reutilização de fontes e latência
até o primeiro conteúdo sem guardar os textos. Conversas com o mesmo modelo local
para título e resposta recebem um título curto da primeira mensagem, evitando uma
inferência auxiliar. O usuário pode selecionar um modelo separado para títulos.


A revisão dos menus usa geometria única para desenho/cliques e ações antes das
categorias. Limites de contexto iguais têm apresentação compacta, mantendo
origem e limite efetivo nos detalhes. Apenas evidência explícita de embeddings
exclui um modelo da seleção de conversa; capacidades/hospedagem desconhecidas
continuam desconhecidas. Campos opcionais em formatos não reconhecidos não
descartam o catálogo ou um contexto válido. Fontes citadas ficam agrupadas, com
caminhos e intervalos completos para cópia e prévia protegida. As referências
inline não são abreviadas, preservando também a seleção de texto.

Raciocínio associado à resposta fica em Raciocínio do modelo antes dela. Código direto ou
em listas tem superfície própria e cabeçalho de linguagem, sem modificar cópia
ou fonte. A seleção de modelos separa destaque de navegação e marcador Em uso;
legendas de navegação têm estilo secundário com contraste, preservando estados
e decisões de permissão. Visões gerais do projeto combinam arquivos básicos e
busca limitada por implementação; fontes preparadas não significam inspeção
completa nem dispensam novas ferramentas quando faltam fatos.


A investigação de fluxos usa os termos da tarefa e até três pistas distintas
para obter uma nova fonte, sem aumentar o limite de leituras. O índice favorece identificadores dentro de
perguntas naturais. Preparação automática resume apenas arquivos lidos no turno;
referências de símbolos completos exigem intervalo entregue e hash coincidente.
O histórico bruto, leituras nativas, e recibos permanecem
preservados. A explicação distingue contrato, implementação e inferência.
Listas simples não ganham separadores por quebra visual. As ações da resposta
expõem largura total/leitura confortável. Fontes mostram o estado registrado
na geração e mantêm referências indisponíveis; isso não é revalidação atual nem
prova de interpretação. Processos recolhidos resumem falhas e saídas parciais
quando registradas nos resultados reais.
As avaliações de explicação acrescentam relações explícitas entrada/retorno e
recusam inversões na fixture, sem juiz por modelo ou custo adicional no chat.
Consulta de fontes compartilha o reconhecimento do validador, mantém estado por
ID da mensagem e relê a prévia por Ctrl+R nas mesmas permissões. Opções longas
mostram início e final e identificam F2 detalhes; processos concluídos sem falhas
usam estilo secundário. Não há novas dependências, painéis ou configurações.

Pedidos gerais de revisão de código recebem buscas separadas por implementação e testes,
com até duas leituras em cada consulta, além dos caminhos explicitamente pedidos
ou do contexto básico de fallback. O índice favorece corpos de funções/métodos e
prioriza arquivos de testes na busca correspondente. O prompt exige conferir se
a proteção já existe e sustentar cada recomendação com implementação, chamadores
e testes disponíveis; hipóteses ficam como investigação, não implementação
prescrita. Rotas temáticas mais específicas e fluxos mantêm sua prioridade.
Essa preparação limitada não equivale a uma auditoria completa nem
executa testes. O plano expandido usa a mesma superfície e divisória das perguntas,
com progresso e etapa ativa; sessão e controles completos permanecem em `/task`.
