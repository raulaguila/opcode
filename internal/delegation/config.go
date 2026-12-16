package delegation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/localstate"
)

type Config struct {
	AdminListen string             `json:"adminListen,omitempty"`
	Webhook     string             `json:"webhook,omitempty"`
	State       string             `json:"stateDir"`
	Agent       string             `json:"agentConfig"`
	Projects    map[string]Project `json:"projects"`
	Parallel    int                `json:"parallel"`
	Timeout     int                `json:"timeoutSeconds"`
	MaxSteps    int                `json:"maxSteps"`
	MaxCost     float64            `json:"maxCost"`
	Listen      string             `json:"listen"`
	TLSCert     string             `json:"tlsCert"`
	TLSKey      string             `json:"tlsKey"`
	OAuth       *OAuth             `json:"oauth"`
}
type Project struct {
	Protected    []string                      `json:"protected,omitempty"`
	IncludeLocal bool                          `json:"includeLocal,omitempty"`
	Root         string                        `json:"root"`
	Checks       map[string]config.CheckConfig `json:"checks"`
	Publish      bool                          `json:"publish"`
	MaxActive    int                           `json:"maxActive,omitempty"`
	MaxRounds    int                           `json:"maxRounds,omitempty"`
	Memory       string                        `json:"memory,omitempty"`
	ComplexModel string                        `json:"complexModel,omitempty"`
	Reviewer     string                        `json:"reviewer,omitempty"`
}

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
var oidPattern = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)

func Load(path string) (Config, error) {
	var cfg Config
	var raw json.RawMessage
	if err := localstate.Read(path, 1<<20, &raw); err != nil {
		return cfg, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, err
	}
	err := cfg.validate()
	return cfg, err
}

func (c *Config) validate() error {
	if err := c.validateEndpoints(); err != nil {
		return err
	}
	if c.Parallel == 0 {
		c.Parallel = 2
	}
	if c.Timeout == 0 {
		c.Timeout = 900
	}
	if c.MaxSteps == 0 {
		c.MaxSteps = 80
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:4097"
	}
	if c.Parallel < 1 || c.Parallel > 16 || c.Timeout < 1 || c.Timeout > 86400 || c.MaxSteps < 1 || c.MaxSteps > 500 || c.MaxCost < 0 {
		return fmt.Errorf("invalid worker limits")
	}
	if len(c.Projects) == 0 || len(c.Projects) > 64 || !filepath.IsAbs(c.State) || !filepath.IsAbs(c.Agent) {
		return fmt.Errorf("set absolute stateDir and agentConfig and 1–64 projects")
	}
	c.State = filepath.Clean(c.State)
	for name, p := range c.Projects {
		if within(p.Root, c.Agent) {
			return fmt.Errorf("agentConfig must be outside project roots")
		}
		if err := p.validate(name, c.State); err != nil {
			return err
		}
	}
	return nil
}

func (p Project) validate(name, state string) error {
	if p.MaxActive < 0 || p.MaxActive > 32 || p.MaxRounds < 0 || p.MaxRounds > 32 || len(p.Memory) > 8192 || p.ComplexModel != "" && !namePattern.MatchString(p.ComplexModel) || p.Reviewer != "" && !modelName.MatchString(p.Reviewer) {
		return fmt.Errorf("invalid project limits, notes or model")
	}
	if len(p.Protected) > 128 || containsSecret(p.Memory) {
		return fmt.Errorf("invalid protected paths or private project notes")
	}
	for _, pattern := range p.Protected {
		if !filepath.IsLocal(pattern) || !doublestar.ValidatePattern(pattern) || strings.ContainsAny(pattern, "{}") {
			return fmt.Errorf("invalid protected path")
		}
	}
	if _, err := readExclusions(p.Root); err != nil {
		return err
	}
	if p.IncludeLocal && p.Publish {
		return fmt.Errorf("includeLocal cannot be combined with publish")
	}
	if !namePattern.MatchString(name) || !filepath.IsAbs(p.Root) || filepath.Clean(p.Root) != p.Root {
		return fmt.Errorf("invalid project ID or root")
	}
	root, err := filepath.EvalSymlinks(p.Root)
	if err != nil || root != p.Root || within(root, state) || within(state, root) {
		return fmt.Errorf("project %s needs a canonical root separate from stateDir", name)
	}
	if len(p.Checks) == 0 || len(p.Checks) > 16 {
		return fmt.Errorf("project %s needs 1–16 mandatory checks", name)
	}
	for id, check := range p.Checks {
		if !namePattern.MatchString(id) || strings.TrimSpace(check.Command) == "" || len(check.Command) > 4096 || check.Timeout < 0 || check.Timeout > 600000 {
			return fmt.Errorf("invalid check in project %s", name)
		}
	}
	return nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

func prepareState(path string) (func(), error) {
	root, err := localstate.OpenPrivateRoot(path, true)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("stateDir must be private (0700)")
	}
	return localstate.LockFile(filepath.Join(path, "server"))
}

func loadAgent(path string) (map[string]json.RawMessage, error) {
	var src map[string]json.RawMessage
	if err := localstate.Read(path, 2<<20, &src); err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, key := range []string{"agents", "models", "providers", "providerProfiles"} {
		if v, ok := src[key]; ok {
			out[key] = v
		}
	}
	var agents struct{ Coder struct{ Model string } }
	if json.Unmarshal(out["agents"], &agents) != nil || strings.TrimSpace(agents.Coder.Model) == "" {
		return nil, fmt.Errorf("agentConfig requires agents.coder.model")
	}
	return out, nil
}

// ValidateInstallation is a read-only check for the administrative CLI.
func (c Config) ValidateInstallation(ctx context.Context) error {
	if err := c.validate(); err != nil {
		return err
	}
	if c.OAuth != nil {
		if err := c.OAuth.validate(); err != nil {
			return err
		}
	}
	if _, err := c.agentSettings(); err != nil {
		return err
	}
	for _, p := range c.Projects {
		if _, err := head(ctx, p.Root); err != nil {
			return err
		}
		if err := checkGitConfig(ctx, p.Root); err != nil {
			return err
		}
	}
	return nil
}
