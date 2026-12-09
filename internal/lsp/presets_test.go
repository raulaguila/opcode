package lsp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/stretchr/testify/require"
)

func TestLazyServerMatchingNeedsKnownTypeAndRootMarker(t *testing.T) {
	root := t.TempDir()
	processTestConfig(t).WorkingDir = root
	file := filepath.Join(root, "service.py")
	require.False(t, ServerMatches(config.LSPConfig{Command: "pyright-langserver"}, file))
	require.NoError(t, os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\nname='test'"), 0600))
	require.True(t, ServerMatches(config.LSPConfig{Command: "pyright-langserver"}, file))
	require.False(t, ServerMatches(config.LSPConfig{Command: "gopls"}, file))
	require.False(t, ServerMatches(config.LSPConfig{Command: "bash"}, file))
	clients := map[string]*Client{}
	called := 0
	unregister := RegisterLazyClients(clients, func(context.Context, string) error { called++; return nil })
	require.NoError(t, EnsureClients(context.Background(), clients, file))
	require.Equal(t, 1, called)
	unregister()
	require.NoError(t, EnsureClients(context.Background(), clients, file))
	require.Equal(t, 1, called)
}

func TestExpandedLanguageServerPresetsRequireProjectMarkers(t *testing.T) {
	root := t.TempDir()
	processTestConfig(t).WorkingDir = root
	cfg := config.Get()
	old := cfg.WorkingDir
	cfg.WorkingDir = root
	t.Cleanup(func() { cfg.WorkingDir = old })
	for _, test := range []struct{ command, file, marker string }{
		{"ruby-lsp", "ledger.rb", "Gemfile"}, {"intelephense", "ledger.php", "composer.json"},
		{"kotlin-language-server", "ledger.kt", "build.gradle.kts"}, {"sourcekit-lsp", "ledger.swift", "Package.swift"},
		{"bash-language-server", "ledger.sh", ".shellcheckrc"}, {"lua-language-server", "ledger.lua", ".luarc.json"},
		{"dart", "ledger.dart", "pubspec.yaml"}, {"vue-language-server", "Ledger.vue", "package.json"},
		{"svelteserver", "Ledger.svelte", "svelte.config.js"}, {"terraform-ls", "main.tf", "main.tf"},
		{"taplo", "ledger.toml", "taplo.toml"},
	} {
		t.Run(test.command, func(t *testing.T) {
			entry := config.LSPConfig{Command: test.command}
			file := filepath.Join(root, test.file)
			require.False(t, ServerMatches(entry, file))
			require.NoError(t, os.WriteFile(filepath.Join(root, test.marker), []byte("fixture"), 0600))
			require.True(t, ServerMatches(entry, file))
			require.False(t, ServerMatches(entry, filepath.Join(root, "other.unknown")))
			require.NoError(t, os.Remove(filepath.Join(root, test.marker)))
		})
	}
}

func TestDetectOffersInstalledServersForTheProjectOncePerLanguage(t *testing.T) {
	bin, root := t.TempDir(), t.TempDir()
	for _, name := range []string{"gopls", "pylsp", "pyright-langserver", "rust-analyzer"} {
		require.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0700))
	}
	t.Setenv("PATH", bin)
	for _, marker := range []string{"go.mod", "pyproject.toml"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, marker), nil, 0600))
	}
	var names []string
	for _, d := range Detect(root, nil) {
		names = append(names, d.Name)
	}
	require.Equal(t, []string{"gopls", "pylsp"}, names, "no Cargo.toml, no rust-analyzer; one Python server")
	found := Detect(root, map[string]config.LSPConfig{"go": {Command: "/usr/bin/gopls"}})
	require.Len(t, found, 1)
	require.Equal(t, "pylsp", found[0].Name, "a configured server's language is not offered again")
}

// Reading a Python file is no news to gopls: only the servers for the file's
// language hear of it, plus clients the configuration does not describe.
func TestFilesOpenOnlyInTheServersOfTheirLanguage(t *testing.T) {
	root := t.TempDir()
	cfg := processTestConfig(t)
	cfg.WorkingDir = root
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\nname='x'"), 0600))
	previous := cfg.LSP
	t.Cleanup(func() { cfg.LSP = previous })
	cfg.LSP = map[string]config.LSPConfig{"gopls": {Command: "gopls"}, "pyright": {Command: "pyright-langserver"}}
	clients := map[string]*Client{"gopls": {}, "pyright": {}, "custom": {}}
	names := func(path string) []string {
		var out []string
		for name := range ClientsFor(clients, path) {
			out = append(out, name)
		}
		return out
	}
	require.ElementsMatch(t, []string{"pyright", "custom"}, names(filepath.Join(root, "a.py")))
	require.ElementsMatch(t, []string{"gopls", "custom"}, names(filepath.Join(root, "a.go")))
}
