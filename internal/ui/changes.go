package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/diff"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/review"
)

// reviewedMsg brings the outcome of an undo or redo.
type reviewedMsg struct {
	redo bool
	err  error
}

func reviewStore() *review.Store {
	cfg := config.Get()
	return review.New(cfg.WorkingDir, cfg.Data.Directory)
}

// openChanges lists the turns of this conversation that edited files, newest
// first, beside what Enter would do: undo an applied turn, redo an undone one.
func (m *Model) openChanges() tea.Cmd { return m.openChangesAt("") }

// openChangesAt opens the list on the newest turn that changed file, a path
// relative to the project; "" keeps the newest turn.
func (m *Model) openChangesAt(file string) tea.Cmd {
	if m.session.ID == "" {
		m.info = textFor("Nenhuma alteração nesta conversa", "No changes in this conversation")
		return nil
	}
	store := reviewStore()
	turns, err := store.List(m.session.ID)
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	var items []Item
	selected := -1
	root := config.Get().WorkingDir
	for _, turn := range slices.Backward(turns) {
		preview, err := store.Preview(m.session.ID, turn.ID, turn.Undone)
		if err != nil {
			continue
		}
		state := textFor("aplicada", "applied")
		if turn.Undone {
			state = textFor("desfeita", "undone")
		}
		group := time.Unix(turn.CreatedAt, 0).Format("02/01 15:04") + " · " + state
		for _, change := range preview.Changes { // one row per file, under its turn
			name := change.Path
			if relative, err := filepath.Rel(root, change.Path); err == nil && filepath.IsLocal(relative) {
				name = filepath.ToSlash(relative)
			}
			if selected < 0 && file != "" && (change.Path == file || name == file) {
				selected = len(items) // the newest turn that touched it
			}
			before, after := "", ""
			if change.Before != nil {
				before = *change.Before
			}
			if change.After != nil {
				after = *change.After
			}
			if !preview.Redo { // an undo preview runs backwards; the row shows what the turn did
				before, after = after, before
			}
			text, added, removed := diff.GenerateDiff(before, after, change.Path)
			items = append(items, Item{ID: turn.ID + "\x00" + change.Path, Group: group, Title: name, Right: fmt.Sprintf("+%d −%d", added, removed), Faint: turn.Undone,
				Value: changeRow{preview: preview, diff: tools.RedactCredentials(text)}})
		}
	}
	if len(items) == 0 {
		m.info = textFor("Nenhuma alteração de arquivo nesta conversa", "No file changes in this conversation")
		return nil
	}

	m.dialog = &listDialog{
		title:    textFor("Alterações", "Changes"),
		legend:   textFor("↑↓ arquivo · Enter desfaz ou refaz a interação · Esc volta à conversa", "↑↓ file · Enter undoes or redoes the turn · Esc back to the conversation"),
		noSearch: true,
		width:    1 << 10, // the whole screen: the diff needs the room
		split:    32,
		tall:     true,
		list:     List{Items: items, Grouped: true, Cursor: "◆", Selected: max(0, selected)},
		meta:     func(d *listDialog) string { return fmt.Sprintf(textFor("%d interações", "%d turns"), len(turns)) },
		side: func(m *Model, item Item, width int) []string {
			row := item.Value.(changeRow)
			head := textFor("Enter desfaz a interação", "Enter undoes the turn")
			if row.preview.Redo {
				head = textFor("Enter refaz a interação", "Enter redoes the turn")
			}
			if n := len(row.preview.Changes); n > 1 {
				head += fmt.Sprintf(textFor(" (%d arquivos)", " (%d files)"), n)
			}
			rows, _, _ := diffPreview(row.diff, width, max(3, m.height-13))
			return append([]string{Line(on(P.Surface, P.Muted).Render(head+":"), width, P.Surface)}, rows...)
		},
		choose: func(m *Model, item Item) tea.Cmd {
			m.dialog = nil
			return m.applyReview(item.Value.(changeRow).preview)
		},
	}
	return nil
}

// changeRow is one file of a turn: the diff shown and the turn Enter acts on.
type changeRow struct {
	preview review.Preview
	diff    string
}

// undoLast undoes the newest applied turn, or redoes the undone one; each
// file still goes through the approval card, which shows its diff.
func (m *Model) undoLast(redo bool) tea.Cmd {
	if m.session.ID == "" {
		m.info = textFor("Nada para desfazer nesta conversa", "Nothing to undo in this conversation")
		return nil
	}
	preview, err := reviewStore().Preview(m.session.ID, "", redo)
	switch {
	case errors.Is(err, review.ErrNothingToReview) && redo:
		m.info = textFor("Nada para refazer", "Nothing to redo")
	case errors.Is(err, review.ErrNothingToReview):
		m.info = textFor("Nada para desfazer nesta conversa", "Nothing to undo in this conversation")
	case err != nil:
		m.notice = err.Error()
	default:
		return m.applyReview(preview)
	}
	return nil
}

func (m *Model) applyReview(p review.Preview) tea.Cmd {
	if m.busy {
		m.notice = textFor("Aguarde ou cancele a execução antes de desfazer", "Wait for or cancel the run before undoing")
		return nil
	}
	id, permissions, flows := m.session.ID, m.app.Permissions, m.app.Workflows
	return func() tea.Msg {
		ctx := context.Background()
		var changed func() error
		if flows != nil {
			changed = func() error { return flows.Mutated(ctx, id) }
		}
		return reviewedMsg{redo: p.Redo, err: reviewStore().Apply(ctx, id, p, permissions, changed)}
	}
}

func (m *Model) reviewed(msg reviewedMsg) {
	switch {
	case errors.Is(msg.err, permission.ErrorPermissionDenied):
		m.info = textFor("Nada foi alterado: aprovação recusada", "Nothing changed: approval denied")
	case msg.err != nil:
		m.notice = msg.err.Error()
	case msg.redo:
		m.info = textFor("Interação refeita · rode as verificações de novo", "Turn redone · rerun your checks")
	default:
		m.info = textFor("Interação desfeita · comandos executados não são desfeitos", "Turn undone · commands that ran are not undone")
	}
}
