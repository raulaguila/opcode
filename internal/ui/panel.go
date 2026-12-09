package ui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/tools"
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
		len(m.queued) > 0 || m.runningProcesses() || len(m.changedFiles()) > 0)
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
	m.queued = m.queued[:0]
	control, ok := m.app.CoderAgent.(agent.QueueControl)
	if !ok {
		return
	}
	for _, queued := range control.QueuedInstructions(m.session.ID) {
		m.queued = append(m.queued, strings.Join(strings.Fields(queued.Content), " "))
	}
}

// panelRows is the panel cut to height rows, each panelWidth wide.
func (m *Model) panelRows(height int) []string {
	bg, inner := P.Surface, panelWidth-3
	var body []string
	section := func(title, meta string) {
		if len(body) > 0 {
			body = append(body, "")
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
		done := 0
		for _, step := range steps {
			if step.Status == "completed" {
				done++
			}
		}
		section(textFor("PLANO", "PLAN"), fmt.Sprintf("%d/%d", done, len(steps)))
		filled := inner * done / len(steps)
		tone := P.Plan
		if planDone(steps) {
			tone = P.Success
		}
		body = append(body, on(bg, tone).Render(strings.Repeat("━", filled))+on(bg, P.Rule).Render(strings.Repeat("━", inner-filled)))
		first, last := planWindow(steps, panelItems)
		current := true // the first unfinished step is the one under way
		for i, step := range steps {
			mark, tint, text := "○", P.Faint, P.Muted
			switch {
			case step.Status == "completed":
				mark, tint, text = "✓", P.Success, P.Text
			case step.Status == "blocked":
				mark, tint, text, current = "■", P.Danger, P.Text, false
			case current:
				mark, tint, text, current = "●", P.Plan, P.Strong, false
			}
			if i >= first && i < last {
				body = append(body, on(bg, tint).Render(mark)+on(bg, text).Render(" "+step.Title))
			}
		}
		if hidden := len(steps) - (last - first); hidden > 0 {
			hint(fmt.Sprintf(textFor("  +%d etapas", "  +%d steps"), hidden))
		}
	}

	if files := m.changedFiles(); len(files) > 0 {
		unit := textFor("arquivos", "files")
		if len(files) == 1 {
			unit = textFor("arquivo", "file")
		}
		section(textFor("ALTERAÇÕES", "CHANGES"), fmt.Sprintf("%d %s", len(files), unit))
		for _, file := range files[max(0, len(files)-panelItems):] { // the latest edits
			size := ""
			if file.added > 0 {
				size = on(bg, P.AddedText).Render(fmt.Sprintf("+%d", file.added))
			}
			if file.removed > 0 {
				size += on(bg, P.RemovedText).Render(fmt.Sprintf(" −%d", file.removed))
			}
			body = append(body, Spread(on(bg, P.Text).Render(file.name), size, inner, bg))
		}
		more(len(files))
		hint(textFor("/changes revisar · /undo desfazer", "/changes review · /undo undo"))
	}

	if receipts := m.task.Validation; len(receipts) > 0 {
		section(textFor("VERIFICAÇÕES", "CHECKS"), fmt.Sprint(len(receipts)))
		for _, receipt := range receipts[max(0, len(receipts)-panelItems):] {
			mark, tint := "✓", P.Success
			if !receipt.Passed {
				mark, tint = "✗", P.Danger
			}
			body = append(body, on(bg, tint).Render(mark)+on(bg, P.Text).Render(" "+receipt.Name))
		}
		more(len(receipts))
	}

	if len(m.queued) > 0 {
		section(textFor("FILA", "QUEUE"), fmt.Sprint(len(m.queued)))
		for i, text := range m.queued[:min(len(m.queued), panelItems)] {
			body = append(body, on(bg, P.Muted).Render(fmt.Sprintf("%d ", i+1))+on(bg, P.Text).Render(text))
		}
		more(len(m.queued))
		hint(textFor("/queue editar ou remover", "/queue edit or remove"))
	}

	var running []tools.ProcessSnapshot
	for _, process := range m.processes {
		if process.SessionID == m.session.ID && process.Running {
			running = append(running, process)
		}
	}
	if len(running) > 0 {
		section(textFor("PROCESSOS", "PROCESSES"), fmt.Sprint(len(running)))
		for _, process := range running[:min(len(running), panelItems)] {
			body = append(body, on(bg, P.Success).Render("●")+on(bg, P.Text).Render(" "+strings.Join(strings.Fields(process.Command), " ")))
		}
		more(len(running))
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
