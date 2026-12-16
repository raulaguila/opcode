package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/lsp"
)

// ---- connections

// Connection is one configured provider as its card shows it. Keys never
// leave the backend: only how the key is stored is reported.
type Connection struct {
	Provider   models.ModelProvider `json:"provider"`
	ID         string               `json:"id"`
	Legacy     bool                 `json:"legacy"`
	Name       string               `json:"name"`
	Backend    models.ModelProvider `json:"backend"`
	URL        string               `json:"url"`
	API        string               `json:"api"`
	Auth       string               `json:"auth"` // none, api_key, environment, vault
	Env        string               `json:"env"`
	Disabled   bool                 `json:"disabled"`
	KeyMissing bool                 `json:"key_missing"`
	Context    int64                `json:"context"`
	Output     int64                `json:"output"`
	TLS        bool                 `json:"tls_insecure"`
}

func connection(id string, legacy bool, name string, backend models.ModelProvider, raw config.Provider) Connection {
	c := Connection{ID: id, Legacy: legacy, Name: name, Backend: backend, URL: raw.BaseURL, API: raw.API, Env: raw.APIKeyEnv, Disabled: raw.Disabled, Context: raw.ContextWindow, Output: raw.DefaultMaxTokens, TLS: raw.TLSInsecure, Auth: "none"}
	c.Provider = models.ModelProvider("profile:" + id)
	if legacy {
		c.Provider = backend
	}
	switch {
	case raw.APIKeyRef != "":
		c.Auth = "vault"
	case raw.APIKeyEnv != "":
		c.Auth = "environment"
		// Loaded off because its variable is unset, or on with the variable since removed.
		c.KeyMissing = config.KeyMissing(c.Provider) || (!raw.Disabled && os.Getenv(raw.APIKeyEnv) == "" && raw.APIKey == "")
		c.Disabled = raw.Disabled && !c.KeyMissing
	case config.StoredProviderKey(id, legacy) != "":
		c.Auth = "api_key"
	}
	return c
}

func (s *Server) connections(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	out := []Connection{}
	for id, raw := range cfg.Providers {
		out = append(out, connection(string(id), true, backendName(id), id, raw))
	}
	for id, profile := range cfg.ProviderProfiles {
		name := profile.Name
		if name == "" {
			name = id
		}
		out = append(out, connection(id, false, name, profile.Backend, profile.Provider))
	}
	active := s.app.CoderAgent.Model().Provider
	slices.SortFunc(out, func(a, b Connection) int {
		if (a.Provider == active) != (b.Provider == active) {
			if a.Provider == active {
				return -1
			}
			return 1
		}
		if a.Disabled != b.Disabled {
			if a.Disabled {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Name, b.Name)
	})
	presets := []map[string]any{}
	for _, p := range config.ProviderPresets {
		presets = append(presets, map[string]any{"id": p.ID, "name": p.Profile.Name, "backend": p.Profile.Backend, "url": p.Profile.BaseURL, "api": p.Profile.API, "env": p.Profile.APIKeyEnv, "output": p.Profile.DefaultMaxTokens})
	}
	integrations := []string{}
	for name := range cfg.LSP {
		integrations = append(integrations, name+" · LSP")
	}
	for name := range cfg.MCPServers {
		integrations = append(integrations, name+" · MCP")
	}
	slices.Sort(integrations)
	detected := []map[string]any{}
	for _, d := range lsp.Detect(cfg.WorkingDir, cfg.LSP) {
		detected = append(detected, map[string]any{"name": d.Name, "languages": d.Languages})
	}
	reply(w, http.StatusOK, map[string]any{"active": active, "items": out, "presets": presets, "integrations": integrations, "detected": detected})
}

// enableLanguageServer turns on a server the detection found. Only a detected
// name is accepted: the command and arguments come from its preset, never
// from the request.
func (s *Server) enableLanguageServer(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name string `json:"name"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.guard(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	cfg := config.Get()
	for _, d := range lsp.Detect(cfg.WorkingDir, cfg.LSP) {
		if d.Name == request.Name {
			if err := config.SaveIntegration(config.Integration{Kind: "lsp", Name: d.Name, LSP: config.LSPConfig{Command: d.Command, Args: d.Args}}); err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
			reply(w, http.StatusOK, map[string]any{"name": d.Name})
			return
		}
	}
	fail(w, http.StatusNotFound, errors.New(config.Text("servidor não encontrado neste computador", "server not found on this computer")))
}

// form is the connection editor's content.
type form struct {
	OriginalID string               `json:"original_id"`
	Legacy     bool                 `json:"legacy"`
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	Backend    models.ModelProvider `json:"backend"`
	URL        string               `json:"url"`
	API        string               `json:"api"`
	Auth       string               `json:"auth"`
	Key        string               `json:"key"`
	Env        string               `json:"env"`
	Enabled    bool                 `json:"enabled"`
	Context    string               `json:"context"`
	Output     string               `json:"output"`
	TLS        bool                 `json:"tls_insecure"`
}

// profile reads the form; an untouched key keeps the one already stored.
func (f form) profile() (string, config.ProviderProfile, error) {
	id := strings.TrimSpace(f.ID)
	if f.OriginalID != "" && id != f.OriginalID {
		return "", config.ProviderProfile{}, errors.New(config.Text("o ID da conexão não pode ser alterado; adicione outra conexão", "a connection's ID cannot change; add another connection"))
	}
	if id == "" {
		return "", config.ProviderProfile{}, errors.New(config.Text("informe um ID para a conexão", "enter an ID for the connection"))
	}
	number := func(raw, what string) (int64, error) {
		if strings.TrimSpace(raw) == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf(config.Text("%s deve ser um inteiro não negativo", "%s must be a nonnegative integer"), what)
		}
		return n, nil
	}
	context, err := number(f.Context, config.Text("a janela de contexto", "the context window"))
	if err != nil {
		return "", config.ProviderProfile{}, err
	}
	output, err := number(f.Output, config.Text("os tokens de saída", "the output tokens"))
	if err != nil {
		return "", config.ProviderProfile{}, err
	}
	p := config.ProviderProfile{Name: strings.TrimSpace(f.Name), Backend: f.Backend, Provider: config.Provider{BaseURL: strings.TrimSpace(f.URL), API: f.API, Disabled: !f.Enabled, ContextWindow: context, DefaultMaxTokens: output, TLSInsecure: f.TLS}}
	if err := f.authentication(id, &p); err != nil {
		return "", p, err
	}
	return id, p, nil
}

func (f form) authentication(id string, p *config.ProviderProfile) error {
	switch f.Auth {
	case "none":
	case "api_key":
		p.APIKey = strings.TrimSpace(f.Key)
		if p.APIKey == "" && f.OriginalID != "" {
			p.APIKey = config.StoredProviderKey(id, f.Legacy)
		}
		if p.APIKey == "" && f.Enabled {
			return errors.New(config.Text("informe a chave da API ou escolha outra autenticação", "enter the API key or choose another authentication"))
		}
	case "environment":
		p.APIKeyEnv = strings.TrimSpace(f.Env)
		if p.APIKeyEnv == "" && f.Enabled {
			return errors.New(config.Text("informe o nome da variável de ambiente", "enter the environment variable name"))
		}
	case "vault":
		if f.OriginalID != "" {
			if f.Legacy {
				p.APIKeyRef = config.Get().Providers[f.Backend].APIKeyRef
			} else {
				p.APIKeyRef = config.Get().ProviderProfiles[id].APIKeyRef
			}
		}
		if p.APIKeyRef == "" && strings.TrimSpace(f.Key) == "" {
			return errors.New(config.Text("informe a chave para o cofre do sistema", "enter the key for the system vault"))
		}
	default:
		return errors.New(config.Text("autenticação inválida", "invalid authentication"))
	}
	return nil
}

func (s *Server) testConnection(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Provider models.ModelProvider `json:"provider"`
		Form     *form                `json:"form"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	start := time.Now()
	var found []models.Model
	var err error
	if request.Form != nil {
		id, profile, ferr := request.Form.profile()
		if ferr != nil {
			fail(w, http.StatusBadRequest, ferr)
			return
		}
		if request.Form.Auth == "vault" && strings.TrimSpace(request.Form.Key) != "" {
			profile.APIKeyRef, profile.APIKey = "", strings.TrimSpace(request.Form.Key)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		found, err = config.TestProviderProfile(id, profile)(models.WithoutCatalogMetadata(ctx))
	} else {
		found, err = catalog(r.Context(), request.Provider)
	}
	if err != nil {
		reply(w, http.StatusOK, map[string]any{"ok": false, "error": tools.RedactCredentials(err.Error())})
		return
	}
	chat := 0
	for _, m := range found {
		if !m.EmbeddingOnly() {
			chat++
		}
	}
	reply(w, http.StatusOK, map[string]any{"ok": true, "models": len(found), "chat": chat, "ms": time.Since(start).Milliseconds()})
}

func (s *Server) saveConnection(w http.ResponseWriter, r *http.Request) {
	var f form
	if err := decode(r, &f); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.guard(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	id, profile, err := f.profile()
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	secret := strings.TrimSpace(f.Key)
	switch {
	case f.Legacy && f.Auth == "vault" && secret != "":
		err = errors.New(config.Text("para guardar no cofre, crie uma conexão nomeada", "to use the vault, create a named connection"))
	case f.Legacy:
		err = config.SaveProvider(f.Backend, profile.Provider)
	case f.Auth == "vault" && secret != "":
		err = config.SaveProviderProfileInVault(id, profile, secret)
	default:
		err = config.SaveProviderProfile(id, profile)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.reconfigure()
	reply(w, http.StatusOK, map[string]string{"saved": id})
}

// reconfigure reloads the agent so a changed connection takes effect.
func (s *Server) reconfigure() {
	if s.app.CoderAgent.Model().ID != "" {
		_ = s.app.ConfigureCoderAgent()
	}
}

func (s *Server) deleteConnection(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ID     string `json:"id"`
		Legacy bool   `json:"legacy"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.guard(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	if err := config.DeleteProvider(request.ID, request.Legacy); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"deleted": true})
}

// enableConnection turns a connection off or on. The stored key is written
// back as it was in the file, never one resolved from the environment.
func (s *Server) enableConnection(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ID      string `json:"id"`
		Legacy  bool   `json:"legacy"`
		Enabled bool   `json:"enabled"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.guard(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	cfg := config.Get()
	var err error
	if request.Legacy {
		backend := models.ModelProvider(request.ID)
		if !request.Enabled && s.app.CoderAgent.Model().Provider == backend {
			err = errors.New(config.Text("troque o modelo antes de desativar a conexão em uso", "switch models before disabling the connection in use"))
		} else {
			raw := cfg.Providers[backend]
			raw.Disabled, raw.APIKey = !request.Enabled, config.StoredProviderKey(request.ID, true)
			err = config.SaveProvider(backend, raw)
		}
	} else {
		if !request.Enabled && s.app.CoderAgent.Model().Provider == models.ModelProvider("profile:"+request.ID) {
			err = errors.New(config.Text("troque o modelo antes de desativar a conexão em uso", "switch models before disabling the connection in use"))
		} else {
			profile := cfg.ProviderProfiles[request.ID]
			profile.Disabled, profile.APIKey = !request.Enabled, config.StoredProviderKey(request.ID, false)
			err = config.SaveProviderProfile(request.ID, profile)
		}
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"enabled": request.Enabled})
}
