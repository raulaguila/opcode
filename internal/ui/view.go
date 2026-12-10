package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/fileutil"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/transcript"
	"github.com/raulaguila/opcode/internal/ui/styles"
)

const (
	headerRows = 2 // title bar and its rule
	footerRows = 2 // a row of air under the composer's keys, then the footer
	gutter     = 2 // left margin of the transcript
)

func (m *Model) View() tea.View {
	body := ""
	if m.width > 0 && m.height > 0 {
		var below []string
		if work := m.workView(); work != "" {
			below = append(below, work)
		}
		if composer := m.composerView(); composer != "" {
			if len(m.mention) > 0 {
				below = append(below, m.mentionView())
			}
			below = append(below, composer)
		}
		below = append(below, m.footer())
		body = m.screen(m.header(), m.transcriptRows(), below)
		body = m.overlay(body)
	}
	view := tea.NewView(styles.TerminalOutput(body))
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.ReportFocus = true
	return view
}

// transcriptRows cuts the visible rows out of the painted transcript; the
// viewport keeps only the scroll position, since restyling every visible
// row each frame was most of the cost of drawing the screen.
func (m *Model) transcriptRows() []string {
	from := min(max(0, m.transcript.YOffset()), len(m.rows))
	return m.highlightSelection(m.rows[from:min(len(m.rows), from+m.transcript.Height())], from)
}

// screen stacks the header over the main column (the transcript's visible
// rows, already painted to its width, then the parts below) into exactly the
// window's rows; on a wide screen the work panel runs beside the column from
// under the header to the bottom.
func (m *Model) screen(header string, transcript, below []string) string {
	main := m.chatWidth()
	fit := func(rows []string, width int) []string {
		for i, row := range rows {
			if ansi.StringWidth(row) != width {
				rows[i] = Line(row, width, P.Ground)
			}
		}
		return rows
	}
	rows := fit(strings.Split(header, "\n"), m.width)
	body := rows[len(rows):]
	body = append(body, transcript...)
	for range m.transcript.Height() - len(transcript) {
		body = append(body, Line("", main, P.Ground))
	}
	body = append(body, fit(strings.Split(strings.Join(below, "\n"), "\n"), main)...)
	height := max(0, m.height-len(rows))
	body = body[:min(len(body), height)]
	for len(body) < height {
		body = append(body, Line("", main, P.Ground))
	}
	if main < m.width {
		for i, row := range m.panelRows(height) {
			body[i] += row
		}
	}
	return strings.Join(append(rows, body...), "\n")
}

func modeLabel(mode string) string {
	switch mode {
	case "ask":
		return config.Text("Perguntar", "Ask")
	case "plan":
		return config.Text("Planejar", "Plan")
	}
	return config.Text("Executar", "Execute")
}

// header: product, project, branch and conversation on the left; the model
// and what it costs (reasoning, context, money) on the right, then a rule.
// The title opens the conversations, the right side the models.
func (m *Model) header() string {
	muted, dot := on(P.Ground, P.Muted), on(P.Ground, P.Dim).Render(" · ")
	// Before the first message the slot still says where you are, and opens
	// the list of conversations like a title would.
	title := on(P.Ground, P.Faint).Render(textFor("nova", "new"))
	if name := strings.TrimSpace(m.session.Title); name != "" {
		title = on(P.Ground, P.Strong).Bold(true).Render(name)
	}
	model, reasoning, context, cost := m.headerChips()
	// The full path gives way to the folder's name before the title is cut.
	var left, branch string
	places := []string{""}
	if config.Get() != nil {
		dir := config.WorkingDirectory()
		places, branch = []string{fileutil.HomeRelative(dir), filepath.Base(dir)}, fileutil.GitBranch(dir)
	}
	start := 0
	for _, where := range places {
		left = on(P.Ground, P.Strong).Bold(true).Render(" opcode")
		if where != "" {
			left += dot + muted.Render(where)
			if branch != "" {
				left += dot + on(P.Ground, P.Success).Render("⎇ "+branch)
			}
		}
		left += dot + muted.Render(textFor("conversa ", "conversation "))
		start = ansi.StringWidth(left)
		left += title
		if ansi.StringWidth(left)+ansi.StringWidth(model)+3 <= m.width {
			break
		}
	}
	m.zones.title = [2]int{start, ansi.StringWidth(left)}
	right := ""
	// A narrow screen drops the money first, then reasoning, then context.
	for _, chips := range [][]string{{model, reasoning, context, cost}, {model, reasoning, context}, {model, context}, {model}} {
		chips = slices.DeleteFunc(chips, func(chip string) bool { return chip == "" })
		right = strings.Join(chips, on(P.Ground, P.Ground).Render(" ")) + on(P.Ground, P.Ground).Render(" ")
		if ansi.StringWidth(left)+ansi.StringWidth(right)+2 <= m.width {
			break
		}
	}
	m.zones.model = [2]int{m.width - ansi.StringWidth(right), m.width}
	return Spread(left, right, m.width, P.Ground) + "\n" + on(P.Ground, P.Rule).Render(strings.Repeat("─", m.width))
}

// headerChips: the model, then reasoning, context and cost; empty where it
// does not apply.
func (m *Model) headerChips() (model, reasoning, context, cost string) {
	if m.app == nil {
		return
	}
	if !m.hasModel() {
		return on(P.Ground, P.Warning).Render(textFor("escolher modelo ▾", "choose a model ▾")), "", "", ""
	}
	current := m.app.CoderAgent.Model()
	chip := func(text string) string { return on(P.Raised, P.Text).Render(" " + text + " ") }
	model = on(P.Ground, P.Text).Render(modelName(current.ID) + " ▾")
	if cfg := config.Get(); cfg != nil && len(config.ModelWithProviderDefaults(current).ReasoningChoices()) > 0 {
		reasoning = chip(textFor("raciocínio ", "reasoning ") + effortName(cfg.Agents[config.AgentCoder].ReasoningEffort))
	}
	if window := current.ContextWindow; window > 0 && m.session.PromptTokens > 0 {
		used := float64(m.session.PromptTokens) / float64(window)
		context = on(P.Raised, P.Text).Render(" ctx ") + Meter(used, P.Ask, P.Raised) + on(P.Raised, P.Text).Render(fmt.Sprintf(" %d%% ", int(used*100)))
	}
	if m.session.Cost > 0 {
		cost = chip(fmt.Sprintf("$%.2f", m.session.Cost))
	}
	return
}

// renderTranscript draws the conversation as the proposal does: your message
// on a heavy violet bar, tool steps as one muted line, replies on a thin blue
// bar with their model and duration.
func (m *Model) renderTranscript(width int) string {
	inner := max(10, width-gutter-3)
	if cfg := config.Get(); cfg != nil && cfg.TUI.ProseWidth > 0 {
		inner = min(inner, cfg.TUI.ProseWidth) // the reading width, as preferred
	}
	p := transcriptPaint{m: m, inner: inner, indent: on(P.Ground, P.Ground).Render(strings.Repeat(" ", gutter)), fresh: map[string]renderedBlock{}, failureAt: -1}
	p.results, p.started = toolTimeline(m.messages)
	p.commands = m.commandEntries()
	p.commandByID = map[string]commandEntry{}
	for _, entry := range p.commands {
		p.commandByID[entry.id] = entry
		if strings.HasPrefix(entry.id, "process:") {
			p.managed = append(p.managed, entry)
		}
	}
	slices.SortStableFunc(p.managed, func(a, b commandEntry) int { return cmp.Compare(a.since, b.since) })
	// Messages render once; only the reply still streaming renders again.
	defer func() { m.blocks = p.fresh }()
	p.conversation()
	// While the model thinks, its reasoning shows live; the answer replaces it.
	if thought := message.LiveThought(m.messages, 4000); m.busy && thought != "" {
		rows := strings.Split(ansi.Wrap(thought, inner-1, ""), "\n")
		rows = append([]string{textFor("Pensando…", "Thinking…")}, rows[max(0, len(rows)-6):]...)
		p.add(barred(strings.Join(rows, "\n"), "┊", P.Faint, P.Muted, inner, p.indent), false)
	}
	if m.failure != nil {
		if p.failureAt < 0 {
			p.failureAt = len(p.blocks)
		}
		p.blocks = slices.Insert(p.blocks, p.failureAt, m.failureView())
		p.bars = slices.Insert(p.bars, p.failureAt, false)
	}
	if len(p.blocks) == 0 {
		return m.emptyState(inner, p.indent)
	}
	return p.joined()
}

// joined separates blocks by a blank row; inside an answer the row keeps the
// reply's bar, so its text and steps read as one turn.
func (p *transcriptPaint) joined() string {
	var out strings.Builder
	out.WriteString("\n")
	gap := "\n" + p.indent + on(P.Ground, P.Ask).Render("│") + "\n"
	for i, block := range p.blocks {
		switch {
		case i == 0:
		case p.bars[i-1] && p.bars[i]:
			out.WriteString(gap)
		default:
			out.WriteString("\n\n")
		}
		out.WriteString(block)
	}
	out.WriteString("\n")
	return out.String()
}

func (p *transcriptPaint) add(block string, bar bool) {
	p.blocks = append(p.blocks, block)
	p.bars = append(p.bars, bar)
}

// toolTimeline pairs each tool call with its result and the moment it started:
// a call runs once the model finishes asking for it.
func toolTimeline(messages []message.Message) (map[string]message.ToolResult, map[string]int64) {
	results, started := map[string]message.ToolResult{}, map[string]int64{}
	for _, msg := range messages {
		for _, result := range msg.ToolResults() {
			results[result.ToolCallID] = result
		}
		for _, call := range msg.ToolCalls() {
			started[call.ID] = msg.CreatedAt
			if finish := msg.FinishPart(); finish != nil {
				started[call.ID] = finish.Time
			}
		}
	}
	return results, started
}

// lastReplies names the reply each turn shows: only its last public text.
func lastReplies(messages []message.Message) map[int]string {
	latest, turn := map[int]string{}, 0
	for _, msg := range messages {
		if msg.Role == message.User && !msg.IsApplication() {
			turn++
		}
		if msg.Role == message.Assistant && strings.TrimSpace(msg.Content().String()) != "" {
			latest[turn] = msg.ID
		}
	}
	return latest
}

// transcriptPaint is one pass over the conversation, block by block.
type transcriptPaint struct {
	m               *Model
	inner           int
	indent          string
	results         map[string]message.ToolResult
	started         map[string]int64
	commands        []commandEntry
	commandByID     map[string]commandEntry
	fresh           map[string]renderedBlock
	blocks          []string
	bars            []bool // blocks drawn inside the reply's bar
	steps, turnCall []message.ToolCall
	managed         []commandEntry // executions with no call of their own, oldest first
	failureAt       int            // the recovery card follows the last steps of the conversation
}

func (p *transcriptPaint) conversation() {
	latest, turn := lastReplies(p.m.messages), 0
	for _, msg := range p.m.messages {
		if line := resumeLine(msg); line != "" {
			p.flushSteps()
			p.add(p.indented([]string{on(P.Ground, P.Ask).Render("│") + on(P.Ground, P.Ground).Render(" ") + line}), true)
			continue
		}
		if msg.IsApplication() || msg.Role == message.Tool {
			continue
		}
		text := strings.TrimSpace(msg.Content().String())
		if msg.Role == message.User {
			p.flushSteps()
			p.managedUntil(msg.CreatedAt, turn > 0)
			turn++
			p.turnCall = nil
			p.add(p.m.cached(msg.ID, text, p.inner, p.fresh, func() string {
				return barred(text, "┃", P.User, P.Strong, p.inner, p.indent)
			}), false)
			continue
		}
		if text != "" && latest[turn] == msg.ID {
			p.flushSteps()
			p.managedUntil(msg.CreatedAt, true)
			p.reply(msg, text)
		}
		p.calls(msg)
	}
	p.flushSteps()
	p.managedUntil(math.MaxInt64, turn > 0)
}

func (p *transcriptPaint) reply(msg message.Message, text string) {
	key := text
	read := agent.SourcesLabel(agent.SourcesRead(p.turnCall, p.results))
	if msg.IsFinished() {
		key += "\x00" + string(msg.Model) + "\x00" + read // the meta line appears when it finishes
	}
	p.add(p.m.cached(msg.ID, key, p.inner, p.fresh, func() string {
		var body string
		if msg.IsFinished() {
			body = styles.RenderMarkdownBlocks(text, p.inner, p.inner)
		} else {
			// Settled paragraphs of the live reply come from its block cache.
			body = p.m.live.RenderStreaming(text, p.inner, p.inner)
		}
		body = strings.TrimSuffix(body, "\n")
		if finish := msg.FinishPart(); finish != nil && msg.IsFinished() {
			body += "\n" + on(P.Ground, P.Faint).Render(replyMeta(msg, finish, text, read))
		}
		return barredRendered(body, "│", P.Ask, p.indent)
	}), true)
}

// replyMeta is the faint line under a finished reply.
func replyMeta(msg message.Message, finish *message.Finish, text, read string) string {
	meta := " " + modelName(msg.Model) + " · " + duration(msg.CreatedAt, finish.Time)
	if read != "" {
		return meta + " · " + textFor("lido: ", "read: ") + read
	}
	if cites := agent.SourceCitations(text); len(cites) > 0 && cites[0].StartLine > 0 {
		meta += fmt.Sprintf(" · %s:%d", filepath.Base(cites[0].Path), cites[0].StartLine)
	}
	return meta
}

// calls queues a reply's tool calls as steps; answered questions show at once.
func (p *transcriptPaint) calls(msg message.Message) {
	for _, call := range msg.ToolCalls() {
		decisions := transcript.AnsweredQuestions(call, p.results[call.ID])
		if len(decisions) == 0 {
			p.steps = append(p.steps, call)
			continue
		}
		p.flushSteps()
		for _, decision := range decisions {
			text := textFor("Pergunta: ", "Question: ") + decision.Question + "\n" + textFor("Sua resposta: ", "Your answer: ") + decision.Answer
			p.add(barred(safeCommandText(text), "│", P.Ask, P.Text, p.inner, p.indent), true)
		}
	}
	p.turnCall = append(p.turnCall, msg.ToolCalls()...)
}

// stepsKey changes only when a call starts, ends or its seconds advance, so a
// run of steps is not redrawn otherwise.
func (p *transcriptPaint) stepsKey() string {
	var key strings.Builder
	fmt.Fprintf(&key, "%t:%t:%d", p.m.approval != nil, config.Get() != nil && config.Get().Preferences.ProcessVisible(), p.m.processVersion)
	for _, call := range p.steps {
		result, done := p.results[call.ID]
		fmt.Fprintf(&key, "|%s:%d:%t:%t:%t", call.ID, len(call.Input), call.Finished, done, result.IsError)
		entry, command := p.commandByID[call.ID]
		if command {
			fmt.Fprintf(&key, ":%q:%q:%q:%t", entry.command, result.Content, result.Metadata, entry.fixed)
		}
		if !done || command && entry.state == "running" {
			fmt.Fprintf(&key, ":%d", time.Now().Unix()) // its seconds count
		}
	}
	return key.String()
}

func (p *transcriptPaint) flushSteps() {
	if len(p.steps) == 0 {
		return
	}
	run := p.steps
	p.add(p.m.cached("steps:"+run[0].ID, p.stepsKey(), p.inner, p.fresh, func() string {
		return p.stepRows(run)
	}), true)
	p.failureAt = len(p.blocks)
	p.steps = nil
}

// stepRows draws commands on their own and folds the steps between them.
func (p *transcriptPaint) stepRows(run []message.ToolCall) string {
	waiting := p.m.approval != nil
	var rows []string
	var regular []message.ToolCall
	flushRegular := func() {
		rows = append(rows, stepsRows(regular, p.results, p.started, p.inner, waiting, P.Ground)...)
		regular = nil
	}
	for _, call := range run {
		if entry, ok := p.commandByID[call.ID]; ok {
			flushRegular()
			rows = append(rows, commandRows(entry, p.inner, waiting)...)
		} else {
			regular = append(regular, call)
		}
	}
	flushRegular()
	bar := on(P.Ground, P.Ask).Render("│") + on(P.Ground, P.Ground).Render(" ")
	for i := range rows {
		rows[i] = bar + rows[i] // steps sit inside the reply's bar
	}
	return p.indented(rows)
}

func (p *transcriptPaint) indented(rows []string) string {
	for i := range rows {
		rows[i] = p.indent + rows[i]
	}
	return strings.Join(rows, "\n")
}

// managedUntil shows the checks and other executions with no bash call of
// their own that started by at, in the turn they ran in: before the reply or
// the message that came after them, not under the final answer.
func (p *transcriptPaint) managedUntil(at int64, inTurn bool) {
	n := 0
	for n < len(p.managed) && p.managed[n].since <= at {
		n++
	}
	for _, entry := range p.managed[:n] {
		rows := commandRows(entry, p.inner, false)
		if inTurn {
			bar := on(P.Ground, P.Ask).Render("│") + on(P.Ground, P.Ground).Render(" ")
			for i := range rows {
				rows[i] = bar + rows[i]
			}
		}
		p.add(p.indented(rows), inTurn)
		p.failureAt = len(p.blocks)
	}
	p.managed = p.managed[n:]
}

// renderedBlock is a message as drawn at one width, kept while its key
// (its text, and for a reply whether it finished) stays the same.
type renderedBlock struct {
	key   string
	width int
	block string
}

func (m *Model) cached(id, key string, width int, fresh map[string]renderedBlock, draw func() string) string {
	if cached, ok := m.blocks[id]; ok && cached.key == key && cached.width == width {
		fresh[id] = cached
		return cached.block
	}
	block := draw()
	fresh[id] = renderedBlock{key, width, block}
	return block
}

func (m *Model) emptyState(inner int, indent string) string {
	title := on(P.Ground, P.Strong).Bold(true).Render(config.Text("O que vamos fazer neste projeto?", "What shall we do in this project?"))
	hint := on(P.Ground, P.Muted).Render(ansi.Truncate(config.Text("Perguntar lê, Planejar prepara, Executar altera arquivos · F1 teclas", "Ask reads, Plan prepares, Execute changes files · F1 keys"), inner, "…"))
	if m.app != nil && !m.hasModel() {
		title = on(P.Ground, P.Strong).Bold(true).Render(config.Text("Configure uma conexão para começar", "Set up a connection to begin"))
		hint = on(P.Ground, P.Muted).Render(ansi.Truncate(fmt.Sprintf(config.Text("%s › Configurações › Conexões · depois escolha o modelo com %s", "%s › Settings › Connections · then pick the model with %s"), keyLabel(binding("commands")), keyLabel(binding("models"))), inner, "…"))
		if hasConnection() {
			title = on(P.Ground, P.Strong).Bold(true).Render(config.Text("Escolha um modelo para começar", "Choose a model to begin"))
			hint = on(P.Ground, P.Muted).Render(ansi.Truncate(fmt.Sprintf(config.Text("%s abre os modelos das suas conexões", "%s opens the models of your connections"), keyLabel(binding("models"))), inner, "…"))
		}
	}
	return "\n" + indent + title + "\n" + indent + hint + "\n"
}

// stepsRows folds tool calls into one line per run of the same tool and
// outcome: "› ✓ view store.go · main.go", "› ✗ edit store.go ×3 · 3 falhas".
// Older runs fold into a count so the turn stays short.
// A running step counts its seconds from started (unix time per call ID).
func stepsRows(calls []message.ToolCall, results map[string]message.ToolResult, started map[string]int64, width int, waiting bool, bg color.Color) []string {
	runs := foldSteps(calls, results, started)
	var rows []string
	const keep = 4
	if len(runs) > keep {
		earlier := 0
		for _, r := range runs[:len(runs)-keep+1] {
			earlier += len(r.targets)
		}
		rows = append(rows, on(bg, P.Muted).Render("› ")+on(bg, P.Success).Render("✓")+on(bg, P.Muted).Render(fmt.Sprintf(config.Text(" %d passos anteriores", " %d earlier steps"), earlier)))
		runs = runs[len(runs)-keep+1:]
	}
	for _, r := range runs {
		rows = append(rows, r.row(width, waiting, bg))
	}
	return rows
}

// stepRun is consecutive calls of one tool with one outcome.
type stepRun struct {
	name, state    string
	targets        []string
	added, removed int
	since          int64
}

func foldSteps(calls []message.ToolCall, results map[string]message.ToolResult, started map[string]int64) []stepRun {
	unfold := config.Get() != nil && config.Get().Preferences.ProcessVisible() // one line per call
	var runs []stepRun
	for _, call := range calls {
		state := "ok"
		added, removed := 0, 0
		if result, done := results[call.ID]; !done {
			state = "running"
		} else if result.IsError {
			state = "failed"
		} else {
			added, removed = editSize(result)
		}
		target := strings.TrimSpace(strings.TrimPrefix(toolBrief(call), call.Name))
		if n := len(runs); n > 0 && !unfold && runs[n-1].name == call.Name && runs[n-1].state == state {
			runs[n-1].targets = append(runs[n-1].targets, target)
			runs[n-1].added += added
			runs[n-1].removed += removed
			continue
		}
		runs = append(runs, stepRun{call.Name, state, []string{target}, added, removed, started[call.ID]})
	}
	return runs
}

// label names the tool and targets: the same target repeated reads "×3",
// different ones are listed once each.
func (r stepRun) label() string {
	var names []string
	for _, target := range r.targets {
		if target != "" && !slices.Contains(names, target) {
			names = append(names, target)
		}
	}
	label := stepVerb(r.name, r.state == "running")
	if len(names) > 0 {
		label += " " + strings.Join(names, " · ")
	}
	if len(names) == 1 && len(r.targets) > 1 {
		label += fmt.Sprintf(" ×%d", len(r.targets))
	}
	return label
}

func (r stepRun) row(width int, waiting bool, bg color.Color) string {
	icon, tint, status := "✓", P.Success, ""
	switch r.state {
	case "running":
		icon, tint = "●", P.Execute
		if waiting {
			status = on(bg, P.Muted).Render(config.Text(" · aguardando sua aprovação", " · waiting for your approval"))
		} else if r.since > 0 {
			status = on(bg, P.Muted).Render(fmt.Sprintf(" · %ds", max(0, time.Now().Unix()-r.since)))
		}
	case "failed":
		icon, tint = "✗", P.Danger
		unit := config.Text("falhas", "failures")
		if len(r.targets) == 1 {
			unit = config.Text("falha", "failure")
		}
		status = on(bg, P.Danger).Render(fmt.Sprintf(" %d %s", len(r.targets), unit))
	case "ok":
		if r.added > 0 {
			status += on(bg, P.AddedText).Render(fmt.Sprintf(" +%d", r.added))
		}
		if r.removed > 0 {
			status += on(bg, P.RemovedText).Render(fmt.Sprintf(" −%d", r.removed))
		}
	}
	label := ansi.Truncate(r.label(), max(1, width-2-ansi.StringWidth(ansi.Strip(status))), "…")
	verb, targets, _ := strings.Cut(label, " ")
	return on(bg, tint).Render(icon) + on(bg, P.Text).Render(" "+verb) + on(bg, P.Muted).Render(" "+targets) + status
}

// stepVerb says what a tool did, or is doing: "leu", "editando".
func stepVerb(tool string, running bool) string {
	verbs := map[string][4]string{ // past and present, Portuguese then English
		"view":  {"leu", "lendo", "read", "reading"},
		"edit":  {"editou", "editando", "edited", "editing"},
		"write": {"escreveu", "escrevendo", "wrote", "writing"},
		"patch": {"aplicou", "aplicando", "patched", "patching"},
		"grep":  {"buscou", "buscando", "searched", "searching"},
		"glob":  {"buscou", "buscando", "searched", "searching"},
		"ls":    {"listou", "listando", "listed", "listing"},
		"fetch": {"baixou", "baixando", "fetched", "fetching"},
	}
	forms, ok := verbs[tool]
	if !ok {
		return tool
	}
	i := 0
	if running {
		i = 1
	}
	return config.Text(forms[i], forms[i+2])
}

// editSize reads the lines an edit added and removed from its result.
func editSize(result message.ToolResult) (int, int) {
	var lines struct {
		Additions int `json:"additions"`
		Removals  int `json:"removals"`
	}
	if json.Unmarshal([]byte(result.Metadata), &lines) != nil {
		return 0, 0
	}
	return lines.Additions, lines.Removals
}

// sizeLabel is "+12 −3", "+12" or "".
func sizeLabel(added, removed int) string {
	var parts []string
	if added > 0 {
		parts = append(parts, fmt.Sprintf("+%d", added))
	}
	if removed > 0 {
		parts = append(parts, fmt.Sprintf("−%d", removed))
	}
	return strings.Join(parts, " ")
}

// toolBrief names a call by its tool and main argument, e.g. "edit store.go".
func toolBrief(call message.ToolCall) string {
	var input map[string]any
	_ = json.Unmarshal([]byte(call.Input), &input)
	for _, field := range []string{"file_path", "path", "command", "pattern", "query", "url"} {
		if value, ok := input[field].(string); ok && strings.TrimSpace(value) != "" {
			if field == "file_path" || field == "path" {
				value = filepath.Base(value)
			}
			return call.Name + " " + ansi.Truncate(strings.Join(strings.Fields(value), " "), 40, "…")
		}
	}
	return call.Name
}

// barred wraps plain text beside a colored bar.
func barred(text, bar string, barColor, textColor color.Color, width int, indent string) string {
	var rows []string
	for _, line := range strings.Split(ansi.Wrap(text, width, ""), "\n") {
		rows = append(rows, indent+on(P.Ground, barColor).Render(bar)+on(P.Ground, textColor).Render(" "+line))
	}
	return strings.Join(rows, "\n")
}

func barredRendered(body, bar string, barColor color.Color, indent string) string {
	var rows []string
	for _, line := range strings.Split(body, "\n") {
		rows = append(rows, indent+on(P.Ground, barColor).Render(bar)+line)
	}
	return strings.Join(rows, "\n")
}

func modelName(id models.ModelID) string {
	if model, ok := models.SupportedModels[id]; ok {
		return modelLabel(model)
	}
	return string(id)
}

func duration(from, to int64) string {
	if to <= from {
		return "<1s"
	}
	return (time.Duration(to-from) * time.Second).String()
}

// composerRows: the frame's two edges and a blank row on each side of the text;
// the half-block edges leave too little air without them.
// composerRows is 0 while the agent asks: its card is where you answer.
func (m *Model) composerRows() int {
	if m.question != nil && !m.answeringLater() {
		return 0
	}
	return m.composer.Height() + 4
}

// composerView is the input framed in the mode's color, its name on the top
// edge and the keys on the bottom one.
func (m *Model) composerView() string {
	if m.composerRows() == 0 {
		return ""
	}
	accent, title := ModeColor(m.mode), modeLabel(m.mode)
	// While an approval waits, the keys answer it only from an empty composer.
	m.composer.Placeholder = ""
	if m.approval != nil {
		accent, title = P.Border, ""
		m.composer.Placeholder = config.Text("1, 2 ou 3 respondem com o campo vazio; escrever aqui não decide nada", "1, 2 or 3 answer while this is empty; typing here decides nothing")
	}
	lines := strings.Split(m.composer.View(), "\n")
	for i := range lines {
		mark := on(P.Ground, P.Text).Render("  ") // the theme's ground, not the terminal's
		if i == 0 {
			mark = on(P.Ground, accent).Bold(true).Render("❯") + on(P.Ground, P.Text).Render(" ")
		}
		lines[i] = mark + lines[i]
	}
	newline := "Alt+Enter" // Shift+Enter reads as Enter unless the terminal says otherwise
	if m.shiftEnter {
		newline = "Shift+Enter"
	}
	legend := config.Text("Shift+Tab modo · / comandos · @ arquivos · "+newline+" nova linha", "Shift+Tab mode · / commands · @ files · "+newline+" new line")
	if len(m.queued) > 0 {
		legend += textFor(" · ↑ editar fila · Ctrl+G envia agora", " · ↑ edit queue · Ctrl+G sends now")
	}
	if len(m.mention) > 0 {
		legend = config.Text("↑↓ escolher · Tab inserir · Esc fechar", "↑↓ choose · Tab insert · Esc close")
	}
	return Box{Title: title, Legend: legend, Width: m.chatWidth(), PadX: 2, PadY: 1, Accent: accent, Background: P.Ground, TitleColor: accent}.Render(strings.Join(lines, "\n"))
}

// footer: the approval level on the left, what the run is doing in the
// middle, the queue and the reply's speed on the right.
func (m *Model) footer() string {
	muted, width := on(P.Ground, P.Muted), m.chatWidth()
	compact := width < 80 // a narrow screen keeps one word of each part
	tone := P.Strong
	if m.policy == permission.ApprovalFull {
		tone = P.Danger
	}
	approval := muted.Render(" "+textFor("Aprovação: ", "Approval: ")) + on(P.Ground, tone).Bold(true).Render(approvalShort(m.policy)) + muted.Render(" ▾")
	if compact {
		approval = on(P.Ground, tone).Render(" " + approvalShort(m.policy) + " ▾")
	}
	if mode := m.footerMode(); mode != "" {
		approval = on(P.Ground, ModeColor(m.mode)).Bold(true).Render(" "+strings.TrimSpace(mode)) + approval
	}
	m.zones.approval = [2]int{0, ansi.StringWidth(approval)}
	activity := ""
	switch {
	case m.selection != nil && m.selection.moved:
		label := textFor("Ctrl+C copiar · Esc limpar seleção", "Ctrl+C copy · Esc clear selection")
		if m.selection.notice != "" {
			label = m.selection.notice + " · Esc"
		}
		activity = on(P.Ground, P.Ask).Render(label)
	case m.answeringLater():
		activity = on(P.Ground, P.Ask).Render(config.Text("Pergunta pendente · Enter responde", "Question pending · Enter answers"))
	case m.question != nil:
		activity = on(P.Ground, P.Ask).Render("? ") + muted.Render(config.Text("aguardando sua resposta", "waiting for your answer"))
	case m.approval != nil:
		activity = on(P.Ground, P.Warning).Render("! ") + muted.Render(config.Text("aguardando sua aprovação", "waiting for your approval"))
	case m.busy:
		now := m.activity
		if now == config.Text("Trabalhando", "Working") {
			switch _, live, waiting := m.rate(); {
			case waiting:
				now = config.Text("Aguardando modelo", "Awaiting model")
			case live:
				now = config.Text("Gerando resposta", "Generating response")
			}
		}
		if m.retry != "" {
			now = m.retry
		}
		elapsed := time.Since(m.started).Truncate(time.Second)
		dot := on(P.Ground, ModeColor(m.mode)).Render("● ")
		if compact {
			verb, _, _ := strings.Cut(now, " ")
			activity = dot + muted.Render(fmt.Sprintf("%s %s", strings.ToLower(verb), elapsed))
		} else {
			activity = dot + muted.Render(fmt.Sprintf("%s · %s · ", lowerFirst(now), elapsed)) +
				on(P.Ground, P.Strong).Bold(true).Render("Esc") + muted.Render(textFor(" cancela", " cancels"))
		}
	case m.notice != "":
		activity = on(P.Ground, P.Danger).Render(strings.Join(strings.Fields(m.notice), " "))
	case m.info != "":
		activity = on(P.Ground, P.Success).Render(m.info)
	}
	var right []string
	var changes, queue string
	m.zones.queue, m.zones.changes = [2]int{}, [2]int{}
	// Below the panel's width its changes and queue fold into the footer.
	if files := len(m.changedFiles()); files > 0 && !m.panelShown() {
		changes = muted.Render(fmt.Sprintf(textFor("%d arq.", "%d files"), files))
		if files == 1 {
			changes = muted.Render(textFor("1 arq.", "1 file"))
		}
		right = append(right, changes)
	}
	if n := len(m.queued); n > 0 {
		queue = muted.Render(textFor("fila ", "queue ")) + on(P.Ground, P.Strong).Bold(true).Render(fmt.Sprint(n))
		right = append(right, queue)
	}
	if speed, live, _ := m.rate(); speed > 0 && !compact {
		label := tokenRate(speed)
		if live {
			label = "~" + label
		}
		right = append(right, muted.Render(label))
	}
	tail := strings.Join(right, muted.Render(" · ")) + on(P.Ground, P.Ground).Render(" ")
	start := width - ansi.StringWidth(tail)
	if changes != "" {
		m.zones.changes = [2]int{start, start + ansi.StringWidth(changes)}
		start += ansi.StringWidth(changes) + 3 // " · "
	}
	if queue != "" {
		m.zones.queue = [2]int{start, start + ansi.StringWidth(queue)}
	}
	return "\n" + spread3(approval, activity, tail, width, P.Ground)
}

// spread3 places left and right at the edges and center in the middle of
// the row, or right after left when the middle is taken.
func spread3(left, center, right string, width int, bg color.Color) string {
	if center == "" {
		return Spread(left, right, width, bg)
	}
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	room := max(0, width-lw-rw-4)
	center = ansi.Truncate(center, room, "…")
	cw := ansi.StringWidth(center)
	start := max(lw+2, (width-cw)/2)
	if start+cw > width-rw-2 {
		start = lw + 2
	}
	pad := on(bg, bg)
	return left + pad.Render(strings.Repeat(" ", start-lw)) + center + pad.Render(strings.Repeat(" ", max(0, width-rw-start-cw))) + right
}

// lowerFirst lowers the first letter, so a label reads inside a sentence.
func lowerFirst(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToLower(r)) + text[size:]
}

// approvalShort is the level in one word, as the footer shows it.
func approvalShort(policy permission.ApprovalPolicy) string {
	switch policy {
	case permission.ApprovalAuto:
		return "Auto"
	case permission.ApprovalFull:
		return textFor("Total", "Full")
	}
	return "Sandbox" // edits and sandboxed commands run freely; "Ask" read as asking for everything
}

// tokenRate is "42 tok/s" or "1,8k tok/s".
func tokenRate(speed float64) string {
	if speed < 1000 {
		return fmt.Sprintf("%d tok/s", int(speed+0.5))
	}
	return strings.Replace(fmt.Sprintf("%.1fk tok/s", speed/1000), ".", textFor(",", "."), 1)
}

// footerMode is the mode's name when the composer does not show it: while
// an approval keeps only your draft, or a question card replaces it.
func (m *Model) footerMode() string {
	if m.composerRows() > 0 && m.approval == nil {
		return ""
	}
	if m.width < 80 {
		return modeLabel(m.mode)[:1] + " "
	}
	return modeLabel(m.mode) + " "
}

// doing names the step in progress, as the proposal's footer does:
// "Editando main.go", "Testando".
func (m *Model) doing() string {
	results := map[string]bool{}
	for _, msg := range m.messages {
		for _, result := range msg.ToolResults() {
			results[result.ToolCallID] = true
		}
	}
	for i := len(m.messages) - 1; i >= 0; i-- {
		calls := m.messages[i].ToolCalls()
		for j := len(calls) - 1; j >= 0; j-- {
			call := calls[j]
			if results[call.ID] {
				continue
			}
			target := strings.TrimSpace(strings.TrimPrefix(toolBrief(call), call.Name))
			switch {
			case strings.HasPrefix(call.Name, "edit"), strings.HasPrefix(call.Name, "write"), strings.HasPrefix(call.Name, "patch"), strings.HasPrefix(call.Name, "multiedit"):
				return strings.TrimSpace(config.Text("Editando ", "Editing ") + target)
			case call.Name == "bash" && strings.Contains(target, "test"):
				return config.Text("Testando", "Testing")
			case call.Name == "bash":
				return config.Text("Executando", "Running")
			case strings.HasPrefix(call.Name, "view"), strings.HasPrefix(call.Name, "read"):
				return strings.TrimSpace(config.Text("Lendo ", "Reading ") + target)
			case strings.HasPrefix(call.Name, "glob"), strings.HasPrefix(call.Name, "grep"), strings.HasPrefix(call.Name, "ls"), strings.HasPrefix(call.Name, "search"):
				return strings.TrimSpace(config.Text("Buscando ", "Searching ") + target)
			}
			return config.Text("Trabalhando", "Working")
		}
	}
	return config.Text("Trabalhando", "Working")
}

// rate is the model's output speed in tokens per second. While a reply
// streams it is measured live; waiting means the model has not answered yet.
// Idle, it is the last reply's.
func (m *Model) rate() (speed float64, live, waiting bool) {
	if m.app == nil || m.app.CoderAgent == nil || m.session.ID == "" {
		return 0, false, false
	}
	usage, ok := m.app.CoderAgent.(agent.UsageControl)
	if !ok {
		return 0, false, false
	}
	metrics, err := usage.Usage(context.Background(), m.session.ID)
	if err != nil {
		return 0, false, false
	}
	if m.busy && metrics.StreamActive {
		waiting = metrics.StreamOutputBytes == 0
		// The first burst can hold buffered output; measure after it.
		if metrics.StreamSamples >= 2 && metrics.StreamSampleDurationNS >= int64(250*time.Millisecond) {
			speed = metrics.StreamSampleTokens * 1e9 / float64(metrics.StreamSampleDurationNS)
		}
		return speed, !waiting, waiting
	}
	if !m.busy && metrics.LastOutputTokens > 0 && metrics.LastOutputDurationNS > 0 {
		speed = float64(metrics.LastOutputTokens) * 1e9 / float64(metrics.LastOutputDurationNS)
	}
	return speed, false, false
}

// resumeLine shows the agent's own resume note as one line: which attempt
// and what stopped it. Other application messages stay hidden.
func resumeLine(msg message.Message) string {
	if !msg.IsApplication() {
		return ""
	}
	var n, of int
	text := msg.Content().String()
	if _, err := fmt.Sscanf(text, "Automatic resume %d of %d.", &n, &of); err != nil {
		return ""
	}
	_, reason, _ := strings.Cut(text, "The run stopped: ")
	reason, _, _ = strings.Cut(reason, ". Continue the task")
	return on(P.Ground, P.Warning).Render(fmt.Sprintf(textFor("↻ Retomada automática %d de %d", "↻ Automatic resume %d of %d"), n, of)) +
		on(P.Ground, P.Muted).Render(" · "+failureTitle(reason))
}
