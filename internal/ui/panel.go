package ui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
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
		len(m.queued) > 0 || len(m.changedFiles()) > 0 || m.hasPanelProcesses())
}

// panelProcesses splits this conversation's running processes: configured
// checks show under CHECKS, background ones under PROCESSES, and a plain bash
// command only in the chat.
func (m *Model) panelProcesses() (checks, background []tools.ProcessSnapshot, names map[string]string) {
	names = checkNames()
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

// listening finds the port a server says it listens on, the last one named.
var listening = regexp.MustCompile(`(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]):(\d{2,5})\b`)

// processPort reads a running process's port from its output, once per change
// of the process list.
func processPort(process tools.ProcessSnapshot) string {
	for _, output := range []string{process.Stdout, process.Stderr, process.Screen} {
		if found := listening.FindAllStringSubmatch(ansi.Strip(output), -1); len(found) > 0 {
			return found[len(found)-1][1]
		}
	}
	return ""
}

// pollQueue keeps the messages waiting for the run, shown in the panel.
func (m *Model) pollQueue() {
	m.queued = nil
	if control, ok := m.app.CoderAgent.(agent.QueueControl); ok {
		m.queued = control.QueuedInstructions(m.session.ID)
	}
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
		done := 0
		for _, step := range steps {
			if step.Status == "completed" {
				done++
			}
		}
		section(textFor("PLANO", "PLAN"), fmt.Sprintf(textFor("%d de %d", "%d of %d"), done, len(steps)))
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
				row := bg
				if mark == "●" {
					row = P.PlanStep // the step under way stands out
				}
				body = append(body, Line(on(row, tint).Render(mark)+on(row, text).Render(" "+step.Title), inner, row))
			}
		}
		if hidden := len(steps) - (last - first); hidden > 0 {
			hint(fmt.Sprintf(textFor("  +%d etapas", "  +%d steps"), hidden))
		}
		if len(m.task.Criteria) > 0 {
			hint(textFor("Resultado esperado: ", "Expected outcome: ") + strings.Join(m.task.Criteria, ", "))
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
			body = append(body, on(bg, P.Muted).Render(fmt.Sprintf("%d ", i+1))+on(bg, P.Text).Render(strings.Join(strings.Fields(queued.Content), " ")))
		}
		more(len(m.queued))
		hint(textFor("↑ editar · Del remover", "↑ edit · Del remove"))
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

// checkNames maps each configured check's command to its name, so a running
// check shows under VERIFICAÇÕES and not as a process.
func checkNames() map[string]string {
	names := map[string]string{}
	if cfg := config.Get(); cfg != nil {
		for name, check := range cfg.Checks {
			names[strings.TrimSpace(check.Command)] = name
		}
	}
	return names
}

// shortDuration reads like the proposal: "0,8s" under ten seconds, "12s", "1m5s".
func shortDuration(d time.Duration) string {
	if d < 10*time.Second {
		return strings.Replace(fmt.Sprintf("%.1fs", d.Seconds()), ".", textFor(",", "."), 1)
	}
	return d.Round(time.Second).String()
}
