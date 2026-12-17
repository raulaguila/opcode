# Validar o checkout

Execute os comandos na raiz do projeto. Use um ambiente de teste sem credenciais pessoais. Para verificar a CLI e o desktop em Linux, consulte as [dependências](dependencies.md).

## Verificações locais

```sh
go mod verify
make vet test test-desktop test-installer
make test-integration
go run ./scripts/language-docs -check
make build
make vet-desktop build-desktop
```

O alvo de integração desativa as opções de inferência real e executa os pacotes em série com o detector de corrida. Confira as mensagens sobre testes ignorados quando faltarem ferramentas locais. Para medir a cobertura das instruções Go, execute

```sh
go test -p 1 -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

## Análise estática

O [workflow de testes](../.github/workflows/test.yml) fixa as versões das ferramentas. Com os executáveis no PATH, use `make complexity staticcheck` e `govulncheck ./...`. O limite de complexidade cognitiva é 30 por função. O alvo `make quality` inclui a análise de complexidade, Staticcheck, vet e as suítes locais indicadas no [Makefile](../Makefile).

## Testes de delegação

```sh
make test-mcp
make test-plugin-eval
make test-plugin-replay
```

Esses testes usam casos sintéticos, comandos isolados e um provedor simulado. O primeiro exercita MCP, o segundo verifica soluções de referência e controles negativos, e o terceiro conduz o binário por tarefas programadas. Para medir a qualidade de um modelo, consulte o [guia de avaliação](evaluation.md). Chamadas reais podem consumir cota e enviar dados ao provedor.
