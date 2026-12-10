package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/fileutil"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/stretchr/testify/require"
)

func TestCommandNetworkApprovalHasDistinctTitle(t *testing.T) {
	m := New(nil)
	m.width, m.height = 120, 40
	m.approval = &permission.PermissionRequest{ID: "network", ToolName: tools.BashToolName, Action: "network", Params: tools.BashPermissionsParams{Command: "go test ./...", Network: true}}
	view := ansi.Strip(m.approvalView())
	require.Contains(t, view, config.Text("Liberar rede para este comando", "Allow network for this command"))
	require.Contains(t, view, "go test ./...")
}

func TestBoxDrawsTitleMetaLegendAndExactWidth(t *testing.T) {
	view := ansi.Strip(Box{Title: "Escolher modelo", Meta: "Ollama · 7 de 8", Legend: "Enter usar · Esc fechar", Width: 60, PadX: 2, PadY: 1}.Render("linha\numa linha longa demais " + strings.Repeat("x", 80)))
	lines := strings.Split(view, "\n")
	require.Len(t, lines, 6)
	for _, line := range lines {
		require.Equal(t, 60, ansi.StringWidth(line), line)
	}
	require.True(t, strings.HasPrefix(lines[0], " ▁ Escolher modelo "))
	require.True(t, strings.HasSuffix(lines[0], " Ollama · 7 de 8 ▁ "))
	require.True(t, strings.HasPrefix(lines[5], " ─ Enter usar · Esc fechar "))
	require.Contains(t, lines[3], "…")
}

func TestBoxNeverWidensANarrowFrame(t *testing.T) {
	for _, line := range strings.Split(ansi.Strip(Box{Title: "Título bem longo", Meta: "meta", Legend: "legenda", Width: 8}.Render("x")), "\n") {
		require.Equal(t, 8, ansi.StringWidth(line), line)
	}
}

func TestSpreadAndMeter(t *testing.T) {
	row := ansi.Strip(Spread("esquerda", "direita", 30, P.Ground))
	require.Equal(t, 30, ansi.StringWidth(row))
	require.True(t, strings.HasSuffix(row, "direita"))
	require.Equal(t, "██░░░", ansi.Strip(Meter(0.45, P.Info, P.Ground)))
	require.Equal(t, "█████", ansi.Strip(Meter(2, P.Info, P.Ground)))
}

func TestListSearchFindsCommandByItsKey(t *testing.T) {
	list := List{Items: []Item{{Title: "Audit", Right: "/auditoria"}, {Title: "Checks", Right: "/checks"}}}
	list.SetQuery("auditoria")
	visible := list.Visible()
	if len(visible) != 1 || visible[0].Title != "Audit" {
		t.Fatalf("typing a command must find it in any language, got %v", visible)
	}
}

func TestListSearchRanksTitleMatchesFirst(t *testing.T) {
	l := List{Items: []Item{{Title: "Planejar", Desc: "prepara um plano"}, {Title: "Plano", Desc: "mostrar"}}}
	l.SetQuery("plano")
	require.Equal(t, "Plano", l.Visible()[0].Title)
	require.Len(t, l.Visible(), 2)
}

func TestKeyRowPushesTheLastPairRight(t *testing.T) {
	rows := KeyRow("Enter usar · Tab provedor · Esc fechar", 50, P.Surface)
	require.Len(t, rows, 2)
	row := ansi.Strip(rows[1])
	require.Equal(t, 50, ansi.StringWidth(row))
	require.True(t, strings.HasPrefix(row, "Enter usar   Tab provedor"))
	require.True(t, strings.HasSuffix(row, "Esc fechar"))
}

func TestThinEdgesHugTheFill(t *testing.T) {
	box := strings.Split(ansi.Strip(Box{Width: 10}.Render("x")), "\n")
	require.Equal(t, " ▁▁▁▁▁▁▁▁ ", box[0])
	require.Equal(t, "▕x       ▏", box[1])
	require.Equal(t, " ▔▔▔▔▔▔▔▔ ", box[2])
}

func TestRecentCommandsKeepThreeNewestFirst(t *testing.T) {
	m := New(nil)
	for _, title := range []string{"A", "B", "C", "B", "D"} {
		m.remember(title)
	}
	require.Equal(t, []string{"D", "B", "C"}, m.recent)
}

func TestMentionInsertsTheChosenFile(t *testing.T) {
	m := New(nil)
	m.width, m.height = 80, 24
	m.composer.SetValue("veja @mod")
	m.files, m.filesAt = []string{"cmd/root.go", "internal/ui/model.go"}, time.Now()
	m.findMention()
	if len(m.mention) != 1 {
		t.Fatalf("mention = %v", m.mention)
	}
	m.mentionKey("tab")
	if got := m.composer.Value(); got != "veja @internal/ui/model.go " {
		t.Fatalf("composer = %q", got)
	}
	if m.findMention(); m.mention != nil {
		t.Fatalf("a finished mention should close the list, got %v", m.mention)
	}
}

func TestConversationArrowsWalkThePreviewButtons(t *testing.T) {
	d := &sessionsDialog{listDialog: &listDialog{}}
	press := func(code rune) { d.keys(nil, tea.KeyPressMsg{Code: code}) }
	press(tea.KeyRight)
	press(tea.KeyRight)
	if !d.acting || d.action != 1 {
		t.Fatalf("acting=%v action=%d, want Rename", d.acting, d.action)
	}
	press(tea.KeyLeft)
	press(tea.KeyLeft)
	if d.acting {
		t.Fatal("← from the first button should return to the list")
	}
}

func TestMentionSearchesTheWorkspaceWhenTheListingStoppedShort(t *testing.T) {
	m := New(nil)
	m.width, m.height = 80, 24
	m.files, m.filesAt = make([]string, fileutil.WorkspaceLimit), time.Now()
	for i := range m.files {
		m.files[i] = fmt.Sprintf("pasta/arquivo%d.go", i)
	}
	m.composer.SetValue("veja @alvo")
	if m.findMention() == nil {
		t.Fatal("a full listing should schedule a search for the query")
	}
	if len(m.mention) != 0 {
		t.Fatalf("mention = %v before the search", m.mention)
	}
	m.Update(foundMsg{"alvo", []string{"fundo/alvo.go"}})
	if len(m.mention) != 1 || m.mention[0] != "fundo/alvo.go" {
		t.Fatalf("mention = %v after the search", m.mention)
	}
	if m.findMention() != nil {
		t.Fatal("a query already searched should not be searched again")
	}
}

func TestModelPickerCtrlACyclesTheRoleItChoosesFor(t *testing.T) {
	m := &Model{}
	m.openModels()
	picker := m.dialog.(*modelPicker)
	require.Equal(t, config.AgentCoder, picker.role)
	picker.keys(m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	require.Equal(t, config.AgentTask, picker.role)
	require.Contains(t, picker.title, roleName(config.AgentTask))
	for range 3 {
		picker.keys(m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	}
	require.Equal(t, config.AgentCoder, picker.role)
	require.NotContains(t, picker.title, "·")
}

// A reload (Ctrl+R, or ←→ saving a context) keeps the search and the model
// under the cursor; the arrows skip embedding models.
func TestModelPickerReloadKeepsSearchAndSelection(t *testing.T) {
	m := &Model{}
	m.openModels()
	picker := m.dialog.(*modelPicker)
	picker.provider = "p"
	catalog := []models.Model{{ID: "a", APIModel: "alpha"}, {ID: "b", APIModel: "beta"}, {ID: "c", APIModel: "beta-2"}}
	picker.accept(m, catalogMsg{provider: "p", models: catalog})
	picker.list.SetQuery("beta")
	picker.list.Move(1, 10)
	current, _ := picker.list.Current()
	require.Equal(t, "c", current.ID)
	picker.accept(m, catalogMsg{provider: "p", models: append(catalog, models.Model{ID: "d", APIModel: "beta-3"})})
	require.Equal(t, "beta", picker.list.Query)
	current, _ = picker.list.Current()
	require.Equal(t, "c", current.ID)

	embedding := models.Model{ID: "e", APIModel: "embed", SupportsChat: new(bool)}
	picker.accept(m, catalogMsg{provider: "p", models: []models.Model{embedding}})
	picker.list.SetQuery("")
	cmd, done := picker.keys(m, tea.KeyPressMsg{Code: tea.KeyRight})
	require.True(t, done)
	require.Nil(t, cmd, "an embedding model has no context to step")
}

// The picker reads as the proposal: providers beside the models' columns,
// the selected model's settings below, and Tab moves between the columns.
func TestModelPickerShowsProvidersColumnsAndTheModelSheet(t *testing.T) {
	m := &Model{width: 140, height: 40}
	m.openModels()
	picker := m.dialog.(*modelPicker)
	picker.provider, picker.providers = "p", []models.ModelProvider{"p", "q"}
	picker.accept(m, catalogMsg{provider: "p", models: []models.Model{{ID: "a", APIModel: "alpha", ContextWindow: 32768}}})
	view := ansi.Strip(picker.view(m))
	for _, want := range []string{"PROVIDERS", "MODEL", "CONTEXT", "TOOLS", "◆ p", "alpha", "32k", "Context", "applies to this model only", "Tab provider/model"} {
		require.Contains(t, view, want)
	}
	picker.keys(m, tea.KeyPressMsg{Code: tea.KeyTab})
	require.True(t, picker.onProviders)
	picker.keys(m, tea.KeyPressMsg{Code: tea.KeyTab})
	require.False(t, picker.onProviders)
}

// During a run Enter keeps working and the dialog says what a quit loses;
// idle, Enter quits.
func TestQuitDialogEnterStaysDuringARun(t *testing.T) {
	m := &Model{width: 100, height: 30}
	m.queued = make([]agent.QueuedInstruction, 1)
	m.busy, m.dialog = true, confirmQuit{}
	view := ansi.Strip(m.dialog.view(m))
	require.Contains(t, view, "1 queued message(s) are not sent")
	require.Contains(t, view, "Stay · Enter")
	cmd, _ := m.dialog.key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Nil(t, cmd)
	require.Nil(t, m.dialog)
	m.busy, m.dialog = false, confirmQuit{}
	require.NotContains(t, ansi.Strip(m.dialog.view(m)), "not sent")
	cmd, _ = m.dialog.key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
}

func TestResumeNoteShowsAsOneLine(t *testing.T) {
	msg := message.Message{Role: message.User, Parts: []message.ContentPart{message.TextContent{Origin: "application", Text: "Automatic resume 2 of 3. The run stopped: agent step limit reached (1); progress saved. Continue the task from where it stopped."}}}
	require.Equal(t, "↻ Automatic resume 2 of 3 · Step limit reached", ansi.Strip(resumeLine(msg)))
	msg.Parts = []message.ContentPart{message.TextContent{Origin: "application", Text: "Application validation: fix it"}}
	require.Empty(t, resumeLine(msg))
}

func TestContextStepsReachOneMillionAndBeyond(t *testing.T) {
	require.Equal(t, int64(1<<20), nextContext(524288, 1))
	require.Equal(t, int64(1<<20), nextContext(1_000_000, 1), "a provider's 1,000,000 steps up to 1M")
	require.Equal(t, int64(524288), nextContext(1_000_000, -1))
	require.Equal(t, int64(2<<20), nextContext(0, -1))
	require.Zero(t, nextContext(2<<20, 1))
}

func TestTypedContextAcceptsUnitsAndRejectsNonsense(t *testing.T) {
	for text, want := range map[string]int64{"700k": 700_000, "1M": 1_000_000, "1.5m": 1_500_000, "700000": 700_000, "": 0} {
		got, err := parseContext(text)
		require.NoError(t, err, text)
		require.Equal(t, want, got, text)
	}
	for _, text := range []string{"abc", "500", "20M", "1kk"} {
		_, err := parseContext(text)
		require.Error(t, err, text)
	}
}

func TestContextChoicesThisMachineCannotHoldAreRefused(t *testing.T) {
	model := models.Model{APIModel: "llama3.1:8b", TrainedContext: 131072, KVBytesPerToken: 128 << 10}
	require.Contains(t, contextProblem(model, 1<<20, 64<<30), "128k", "past the trained limit")
	require.Empty(t, contextProblem(model, 131072, 64<<30))
	model.TrainedContext = 0
	problem := contextProblem(model, 1<<20, 64<<30) // 128 GiB of cache on 64 GiB
	require.Contains(t, problem, "128.0 GB")
	require.Contains(t, problem, "384k")
	require.Empty(t, contextProblem(model, 1<<20, 0), "a server elsewhere: this machine's memory does not count")
	require.Empty(t, contextProblem(model, 0, 64<<30), "automatic is always allowed")
}
