package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/raulaguila/opcode/internal/llm/models"
)

// ModelSelection validates a candidate without changing the active configuration.
func ModelSelection(name AgentName, model models.Model) (models.Model, Agent, error) {
	model = ModelWithProviderDefaults(model)
	normalized, err := normalizeModel(model.ID, model)
	if err != nil {
		return models.Model{}, Agent{}, err
	}
	p, providerErr := ProviderForModel(normalized)
	if providerErr != nil || p.Disabled || (p.APIKey == "" && normalized.Provider != models.ProviderLocal && normalized.Provider != models.ProviderBedrock && normalized.Provider != models.ProviderVertexAI && normalized.Provider != models.ProviderAzure) {
		return models.Model{}, Agent{}, fmt.Errorf("provider %s is not enabled", normalized.Provider)
	}
	agent := cfg.Agents[name]
	agent.Model = normalized.ID
	if name != AgentCoder {
		// The chat's own model is no choice of the role's: it follows the chat again.
		agent.OwnModel = normalized.ID != cfg.Agents[AgentCoder].Model
	}
	agent.MaxTokens = min(normalized.DefaultMaxTokens, normalized.ContextWindow/2)
	if !normalized.CanReason {
		agent.ReasoningEffort = ""
	}
	return normalized, agent, nil
}

func UpdateAgentModelDefinition(name AgentName, model models.Model) error {
	model, agent, err := ModelSelection(name, model)
	if err != nil {
		return err
	}
	// Discovered context belongs to the runtime, not the user's settings.
	// Omission requests discovery on restart; positive manual overrides remain.
	configured := model
	if model.UsesAutomaticContext() {
		configured.ContextWindow = 0
		configured.ContextSource = ""
		configured.ContextEstimated = false
		configured.ContextAuto = false
	}
	update := func(file *Config) {
		ensureModelSelectionMaps(file)
		file.Agents[name] = agent
		file.Models[model.ID] = configured
		file.Preferences.RecentModels = uniqueModels(append([]models.ModelID{model.ID}, cfg.Preferences.RecentModels...), 20)
		inheritModelSelection(file, name, agent)
	}
	err = updateModelSelectionFile(name, update)
	if err != nil {
		return err
	}
	ensureModelSelectionMaps(cfg)
	cfg.Agents[name] = agent
	cfg.Preferences.RecentModels = uniqueModels(append([]models.ModelID{model.ID}, cfg.Preferences.RecentModels...), 20)
	inheritModelSelection(cfg, name, agent)
	cfg.Models[model.ID] = configured
	models.SupportedModels[model.ID] = model
	return nil
}

// SetModelContext saves one model's context window without choosing the
// model; 0 returns it to what its provider reports.
func SetModelContext(model models.Model, window int64) error {
	if cfg == nil {
		return fmt.Errorf("config not loaded")
	}
	configured, saved := cfg.Models[model.ID]
	if !saved {
		if window == 0 {
			return nil // nothing saved, so it already follows the provider
		}
		configured = model
	}
	configured.ContextWindow, configured.ContextSource, configured.ContextEstimated, configured.ContextAuto = window, "", false, false
	runtime := model
	if window > 0 {
		configured.DefaultMaxTokens = min(configured.DefaultMaxTokens, window/2)
		normalized, err := normalizeModel(model.ID, configured)
		if err != nil {
			return err
		}
		runtime = normalized
	} else {
		runtime.ContextAuto = true
	}
	if err := updateCfgFile(func(file *Config) {
		ensureModelSelectionMaps(file)
		file.Models[model.ID] = configured
	}); err != nil {
		return err
	}
	ensureModelSelectionMaps(cfg)
	cfg.Models[model.ID] = configured
	models.SupportedModels[model.ID] = runtime
	return nil
}

func updateModelSelectionFile(name AgentName, update func(*Config)) error {
	// A project agent setting overrides the global one at load time. Save back
	// to that project file when present so a restart keeps the user's choice.
	path := ProjectConfigPath(cfg.WorkingDir)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot read project configuration: %w", err)
	}
	if err == nil {
		var local Config
		if json.Unmarshal(data, &local) != nil {
			return fmt.Errorf("invalid project configuration JSON")
		}
		if local.Agents[name].Model != "" {
			return patchConfigFile(path, data, update)
		}
	}
	return updateCfgFile(update)
}

// patchConfigFile applies only changed typed fields to the original JSON.
// Unknown fields and credential references survive; resolved environment keys
// never enter this document. Write to a private temp file and rename atomically.
func patchConfigFile(path string, data []byte, update func(*Config)) error {
	var original map[string]json.RawMessage
	var before Config
	if json.Unmarshal(data, &original) != nil || original == nil || json.Unmarshal(data, &before) != nil {
		return fmt.Errorf("invalid configuration JSON")
	}
	oldJSON, err := json.Marshal(before)
	if err != nil {
		return fmt.Errorf("cannot encode configuration")
	}
	update(&before)
	newJSON, err := json.Marshal(before)
	if err != nil {
		return fmt.Errorf("cannot encode updated configuration")
	}
	patched := mergeChangedJSON(data, oldJSON, newJSON)
	var formatted bytes.Buffer
	if err = json.Indent(&formatted, patched, "", "  "); err != nil {
		return fmt.Errorf("cannot format updated configuration")
	}
	formatted.WriteByte('\n')
	file, err := os.CreateTemp(filepath.Dir(path), ".opcode-config-*")
	if err != nil {
		return fmt.Errorf("cannot create configuration file: %w", err)
	}
	temp := file.Name()
	defer os.Remove(temp)
	if _, err = file.Write(formatted.Bytes()); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("cannot save configuration: %w", err)
	}
	if err = os.Rename(temp, path); err != nil {
		return fmt.Errorf("cannot replace configuration: %w", err)
	}
	return nil
}

func mergeChangedJSON(original, before, after json.RawMessage) json.RawMessage {
	if reflect.DeepEqual(before, after) {
		return original
	}
	var a, b, c map[string]json.RawMessage
	if json.Unmarshal(before, &b) != nil || b == nil || json.Unmarshal(after, &c) != nil || c == nil {
		return after
	}
	if json.Unmarshal(original, &a) != nil || a == nil {
		a = map[string]json.RawMessage{}
	}
	for key, value := range c {
		if bytes.Equal(b[key], value) {
			continue
		}
		a[key] = mergeChangedJSON(a[key], b[key], value)
	}
	for key := range b {
		if _, ok := c[key]; !ok {
			delete(a, key)
		}
	}
	result, _ := json.Marshal(a)
	return result
}

// inheritModelSelection gives a new chat model to every auxiliary role that
// follows the chat; one chosen for its role (OwnModel, with Ctrl+A) stays.
func inheritModelSelection(target *Config, name AgentName, agent Agent) {
	if name == AgentCoder {
		for _, auxiliary := range []AgentName{AgentTitle, AgentSummarizer, AgentTask} {
			if !cfg.Agents[auxiliary].OwnModel {
				inherited := agent
				if auxiliary == AgentTitle {
					inherited.MaxTokens = min(80, agent.MaxTokens)
				}
				target.Agents[auxiliary] = inherited
			}
		}
	}
}

func ensureModelSelectionMaps(file *Config) {
	if file.Agents == nil {
		file.Agents = map[AgentName]Agent{}
	}
	if file.Models == nil {
		file.Models = map[models.ModelID]models.Model{}
	}
}

// AuxiliaryElsewhere names the auxiliary agents whose model runs on another
// connection than the main one: each new conversation's title, a summary or a
// subtask then wakes that provider too, a local Ollama included.
func AuxiliaryElsewhere() []AgentName {
	if cfg == nil {
		return nil
	}
	connection := func(id models.ModelID) (models.ModelProvider, string, bool) {
		model, ok := models.SupportedModels[id]
		if !ok {
			model, ok = cfg.Models[id]
		}
		return model.Provider, model.ProviderProfile, ok
	}
	provider, profile, ok := connection(cfg.Agents[AgentCoder].Model)
	if !ok {
		return nil
	}
	var elsewhere []AgentName
	for _, auxiliary := range []AgentName{AgentTitle, AgentSummarizer, AgentTask} {
		id := cfg.Agents[auxiliary].Model
		if id == "" || id == cfg.Agents[AgentCoder].Model {
			continue
		}
		if p, pr, found := connection(id); found && (p != provider || pr != profile) {
			elsewhere = append(elsewhere, auxiliary)
		}
	}
	return elsewhere
}
