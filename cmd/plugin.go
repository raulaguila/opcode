package cmd

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/raulaguila/opcode/internal/version"

	"github.com/raulaguila/opcode/internal/delegation"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/spf13/cobra"
)

//go:embed plugin/SKILL.md
var planner []byte

const catalogName = "opcode-local"

func init() {
	p := &cobra.Command{Use: "plugin", Short: "Install a local planning and review plugin for Codex and Claude Code"}
	var opts pluginOptions
	install := &cobra.Command{Use: "install", Short: "Register a trusted Git project and install the plugin", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error { return opts.install(c) }}
	install.Flags().StringVar(&opts.client, "client", "both", "codex, claude, both or files")
	install.Flags().StringVar(&opts.config, "config", "", "Use an existing private server.json instead of registering a project")
	install.Flags().StringVar(&opts.model, "model", "qwen2.5-coder:14b", "Installed Ollama model")
	opts.validation.bind(install)
	install.Flags().StringVar(&opts.check, "check", "", "Mandatory offline check for the current Git root")
	install.Flags().BoolVar(&opts.local, "include-local", false, "Use eligible working files instead of only HEAD")
	install.Flags().StringVar(&opts.id, "project", "local", "Project ID")
	var which string
	remove := &cobra.Command{Use: "uninstall", Short: "Unregister the plugin, preserving tasks and files", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error { return registerClients(c.Context(), which, "", false) }}
	remove.Flags().StringVar(&which, "client", "both", "codex, claude or both")
	p.AddCommand(install, remove, newPluginAddCommand(), maintenance("status"), maintenance("update"), maintenance("repair"), maintenance("rollback"), maintenance("cleanup"), maintenance("resume"), maintenance("inspect"))
	initCmd := newMCPInitCommand()
	initCmd.Flags().String("cwd", ".", "Git project root")
	rootCmd.AddCommand(initCmd)
	for _, mode := range []string{"connect", "host"} {
		var path string
		child := &cobra.Command{Use: mode, Hidden: true, Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
			return delegation.LocalPlugin(c.Context(), path, mode == "host")
		}}
		child.Flags().StringVar(&path, "config", "", "Private server configuration")
		_ = child.MarkFlagRequired("config")
		p.AddCommand(child)
	}
	rootCmd.AddCommand(p)
}

type pluginOptions struct {
	validation                       localValidation
	client, config, model, check, id string
	local                            bool
}

func (o pluginOptions) install(c *cobra.Command) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("local execution requires Linux with Bubblewrap")
	}
	if o.client != "files" && o.client != "codex" && o.client != "claude" && o.client != "both" {
		return fmt.Errorf("unknown client")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	root := filepath.Join(home, ".opcode", "plugins", catalogName)
	path, err := o.prepare(c, home)
	if err != nil {
		return err
	}
	cfg, err := delegation.Load(path)
	if err != nil {
		return err
	}
	if _, err = delegation.PluginSocket(cfg.State, home); err != nil {
		return err
	}
	if err = cfg.ValidateInstallation(c.Context()); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err = writeCatalog(root, exe, path); err != nil {
		return err
	}
	fmt.Fprintf(c.OutOrStdout(), "Marketplace %s\nConfig %s\n", root, path)
	if o.client == "files" {
		return nil
	}
	if err := registerClients(c.Context(), o.client, root, true); err != nil {
		return fmt.Errorf("%w. Keep the registration and retry the missing client using --config %q", err, path)
	}
	return nil
}

func (o pluginOptions) prepare(c *cobra.Command, home string) (string, error) {
	if o.config != "" {
		if validationFlagsChanged(c) || c.Flags().Changed("include-local") || c.Flags().Changed("check") || c.Flags().Changed("model") || c.Flags().Changed("project") {
			return "", fmt.Errorf("--config uses existing settings; omit project flags")
		}
		return filepath.Abs(o.config)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".local", "share", "opcode", "delegation", o.id)
	if _, err := delegation.PluginSocket(filepath.Join(dir, "tasks"), home); err != nil {
		return "", err
	}
	if o.check == "" {
		path := filepath.Join(dir, "server.json")
		if _, err := os.Stat(path); err == nil {
			cfg, e := delegation.Load(path)
			if e != nil || cfg.Projects[o.id].Root != cwd || validationFlagsChanged(c) || c.Flags().Changed("include-local") || c.Flags().Changed("model") {
				return "", fmt.Errorf("existing registration; specify --config or use plugin add")
			}
			return path, nil
		}
		o.check, err = confirmCheck(c, cwd)
		if err != nil {
			return "", err
		}
	}
	return initLocal(c.Context(), dir, o.id, o.model, o.validation.project(cwd, o.check, o.local))
}

func writeCatalog(root, exe, path string) error {
	dir := filepath.Join(root, "plugins", "opcode")
	item := map[string]any{"name": "opcode", "description": "Delegate coding to Opcode and review tested changes locally", "version": version.Plugin(), "author": map[string]string{"name": "Opcode"}}
	codex := map[string]any{"name": "opcode", "description": item["description"], "version": version.Plugin(), "skills": "./skills/", "mcpServers": "./.mcp.json"}
	server := map[string]any{"command": exe, "args": []string{"plugin", "connect", "--config", path}}
	files := map[string]any{
		filepath.Join(dir, ".mcp.json"):                         map[string]any{"mcpServers": map[string]any{"opcode": server}},
		filepath.Join(dir, ".claude-plugin/plugin.json"):        item,
		filepath.Join(dir, ".codex-plugin/plugin.json"):         codex,
		filepath.Join(root, ".claude-plugin/marketplace.json"):  map[string]any{"name": catalogName, "metadata": map[string]string{"description": "Local feature delegation and review"}, "owner": map[string]string{"name": "Opcode"}, "plugins": []any{map[string]string{"name": "opcode", "source": "./plugins/opcode"}}},
		filepath.Join(root, ".agents/plugins/marketplace.json"): map[string]any{"name": catalogName, "interface": map[string]string{"displayName": "Opcode"}, "plugins": []any{map[string]any{"name": "opcode", "source": map[string]string{"source": "local", "path": "./plugins/opcode"}, "policy": map[string]string{"installation": "AVAILABLE", "authentication": "ON_INSTALL"}}}},
	}
	for file, v := range files {
		if err := localstate.Write(file, v, 65536); err != nil {
			return err
		}
	}
	return localstate.WriteBytes(filepath.Join(dir, "skills/delegate/SKILL.md"), planner)
}

func registerClients(ctx context.Context, which, root string, install bool) error {
	if which != "both" && which != "codex" && which != "claude" {
		return fmt.Errorf("unknown client")
	}
	for _, name := range []string{"codex", "claude"} {
		if which != "both" && which != name {
			continue
		}
		add, remove := "add", "remove"
		if name == "claude" {
			add, remove = "install", "uninstall"
		}
		selector := "opcode@" + catalogName
		calls := [][]string{{"plugin", remove, selector}, {"plugin", "marketplace", "remove", catalogName}}
		if install {
			calls = [][]string{{"plugin", "marketplace", "add", root}, {"plugin", add, selector}}
		}
		for _, args := range calls {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("%s plugin registration: %w", name, err)
			}
		}
	}
	return nil
}
