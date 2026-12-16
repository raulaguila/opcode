package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/tools"
)

// ---- models

type provider struct {
	ID   models.ModelProvider `json:"id"`
	Name string               `json:"name"`
	Host string               `json:"host"`
}

// enabledProviders lists the connections that can offer models, most
// popular backends first.
func enabledProviders() []provider {
	cfg := config.Get()
	var out []provider
	for id, p := range cfg.ProviderProfiles {
		if !p.Disabled {
			name := p.Name
			if name == "" {
				name = id
			}
			out = append(out, provider{models.ModelProvider("profile:" + id), name, host(p.BaseURL)})
		}
	}
	for id, p := range cfg.Providers {
		if !p.Disabled {
			out = append(out, provider{id, backendName(id), host(p.BaseURL)})
		}
	}
	slices.SortFunc(out, func(a, b provider) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func backendName(id models.ModelProvider) string {
	switch id {
	case models.ProviderLocal:
		if config.Get().Providers[id].API == "ollama" {
			return "Ollama"
		}
		return config.Text("Servidor local", "Local server")
	case models.ProviderOpenAI:
		return "OpenAI"
	case models.ProviderAnthropic:
		return "Anthropic"
	case models.ProviderGemini:
		return "Gemini"
	case models.ProviderOpenRouter:
		return "OpenRouter"
	}
	return string(id)
}

func host(base string) string {
	if u, err := url.Parse(base); err == nil {
		return u.Host
	}
	return ""
}

// ModelInfo is one catalog entry as the picker and its details show it.
type ModelInfo struct {
	ID        models.ModelID       `json:"id"`
	Provider  models.ModelProvider `json:"provider"`
	Label     string               `json:"label"`
	Context   int64                `json:"context"`
	Estimated bool                 `json:"estimated"`
	Output    int64                `json:"output"`
	Tools     bool                 `json:"tools"`
	Images    bool                 `json:"images"`
	Reasoning bool                 `json:"reasoning"`
	Embedding bool                 `json:"embedding"`
	Cloud     bool                 `json:"cloud"`
	API       string               `json:"api"`
}

func info(m models.Model) ModelInfo {
	label := m.APIModel
	if label == "" {
		label = string(m.ID)
	}
	name := strings.ToLower(m.APIModel)
	return ModelInfo{m.ID, m.Provider, label, m.ContextWindow, m.ContextEstimated, m.DefaultMaxTokens,
		m.SupportsTools != nil && *m.SupportsTools, m.SupportsAttachments, m.CanReason, m.EmbeddingOnly(),
		m.Hosting == "cloud" || strings.HasSuffix(name, ":cloud") || strings.HasSuffix(name, "-cloud"), m.API}
}

func catalog(ctx context.Context, p models.ModelProvider) ([]models.Model, error) {
	return fetchCatalog(ctx, p, false)
}

// fetchCatalog lists a connection's models; with metadata, each local model
// also reports its tools, images and context.
func fetchCatalog(ctx context.Context, p models.ModelProvider, metadata bool) ([]models.Model, error) {
	fetch := config.ModelCatalog(p)
	if id, ok := strings.CutPrefix(string(p), "profile:"); ok {
		fetch = config.ProfileModelCatalog(id)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if !metadata {
		ctx = models.WithoutCatalogMetadata(ctx)
	}
	return fetch(ctx)
}

// Loaded is where a local Ollama holds a model now.
type Loaded struct {
	Placement string `json:"placement"` // GPU, CPU, CPU/GPU
	Bytes     int64  `json:"bytes"`
	Context   int64  `json:"context"`
}

// loaded asks a local Ollama connection which models it holds in memory.
func loaded(ctx context.Context, p models.ModelProvider) map[string]Loaded {
	base, key, ok := config.OllamaConnection(p)
	if !ok {
		return nil
	}
	running, err := models.InspectOllama(ctx, base, key)
	if err != nil {
		return nil
	}
	out := map[string]Loaded{}
	for _, m := range running {
		out[m.Name] = Loaded{m.Placement(), m.Size, m.Context}
	}
	return out
}

func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	providers := enabledProviders()
	active := s.app.CoderAgent.Model()
	chosen := models.ModelProvider(r.URL.Query().Get("provider"))
	if chosen == "" {
		chosen = active.Provider
	}
	if !slices.ContainsFunc(providers, func(p provider) bool { return p.ID == chosen }) && len(providers) > 0 {
		chosen = providers[0].ID
	}
	result := map[string]any{"providers": providers, "provider": chosen, "active": active.ID, "models": []ModelInfo{}}
	if role := config.AgentName(r.URL.Query().Get("role")); role != "" && role != config.AgentCoder {
		result["active"] = config.Get().Agents[role].Model // the model doing that job
	}
	if chosen == "" {
		reply(w, http.StatusOK, result)
		return
	}
	found, err := fetchCatalog(r.Context(), chosen, true)
	if err != nil {
		// Metadata is a nicety; the plain list is enough to choose.
		found, err = catalog(r.Context(), chosen)
	}
	if err != nil {
		result["error"] = tools.RedactCredentials(err.Error())
	}
	result["loaded"] = loaded(r.Context(), chosen)
	// The active model's knobs: its reasoning effort and the context it asks for.
	current := config.ModelWithProviderDefaults(active)
	effort := ""
	if agentConfig, ok := config.Get().Agents[config.AgentCoder]; ok {
		effort = agentConfig.ReasoningEffort
	}
	result["reasoning"] = map[string]any{"choices": current.ReasoningChoices(), "current": effort}
	result["context"] = map[string]any{"window": current.ContextWindow, "auto": current.UsesAutomaticContext()}
	list := []ModelInfo{}
	for _, m := range found {
		list = append(list, info(m))
	}
	result["models"] = list
	reply(w, http.StatusOK, result)
}

func (s *Server) selectModel(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Provider models.ModelProvider `json:"provider"`
		ID       models.ModelID       `json:"id"`
		Role     config.AgentName     `json:"role"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	found, err := catalog(r.Context(), request.Provider)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	index := slices.IndexFunc(found, func(m models.Model) bool { return m.ID == request.ID })
	if index < 0 || found[index].EmbeddingOnly() {
		fail(w, http.StatusNotFound, errors.New(config.Text("modelo indisponível para conversa", "model not available for chat")))
		return
	}
	switch request.Role {
	case "":
		request.Role = config.AgentCoder
	case config.AgentCoder, config.AgentTask, config.AgentTitle, config.AgentSummarizer:
	default:
		fail(w, http.StatusBadRequest, errors.New(config.Text("função desconhecida", "unknown role")))
		return
	}
	selected, err := s.app.CoderAgent.SelectModel(request.Role, found[index])
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, http.StatusOK, info(selected))
}

// setContext asks the active model for a context window, or for discovery
// with 0. The choice is saved with the model, as the terminal saves it.
func (s *Server) setContext(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Window int64 `json:"window"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if request.Window < 0 || request.Window > 2<<20 {
		fail(w, http.StatusBadRequest, errors.New(config.Text("janela de contexto fora do intervalo", "context window out of range")))
		return
	}
	if err := s.guard(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	model := s.app.CoderAgent.Model()
	model.ContextWindow, model.ContextAuto, model.ContextEstimated = request.Window, request.Window == 0, false
	model.ContextSource = ""
	selected, err := s.app.CoderAgent.SelectModel(config.AgentCoder, model)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, info(selected))
}

// setReasoning sets the active model's reasoning effort, where its provider
// accepts one.
func (s *Server) setReasoning(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Effort string `json:"effort"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	coder, ok := s.app.CoderAgent.(interface {
		SetReasoning(config.AgentName, models.ModelID, string) error
	})
	if !ok {
		fail(w, http.StatusNotImplemented, errors.New(config.Text("este agente não ajusta raciocínio", "this agent does not adjust reasoning")))
		return
	}
	if err := coder.SetReasoning(config.AgentCoder, s.app.CoderAgent.Model().ID, request.Effort); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"effort": request.Effort})
}
