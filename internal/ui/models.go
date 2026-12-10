package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
)

type catalogMsg struct {
	provider models.ModelProvider
	models   []models.Model
	err      error
	loaded   map[string]models.OllamaRuntime // what a local Ollama holds in memory
}

// modelPicker holds the provider tabs and the catalog of the selected one.
type modelPicker struct {
	*listDialog
	providers   []models.ModelProvider
	provider    models.ModelProvider
	catalog     []models.Model
	loaded      map[string]models.OllamaRuntime
	active      models.ModelID
	loading     bool
	refreshed   bool   // the last load came from Ctrl+R
	onProviders bool   // Tab moved the cursor to the providers column
	typing      bool   // Ctrl+T: the context is being typed
	draft       string // the context typed so far
	err         error
	role        config.AgentName // which job the chosen model does; Ctrl+A cycles it
}

var roles = []config.AgentName{config.AgentCoder, config.AgentTask, config.AgentTitle, config.AgentSummarizer}

func roleName(role config.AgentName) string {
	switch role {
	case config.AgentTask:
		return textFor("tarefas", "tasks")
	case config.AgentTitle:
		return textFor("títulos", "titles")
	case config.AgentSummarizer:
		return textFor("resumos", "summaries")
	}
	return textFor("principal", "main")
}

func enabledProviders() []models.ModelProvider {
	cfg := config.Get()
	if cfg == nil {
		return nil
	}
	var out []models.ModelProvider
	for id, p := range cfg.ProviderProfiles {
		if !p.Disabled {
			out = append(out, models.ModelProvider("profile:"+id))
		}
	}
	for id, p := range cfg.Providers {
		if !p.Disabled {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, func(a, b models.ModelProvider) int {
		ra, rb := models.ProviderPopularity[a], models.ProviderPopularity[b]
		if ra == 0 {
			ra = 999
		}
		if rb == 0 {
			rb = 999
		}
		if ra != rb {
			return ra - rb
		}
		return strings.Compare(string(a), string(b))
	})
	return out
}

func providerName(p models.ModelProvider) string {
	if id, ok := strings.CutPrefix(string(p), "profile:"); ok {
		if profile := config.Get().ProviderProfiles[id]; profile.Name != "" {
			return profile.Name
		}
		return id
	}
	switch p {
	case models.ProviderLocal:
		if config.Get().Providers[p].API == "ollama" {
			return "Ollama"
		}
		return textFor("Servidor local", "Local server")
	case models.ProviderOpenAI:
		return "OpenAI"
	case models.ProviderAnthropic:
		return "Anthropic"
	case models.ProviderGemini:
		return "Gemini"
	case models.ProviderOpenRouter:
		return "OpenRouter"
	}
	return string(p)
}

// pickerProvider is the picker tab a model belongs to: its connection profile
// when it has one, since profiles share backends such as "local".
func pickerProvider(model models.Model) models.ModelProvider {
	if model.ProviderProfile != "" {
		return models.ModelProvider("profile:" + model.ProviderProfile)
	}
	return model.Provider
}

func (m *Model) openModels() tea.Cmd {
	picker := &modelPicker{providers: enabledProviders(), role: config.AgentCoder}
	if m.app != nil && m.app.CoderAgent != nil {
		picker.provider = pickerProvider(m.app.CoderAgent.Model())
	}
	if !slices.Contains(picker.providers, picker.provider) && len(picker.providers) > 0 {
		picker.provider = picker.providers[0]
	}
	picker.listDialog = &listDialog{
		title:  textFor("Escolher modelo", "Choose model"),
		width:  110,
		choose: picker.choose,
		keys:   picker.keys,
	}
	m.dialog = picker
	return picker.load()
}

func (p *modelPicker) load() tea.Cmd {
	if p.provider == "" {
		return nil
	}
	p.loading, p.err = true, nil
	provider := p.provider
	fetch := config.ModelCatalog(provider)
	if id, ok := strings.CutPrefix(string(provider), "profile:"); ok {
		fetch = config.ProfileModelCatalog(id)
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		// Metadata says which models take tools and images; the plain list is the fallback.
		found, err := fetch(ctx)
		if err != nil {
			found, err = fetch(models.WithoutCatalogMetadata(ctx))
		}
		msg := catalogMsg{provider: provider, models: found, err: err}
		if base, key, ok := config.OllamaConnection(provider); ok {
			if running, err := models.InspectOllama(ctx, base, key); err == nil {
				msg.loaded = map[string]models.OllamaRuntime{}
				for _, model := range running {
					msg.loaded[model.Name] = model
				}
			}
		}
		return msg
	}
}

// accept fills the list: local models first, then hosted ones; the active
// model carries a check.
func (p *modelPicker) accept(m *Model, msg catalogMsg) {
	if msg.provider != p.provider {
		return
	}
	current, _ := p.list.Current()
	query := p.list.Query
	p.loading, p.err, p.catalog, p.loaded = false, msg.err, msg.models, msg.loaded
	p.markActive(m)
	p.fill()
	p.list.Query = query // a reload (Ctrl+R, ←→) keeps the search and the selected model
	p.reselect(current.ID)
}

// reselect moves the cursor back to the model with this ID, when listed.
func (p *modelPicker) reselect(id string) {
	for i, item := range p.list.Visible() {
		if item.ID == id {
			p.list.Selected = i
			p.list.keepVisible(min(listRows, 20))
		}
	}
}

// markActive checks the model doing the picker's role.
func (p *modelPicker) markActive(m *Model) {
	p.active = ""
	if p.role != config.AgentCoder {
		if cfg := config.Get(); cfg != nil {
			p.active = cfg.Agents[p.role].Model
		}
	} else if m.app != nil && m.app.CoderAgent != nil {
		p.active = m.app.CoderAgent.Model().ID
	}
}

// fill lists the catalog. The details view drops groups and facts, and shows
// embedding models greyed out, as the proposal does.
func (p *modelPicker) fill() {
	var items []Item
	for _, model := range p.catalog {
		item := Item{ID: string(model.ID), Title: modelLabel(model), Value: model, Group: textFor("Locais", "Local")}
		switch {
		case model.EmbeddingOnly():
			continue // makes embeddings, not chat
		}
		if isCloud(model) {
			item.Group = textFor("Nuvem", "Cloud")
		}
		if model.ID == p.active {
			item.Mark = "✓"
		}
		items = append(items, item)
	}
	rank := func(item Item) int {
		switch {
		case item.Faint:
			return 3
		case item.Mark != "":
			return 0
		case isCloudGroup(item):
			return 2
		}
		return 1
	}
	slices.SortStableFunc(items, func(a, b Item) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a.Title, b.Title)
	})
	// The active cloud model leads the list but stays in its group.
	if len(items) > 0 && items[0].Mark != "" && isCloudGroup(items[0]) {
		slices.SortStableFunc(items, func(a, b Item) int { return boolRank(isCloudGroup(a)) - boolRank(isCloudGroup(b)) })
	}
	p.list = List{Items: items}
}

func isCloudGroup(item Item) bool { return item.Group == textFor("Nuvem", "Cloud") }

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isCloud(model models.Model) bool {
	name := strings.ToLower(model.APIModel)
	return model.Hosting == "cloud" || strings.HasSuffix(name, ":cloud") || strings.HasSuffix(name, "-cloud")
}

// modelLabel is the model's API ID, as the proposal lists it: catalog names
// drop the size tag ("Gemma4" for gemma4:12b).
func modelLabel(model models.Model) string {
	if model.APIModel != "" {
		return model.APIModel
	}
	return string(model.ID)
}

func compactTokens(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%dM", n>>20)
	}
	if n >= 1_000_000 && n%1_000_000 == 0 {
		return fmt.Sprintf("%dM", n/1_000_000)
	}
	if n >= 1024 && n%1024 == 0 {
		return fmt.Sprintf("%dk", n/1024)
	}
	if n >= 1000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprint(n)
}

// ownContext says the user set this model's context window.
func ownContext(model models.Model) bool {
	cfg := config.Get()
	if cfg == nil {
		return false
	}
	saved, ok := cfg.Models[model.ID]
	return ok && !saved.UsesAutomaticContext()
}

func (p *modelPicker) meta() string {
	chat := 0
	for _, model := range p.catalog {
		if !model.EmbeddingOnly() {
			chat++
		}
	}
	name := providerName(p.provider)
	switch {
	case p.provider == "":
		return ""
	case p.loading:
		return name + textFor(" · carregando…", " · loading…")
	case p.list.Query != "":
		return name + " · " + results(len(p.list.Visible()))
	}
	// The list's group already names the provider; say what is hidden instead.
	count := fmt.Sprintf(textFor("%d modelos", "%d models"), chat)
	if chat == 1 {
		count = textFor("1 modelo", "1 model")
	}
	if hidden := len(p.catalog) - chat; hidden > 0 {
		count += fmt.Sprintf(textFor(" · %d de embedding oculto", " · %d embedding hidden"), hidden)
	}
	return count
}

// providerHost is the connection's address without scheme and path.
func providerHost(p models.ModelProvider) string {
	cfg := config.Get()
	base := cfg.Providers[p].BaseURL
	if id, ok := strings.CutPrefix(string(p), "profile:"); ok {
		base = cfg.ProviderProfiles[id].BaseURL
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return u.Host
	}
	return ""
}

func (p *modelPicker) keys(m *Model, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if p.typing {
		return p.typeContext(m, msg), true
	}
	switch msg.String() {
	case "ctrl+t":
		if item, ok := p.list.Current(); ok && !item.Faint {
			p.typing, p.draft = true, ""
		}
		return nil, true
	case "shift+left", "shift+right":
		if p.role != config.AgentCoder || m.app == nil || m.app.CoderAgent == nil {
			return nil, true
		}
		return p.cycleReasoning(m), true
	case "up", "down", "enter":
		if !p.onProviders || len(p.providers) == 0 {
			return nil, false
		}
		if msg.String() == "enter" { // the provider is already open: go pick its model
			p.onProviders = false
			return nil, true
		}
		step := 1
		if msg.String() == "up" {
			step = -1
		}
		i := slices.Index(p.providers, p.provider)
		p.provider = p.providers[(i+step+len(p.providers))%len(p.providers)]
		p.catalog, p.list = nil, List{}
		return p.load(), true
	case "left", "right": // the search field has no cursor, so the arrows are free
		step := 1
		if msg.String() == "left" {
			step = -1
		}
		return p.stepContext(m, step), true
	case "ctrl+r":
		cmd := p.load()
		p.refreshed = cmd != nil
		return cmd, true
	case "tab", "shift+tab":
		p.onProviders = !p.onProviders && len(p.providers) > 1
		return nil, true
	case "ctrl+a":
		p.role = roles[(slices.Index(roles, p.role)+1)%len(roles)]
		p.markActive(m)
		p.fill()
		p.title = textFor("Escolher modelo", "Choose model")
		if p.role != config.AgentCoder {
			p.title += " · " + roleName(p.role)
		}
		return nil, true
	case "ctrl+e": // Ctrl+P stays the global key for commands run
		m.dialog = nil
		return m.openSettings(), true
	}
	return nil, false
}

func (p *modelPicker) choose(m *Model, item Item) tea.Cmd {
	if item.Faint {
		m.info = textFor("Modelo de embeddings: não conversa", "Embedding model: not for chat")
		return nil
	}
	model := item.Value.(models.Model)
	selected, err := m.app.CoderAgent.SelectModel(p.role, model)
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	m.dialog = nil
	m.notice = ""
	m.info = fmt.Sprintf(textFor("Modelo: %s", "Model: %s"), modelLabel(selected))
	if p.role != config.AgentCoder {
		m.info = fmt.Sprintf(textFor("Modelo de %s: %s", "Model for %s: %s"), roleName(p.role), modelLabel(selected))
		if !config.Get().Agents[p.role].OwnModel {
			m.info = fmt.Sprintf(textFor("%s seguem o modelo do chat", "%s follow the chat's model"), roleName(p.role))
		}
	}
	if elsewhere := config.AuxiliaryElsewhere(); len(elsewhere) > 0 {
		names := make([]string, len(elsewhere))
		for i, role := range elsewhere {
			names[i] = roleName(role)
		}
		m.info += fmt.Sprintf(textFor(" · %s seguem em outra conexão (Ctrl+A no seletor muda)", " · %s stay on another connection (Ctrl+A in the picker changes it)"), strings.Join(names, ", "))
	}
	return nil
}

func (p *modelPicker) contextLabel(model models.Model, held models.OllamaRuntime, isLoaded bool) string {
	switch {
	case isLoaded && held.Context > 0 && model.ContextWindow > 0 && held.Context != model.ContextWindow:
		return fmt.Sprintf(textFor("%s em uso · %s suportado", "%s in use · %s supported"), compactTokens(held.Context), compactTokens(model.ContextWindow))
	case model.ContextWindow > 0:
		context := compactTokens(model.ContextWindow)
		if model.ContextEstimated {
			context = "~" + context + textFor(" estimado", " estimated")
		}
		if model.ID == p.active {
			context += textFor(" · em uso", " · in use")
		}
		return context
	}
	return textFor("não informado", "not reported")
}

func effortName(effort string) string {
	switch effort {
	case "low":
		return textFor("baixo", "low")
	case "medium":
		return textFor("médio", "medium")
	case "high":
		return textFor("alto", "high")
	case "minimal":
		return textFor("mínimo", "minimal")
	case "":
		return textFor("padrão", "default")
	}
	return effort
}

// contextWindows are the context sizes ←→ step through; 0 is automatic.
var contextWindows = []int64{0, 8192, 16384, 32768, 65536, 131072, 262144, 524288, 1 << 20, 2 << 20}

// stepContext moves the selected model's context one size; it belongs to the
// model, whichever provider serves it. The model in use is chosen again so the
// run picks the new size up.
func (p *modelPicker) stepContext(m *Model, step int) tea.Cmd {
	item, ok := p.list.Current()
	if !ok || item.Faint {
		return nil
	}
	if err := m.saveGuard(); err != nil {
		m.notice = err.Error()
		return nil
	}
	model := item.Value.(models.Model)
	var current int64
	if resolved := config.ModelWithProviderDefaults(model); !resolved.UsesAutomaticContext() {
		current = resolved.ContextWindow
	}
	return p.setContext(m, model, nextContext(current, step))
}

// localMemory is this machine's RAM when the open provider is an Ollama
// running here, so a context's cache is paid for here; 0 otherwise.
func (p *modelPicker) localMemory() int64 {
	if config.Get() == nil {
		return 0
	}
	base, _, ok := config.OllamaConnection(p.provider)
	if !ok || !models.OnThisMachine(base) {
		return 0
	}
	return models.SystemMemory()
}

// contextProblem refuses a context the model cannot use or this machine
// cannot hold: past the model's trained limit, or a cache over three
// quarters of the memory.
func contextProblem(model models.Model, window, memory int64) string {
	if window == 0 {
		return ""
	}
	if model.TrainedContext > 0 && window > model.TrainedContext {
		return fmt.Sprintf(textFor("%s vai até %s de contexto; acima disso o modelo não usa e só gasta memória", "%s goes up to %s of context; past that the model gains nothing and only spends memory"), modelLabel(model), compactTokens(model.TrainedContext))
	}
	if memory > 0 && model.ContextMemory(window) > memory*3/4 {
		fit := memory * 3 / 4 / model.KVBytesPerToken
		return fmt.Sprintf(textFor("%s de contexto ocupam ≈ %s só de cache, e esta máquina tem %s; escolha até %s", "%s of context takes ≈ %s of cache alone, and this machine has %s; choose up to %s"), compactTokens(window), gigabytes(model.ContextMemory(window)), gigabytes(memory), compactTokens(fit))
	}
	return ""
}

// gigabytes is a byte count as a short GB figure.
func gigabytes(n int64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// typeContext edits the Ctrl+T field: digits and k/M, Enter saves, Esc leaves.
func (p *modelPicker) typeContext(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch key := msg.String(); key {
	case "esc":
		p.typing = false
	case "backspace":
		if p.draft != "" {
			p.draft = p.draft[:len(p.draft)-1]
		}
	case "enter":
		window, err := parseContext(p.draft)
		if err != nil {
			m.notice = err.Error()
			return nil
		}
		p.typing = false
		item, ok := p.list.Current()
		if !ok {
			return nil
		}
		return p.setContext(m, item.Value.(models.Model), window)
	default:
		if len(msg.Text) == 1 && strings.ContainsAny(msg.Text, "0123456789kKmM.") && len(p.draft) < 12 {
			p.draft += msg.Text
		}
	}
	return nil
}

// parseContext reads 700k, 1M, 1.5M or 700000; empty is automatic. k and M
// are decimal (1M = 1,000,000), as model cards state them: a typed size never
// passes the model's real window.
func parseContext(text string) (int64, error) {
	text = strings.TrimSpace(strings.ToLower(text))
	if text == "" {
		return 0, nil
	}
	unit := 1.0
	switch {
	case strings.HasSuffix(text, "k"):
		unit, text = 1e3, strings.TrimSuffix(text, "k")
	case strings.HasSuffix(text, "m"):
		unit, text = 1e6, strings.TrimSuffix(text, "m")
	}
	n, err := strconv.ParseFloat(text, 64)
	window := int64(n * unit)
	if err != nil || window < 1000 || window > 16e6 {
		return 0, errors.New(textFor("Contexto inválido: use 700k, 1M ou 700000 (de 1k a 16M)", "Invalid context: use 700k, 1M or 700000 (1k to 16M)"))
	}
	return window, nil
}

// setContext saves a context size on the model; 0 is automatic.
func (p *modelPicker) setContext(m *Model, model models.Model, next int64) tea.Cmd {
	if problem := contextProblem(model, next, p.localMemory()); problem != "" {
		m.notice = problem
		return nil
	}
	if m.app != nil && m.app.CoderAgent != nil && model.ID == m.app.CoderAgent.Model().ID {
		model.ContextWindow, model.ContextAuto, model.ContextEstimated, model.ContextSource = next, next == 0, false, ""
		if _, err := m.app.CoderAgent.SelectModel(config.AgentCoder, model); err != nil {
			m.notice = err.Error()
			return nil
		}
		p.active = m.app.CoderAgent.Model().ID
	} else if err := config.SetModelContext(model, next); err != nil {
		m.notice = err.Error()
		return nil
	}
	return p.load()
}

// nextContext is the size after (step > 0) or before current, wrapping
// through automatic (0); a size off the list, like 1,000,000, steps to
// its neighbours instead of restarting.
func nextContext(current int64, step int) int64 {
	sizes := contextWindows[1:]
	if step > 0 {
		for _, size := range sizes {
			if size > current {
				return size
			}
		}
		return 0
	}
	if current == 0 {
		return sizes[len(sizes)-1]
	}
	for i := len(sizes) - 1; i >= 0; i-- {
		if sizes[i] < current {
			return sizes[i]
		}
	}
	return 0
}

// cycleReasoning changes the active model's reasoning (R), saved with the
// model as the terminal saves any choice of model.
func (p *modelPicker) cycleReasoning(m *Model) tea.Cmd {
	if err := m.saveGuard(); err != nil {
		m.notice = err.Error()
		return nil
	}
	model := m.app.CoderAgent.Model()
	choices := config.ModelWithProviderDefaults(model).ReasoningChoices()
	coder, ok := m.app.CoderAgent.(interface {
		SetReasoning(config.AgentName, models.ModelID, string) error
	})
	if len(choices) == 0 || !ok {
		m.info = textFor("Este modelo não ajusta raciocínio", "This model does not adjust reasoning")
		return nil
	}
	at := slices.Index(choices, config.Get().Agents[config.AgentCoder].ReasoningEffort)
	if err := coder.SetReasoning(config.AgentCoder, model.ID, choices[(at+1)%len(choices)]); err != nil {
		m.notice = err.Error()
		return nil
	}
	p.active = m.app.CoderAgent.Model().ID
	return p.load()
}
