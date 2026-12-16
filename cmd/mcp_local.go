package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/delegation"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/spf13/cobra"
)

func newMCPInitCommand() *cobra.Command {
	var id, model, check, dir string
	var local bool
	c := &cobra.Command{Use: "init", Short: "Register the current Git checkout for a private local MCP server", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			root, err := filepath.Abs(mcpCwd(c))
			if err != nil {
				return err
			}
			root, err = filepath.EvalSymlinks(root)
			if err != nil {
				return err
			}
			if dir == "" {
				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}
				dir = filepath.Join(home, ".local", "share", "opcode", "delegation", id)
			}
			dir, err = filepath.Abs(dir)
			if err != nil {
				return err
			}
			if check == "" {
				check, err = confirmCheck(c, root)
				if err != nil {
					return err
				}
			}
			path, err := initLocal(c.Context(), dir, root, id, model, check, local)
			if err != nil {
				return err
			}
			fmt.Fprintf(c.OutOrStdout(), "opcode mcp serve --stdio --config %q\n", path)
			return nil
		}}
	c.Flags().StringVar(&id, "project", "local", "Project ID")
	c.Flags().StringVar(&dir, "directory", "", "New private directory outside the checkout")
	c.Flags().StringVar(&model, "model", "qwen2.5-coder:14b", "Installed Ollama model")
	c.Flags().StringVar(&check, "check", "", "Offline verification command (otherwise confirm detected command)")
	c.Flags().BoolVar(&local, "include-local", false, "Snapshot working files including eligible uncommitted changes")
	return c
}

func localProject(root, check string, local bool) delegation.Project {
	return delegation.Project{Root: root, IncludeLocal: local, Checks: map[string]config.CheckConfig{"test": {Command: check, Timeout: 120000}}}
}

func initLocal(ctx context.Context, dir, root, id, model, check string, local bool) (string, error) {
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`).MatchString(id) || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,149}$`).MatchString(model) {
		return "", fmt.Errorf("invalid project or model")
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || filepath.IsLocal(rel) {
		return "", fmt.Errorf("choose a directory outside the project")
	}
	server := filepath.Join(dir, "server.json")
	agent := filepath.Join(dir, "agent.json")
	cfg := delegation.Config{State: filepath.Join(dir, "tasks"), Agent: agent, Projects: map[string]delegation.Project{
		id: localProject(root, check, local)}}
	parent, err := localstate.OpenPrivateRoot(filepath.Dir(dir), true)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	if err = parent.Mkdir(filepath.Base(dir), 0700); err != nil {
		if os.IsExist(err) {
			return "", fmt.Errorf("existing registration: use --config %q or plugin add for another project", server)
		}
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(server)
			_ = os.Remove(agent)
			_ = os.Remove(dir)
		}
	}()
	settings := map[string]any{
		"providers": map[string]any{"local": map[string]any{"baseURL": "http://127.0.0.1:11434/v1", "api": "ollama"}},
		"models":    map[string]any{"local.coder": map[string]any{"provider": "local", "api": "ollama", "api_model": model, "context_window": 16384, "default_max_tokens": 4096}},
		"agents":    map[string]any{"coder": map[string]string{"model": "local.coder"}}}
	if err = localstate.Write(agent, settings, 1<<20); err != nil {
		return "", err
	}
	if err = localstate.Write(server, cfg, 1<<20); err != nil {
		return "", err
	}
	cfg, err = delegation.Load(server)
	if err != nil {
		return "", err
	}
	err = cfg.ValidateInstallation(ctx)
	return server, err
}

func newMCPApplyCommand() *cobra.Command {
	var path string
	var dry bool
	c := &cobra.Command{Use: "apply TASK_ID REVISION", Short: "Apply a reviewed diff to local files without staging it", Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			cfg, err := delegation.Load(path)
			if err != nil {
				return err
			}
			if err = delegation.ApplyLocal(c.Context(), cfg, args[0], args[1], dry); err != nil {
				return err
			}
			if dry {
				fmt.Fprintln(c.OutOrStdout(), "Patch applies cleanly")
			} else {
				fmt.Fprintln(c.OutOrStdout(), "Applied without staging")
			}
			return nil
		}}
	c.Flags().StringVar(&path, "config", "", "Server configuration file")
	c.Flags().BoolVar(&dry, "dry-run", false, "Check the patch without changing files")
	_ = c.MarkFlagRequired("config")
	return c
}

func newPluginAddCommand() *cobra.Command {
	var id, path, check string
	var local bool
	c := &cobra.Command{Use: "add", Short: "Add the current Git root to a local plugin configuration", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if path == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			path = filepath.Join(home, ".local", "share", "opcode", "delegation", "local", "server.json")
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		unlock, err := localstate.LockFile(abs)
		if err != nil {
			return err
		}
		defer unlock()
		cfg, err := delegation.Load(abs)
		if err != nil {
			return err
		}
		if err := registerLocalProject(c.Context(), &cfg, abs, id, check, local); err != nil {
			return err
		}
		if err := localstate.Write(abs, cfg, 1<<20); err != nil {
			return err
		}
		fmt.Fprintln(c.OutOrStdout(), "Registered", id, "in", abs, "— reconnect after the previous host exits")
		return nil
	}}
	c.Flags().StringVar(&id, "project", "", "New project ID")
	c.Flags().StringVar(&path, "config", "", "Existing server.json (default local registration)")
	c.Flags().StringVar(&check, "check", "", "Mandatory offline verification command")
	c.Flags().BoolVar(&local, "include-local", false, "Include eligible working files")
	_ = c.MarkFlagRequired("project")
	_ = c.MarkFlagRequired("check")
	return c
}

func registerLocalProject(ctx context.Context, cfg *delegation.Config, abs, id, check string, local bool) error {
	if _, ok := cfg.Projects[id]; ok || cfg.OAuth != nil {
		return fmt.Errorf("use an unused ID and a local plugin configuration")
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, abs); err != nil || filepath.IsLocal(rel) {
		return fmt.Errorf("configuration must be outside the checkout")
	}
	for _, p := range cfg.Projects {
		if p.Root == root {
			return fmt.Errorf("project already registered")
		}
	}
	cfg.Projects[id] = localProject(root, check, local)
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if _, err := delegation.PluginSocket(cfg.State, home); err != nil {
		return err
	}
	return cfg.ValidateInstallation(ctx)
}
