package ui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/workflow"
)

const (
	panelWidth    = 44  // the work panel's column, its rule included
	panelMinWidth = 120 // narrower screens keep the plan under the chat
	panelItems    = 6   // rows per section before "+N"
)

// changedFile is one file this conversation edited, with its lines summed.
type changedFile struct {
	name           string
	added, removed int
}

// panelShown: the plan, changes, checks, queue and processes move beside the
// chat on a wide screen, once there is any of them.
func (m *Model) panelShown() bool {
	return m.width >= panelMinWidth && (len(m.task.Steps) > 0 || len(m.task.Validation) > 0 ||
		len(m.queued) > 0 || len(m.changedFiles()) > 0 || m.hasPanelProcesses())
}

// panelProcesses splits this conversation's running processes: configured
// checks show under CHECKS, background ones under PROCESSES, and a plain bash
// command only in the chat.
func (m *Model) panelProcesses() (checks, background []tools.ProcessSnapshot, names map[string]string) {
	names = config.CheckNames()
	for _, process := range m.processes {
		if process.SessionID != m.session.ID || !process.Running {
			continue
		}
		if _, check := names[strings.TrimSpace(process.Command)]; check {
			checks = append(checks, process)
		} else if process.Background {
			background = append(background, process)
		}
	}
	return checks, background, names
}

func (m *Model) hasPanelProcesses() bool {
	checks, background, _ := m.panelProcesses()
	return len(checks)+len(background) > 0
}

// chatWidth is the transcript's width: the screen, less the panel beside it.
func (m *Model) chatWidth() int {
	if m.panelShown() {
		return m.width - panelWidth
	}
	return m.width
}

// changedFiles sums this conversation's successful edits per file; it walks
// the messages only when they changed.
func (m *Model) changedFiles() []changedFile {
	if m.changes.version == m.version && m.changes.session == m.session.ID && m.changes.count == len(m.messages) {
		return m.changes.files
	}
	results, _ := toolTimeline(m.messages)
	var files []changedFile
	index := map[string]int{}
	for _, msg := range m.messages {
		for _, call := range msg.ToolCalls() {
			result, done := results[call.ID]
			if call.Name != tools.EditToolName && call.Name != tools.WriteToolName || !done || result.IsError {
				continue
			}
			name := editedName(call.Input)
			if name == "" {
				continue
			}
			i, seen := index[name]
			if !seen {
				i = len(files)
				index[name] = i
				files = append(files, changedFile{name: name})
			}
			added, removed := editSize(result)
			files[i].added += added
			files[i].removed += removed
		}
	}
	m.changes.files, m.changes.version, m.changes.session, m.changes.count = files, m.version, m.session.ID, len(m.messages)
	return files
}

// editedName is the edited path relative to the project, or its base name
// outside it.
func editedName(input string) string {
	var call struct {
		Path string `json:"file_path"`
	}
	if json.Unmarshal([]byte(input), &call) != nil || strings.TrimSpace(call.Path) == "" {
		return ""
	}
	if cfg := config.Get(); cfg != nil {
		if relative, err := filepath.Rel(cfg.WorkingDir, call.Path); err == nil && filepath.IsLocal(relative) {
			return filepath.ToSlash(relative)
		}
	}
	return filepath.Base(call.Path)
}

// pollQueue keeps the messages waiting for the run, shown in the panel.
func (m *Model) pollQueue() {
	m.queued = nil
	if control, ok := m.app.CoderAgent.(agent.QueueControl); ok {
		m.queued = control.QueuedInstructions(m.session.ID)
	}
}

// sendQueuedNow hands the queue to the run at its next step, instead of after it.
func (m *Model) sendQueuedNow() tea.Cmd {
	if len(m.queued) == 0 || m.app == nil || m.app.CoderAgent == nil {
		m.info = textFor("Nada na fila", "Nothing queued")
		return nil
	}
	control, ok := m.app.CoderAgent.(agent.QueueControl)
	if !ok {
		return nil
	}
	if _, err := control.SendNow(m.session.ID); err != nil {
		m.notice = err.Error()
		return nil
	}
	m.pollQueue()
	m.info = textFor("A fila entra na próxima etapa", "The queue goes in at the next step")
	return nil
}

// queueKey: from an empty composer, ↑ takes the newest queued message back to
// edit and Delete drops it.
func (m *Model) queueKey(key string) bool {
	if len(m.queued) == 0 || m.recall > 0 || strings.TrimSpace(m.composer.Value()) != "" || key != "up" && key != "delete" {
		return false
	}
	return m.takeQueued(len(m.queued)-1, key == "up")
}

// takeQueued takes queued message i out of the queue: into the composer to
// edit it, or away.
func (m *Model) takeQueued(i int, edit bool) bool {
	control, ok := m.app.CoderAgent.(agent.QueueControl)
	if !ok {
		return false
	}
	item := m.queued[i]
	if _, err := control.TakeInstruction(m.session.ID, item.ID); err != nil {
		m.notice = err.Error()
		return true
	}
	m.queued = slices.Delete(m.queued, i, i+1)
	if edit {
		m.composer.SetValue(item.Content)
	} else {
		m.info = textFor("Mensagem removida da fila", "Message removed from the queue")
	}
	m.layout()
	return true
}

// panelHit is a panel row a click acts on: a changed file or a queued message.
type panelHit struct {
	row    int
	file   string
	queued int // index in m.queued, or -1
}

// clickPanel opens the diff of a changed file, or takes a queued message into
// the empty composer to edit it.
func (m *Model) clickPanel(row int) tea.Cmd {
	for _, hit := range m.panelHits {
		if hit.row != row {
			continue
		}
		if hit.file != "" {
			return m.openChangesAt(hit.file)
		}
		if hit.queued < len(m.queued) && m.app != nil && m.app.CoderAgent != nil {
			if strings.TrimSpace(m.composer.Value()) != "" {
				m.info = textFor("Envie ou apague o rascunho para editar a fila", "Send or clear the draft to edit the queue")
				return nil
			}
			m.takeQueued(hit.queued, true)
		}
	}
	return nil
}

// panelRows is the panel cut to height rows, each panelWidth wide.
func (m *Model) panelRows(height int) []string {
	bg, inner := P.Surface, panelWidth-3
	var body []string
	m.panelHits = m.panelHits[:0]
	section := func(title, meta string) {
		if len(body) > 0 { // a rule closes the section above
			body = append(body, "", on(bg, P.Rule).Render(strings.Repeat("─", inner)), "")
		}
		body = append(body, Spread(on(bg, P.Strong).Bold(true).Render(title), on(bg, P.Muted).Render(meta), inner, bg))
	}
	more := func(total int) {
		if total > panelItems {
			body = append(body, on(bg, P.Faint).Render(fmt.Sprintf("  +%d", total-panelItems)))
		}
	}
	hint := func(text string) { body = append(body, on(bg, P.Faint).Render(text)) }

	if steps := m.task.Steps; len(steps) > 0 {
		state := m.planState()
		section(textFor("PLANO", "PLAN"), "")
		body[len(body)-1] = Spread(on(bg, P.Strong).Bold(true).Render(textFor("PLANO", "PLAN")), on(bg, state.tone).Render(state.meta), inner, bg)
		if objective := strings.Join(strings.Fields(m.task.Objective), " "); objective != "" {
			body = append(body, on(bg, P.Text).Render(objective))
		}
		filled := inner * state.done / len(steps)
		body = append(body, on(bg, state.tone).Render(strings.Repeat("━", filled))+on(bg, P.Rule).Render(strings.Repeat("━", inner-filled)))
		first, last := planWindow(steps, panelItems)
		current := true // the first unfinished step is the one under way
		for i, step := range steps {
			mark, tint, text, row, tag, tagColor := "○", P.Faint, P.Muted, bg, "", P.Faint
			switch {
			case step.Status == "completed":
				mark, tint, text = "✓", P.Success, P.Text
			case step.Status == "blocked":
				mark, tint, text, current = "■", P.Danger, P.Text, false
			case current:
				mark, tint, text, row, tag, tagColor, current = state.mark, state.tone, P.Strong, state.row, state.tag, state.tone, false
			}
			if state.proposed { // a proposal lists its steps by number; none is under way yet
				mark, tint, text, row, tag = fmt.Sprint(i+1), P.Plan, P.Text, bg, ""
			}
			if i >= first && i < last {
				left := on(row, tint).Render(mark) + on(row, text).Render(" "+step.Title)
				body = append(body, Spread(left, on(row, tagColor).Render(tag), inner, row))
			}
		}
		if hidden := len(steps) - (last - first); hidden > 0 {
			hint(fmt.Sprintf(textFor("  +%d etapas", "  +%d steps"), hidden))
		}
		if len(m.task.Criteria) > 0 {
			hint(textFor("Resultado esperado: ", "Expected outcome: ") + strings.Join(m.task.Criteria, ", "))
		}
		if state.alert != "" {
			body = append(body, "", on(bg, state.tone).Bold(true).Render(state.alert))
		}
	}

	if files := m.changedFiles(); len(files) > 0 {
		unit := textFor("arquivos", "files")
		if len(files) == 1 {
			unit = textFor("arquivo", "file")
		}
		section(textFor("ALTERAÇÕES", "CHANGES"), fmt.Sprintf("%d %s", len(files), unit))
		for _, file := range files[max(0, len(files)-panelItems):] { // the latest edits
			size := on(bg, P.AddedText).Render(fmt.Sprintf("+%d", file.added))
			size += on(bg, P.RemovedText).Render(fmt.Sprintf(" −%d", file.removed))
			m.panelHits = append(m.panelHits, panelHit{row: len(body), file: file.name, queued: -1})
			body = append(body, Spread(on(bg, P.Text).Render(file.name), size, inner, bg))
		}
		more(len(files))
		hint(textFor("Enter ver diff · /undo desfaz a última", "Enter see diff · /undo undoes the last"))
	}

	underway, running, checks := m.panelProcesses()
	if receipts := m.task.Validation; len(receipts)+len(underway) > 0 {
		section(textFor("VERIFICAÇÕES", "CHECKS"), fmt.Sprint(len(receipts)+len(underway)))
		shown := receipts[max(0, len(receipts)-max(0, panelItems-len(underway))):]
		for _, receipt := range shown {
			mark, tint := "✓", P.Success
			if !receipt.Passed {
				mark, tint = "✗", P.Danger
			}
			when := time.Unix(receipt.At, 0).Format("15:04") // receipts from before durations were kept
			if receipt.Duration > 0 {
				when = shortDuration(time.Duration(receipt.Duration) * time.Millisecond)
			}
			body = append(body, Spread(on(bg, tint).Render(mark)+on(bg, P.Text).Render(" "+receipt.Name), on(bg, P.Muted).Render(when), inner, bg))
		}
		for _, process := range underway[:min(len(underway), panelItems)] {
			body = append(body, Spread(on(bg, P.Execute).Render("●")+on(bg, P.Text).Render(" "+checks[strings.TrimSpace(process.Command)]), on(bg, P.Muted).Render(shortDuration(time.Since(process.StartedAt))), inner, bg))
		}
		more(len(receipts) + len(underway))
	}

	if len(m.queued) > 0 {
		section(textFor("FILA", "QUEUE"), fmt.Sprint(len(m.queued)))
		for i, queued := range m.queued[:min(len(m.queued), panelItems)] {
			m.panelHits = append(m.panelHits, panelHit{row: len(body), queued: i})
			mark := on(bg, P.Muted).Render(fmt.Sprintf("%d ", i+1))
			if queued.Now {
				mark = on(bg, P.Execute).Render("→ ") // going in at the next step
			}
			body = append(body, mark+on(bg, P.Text).Render(strings.Join(strings.Fields(queued.Content), " ")))
		}
		more(len(m.queued))
		hint(textFor("↑ editar · Del remover · Ctrl+G envia agora", "↑ edit · Del remove · Ctrl+G sends now"))
	}

	if len(running) > 0 {
		section(textFor("PROCESSOS", "PROCESSES"), fmt.Sprint(len(running)))
		for _, process := range running[:min(len(running), panelItems)] {
			where := textFor("sandbox", "sandbox")
			if process.Host {
				where = "host"
			}
			if port := m.processPorts[process.ID]; port != "" {
				where = ":" + port + " · " + where
			}
			body = append(body, Spread(on(bg, P.Success).Render("●")+on(bg, P.Text).Render(" "+strings.Join(strings.Fields(process.Command), " ")), on(bg, P.Muted).Render(where), inner, bg))
		}
		more(len(running))
	}

	if window, used := m.contextUse(); window > 0 && len(body) > 0 { // how full the window is, under the work
		section(textFor("CONTEXTO", "CONTEXT"), fmt.Sprintf("%d%%", int(used*100)))
		body = append(body, Meter(used, P.Ask, bg)+on(bg, P.Muted).Render(fmt.Sprintf(textFor("  %s de %s tokens", "  %s of %s tokens"), compactTokens(m.session.PromptTokens), compactTokens(window))))
	}

	rule := on(bg, P.Rule).Render("│") + on(bg, bg).Render(" ")
	edge := on(bg, bg).Render(" ")
	rows := make([]string, height)
	for i := range rows {
		text := ""
		if i > 0 && i-1 < len(body) { // a row of air under the header
			text = body[i-1]
		}
		rows[i] = rule + Line(ansi.Truncate(text, inner, "…"), inner, bg) + edge
	}
	return rows
}

// contextUse is the model's window and the share of it the conversation fills.
func (m *Model) contextUse() (window int64, used float64) {
	if m.app == nil || m.app.CoderAgent == nil || m.session.PromptTokens <= 0 {
		return 0, 0
	}
	window = m.app.CoderAgent.Model().ContextWindow
	if window <= 0 {
		return 0, 0
	}
	return window, min(1, float64(m.session.PromptTokens)/float64(window))
}

// planLook is how the panel draws the plan in its current situation.
type planLook struct {
	done        int
	meta, alert string
	tone, row   color.Color
	mark, tag   string // of the step under way
	proposed    bool   // nothing done yet in Plan mode: numbered, waiting on you
}

// planState reads the plan's situation: done, waiting on an approval, failed
// a check, proposed, paused or running.
func (m *Model) planState() planLook {
	steps := m.task.Steps
	look := planLook{tone: P.Plan, row: P.PlanStep, mark: "●", tag: textFor("agora", "now")}
	for _, step := range steps {
		if step.Status == "completed" {
			look.done++
		}
	}
	look.meta = fmt.Sprintf(textFor("%d de %d", "%d of %d"), look.done, len(steps))
	receipts := m.task.Validation
	failed := len(receipts) > 0 && !receipts[len(receipts)-1].Passed
	switch {
	case planDone(steps):
		look.meta, look.tone = fmt.Sprintf(textFor("%d de %d ✓", "%d of %d ✓"), look.done, len(steps)), P.Success
	case m.approval != nil:
		look.meta, look.tone, look.row, look.mark, look.tag = textFor("aguarda aprovação", "awaits approval"), P.Warning, P.ApprovalCard, "▲", textFor("aguarda", "waiting")
		look.alert = textFor("▲ Responda a aprovação abaixo", "▲ Answer the approval below")
	case m.task.Status == "blocked" && !m.busy: // the run stopped: a limit, an error
		look.meta, look.tone, look.row, look.mark, look.tag = fmt.Sprintf(textFor("parou %d de %d", "stopped %d of %d"), look.done, len(steps)), P.Danger, P.DangerCard, "■", textFor("parou", "stopped")
	case failed && !m.busy: // while running, the agent is still fixing it
		look.meta, look.tone, look.row, look.mark, look.tag = textFor("verificação falhou", "check failed"), P.Danger, P.DangerCard, "■", textFor("falhou", "failed")
		look.alert = "✗ " + receipts[len(receipts)-1].Name
	case m.task.Mode == workflow.Plan && look.done == 0:
		look.proposed = true
		if !m.busy {
			look.meta = textFor("aguarda você", "awaits you")
		}
	case !m.busy && look.done > 0:
		look.meta, look.tone, look.row, look.mark, look.tag = fmt.Sprintf(textFor("pausado %d de %d", "paused %d of %d"), look.done, len(steps)), P.Muted, P.Selected, "‖", textFor("pausada", "paused")
	}
	return look
}

// shortDuration reads like the proposal: "0,8s" under ten seconds, "12s", "1m5s".
func shortDuration(d time.Duration) string {
	if d < 10*time.Second {
		return strings.Replace(fmt.Sprintf("%.1fs", d.Seconds()), ".", textFor(",", "."), 1)
	}
	return d.Round(time.Second).String()
}
