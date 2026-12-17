# Medir desempenho

Use a mesma máquina, configuração de CPU, versão do Go e dados de entrada para as duas medições. Compile os pacotes antes de medir e execute cada revisão separadamente.

```sh
export GOMAXPROCS=2
make bench-compile
make bench-performance > /tmp/opcode-before.log
# Na segunda revisão, repita a compilação e a medição.
make bench-compile
make bench-performance > /tmp/opcode-after.log
make bench-compare BEFORE=/tmp/opcode-before.log AFTER=/tmp/opcode-after.log
```

O [comparador](../scripts/bench-compare/main.go) usa medianas de pelo menos três amostras por caso. O critério de regressão é crescimento acima de 10% em bytes ou alocações por operação. Analise os tempos separadamente. Os bytes alocados por operação não medem o pico de memória residente.

Para medir o custo da preparação de histórico, use `make bench-summary`. O [workflow de desempenho](../.github/workflows/performance.yml) mostra como manter as mesmas entradas entre revisões.
