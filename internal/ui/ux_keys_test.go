package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/stretchr/testify/require"
)

func TestQuestionMarkOpensHelpOnlyWhenTheComposerIsEmpty(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	m.key(tea.KeyPressMsg{Code: '?', Text: "?"})
	require.NotNil(t, m.dialog, "? on an empty composer opens help")

	m = New(nil)
	m.width, m.height = 100, 30
	m.composer.SetValue("why")
	m.key(tea.KeyPressMsg{Code: '?', Text: "?"})
	require.Nil(t, m.dialog)
	require.Equal(t, "why?", m.composer.Value(), "mid-sentence ? is just a character")
}

func TestEscClearsTheDraftOnlyOnTheSecondPress(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	m.composer.SetValue("rascunho")
	m.key(esc)
	require.Equal(t, "rascunho", m.composer.Value(), "one Esc keeps the draft")
	require.Equal(t, clearDraftHint(), m.info)

	m.key(tea.KeyPressMsg{Code: 'x', Text: "x"})
	require.Empty(t, m.info, "another key disarms")
	m.key(esc)
	require.Equal(t, "rascunhox", m.composer.Value())
	m.key(esc)
	require.Empty(t, m.composer.Value())
	require.Empty(t, m.info)
}

func TestPickerProviderUsesTheConnectionProfile(t *testing.T) {
	require.Equal(t, models.ModelProvider("profile:nvidia"), pickerProvider(models.Model{Provider: "local", ProviderProfile: "nvidia"}))
	require.Equal(t, models.ModelProvider("openai"), pickerProvider(models.Model{Provider: "openai"}))
}

func TestListSaysHowManyItemsSitAboveAndBelow(t *testing.T) {
	var l List
	for i := range 10 {
		l.Items = append(l.Items, Item{Title: fmt.Sprint("item ", i)})
	}
	rows := func() string { return ansi.Strip(strings.Join(l.Render(40, 5), "\n")) }
	require.Len(t, l.Render(40, 5), 5)
	require.Contains(t, rows(), "↓ 6 more")
	require.NotContains(t, rows(), "↑")

	for range 6 {
		l.Move(1, 5)
	}
	require.Contains(t, rows(), "item 6", "the selection stays in view")
	require.Contains(t, rows(), "↑")
	require.Contains(t, rows(), "↓")
	require.LessOrEqual(t, len(l.Render(40, 5)), 5)

	l.Move(3, 5)
	require.Contains(t, rows(), "item 9")
	require.NotContains(t, rows(), "↓")

	short := List{Items: l.Items[:3]}
	require.NotContains(t, ansi.Strip(strings.Join(short.Render(40, 5), "\n")), "more", "a list that fits has no markers")
}
