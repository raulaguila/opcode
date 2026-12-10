package ui

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/ui/layout"
)

func textFor(pt, en string) string { return config.Text(pt, en) }

// listDialog is a framed List that floats over the screen: the palette, the
// model picker and the conversations are all one of these.
type listDialog struct {
	title, legend string
	meta          func(*listDialog) string
	list          List
	width         int
	searchPrompt  string
	placeholder   string
	noSearch      bool // the details view lists without a field
	tall          bool // fills the screen's height, as the changes view does
	split         int  // percent of the width the list takes beside a side column; 45 by default
	// header adds rows between search and list (tabs); side draws a column
	// beside the list (details, a preview); choose acts on Enter.
	header func(*Model, int) []string
	side   func(*Model, Item, int) []string
	choose func(*Model, Item) tea.Cmd
	keys   func(*Model, tea.KeyPressMsg) (tea.Cmd, bool)
}

const listRows = 12

// rows is how many list rows fit: a fixed dozen, or the screen for a tall one.
func (d *listDialog) rows(m *Model) int {
	if d.tall {
		return max(3, m.height-12)
	}
	return min(listRows, max(3, m.height-14))
}

func (d *listDialog) view(m *Model) string {
	width := min(d.width, m.width-4)
	box := Box{Title: d.title, Width: width, PadX: 2, PadY: 1}
	if d.meta != nil {
		box.Meta = d.meta(d)
	}
	inner := box.Inner()
	listWidth := inner
	var side []string
	if current, ok := d.list.Current(); ok && d.side != nil && inner >= 70 {
		split := d.split
		if split == 0 {
			split = 45
		}
		listWidth = inner * split / 100
		side = d.side(m, current, inner-listWidth-3)
	}
	var rows []string
	if d.header != nil {
		rows = append(rows, d.header(m, listWidth)...)
	}
	if !d.noSearch {
		placeholder := d.placeholder
		if placeholder == "" {
			placeholder = textFor("Buscar", "Search")
		}
		field := on(P.Field, P.Ask).Render(" "+d.searchPrompt+" ") + on(P.Field, P.Strong).Render(d.list.Query) + on(P.Field, P.Ask).Render("▏")
		if d.list.Query == "" {
			field = on(P.Field, P.Ask).Render(" "+d.searchPrompt+" ") + on(P.Field, P.Faint).Render(placeholder)
		}
		rows = append(rows, Line(field, listWidth, P.Field), Line("", listWidth, P.Surface))
	}
	rows = append(rows, d.list.Render(listWidth, d.rows(m))...)
	for i := range rows {
		rows[i] = Line(rows[i], listWidth, P.Surface)
	}
	if side != nil {
		rule := on(P.Surface, P.Border).Render(" │ ")
		for len(rows) < len(side) {
			rows = append(rows, Line("", listWidth, P.Surface))
		}
		for i := range rows {
			right := ""
			if i < len(side) {
				right = side[i]
			}
			rows[i] += rule + right
		}
	}
	if d.legend != "" {
		rows = append(rows, "")
		rows = append(rows, KeyRow(d.legend, inner, P.Surface)...)
	}
	return box.Render(strings.Join(rows, "\n"))
}

func (d *listDialog) key(m *Model, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if d.keys != nil {
		if cmd, done := d.keys(m, msg); done {
			return cmd, true
		}
	}
	rows := d.rows(m)
	switch msg.String() {
	case "esc":
		m.dialog = nil
		return nil, true
	case "up":
		d.list.Move(-1, rows)
	case "down":
		d.list.Move(1, rows)
	case "enter":
		if item, ok := d.list.Current(); ok && d.choose != nil {
			return d.choose(m, item), true
		}
	case "backspace":
		if q := []rune(d.list.Query); len(q) > 0 {
			d.list.SetQuery(string(q[:len(q)-1]))
		}
	case "ctrl+u":
		d.list.SetQuery("")
	default:
		if msg.Text != "" {
			d.list.SetQuery(d.list.Query + msg.Text)
		}
	}
	return nil, true
}

func (d *listDialog) paste(text string) { d.list.SetQuery(d.list.Query + text) }

// floating is what every panel over the screen offers it.
type floating interface {
	view(*Model) string
	key(*Model, tea.KeyPressMsg) (tea.Cmd, bool)
}

// overlay centers a floating panel over the screen.
func (m *Model) overlay(base string) string {
	if m.dialog == nil {
		return base
	}
	// The screen behind recedes, as in the proposal: plain text in a faint
	// tone. It changes rarely while a panel is open, so it is kept.
	if base != m.behind {
		var dimmed []string
		// Half-block frame edges would peek out beside the panel as stray
		// fragments; the receded screen keeps its text without them.
		plain := strings.NewReplacer("▁", " ", "▔", " ", "▕", " ", "▏", " ").Replace(ansi.Strip(base))
		for _, line := range strings.Split(plain, "\n") {
			dimmed = append(dimmed, on(P.Ground, P.Dim).Render(line))
		}
		m.behind, m.dimmed = base, strings.Join(dimmed, "\n")
	}
	base = m.dimmed
	panel := m.dialog.view(m)
	x := max(0, (m.width-ansi.StringWidth(strings.SplitN(panel, "\n", 2)[0]))/2)
	y := max(1, (m.height-strings.Count(panel, "\n")-1)/3)
	m.placeHosted(x, y)
	return layout.PlaceOverlay(x, y, panel, base, false)
}

// confirmQuit asks before closing and says what stays and what is lost. Idle,
// Enter quits; during a run Enter stays, P pauses and quits, a second Ctrl+C
// quits at once.
type confirmQuit struct{}

func (confirmQuit) view(m *Model) string {
	box := Box{Title: textFor("Sair do opcode?", "Quit opcode?"), Meta: textFor("Ctrl+C de novo sai", "Ctrl+C again quits"), Width: min(72, m.width-4), PadX: 2, PadY: 1}
	inner := box.Inner()
	bg := P.Surface
	var rows []string
	row := func(mark string, tone color.Color, text, note string) {
		rows = append(rows, Line(on(bg, tone).Render(mark+" ")+on(bg, P.Text).Render(text)+on(bg, P.Faint).Render(note), inner, bg))
	}
	if m.busy {
		rows = append(rows, Line(on(bg, P.Warning).Bold(true).Render("▲ "+textFor("Execução em andamento: ", "A run is in progress: "))+on(bg, P.Text).Render(textFor("ela para no meio.", "it stops midway.")), inner, bg), "")
	}
	title := strings.TrimSpace(m.session.Title)
	if title != "" {
		title = " · " + title
	}
	row("✓", P.Success, textFor("Conversa salva", "Conversation saved"), title)
	if len(m.task.Steps) > 0 && !planDone(m.task.Steps) {
		row("✓", P.Success, textFor("Plano salvo", "Plan saved"), textFor(" · /resume retoma", " · /resume picks it up"))
	}
	if files := len(m.changedFiles()); files > 0 {
		row("✓", P.Success, textFor("Alterações ficam no disco", "Changes stay on disk"), fmt.Sprintf(textFor(" · %d arquivo(s)", " · %d file(s)"), files))
	}
	if m.busy {
		checks, background, _ := m.panelProcesses()
		for _, process := range append(checks, background...) {
			row("✗", P.Danger, strings.Join(strings.Fields(process.Command), " "), textFor(" é encerrado", " is stopped"))
		}
		if n := len(m.queued); n > 0 {
			row("✗", P.Danger, fmt.Sprintf(textFor("%d mensagem(ns) na fila não são enviadas", "%d queued message(s) are not sent"), n), "")
		}
	}
	gap := on(bg, bg).Render("  ")
	buttons := Button(textFor("Sair · Enter", "Quit · Enter"), true, P.Danger) + gap + Button(textFor("Ficar · Esc", "Stay · Esc"), false, P.Ask)
	if m.busy { // Enter stays: a stray key must not stop the work
		buttons = Button(textFor("Ficar · Enter", "Stay · Enter"), true, P.Ask) + gap + Button(textFor("Pausar e sair · P", "Pause and quit · P"), false, P.Ask) + gap +
			on(P.DangerCard, P.Danger).Render(" "+textFor("Sair agora · Ctrl+C", "Quit now · Ctrl+C")+" ")
	}
	rows = append(rows, Line("", inner, bg), Line(buttons, inner, bg))
	return box.Render(strings.Join(rows, "\n"))
}

func (confirmQuit) key(m *Model, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	key := msg.String()
	switch {
	case key == "ctrl+c":
		return tea.Quit, true
	case m.busy && (key == "enter" || key == "esc" || key == "n"):
		m.dialog = nil
	case m.busy && key == "p":
		if m.app != nil && m.app.CoderAgent != nil {
			m.app.CoderAgent.Cancel(m.session.ID) // stop cleanly, so the plan keeps its place
		}
		return tea.Quit, true
	case key == "enter" || key == "s" || key == "y":
		return tea.Quit, true
	case key == "esc" || key == "n":
		m.dialog = nil
	}
	return nil, true
}
