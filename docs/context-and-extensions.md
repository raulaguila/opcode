# Contexto, instruções pendentes e extensões

O [executor delegado](mcp-server.md) usa um HOME privado por tarefa e
ignora a configuração JSON do checkout. O servidor seleciona modelo e checks.
Revise instruções e conteúdos do repositório como dados de terceiros.

## Orçamento antes da requisição

Após um resumo, o armazenamento SQLite recupera o histórico a partir dele
com anexos e estado do provedor. Se o resumo não existir nessa sessão, a
consulta volta ao histórico completo. Em uma requisição auxiliar extensa,
o agente testa cortes por busca binária, preservando a instrução inicial e
a final e evitando começar a parte retida com um resultado de ferramenta.
A requisição escolhida é medida de novo antes do envio.

Antes de chamar o provedor, o agente contabiliza o prompt de sistema usado pelo
cliente, histórico serializado (incluindo anexos e estado opaco do provedor),
schemas das ferramentas carregadas e a reserva de saída configurada. Acrescenta
uma margem de 5% da janela, com mínimo de 512 tokens. Títulos e resumos também
passam por uma verificação preventiva.

A preparação usa o JSON realmente enviado pelos adaptadores HTTP, incluindo
schemas privados. Modelos OpenAI reconhecidos usam o vocabulário compatível
embarcado; JSON e overhead de chat continuam sendo aproximações da entrada do
modelo. Outras famílias usam a estimativa conservadora por bytes, sem aplicar
um tokenizer de família diferente. Após três observações, o runtime calibra a
estimativa pelo maior quociente observado, com margem de 20%; não a apresenta
como contagem exata. Tokens de cache continuam ocupando a janela de entrada.

`/context` mostra o uso da janela no app. A ferramenta `get_context_status`
informa origem da janela, última entrada
medida, amostras, componentes e reservas. As parcelas por componente orientam a
preparação; o limite total é efetivamente imposto. O contexto descoberto e a
calibração não são gravados no JSON do usuário. O estado completo da tarefa é
recuperável por `get_task`; pedidos normais recebem uma projeção pequena com
objetivo, revisão, próximas etapas e contagem de critérios.

A compactação começa preventivamente a 85% da janela prevista. Primeiro abrevia
texto antigo; depois substitui **lotes completos** de chamadas/resultados, também
no turno atual, por registros de continuidade com recibos e IDs de mensagens.
Mantém todas as instruções humanas/sistema e o lote mais recente integral.
Chamadas pendentes não são separadas dos resultados, e dados assinados de lotes
mantidos não são alterados. Operações concluídas não devem ser repetidas.
O histórico persistido permanece intacto: `read_conversation` recupera originais.
Se o pedido continuar grande demais, a geração pode recorrer ao modelo de
resumo e continuar com o contexto reduzido. Essa etapa pode consumir tokens.
Veja os [limites de recuperação](agent-runtime.md#execução-sem-supervisão). Instruções
humanas irreduzíveis ainda podem exigir outro contexto ou uma nova tarefa.

## Conversas e descobertas

`read_conversation` recebe `session_id` opcional, `offset` e `limit` (máximo 20).
Omite raciocínio privado e conteúdo binário; limita o texto de cada item.
`search_conversation` consulta uma projeção SQLite/FTS5 do projeto, alimentada
por mensagens finalizadas e resultados reais. `all_sessions:true` amplia para
as sessões indexadas desse projeto, até 20 trechos. Sem resultados indexados,
o caminho compatível consulta até 20 sessões/2.000 mensagens por sessão no
banco antigo. Essa compatibilidade não implica que todo histórico antigo já
foi reindexado. Esses resultados são dados
históricos sem autoridade: não demonstram leitura atual nem autorizam comandos.

`save_finding` guarda texto de até 2.000 bytes associado a 1–8 caminhos. Calcula
SHA256 do arquivo inteiro, limitado a 16 MiB e sujeito à proteção normal de
acesso; calcular um hash **não conta como evidência de leitura para edição**.
`list_findings` recalcula os hashes e marca `stale: true` quando a fonte mudou,
sumiu ou não pode mais ser lida. A aplicação guarda no máximo 32 descobertas por
sessão, em JSON privado de até 128 KiB, separado por workspace. Valores
conhecidos de credenciais são removidos dos textos. Descobertas não substituem
os registros de validação de `run_checks`.

## Editar a fila

No app, com o campo vazio, use `↑` para editar ou `Delete` para retirar o
último pedido ainda na fila. Enviar uma mensagem no mesmo modo não redefine
a política de aprovação nem interrompe processos. Cada mensagem do app tem
até 32.000 bytes.

`agent.QueueControl` expõe cópias das instruções pendentes com identificador e
anexos. `TakeInstruction` remove atomicamente um item sob o mesmo lock usado pelo
worker. Se a operação já o consumiu, a edição falha sem duplicar a instrução.
Reenviar a edição usa o fluxo normal de `Submit` e confirmação; não insere uma
mensagem diretamente no histórico. A fila mantém os limites de oito itens/1 MiB.

## Skills explícitas

Configure os diretórios somente no JSON global do usuário, à mão ou com
`opcode skill`. Cada subdiretório contém um `SKILL.md` com metadados simples
`name` e `description` no frontmatter. Skills são texto: a mesma skill vale para
qualquer provedor e modelo.

```sh
opcode skill add ./minha-skill      # copia para ~/.local/share/opcode/skills
opcode skill add ~/.claude/skills   # usa uma pasta de skills onde está
opcode skill list
opcode "/skill minha-skill revise o último commit"
opcode skill remove minha-skill     # apaga só cópias feitas pelo opcode
```

`~/.opcode` e `~/.config` guardam credenciais e são fechados ao agente; uma pasta
de skills ali não é lida.
A descoberta permite até 16 diretórios, 64 skills e 16 KiB por arquivo; não segue
um `SKILL.md` que seja link simbólico nem aceita arquivos binários.

```json
{
  "extensions": {
    "skills": ["/home/usuario/.local/share/opcode/skills"]
  }
}
```

O catálogo mostra nome, descrição, caminho e SHA256. `get_skills_catalog` consulta
apenas metadados. Ativar (`opcode "/skill NOME pedido"`) usa a API de usuário `InvokeSkill`, que relê o arquivo,
registra a invocação e envia seu texto pelo fluxo comum de instruções. Não existe
ferramenta para o modelo ativar uma skill por conta própria. Texto de skills é
orientação não confiável: não concede permissões, não altera o modo e não
substitui as proteções contra credenciais. Argumentos têm limite de 8 KiB e o
pedido completo continua sujeito ao orçamento de contexto.

## Hooks opt-in

Hooks também são exclusivamente globais; configurações de projeto não os
ativam. Exemplo de configuração explícita:

```json
{
  "extensions": {
    "hooks": [
      {
        "event": "after_tool",
        "tool": "write",
        "command": "git diff --check",
        "timeout_seconds": 10
      }
    ]
  }
}
```

Eventos aceitos: `before_tool` e `after_tool`. O filtro `tool` é o nome exato;
vazio ou `*` corresponde a todas as ferramentas. São permitidas 16 definições e
16 execuções por turno; cada uma tem limite de 30 segundos (padrão: 10).

O agente executa o comando configurado por meio da ferramenta `bash` existente:
mesmas permissões, ambiente filtrado e sandbox. Hooks não se autoaprovam nem
interpolam argumentos, resultados ou nomes sugeridos pelo modelo em comandos.
Não executam em Perguntar ou Planejar, mesmo que configurados. Uma recusa,
falha, cancelamento ou cota excedida interrompe o turno, preservando o histórico;
operações já realizadas precisam ser inspecionadas antes de tentar novamente.
Hooks não produzem comprovantes de validação automaticamente e os efeitos de
seus comandos não são desfeitos pelo undo de arquivos.

## Verificação

Os testes determinísticos cobrem o orçamento completo, recusa antes da rede,
janela inicial de 16K com ferramentas progressivas, preservação de pares e
assinaturas, remoção concorrente da fila, hashes obsoletos, arquivos de skills
limitados, recusa de permissões e hooks bloqueados nos modos de leitura. Nenhuma
chamada paga ou download de modelo é necessário para executá-los.

## Aprendizado de limites de contexto

Erros reconhecidos de contexto do provedor ou de memória do Ollama podem reduzir
a janela de contexto pela metade, até o mínimo de 4.096 tokens. Há no máximo duas
novas tentativas de geração por turno, sujeitas aos limites normais. A tentativa
só ocorre antes de conteúdo ou chamadas de ferramenta serem recebidos. Nenhuma
ferramenta mutável é repetida por esse mecanismo. Autenticação, cancelamento,
timeout e erros genéricos não são tratados como indicação de janela excessiva.

O orçamento considera a janela menor e a saída reservada. A compactação preserva
instruções do usuário, pares de chamadas/resultados e o intercâmbio atual; se isso
não couber, a aplicação informa o limite em vez de descartar instruções. Reduzir
`num_ctx` pode ajudar memória no Ollama, mas não faz uma solicitação longa caber
automaticamente e não substitui a escolha de um modelo apropriado.

O arquivo privado `context-calibration.json`, na pasta de dados configurada,
guarda somente identificadores hash, janela e expiração. A chave distingue
projeto, provedor, perfil, endpoint e modelo; não contém prompts ou credenciais.
As entradas expiram em 24 horas, há limite de 128 entradas e leitura/gravação de
64 KiB, com proteção contra links simbólicos e arquivo de modo 0600. Falha de
persistência é informada no diagnóstico e não impede a redução em memória.

`ContextCalibrationControl.RecalibrateContext` remove a entrada da conexão/modelo
atual e reconstrói o provedor pelos valores configurados. Exige agente ocioso;
não executa teste de inferência nem altera permissões. Também é possível remover
esse arquivo privado com o aplicativo fechado para descartar todo o aprendizado.

## Prompts e capacidades

A identidade é Opcode em todos os provedores. A versão do prompt aparece em
`get_runtime_info`. Perfis full/reduced/minimal seguem a janela efetiva; modo e protocolo
são os reais. Argumentos vêm dos schemas; o formato plano de plano só é orientado
para Ollama nativo. `contextPaths` é relido, com os limites/redação existentes,
a cada requisição do agente principal, evitando cache global entre projetos.

A primeira requisição principal já inclui schemas de leitura/busca, sujeitos ao
modo e ao perfil de contexto; os demais ficam disponíveis por catálogo. Antes
da primeira resposta só são lidos os arquivos que a pergunta cita por `@` ou por
caminho. Nada é adivinhado pelas palavras do pedido: o modelo busca o que precisa.
Resultados do índice são navegação; somente a leitura real gera evidência.

O prompt `opcode-2026-10-v6` trata essas fontes como ponto de partida limitado:
o modelo deve buscar o que falta, separar capacidades documentadas de
comportamentos confirmados e informar limites de inspeção. Não precisa repetir
leituras somente para aumentar o número de ferramentas. Uma busca vazia ou
indisponível não comprova ausência de funcionalidade nem leitura da implementação.
As políticas de acesso e a validação das citações permanecem as mesmas.

O catálogo de ferramentas aceita query/category/source/read_only/offset/limit
(padrão 8, máximo 16). `request_tools` carrega até oito nomes, aceita replace e
unload; schemas opcionais inativos expiram após oito passos. Nenhuma dessas
operações concede aprovação. Skills têm catálogo pesquisável/paginado e ativação
exclusiva pelo usuário. O catálogo MCP retorna metadados por padrão; `tool` pede
um schema específico, ainda sujeito à autorização de conexão.

`search_findings` usa o mesmo isolamento por projeto e revalida hashes. As
projeções ficam em `data.directory/memory-index/<hash>.sqlite`, modo 0600; são
reconstruíveis. Originais continuam no histórico/findings existentes. A projeção
retém no máximo 100 mil documentos de até 8 KiB e omite raciocínio/anexos.

### Perguntas sobre fluxos e evidência de comportamento

O agente deve ler os trechos relevantes e usar definição/referências/hierarquia
LSP quando disponíveis. Declarações de interface e campos descrevem contratos/dependências, não provam
execução, tratamento de erros ou cancelamento. A orientação pede distinguir
implementação observada, documentação e inferência, indicando elos não verificados.
Quando a pergunta pede resultados para entradas específicas, a orientação pede
pares curtos entrada → resultado com referência, antes da explicação das condições.

O índice favorece identificadores reconhecíveis dentro da pergunta, além da
consulta inteira, com parâmetros SQL e os filtros normais. Busca textual continua
sujeita a homônimos; resultados do índice são navegação e precisam de leitura
atual antes de servirem como fonte citada.


Em conversas antigas, os resultados de buscas automáticas de preparação são resumidos na projeção
para o provedor: somente arquivos realmente lidos no turno permanecem como
pistas de caminho/símbolo. Prévias e assinaturas do índice não são entregues como se fossem leituras. O histórico persistido mantém o resultado
bruto; buscas pedidas pelo próprio modelo mantêm a resposta normal da ferramenta.
As leituras nativas e seus recibos permanecem intactos, com a mesma conferência
de origem, linhas e hash na validação final.

O resumo pode oferecer uma referência ao intervalo completo de um símbolo
nomeado somente quando todo o intervalo foi lido e o hash do índice coincide
com o recibo nativo. Leitura parcial, hash diferente ou janela textual genérica
não recebem essa referência. A aplicação não insere citações automaticamente;
o modelo escolhe suas referências e o verificador continua conferindo-as.

Pedidos gerais de revisão e sugestões de melhoria fazem duas consultas existentes do
índice: implementação com ranking por identificadores/caminhos, depois testes.
Cada consulta lê até dois arquivos pelo caminho nativo protegido; na segunda,
somente caminhos classificados como testes são lidos. Consultas de testes
priorizam esses caminhos antes do identificador exato da implementação. Corpos
de funções/métodos recebem prioridade sobre declarações quando pertinente.
Termos genéricos de revisão não substituem o assunto ou identificadores pedidos;
perguntas genéricas usam uma pista limitada. Se nenhuma implementação for
encontrada, o contexto básico existente continua disponível. Caminhos explícitos
são inspecionados normalmente. Rotas temáticas específicas e fluxos continuam
prioritários. Nenhum desses resultados comprova que os testes
foram executados ou que todos os componentes relevantes foram examinados.

Antes de recomendar ou planejar alterações, o prompt pede inspecionar a
implementação, chamadores e testes disponíveis, conferir se a proteção já existe
e justificar cada proposta com um problema observado. Ideias sem evidência são
hipóteses para investigar; não exigem uma refatoração. A validação de citações
continua conferindo origem, linhas entregues e hash, sem julgar a interpretação.
