package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/message"
)

func BenchmarkAuxiliaryHistoryBudget(b *testing.B) {
	m := models.Model{Provider: models.ProviderLocal, APIModel: "fixture", ContextWindow: 8192, DefaultMaxTokens: 1024}
	p, e := provider.NewProvider(m.Provider, provider.WithModel(m), provider.WithBaseURL("http://127.0.0.1:11434/v1"), provider.WithMaxTokens(1024))
	if e != nil {
		b.Fatal(e)
	}
	actual := &auxiliaryRequestPreparation{Provider: p, preparer: p.(provider.RequestPreparer)}
	for _, n := range []int{64, 128, 256, 512} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			h := make([]message.Message, n)
			for i := range h {
				role := message.User
				if i%2 == 1 {
					role = message.Assistant
				}
				h[i] = message.Message{Role: role, Parts: []message.ContentPart{message.TextContent{Text: strings.Repeat("x", 512)}}}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				r, e := auxiliaryBudgetTools(config.AgentSummarizer, actual, h, nil)
				if e != nil {
					b.Fatal(e)
				}
				b.ReportMetric(float64(len(r)), "remaining/op")
			}
		})
	}
}
