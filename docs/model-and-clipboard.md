# Raciocínio do modelo e clipboard

## Esforço de raciocínio

Abra `Ctrl+O` no app e exiba os detalhes com `Ctrl+D`. Para o modelo
principal ativo, use o controle **Raciocínio** quando houver opções.
Aguarde a tarefa terminar antes de alterar o esforço.

Os níveis não são inferidos pelo nome do modelo. O cadastro JSON pode declarar
`"can_reason": true` e `"reasoning_levels": ["low", "medium", "high"]` no objeto
do modelo, somente quando o endpoint documentar esses valores. O schema admite
`none`, `minimal`, `low`, `medium`, `high` e `xhigh`; a lista precisa corresponder
ao modelo. Consulte o [schema](../opcode-schema.json) para os demais campos.

Os controles atendem ao parâmetro de esforço dos adaptadores OpenAI compatíveis
com Chat Completions ou Responses. Não presumem orçamento de pensamento para
Anthropic/Gemini nem opções equivalentes para Ollama. Modelo sem capacidades
declaradas não ganha uma escolha fictícia. O provedor ainda pode recusar uma
declaração manual incorreta. Mais esforço pode aumentar tempo e consumo.

## Copiar respostas e código

No app, selecione o texto e use a cópia do navegador ou do sistema. Para
guardar a conversa inteira, escolha `/export` ou abra `Ctrl+S`, selecione uma
conversa e use `Ctrl+E`. Revise o conteúdo antes de compartilhá-lo.

No terminal, inclusive por SSH, use a seleção e a colagem do cliente local.
Em scripts, capture stdout. Por exemplo, para salvar a resposta em Markdown

```sh
opcode --mode ask "Explique o fluxo de mensagens" > resposta.md
```

O progresso interativo vai para stderr. Para guardar também o resultado,
a sessão e o custo, use [`-f json`](../README.md#automação).
