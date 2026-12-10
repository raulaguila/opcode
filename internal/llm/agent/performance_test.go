package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/stretchr/testify/require"
)

type titleProbe struct {
	provider.Provider
	model models.Model
	calls int
}

func (p *titleProbe) Model() models.Model { return p.model }
func (p *titleProbe) SendMessages(context.Context, []message.Message, []tools.BaseTool) (*provider.ProviderResponse, error) {
	p.calls++
	return &provider.ProviderResponse{Content: "Generated title"}, nil
}

type titleSessions struct {
	memorySessions
	saved session.Session
}

func (s *titleSessions) Rename(_ context.Context, id, title string) (session.Session, error) {
	s.saved = session.Session{ID: id, Title: title}
	return s.saved, nil
}
func TestLocalTitleAvoidsSameModelInferenceAndBoundsText(t *testing.T) {
	p := &titleProbe{model: models.Model{ID: "local.llama", Provider: models.ProviderLocal}}
	s := &titleSessions{}
	a := &agent{provider: p, titleProvider: p, sessions: s}
	require.NoError(t, a.generateTitle(context.Background(), "s", "  Olá\n"+strings.Repeat("mundo ", 40)))
	require.Zero(t, p.calls)
	require.Len(t, []rune(s.saved.Title), 72)
	require.True(t, strings.HasPrefix(s.saved.Title, "Olá mundo"))
	u, err := a.Usage(context.Background(), "s")
	require.NoError(t, err)
	require.EqualValues(t, 1, u.Performance.LocalTitles)
}

func TestSeparatelySelectedTitleModelStillUsesProvider(t *testing.T) {
	modelTitles(t)
	main := &titleProbe{model: models.Model{ID: "local.llama", Provider: models.ProviderLocal}}
	title := &titleProbe{model: models.Model{ID: "local.title", Provider: models.ProviderLocal, ContextWindow: 16384, DefaultMaxTokens: 128}}
	s := &titleSessions{}
	a := &agent{provider: main, titleProvider: title, sessions: s}
	require.NoError(t, a.generateTitle(context.Background(), "s", "Explique o projeto"))
	require.Zero(t, main.calls)
	require.Equal(t, 1, title.calls)
	require.Equal(t, "Generated title", s.saved.Title)
}

func TestPerformanceWindowAndDetachedSnapshots(t *testing.T) {
	a := &agent{}
	for i := 1; i <= 100; i++ {
		a.observePhase("s", "first_token", time.Duration(i)*time.Millisecond)
	}
	a.observePreparation("s", tools.ViewToolName, false, 12)
	a.observePreparation("s", tools.ViewToolName, true, 8)
	u, err := a.Usage(context.Background(), "s")
	require.NoError(t, err)
	require.Equal(t, 64, u.Performance.FirstTokenSamples)
	require.EqualValues(t, 100, u.Performance.FirstTokenLastMS)
	require.EqualValues(t, 68, u.Performance.FirstTokenP50MS)
	require.EqualValues(t, 97, u.Performance.FirstTokenP95MS)
	require.EqualValues(t, 1, u.Performance.PreparationSourceReads)
	require.EqualValues(t, 1, u.Performance.PreparationReuses)
	require.EqualValues(t, 20, u.Performance.PreparationBytes)
	u.Performance.PreparationBytes = -1
	v, err := a.Usage(context.Background(), "s")
	require.NoError(t, err)
	require.EqualValues(t, 20, v.Performance.PreparationBytes)
	empty, err := a.Usage(context.Background(), "other")
	require.NoError(t, err)
	require.Nil(t, empty.Performance)
}

func TestDeletedSessionStateIsForgotten(t *testing.T) {
	sessions := session.NewService(nil).(interface {
		Subscribe(context.Context) <-chan pubsub.Event[session.Session]
		PublishEvent(pubsub.Event[session.Session])
	})
	a := &agent{contextStatuses: map[string]ContextStatus{"gone": {}, "kept": {}}, compactSessions: map[string]bool{"gone": true}, usageMetrics: map[string]UsageMetrics{"gone": {}}, performance: map[string]*performanceState{"gone": {}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.forgetDeletedSessions(sessions.Subscribe(ctx)); close(done) }()
	require.Eventually(t, func() bool {
		sessions.PublishEvent(pubsub.Event[session.Session]{Type: pubsub.DeletedEvent, Payload: session.Session{ID: "gone"}})
		a.contextMu.Lock()
		defer a.contextMu.Unlock()
		return len(a.compactSessions)+len(a.usageMetrics)+len(a.performance) == 0
	}, time.Second, time.Millisecond)
	cancel()
	<-done
	a.contextMu.Lock()
	defer a.contextMu.Unlock()
	require.Equal(t, map[string]ContextStatus{"kept": {}}, a.contextStatuses)
}

// modelTitles turns on the opt-in model-written titles for one test.
func modelTitles(t *testing.T) {
	t.Helper()
	steeringAgent(t) // Initialize the isolated configuration.
	config.Get().Preferences.ModelTitles = true
	t.Cleanup(func() { config.Get().Preferences.ModelTitles = false })
}

// By default the first message names the conversation: no title request,
// even with a separate title model.
func TestTitlesComeFromTheFirstMessageUnlessModelTitlesAreOn(t *testing.T) {
	steeringAgent(t)
	main := &titleProbe{model: models.Model{ID: "cloud.main", Provider: models.ProviderOpenAI}}
	title := &titleProbe{model: models.Model{ID: "cloud.title", Provider: models.ProviderOpenAI}}
	s := &titleSessions{}
	a := &agent{provider: main, titleProvider: title, sessions: s}
	require.NoError(t, a.generateTitle(context.Background(), "s", "Corrija o   bug\ndo login"))
	require.Zero(t, title.calls)
	require.Equal(t, "Corrija o bug do login", s.saved.Title)
}
