package app

import (
	"context"
	"testing"

	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/stretchr/testify/require"
)

func TestRunOutcome(t *testing.T) {
	for _, test := range []struct {
		outcome string
		cause   error
		cost    float64
		want    string
		code    int
	}{
		{"completed", nil, 0, "completed", 0},
		{"partial", nil, 0, "partial", 2},
		{"blocked", nil, 0, "blocked", 2},
		{"completed", context.Canceled, 0, "cancelled", 130},
		{"completed", context.Canceled, 2, "cost_limit", 3},
	} {
		t.Run(test.want, func(t *testing.T) {
			a := App{MaxCost: 1}
			report := format.Result{Outcome: test.outcome, Cost: test.cost}
			err := a.runOutcome(agent.AgentEvent{Error: test.cause}, "s", &report, false)
			require.Equal(t, test.want, report.Outcome)
			if test.code == 0 {
				require.NoError(t, err)
				return
			}
			var exit *ExitError
			require.ErrorAs(t, err, &exit)
			require.Equal(t, test.code, exit.Code)
		})
	}
}
