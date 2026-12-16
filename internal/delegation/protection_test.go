package delegation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/stretchr/testify/require"
)

func TestProtectedCheckout(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	p.Protected = []string{"spec/**"}
	f := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(p.Root, name), []byte(body), 0600))
	}
	f("private.txt", "never included")
	runGit(t, p.Root, "add", "private.txt")
	runGit(t, p.Root, "commit", "-qm", "secret")
	r.Base = runGit(t, p.Root, "rev-parse", "HEAD")
	f(".opcodeignore", "**/private.*\n")
	rules, err := readExclusions(p.Root)
	require.NoError(t, err)
	task := Task{Status: Status{ID: uuid.NewString(), Round: 1, Project: r.Project}, Request: r, IgnoreStamp: rules.stamp}
	require.NoError(t, d.checkout(t.Context(), task))
	for _, name := range []string{"private.txt", ".env", ".opcodeignore"} {
		require.NoFileExists(t, filepath.Join(d.tree(task.ID), name))
		_, err := d.read(t.Context(), fileArg{Project: r.Project, Path: name})
		require.Error(t, err)
	}
	require.Error(t, task.checkPaths(p, []string{"spec/a.py"}))
	require.Error(t, task.checkPaths(p, []string{"Makefile"}))
	require.Empty(t, coderKey(d.agent, ""))
	require.Equal(t, "[redacted]", tools.RedactCredentials("sk-abcdefghijklmnopqrstuvwxyz"))
	f(".opcodeignore", "public\n")
	_, _, err = d.snapshot(t.Context(), task)
	require.ErrorContains(t, err, "policy changed")
}

func TestProviderScopeAndSecretInput(t *testing.T) {
	d, r := fixture(t)
	d.agent["providers"] = json.RawMessage(`{"openai":{"apiKey":"secret-other"},"local":{"api":"ollama"}}`)
	settings, err := workerSettings(d.agent, "")
	require.NoError(t, err)
	content, err := json.Marshal(settings)
	require.NoError(t, err)
	require.NotContains(t, string(content), "secret-other")
	require.Contains(t, string(content), "ollama")
	require.Equal(t, "OPENAI_API_KEY", coderKey(d.agent, "openai.model"))
	r.Plan = []string{"sk-abcdefghijklmnopqrstuvwxyz"}
	require.ErrorContains(t, r.validate(d.cfg.Projects[r.Project]), "credentials")
}
