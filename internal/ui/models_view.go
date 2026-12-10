package ui

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
)

const (
	pickerProviderWidth = 26 // the providers column, its status included
	pickerModelRows     = 10
)

// view draws the picker as the proposal does: providers on the left, the
// provider's models in columns on the right, and below them the selected
// model's own settings.
func (p *modelPicker) view(m *Model) string {
	meta := ""
	if p.provider != "" {
		meta = providerName(p.provider)
	}
	box := Box{Title: p.title, Meta: meta, Width: min(p.width, m.width-4), PadX: 1, Accent: P.BorderStrong}
	inner := box.Inner()
	bg := P.Surface
	left, right := pickerProviderWidth, max(20, inner-pickerProviderWidth-2)
	bar := on(bg, P.Rule).Render("│ ")

	// The filter row carries the list's state on its right.
	filter := on(bg, P.Ask).Bold(true).Render("/ ") + on(bg, P.Faint).Render(textFor("filtrar modelos…", "filter models…"))
	if p.list.Query != "" {
		filter = on(bg, P.Ask).Bold(true).Render("/ ") + on(bg, P.Strong).Render(p.list.Query) + on(bg, P.Ask).Render("▏")
	}
	rows := []string{
		Line(on(bg, P.Faint).Render(textFor("PROVEDORES", "PROVIDERS")), left, bg) + bar + Spread(filter, p.listState(bg), right, bg),
		on(bg, P.Rule).Render(strings.Repeat("─", left) + "┼" + strings.Repeat("─", right+1)),
	}
	providers := p.providerRows(left, bg)
	list := p.modelRows(right, bg)
	for i := range max(len(providers), len(list)) {
		l, r := Line("", left, bg), Line("", right, bg)
		if i < len(providers) {
			l = providers[i]
		}
		if i < len(list) {
			r = list[i]
		}
		rows = append(rows, l+bar+r)
	}
	rows = append(rows, on(bg, P.Rule).Render(strings.Repeat("─", inner)))
	rows = append(rows, p.modelSheet(inner, bg)...)
	rows = append(rows, "")
	legend := textFor("Tab provedor/modelo · Enter usar · ←→ contexto · Ctrl+T digitar contexto · Shift+←→ raciocínio · Ctrl+R atualizar lista · Ctrl+A função · Ctrl+E conexão · Esc fechar",
		"Tab provider/model · Enter use · ←→ context · Ctrl+T type context · Shift+←→ reasoning · Ctrl+R refresh list · Ctrl+A role · Ctrl+E connection · Esc close")
	rows = append(rows, KeyRow(legend, inner, bg)...)
	for i := range rows {
		rows[i] = Line(rows[i], inner, bg)
	}
	return box.Render(strings.Join(rows, "\n"))
}

// listState: loading, refreshed, or how to refresh.
func (p *modelPicker) listState(bg color.Color) string {
	switch {
	case p.loading:
		return on(bg, P.Info).Render(textFor("↻ atualizando a lista…", "↻ refreshing the list…"))
	case p.err != nil:
		return on(bg, P.Danger).Render(textFor("lista indisponível", "list unavailable"))
	case p.refreshed:
		return on(bg, P.Success).Render(textFor("✓ atualizada agora", "✓ refreshed now"))
	}
	return on(bg, P.Faint).Render(results(len(p.list.Visible()))+" · ") + on(bg, P.Strong).Bold(true).Render("Ctrl+R") + on(bg, P.Faint).Render(textFor(" atualiza", " refreshes"))
}

// providerRows: each enabled connection with its state; the open one is marked.
func (p *modelPicker) providerRows(width int, bg color.Color) []string {
	if len(p.providers) == 0 {
		return []string{
			Line(on(bg, P.Muted).Render(textFor("Nenhuma conexão", "No connection")), width, bg),
			Line(on(bg, P.Faint).Render(textFor("Ctrl+E configura", "Ctrl+E sets one up")), width, bg),
		}
	}
	var rows []string
	for _, provider := range p.providers {
		state, tone := "●", P.Success
		switch {
		case provider == models.ProviderLocal:
			state, tone = "● local", P.Info
		case config.KeyMissing(provider):
			state, tone = textFor("▲ sem chave", "▲ no key"), P.Warning
		}
		row, mark, text, open := bg, "  ", P.Text, provider == p.provider
		if open {
			mark, text = "◆ ", P.Strong
			if p.onProviders {
				row = P.Selected
			}
		}
		name := ansi.Truncate(providerName(provider), width-14, "…")
		rows = append(rows, Spread(on(row, P.Ask).Render(mark)+on(row, text).Bold(open).Render(name), on(row, tone).Render(state+" "), width, row))
	}
	return rows
}

// modelRows: a header, then the models as columns of name, context, tools and cost.
func (p *modelPicker) modelRows(width int, bg color.Color) []string {
	const ctxW, toolsW, costW = 10, 8, 8
	nameW := max(8, width-2-ctxW-toolsW-costW)
	cell := func(text string, w int) string {
		text = ansi.Truncate(text, w-1, "…")
		return text + strings.Repeat(" ", w-ansi.StringWidth(text))
	}
	header := "  " + cell(textFor("MODELO", "MODEL"), nameW) + cell(textFor("CONTEXTO", "CONTEXT"), ctxW) + cell(textFor("FERRAM.", "TOOLS"), toolsW) + cell(textFor("CUSTO", "COST"), costW)
	rows := []string{Line(on(bg, P.Faint).Render(header), width, bg)}
	switch {
	case p.provider == "":
		return append(rows, Line(on(bg, P.Muted).Render(textFor("Nenhuma conexão ativa · Ctrl+E configura uma", "No active connection · Ctrl+E sets one up")), width, bg))
	case p.err != nil:
		return append(rows, Line(on(bg, P.Danger).Render(ansi.Truncate(textFor("Catálogo indisponível: ", "Catalog unavailable: ")+p.err.Error(), width, "…")), width, bg))
	}
	items := p.list.Visible()
	if len(items) == 0 && !p.loading {
		return append(rows, Line(on(bg, P.Muted).Render("  "+textFor("Nada encontrado", "Nothing found")), width, bg))
	}
	p.list.keepVisible(pickerModelRows)
	end := min(len(items), p.list.Offset+pickerModelRows)
	for i := p.list.Offset; i < end; i++ {
		model := items[i].Value.(models.Model)
		selected := i == p.list.Selected && !p.onProviders
		row, text := bg, P.Text
		if selected {
			row, text = P.Selected, P.Strong
		}
		mark := "  "
		if model.ID == p.active {
			mark = "● "
		}
		contextTone := text
		if ownContext(model) {
			contextTone = P.Info
		}
		tools, toolsTone := "—", P.Faint
		if model.SupportsTools != nil {
			tools, toolsTone = textFor("não", "no"), P.Danger
			if *model.SupportsTools {
				tools, toolsTone = textFor("sim", "yes"), P.Success
			}
		}
		line := on(row, P.Execute).Render(mark) + on(row, text).Bold(selected).Render(cell(modelLabel(model), nameW)) +
			on(row, contextTone).Render(cell(modelContext(model), ctxW)) + on(row, toolsTone).Render(cell(tools, toolsW)) + on(row, P.Muted).Render(cell(modelCost(model), costW))
		rows = append(rows, Line(line, width, row))
	}
	if more := len(items) - end; more > 0 {
		rows = append(rows, Line(on(bg, P.Faint).Render(fmt.Sprintf(textFor("  ↓ mais %d", "  ↓ %d more"), more)), width, bg))
	}
	return rows
}

// modelContext is the context column: "128k", "~32k" estimated, "128k*" set on the model.
func modelContext(model models.Model) string {
	own := ownContext(model)
	model = resolvedModel(model)
	if model.ContextWindow <= 0 {
		return "—"
	}
	text := compactTokens(model.ContextWindow)
	if model.ContextEstimated {
		text = "~" + text
	}
	if own {
		text += "*"
	}
	return text
}

// resolvedModel applies the provider's defaults, when a configuration is loaded.
func resolvedModel(model models.Model) models.Model {
	if config.Get() == nil {
		return model
	}
	return config.ModelWithProviderDefaults(model)
}

// modelCost is the price per million input tokens; "local" runs on this machine.
func modelCost(model models.Model) string {
	switch {
	case model.Provider == models.ProviderLocal && !isCloud(model):
		return "local"
	case model.CostPer1MIn > 0:
		return fmt.Sprintf("$%.2f", model.CostPer1MIn)
	}
	return "—"
}

// modelSheet is the selected model's own settings: context, reasoning and
// output, each saved with the model.
func (p *modelPicker) modelSheet(width int, bg color.Color) []string {
	item, ok := p.list.Current()
	if !ok {
		return []string{on(bg, P.Faint).Render(textFor("Escolha um modelo para ver as opções dele", "Pick a model to see its settings"))}
	}
	model := item.Value.(models.Model)
	resolved := resolvedModel(model)
	key := func(text string) string { return on(bg, P.Muted).Render(fmt.Sprintf("%-12s", text)) }
	note := func(text string) string { return on(bg, P.Faint).Render("   " + text) }
	value := func(text string) string {
		return on(bg, P.Ask).Bold(true).Render("‹ ") + on(bg, P.Strong).Bold(true).Render(text) + on(bg, P.Ask).Bold(true).Render(" ›")
	}
	name := on(bg, P.Strong).Bold(true).Render(modelLabel(model)) + on(bg, P.Muted).Render(" · "+providerName(p.provider))
	if model.ID == p.active {
		name += on(bg, P.Execute).Render(textFor(" · em uso", " · in use"))
	}
	rows := []string{Spread(name, on(bg, P.Faint).Render(textFor("vale só para este modelo", "applies to this model only")), width, bg), ""}

	window, source := textFor("automático", "automatic"), ""
	if ownContext(model) {
		window = compactTokens(resolved.ContextWindow)
		source = textFor("← até automático volta ao provedor", "← to automatic returns to the provider")
	} else {
		held, isLoaded := p.loaded[model.APIModel]
		source = p.contextLabel(model, held, isLoaded) + textFor(" informado pelo provedor", " reported by the provider")
	}
	if p.typing {
		field := on(P.Field, P.Strong).Render(" "+p.draft) + on(P.Field, P.Ask).Render("▏")
		rows = append(rows, Spread(key(textFor("Contexto", "Context"))+field+note(textFor("ex.: 700k, 1M, 700000 · vazio = automático", "e.g. 700k, 1M, 700000 · empty = automatic")), on(bg, P.Faint).Render(textFor("Enter salva · Esc volta", "Enter saves · Esc back")), width, bg))
	} else {
		if memory := p.localMemory(); memory > 0 && resolved.KVBytesPerToken > 0 {
			used := resolved.ContextWindow
			if safe := resolved.SafeContext(memory); !ownContext(model) && safe >= 4096 && used > safe {
				used = safe
				source = fmt.Sprintf(textFor("limitado a %s para caber em 1/4 da memória", "limited to %s to fit a quarter of memory"), compactTokens(safe))
			}
			source += " · cache ≈ " + gigabytes(resolved.ContextMemory(used))
		}
		rows = append(rows, Spread(key(textFor("Contexto", "Context"))+value(window)+note(source), on(bg, P.Faint).Render(textFor("←→ · Ctrl+T digitar", "←→ · Ctrl+T type")), width, bg))
	}

	reasoning := textFor("não ajusta", "not adjustable")
	if choices := resolved.ReasoningChoices(); len(choices) > 0 {
		reasoning = textFor("use o modelo para ajustar", "use the model to adjust it")
		if model.ID == p.active && p.role == config.AgentCoder {
			names := make([]string, len(choices))
			for i, choice := range choices {
				names[i] = effortName(choice)
			}
			rows = append(rows, Spread(key(textFor("Raciocínio", "Reasoning"))+value(effortName(currentEffort()))+note(strings.Join(names, " · ")), on(bg, P.Faint).Render("Shift+←→"), width, bg))
			reasoning = ""
		}
	}
	if reasoning != "" {
		rows = append(rows, key(textFor("Raciocínio", "Reasoning"))+on(bg, P.Faint).Render(reasoning))
	}
	if resolved.DefaultMaxTokens > 0 {
		rows = append(rows, key(textFor("Saída máx.", "Max output"))+on(bg, P.Text).Render(compactTokens(resolved.DefaultMaxTokens))+note(textFor("no máximo metade do contexto", "at most half the context")))
	}
	return rows
}

// currentEffort is the chat model's reasoning effort; "" is the default.
func currentEffort() string {
	if cfg := config.Get(); cfg != nil {
		return cfg.Agents[config.AgentCoder].ReasoningEffort
	}
	return ""
}
