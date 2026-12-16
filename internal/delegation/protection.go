package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
)

type exclusions struct {
	patterns []string
	stamp    string
}

func readExclusions(root string) (exclusions, error) {
	var rules exclusions
	path := filepath.Join(root, ".opcodeignore")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return rules, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32768 {
		return rules, fmt.Errorf("invalid .opcodeignore")
	}
	f, err := os.Open(path)
	if err != nil {
		return rules, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 32769))
	if err != nil || len(b) > 32768 || !utf8.Valid(b) {
		return rules, fmt.Errorf("cannot read .opcodeignore")
	}
	rules.stamp = fmt.Sprintf("%x", sha256.Sum256(b))
	for line := range strings.SplitSeq(string(b), "\n") {
		pattern := strings.TrimSpace(line)
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		pattern = strings.TrimSuffix(strings.TrimPrefix(pattern, "/"), "/")
		if !filepath.IsLocal(pattern) || strings.HasPrefix(pattern, "!") || strings.ContainsAny(pattern, "{}\\\x00") || !doublestar.ValidatePattern(pattern) || len(rules.patterns) >= 128 {
			return rules, fmt.Errorf("invalid .opcodeignore rule or more than 128 patterns")
		}
		rules.patterns = append(rules.patterns, pattern)
	}
	return rules, nil
}
func matches(patterns []string, path string) bool {
	for ; path != "."; path = filepath.Dir(path) {
		for _, pattern := range patterns {
			if doublestar.MatchUnvalidated(pattern, path) {
				return true
			}
		}
	}
	return false
}
func (r exclusions) visible(path string) bool {
	return path != ".opcodeignore" && allowed(path) && !matches(r.patterns, path)
}
func (t Task) rules(p Project) (exclusions, error) {
	r, err := readExclusions(p.Root)
	if err != nil || r.stamp != t.IgnoreStamp {
		return r, fmt.Errorf("exclusion policy changed; delegate again")
	}
	return r, nil
}

// Keep excluded blobs in the index so resulting diffs never delete them.
// Never materialize them for a model, tool or check.
func prepareIndex(ctx context.Context, dir, base string, r exclusions) error {
	if _, err := git(ctx, dir, "read-tree", base); err != nil {
		return err
	}
	names, err := git(ctx, dir, "ls-files", "-z")
	if err != nil {
		return err
	}
	var skip strings.Builder
	for path := range strings.SplitSeq(names, "\x00") {
		if path != "" && !r.visible(path) {
			skip.WriteString(path)
			skip.WriteByte(0)
		}
	}
	if skip.Len() > 0 {
		if _, err = gitInput(ctx, dir, "", skip.String(), "update-index", "--skip-worktree", "-z", "--stdin"); err != nil {
			return err
		}
	}
	_, err = git(ctx, dir, "checkout-index", "--all")
	return err
}

func (p Project) protected(path string) bool {
	if matches(p.Protected, path) {
		return true
	}
	switch filepath.Base(path) {
	case "Makefile", "GNUmakefile", "makefile", "package.json", "pyproject.toml", "pytest.ini", "tox.ini", "conftest.py", "setup.cfg", ".gitattributes", ".gitignore":
		return true
	}
	for _, check := range p.allChecks() {
		for i, word := range strings.Fields(check.Command) {
			file := strings.TrimPrefix(strings.Trim(word, "'\"();"), "./")
			if file == path && (i == 0 || strings.HasSuffix(file, ".sh") || strings.HasSuffix(file, ".py") || strings.HasSuffix(file, ".js")) {
				return true
			}
		}
	}
	return false
}

func (t Task) checkPaths(p Project, paths []string) error {
	r, err := t.rules(p)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if !r.visible(path) || p.protected(path) {
			return fmt.Errorf("private path or protected validation file changed")
		}
	}
	return nil
}

func containsSecret(s string) bool { return tools.RedactCredentials(s) != s }

// Forward credentials only for the active coder profile, never to its tools.
func coderProfile(agent map[string]json.RawMessage, model string) (string, string) {
	var agents map[string]struct{ Model string }
	var models map[string]struct {
		Provider string
		Profile  string `json:"provider_profile"`
	}
	if model == "" {
		_ = json.Unmarshal(agent["agents"], &agents)
		model = agents["coder"].Model
	}
	_ = json.Unmarshal(agent["models"], &models)
	provider := models[model].Provider
	if provider == "" {
		provider, _, _ = strings.Cut(model, ".")
	}
	return provider, models[model].Profile
}
func coderKey(agent map[string]json.RawMessage, model string) string {
	provider, profile := coderProfile(agent, model)
	if profile != "" && (provider == "openai" || provider == "local") {
		var profiles map[string]config.ProviderProfile
		if json.Unmarshal(agent["providerProfiles"], &profiles) != nil {
			return ""
		}
		p := profiles[profile]
		if p.APIKeyEnv == "NVIDIA_API_KEY" {
			if string(p.Backend) != provider || p.Disabled || p.TLSInsecure || p.APIKeyRef != "" || p.BaseURL != "https://integrate.api.nvidia.com/v1" {
				return ""
			}
			return "NVIDIA_API_KEY"
		}
	}
	switch provider {
	case "openai":
		return "OPENAI_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	}
	return ""
}

func auditWorkspace(dir string, r exclusions) error {
	var size int64
	var count int
	return filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot audit workspace")
		}
		if path == dir || path == filepath.Join(dir, ".git") {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || !r.visible(rel) {
			return fmt.Errorf("private path in workspace")
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		count++
		size += info.Size()
		if size > 2<<30 || count > 200000 {
			return fmt.Errorf("workspace budget exceeded")
		}
		return nil
	})
}

// Omit unrelated provider settings (which may include literal credentials)
// from each private worker configuration.
func workerSettings(agent map[string]json.RawMessage, model string) (map[string]any, error) {
	provider, profile := coderProfile(agent, model)
	result := map[string]any{}
	for _, key := range []string{"agents", "models"} {
		if v := agent[key]; v != nil {
			result[key] = v
		}
	}
	for key, name := range map[string]string{"providers": provider, "providerProfiles": profile} {
		if name == "" || agent[key] == nil {
			continue
		}
		var settings map[string]json.RawMessage
		if json.Unmarshal(agent[key], &settings) != nil {
			return nil, fmt.Errorf("invalid provider settings")
		}
		if v, ok := settings[name]; ok {
			result[key] = map[string]json.RawMessage{name: v}
		}
	}
	return result, nil
}
