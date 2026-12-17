# Opcode

O Opcode é um agente de programação em Go. Você pode explorar um repositório, planejar uma alteração e executar uma tarefa pela linha de comando ou pelo aplicativo. Para delegar trabalho a partir de outro cliente, use o plugin local ou o servidor MCP.

## Primeira execução

Na raiz do checkout, com Go 1.27 ou superior e Make disponíveis, execute

```sh
make build
./bin/opcode --version
./bin/opcode app
```

No aplicativo, configure uma conexão e escolha o modelo. A compilação padrão abre a interface no navegador. Para uma janela nativa, consulte as [dependências](docs/dependencies.md).

Na raiz do projeto que pretende analisar, use o caminho do executável compilado. Os exemplos a seguir pressupõem que `opcode` esteja no `PATH`.

```sh
opcode doctor
opcode --mode ask "Onde começa o processamento de uma solicitação?"
opcode --mode plan "Planeje uma mudança e liste os testes necessários"
opcode --mode execute "Implemente a mudança aprovada e rode os testes"
```

Cada comando acima inicia uma conversa independente. Use `opcode --resume "Continue a investigação"` para retomar a última conversa ou `--resume=ID` para selecionar uma sessão. Confira a pasta e o modo antes de autorizar edições. Use um diretório de dados por projeto e evite editar a mesma sessão em dois processos simultaneamente.

## Automação

```sh
opcode --mode ask -q -f json --max-steps 8 --max-seconds 120 \
  -p "Identifique os pontos de entrada do projeto"
```

O modo silencioso recusa solicitações que dependem de confirmação. Em execução, `--approval sandbox` permite edições e comandos isolados. A opção `--approval auto` também permite restauração de dependências nas condições da política. Leia o [guia de ferramentas](docs/tools.md) antes de autorizar operações automáticas.

Valide o JSON e confira `version`, `outcome`, `session_id`, `files_changed` e `checks`. O campo `cost` estima o gasto da sessão. Os códigos de saída previstos são 0 para sucesso, 1 para erro, 2 para conclusão parcial ou bloqueio, 3 para limite de custo e 130 para cancelamento.

## Delegação

Em Linux, o [plugin local](docs/local-plugin.md) usa Git e Bubblewrap. O executor trabalha numa árvore separada. Defina testes que funcionem sem rede e confira o diff, os resultados e a revisão antes de aplicar as mudanças.

Para operar o servidor em um host dedicado, comece pelo [plano de instalação](docs/installation-server.md). O servidor de delegação e a API local de sessões têm configurações de acesso diferentes.

## Desenvolvimento

- [Mapa do código](ARCHITECTURE.md)
- [Guias de uso e operação](docs/README.md)
- [Testes](docs/validation.md) e [medições de desempenho](docs/performance.md)
- [Configuração em JSON](opcode-schema.json)

## Licença

Derivado do [OpenCode](https://github.com/opencode-ai/opencode). Consulte a [licença MIT](LICENSE).
