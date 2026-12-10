package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/fileutil"
	"github.com/raulaguila/opcode/internal/llm/tools"
)

// diffRows is how many changed lines the approval card previews.
const diffRows = 6

// approvalView is the proposal's approval card, docked above the composer:
// what will happen and where, the change itself and three numbered choices.
func (m *Model) approvalView() string {
	request := m.approval
	verb := config.Text("Aprovar ", "Approve ") + request.ToolName
	scope := config.Text("2 Repetir sem perguntar nesta sessão", "2 Repeat without asking this session")
	var diff, command, file string
	switch params := request.Params.(type) {
	case tools.EditPermissionsParams:
		diff, file = params.Diff, params.FilePath
	case tools.WritePermissionsParams:
		diff, file = params.Diff, params.FilePath
	case tools.BashPermissionsParams:
		command = params.Command
	}
	switch request.ToolName {
	case tools.EditToolName, tools.WriteToolName, tools.PatchToolName:
		verb = config.Text("Editar", "Edit")
		scope = config.Text("2 Permitir edições no projeto nesta sessão", "2 Allow project edits this session")
	case tools.BashToolName:
		verb = config.Text("Executar comando", "Run command")
		scope = config.Text("2 Permitir este comando exato na sessão", "2 Allow this exact command this session")
	case tools.FetchToolName:
		verb = config.Text("Acessar a rede", "Access the network")
	}
	if request.ToolName == tools.BashToolName && request.Action == "network" {
		verb = config.Text("Liberar rede para este comando", "Allow network for this command")
	}
	bg := P.ApprovalCard
	box := Box{Width: m.chatWidth() - 2*gutter + 2, PadX: 2, PadY: 1, Accent: P.Warning, Background: bg, Outer: P.Ground}
	inner := box.Inner()
	limit := diffRows
	if m.fullDiff {
		limit = max(diffRows, m.height-20) // the whole change, as far as the screen allows
	}
	preview, added, removed := diffPreview(diff, inner, limit)
	title := on(bg, P.Warning).Bold(true).Render("! ") + on(bg, P.Strong).Bold(true).Render(verb)
	if file != "" {
		name := file
		if rel, err := filepath.Rel(config.WorkingDirectory(), file); err == nil && !strings.HasPrefix(rel, "..") {
			name = rel
		}
		title += on(bg, P.Info).Render(" "+name) + on(bg, P.AddedText).Render(fmt.Sprintf(" +%d", added)) + on(bg, P.RemovedText).Render(fmt.Sprintf(" −%d", removed))
	}
	where := ""
	if request.Path != "" {
		where = on(bg, P.Faint).Render(config.Text("escopo: ", "scope: ") + fileutil.HomeRelative(request.Path))
	}
	lines := []string{Spread(title, where, inner, bg)}
	if file == "" && command == "" && request.Description != "" {
		lines = append(lines, on(bg, P.Text).Render(request.Description))
	}
	if command != "" {
		lines = append(lines, "", Line(on(P.Field, P.Faint).Render(" $ ")+on(P.Field, P.Strong).Render(strings.Join(strings.Fields(command), " ")), inner, P.Field))
	}
	if len(preview) > 0 {
		lines = append(append(lines, ""), preview...)
		if !m.fullDiff {
			lines = append(lines, on(bg, P.Faint).Render(config.Text("T mostra o diff inteiro", "T shows the whole diff")))
		}
	}
	gap := on(bg, bg).Render("  ")
	lines = append(lines, "",
		Button(config.Text("1 Permitir uma vez", "1 Allow once"), true, P.Warning)+gap+
			Button(scope, false, P.Warning)+gap+
			on(P.Raised, P.Danger).Render(" "+config.Text("3 Recusar", "3 Deny")+" "),
		on(bg, P.Faint).Render(config.Text("1 · 2 · 3 respondem com o campo vazio. Enter nunca aprova.", "1 · 2 · 3 answer while the composer is empty. Enter never approves.")),
	)
	for i := range lines {
		lines[i] = Line(lines[i], inner, bg)
	}
	return indentBlock(box.Render(strings.Join(lines, "\n")))
}

// diffPreview draws the first changed lines of a unified diff with their
// line numbers, on the field ground, and counts additions and removals.
func diffPreview(diff string, width, limit int) (rows []string, added, removed int) {
	newLine, oldLine, shown, hidden := 0, 0, 0, 0
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "@@"):
			// "@@ -12,3 +12,8 @@": read where both sides start.
			for _, field := range strings.Fields(line) {
				start, _, _ := strings.Cut(field[1:], ",")
				if n, err := strconv.Atoi(start); err == nil && field[0] == '+' {
					newLine = n
				} else if err == nil && field[0] == '-' {
					oldLine = n
				}
			}
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		case line == "" || line[0] == '\\' || newLine == 0 && oldLine == 0:
			continue
		}
		bg, fg, numberColor, number := P.Field, P.Faint, P.Faint, newLine
		switch line[0] {
		case '+':
			bg, fg, numberColor = P.Added, P.AddedText, P.AddedNumber
			newLine++
		case '-':
			bg, fg, numberColor, number = P.Removed, P.RemovedText, P.RemovedText, oldLine
			oldLine++
		default:
			newLine++
			oldLine++
		}
		if shown >= limit {
			hidden++
			continue
		}
		shown++
		text := strings.ReplaceAll(line, "\t", "    ")
		rows = append(rows, Line(on(bg, numberColor).Render(fmt.Sprintf("%5d  ", number))+on(bg, fg).Render(ansi.Strip(text)), width, bg))
	}
	if hidden > 0 {
		rows = append(rows, Line(on(P.Field, P.Faint).Render(fmt.Sprintf(config.Text("    …  mais %d linhas · T mostra tudo", "    …  %d more lines · T shows all"), hidden)), width, P.Field))
	}
	if len(rows) > 0 {
		rows = append([]string{Line("", width, P.Field)}, append(rows, Line("", width, P.Field))...)
	}
	return rows, added, removed
}
