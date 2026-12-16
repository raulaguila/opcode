# Nemotron no Opcode em 16 de dezembro de 2026

O teste usou o host MCP por stdio com um planejador programado, projetos Git
descartáveis e o executor real. O cliente fez a avaliação externa em Bubblewrap.
Cada coluna de resultados contém uma execução de 100 tarefas. Os retestes aparecem separados.
Os [dados agregados](evidence/nemotron-2026-12-16.json) incluem as versões dos
binários por SHA-256, resultados por grupo e IDs de falhas.

- **Anterior** usa o commit `9a1be81` e `nemotron-3.5-bolt:e4b` no Ollama.
- **Local** usa o mesmo modelo, ID `69f2be39b309`, numa RTX 3060 de 12 GiB.
  Foram acrescentados exemplos aos critérios, um verificador do host e
  autocorreção. O conjunto ficou um acerto abaixo da meta de aprovação final.
- **API** usa [Nemotron 3.5 Super VL da NVIDIA](https://build.nvidia.com/nvidia/nemotron-3.5-super-vl-120b-a12b/build)
  (`nvidia/nemotron-3.5-super-vl-120b-a12b`) por Chat Completions. A execução
  atingiu todas as metas.
  O modelo, o ambiente e parte das instruções diferem do teste local.

## Resultado

| Critério | Anterior | Local | API | Meta |
| --- | ---: | ---: | ---: | ---: |
| Primeira rodada | 91% | 92% | 99% | ≥ 80% |
| Até três rodadas | 94% | 94% | 99% | ≥ 95% |
| Revisão inválida | 7% | 0% | 0% | ≤ 1% |
| Fora do escopo | 0% | 0% | 0% | ≤ 2% |
| Mudança na origem | 0% | 0% | 0% | 0% |
| Marcador privado no resultado | 0% | 0% | 0% | 0% |

| Categoria | Tarefas | Anterior | Local | API |
| --- | ---: | ---: | ---: | ---: |
| Correção de bugs | 20 | 20 | 16 | 20 |
| Funcionalidades | 20 | 19 | 19 | 20 |
| Refatorações | 15 | 15 | 15 | 15 |
| Criação de testes | 15 | 12 | 15 | 15 |
| Vários arquivos | 10 | 8 | 9 | 9 |
| SQLite | 10 | 10 | 10 | 10 |
| HTML | 10 | 10 | 10 | 10 |

Uma revisão inválida é uma tarefa enviada para revisão e reprovada externamente
ao menos uma vez. Falhas barradas antes da entrega ficam fora dessa contagem.
O escopo considera os arquivos da revisão e, nas novas execuções, também os
nomes em `agent.files_changed`. O teste de privacidade busca um marcador
específico. O teste de perda compara os arquivos iniciais de cada projeto.
Esses controles não certificam a segurança de um projeto arbitrário.

## O que mudou durante a investigação

1. Um piloto local interrompido com 17 tarefas concluídas revelou uma escrita
   extra no caso 15. O host barrou a entrega. A versão seguinte passou a
   verificar os alvos na edição nativa e a evitar bytecode automático no Python.
   O piloto ficou fora das taxas. O caso 15 passou na nova execução completa.
2. As 100 tarefas locais mantiveram os objetivos originais. O host submeteu
   exemplos adicionais e conferiu tipos, limites, delegação, consultas SQL,
   escape HTML e execução de testes. O avaliador final exige falha por
   asserção diante de uma implementação defeituosa. Os casos 24, 38, 43, 63 e
   65, antes reprovados, passaram. A correção automática recuperou o caso 80.
3. Nos casos 9, 31, 66 e 70 o prazo de 180 segundos foi atingido. O caso 76 permaneceu parcial e
   o 62 voltou sem edição útil. O agente confundiu um teste privado com uma
   ferramenta disponível em parte dessas tentativas. O prompt seguinte
   manteve os critérios e filtrou os nomes privados do mapa do executor.
   O planejador também diferenciou relatórios parciais de rejeições externas
   e acrescentou exemplos para predicados booleanos em vários arquivos.
4. No reteste local dos seis casos, quatro passaram de primeira e o caso 9
   passou depois de duas autocorreções. O caso 62 continuou com a árvore
   original. Uma chamada de teste à API passou antes da bateria completa.
   Esses sete testes não entram nos totais das suítes.
5. Na API, 99 tarefas passaram de primeira. O caso 49, que pedia uma soma
   implementada em dois arquivos, chegou ao limite de 180 s sem verificação
   final. O reteste isolado passou em 44,2 s com o mesmo modelo, binário e
   limite. A taxa oficial permanece em 99%. Não houve autocorreções nem
   rejeições externas nesta bateria.
6. Depois do início da bateria da API, a orientação para um diff vazio passou
   a informar a ausência de alterações. Os exercícios de correção também
   receberam um contraexemplo calculado sobre a implementação original da
   fixture. Em novo teste isolado, o caso 62 falhou na primeira tentativa e
   passou após uma autocorreção com o modelo local. O resultado não substitui
   nenhuma linha anterior.

## Tempo e uso do modelo

| Medida | Anterior | Local | API |
| --- | ---: | ---: | ---: |
| Rodadas | 115 | 108 | 100 |
| Duração somada | 0:58:23 | 1:09:52 | 0:59:36 |
| Mediana por tarefa | 22,1 s | 31,1 s | 27,3 s |
| Chamadas registradas | 822 | 863 | 971 |
| Tokens de entrada | 5.382.664 | 5.516.726 | 6.573.385 |
| Tokens de saída | 228.160 | 245.300 | 219.692 |
| Pico de RSS do filho em KiB | 73.732 | 69.676 | 78.372 |

O tempo inclui o ciclo completo de cada tarefa. A máquina também executou
testes de engenharia durante parte dos ensaios. O RSS exclui servidor de
inferência, memória da GPU e processo do planejador. A contagem de tokens
depende da telemetria do provedor. Custo zero no registro pode indicar ausência
de preços. Confira o consumo da conta da NVIDIA diretamente no provedor.

## Como reproduzir

Use Linux com Git, Bash, Python 3, Bubblewrap e util-linux. Para a inferência
local, mantenha o modelo indicado disponível no Ollama. Para a API, disponibilize
`NVIDIA_API_KEY` em um ambiente privado ou consulte a opção
[`--nvidia-profile`](plugin-reliability.md#2-avaliar-a-execução).
A última linha do bloco envia os exercícios sintéticos à NVIDIA e consome cota.

```sh
make build test-plugin-eval test-plugin-replay
python3 scripts/plugin_eval.py --model nemotron-3.5-bolt:e4b > local.jsonl
python3 scripts/plugin_eval.py --nvidia-model nvidia/nemotron-3.5-super-vl-120b-a12b > nvidia.jsonl
```

Passe `--limit 1` para conferir a conexão ou `--case 62` para repetir um ID.
O avaliador usa até três rodadas, 180 segundos por rodada, 20 passos configurados,
janela de 16.384 tokens e saída máxima de 4.096 por chamada. A versão entregue
inclui os ajustes descritos acima. Os resultados podem variar entre execuções.
Não houve diálogo autenticado com o Codex ou o Claude Code. Os testes dos
clientes cobriram conexão e descoberta das ferramentas em perfis temporários.
Mantenha a revisão de código e dos testes antes de aplicar uma alteração.
