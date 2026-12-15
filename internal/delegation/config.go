package delegation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/localstate"
)

type Config struct {
	State    string             `json:"stateDir"`
	Agent    string             `json:"agentConfig"`
	Projects map[string]Project `json:"projects"`
	Parallel int                `json:"parallel"`
	Timeout  int                `json:"timeoutSeconds"`
	MaxSteps int                `json:"maxSteps"`
	MaxCost  float64            `json:"maxCost"`
	Listen   string             `json:"listen"`
	TLSCert  string             `json:"tlsCert"`
	TLSKey   string             `json:"tlsKey"`
	OAuth    *OAuth             `json:"oauth"`
}
type Project struct {
	Root    string                        `json:"root"`
	Checks  map[string]config.CheckConfig `json:"checks"`
	Publish bool                          `json:"publish"`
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
