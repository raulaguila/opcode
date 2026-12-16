package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/delegation"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/raulaguila/opcode/internal/version"
	"github.com/spf13/cobra"
)

func detectCheck(root string) (string, string) {
	for _, item := range []struct{ file, stack, check string }{
		{"go.mod", "Go modules", "go test ./..."},
		{"Cargo.toml", "Rust/Cargo", "cargo test --offline"},
		{"pnpm-lock.yaml", "Node/pnpm", "pnpm test"},
		{"yarn.lock", "Node/Yarn", "yarn test"},
		{"bun.lock", "Node/Bun", "bun test"},
		{"package.json", "Node/npm", "npm test"},
		{"pytest.ini", "Python/pytest", "python3 -B -m pytest -p no:cacheprovider"},
		{"pyproject.toml", "Python", "python3 -B -m unittest discover"},
		{"pom.xml", "Java/Maven", "mvn -o test"},
		{"Makefile", "Make", "make test"},
		{"scripts/test.sh", "Bash", "bash scripts/test.sh"},
	} {
		info, err := os.Lstat(filepath.Join(root, item.file))
		if err == nil && info.Mode().IsRegular() {
			return item.stack, item.check
		}
	}
	return "unknown", ""
}
func confirmCheck(c *cobra.Command, root string) (string, error) {
	stack, command := detectCheck(root)
	if command == "" {
		return "", fmt.Errorf("no default check detected; provide --check")
	}
	fmt.Fprintf(c.ErrOrStderr(), "Detected %s. Use %q as mandatory offline check? [y/N] ", stack, command)
	line, err := bufio.NewReader(c.InOrStdin()).ReadString('\n')
	if err == nil && slices.Contains([]string{"s", "sim", "y", "yes"}, strings.ToLower(strings.TrimSpace(line))) {
		return command, nil
	}
	return "", fmt.Errorf("check not confirmed; provide --check")
}

func pluginPaths(path string) (string, string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	root := filepath.Join(home, ".opcode", "plugins", catalogName)
	if path == "" {
		var doc struct {
			Servers map[string]struct{ Args []string } `json:"mcpServers"`
		}
		if localstate.Read(filepath.Join(root, "plugins/opcode/.mcp.json"), 65536, &doc) == nil {
			args := doc.Servers["opcode"].Args
			if len(args) == 4 && args[2] == "--config" && filepath.IsAbs(args[3]) {
				path = args[3]
			}
		}
		if path == "" {
			path = filepath.Join(home, ".local/share/opcode/delegation/local/server.json")
		}
	}
	abs, err := filepath.Abs(path)
	return root, abs, err
}

func maintenance(action string) *cobra.Command {
	var path string
	var age time.Duration
	var execute bool
	c := &cobra.Command{Use: action, Args: cobra.NoArgs, Short: map[string]string{
		"status":   "Check the local plugin, clients and model without inference",
		"repair":   "Rebuild the local marketplace from the existing configuration",
		"update":   "Refresh plugin files from this executable, retaining one backup",
		"rollback": "Restore the previous local marketplace",
		"cleanup":  "Preview clean, closed worktrees past retention",
		"inspect":  "Inspect the actual diff of an interrupted task offline",
		"resume":   "Resume an interrupted task offline after inspecting its tree",
	}[action]}
	c.Flags().StringVar(&path, "config", "", "Private server configuration")
	if action == "cleanup" {
		c.Flags().DurationVar(&age, "older-than", 30*24*time.Hour, "Minimum age (at least 24h)")
		c.Flags().BoolVar(&execute, "execute", false, "Remove eligible worktrees")
	}
	if action == "inspect" {
		c.Use += " TASK_ID"
		c.Args = cobra.ExactArgs(1)
	}
	if action == "resume" {
		c.Use += " TASK_ID [TREE]"
		c.Args = cobra.RangeArgs(1, 2)
	}
	c.RunE = func(c *cobra.Command, args []string) error {
		root, path, err := pluginPaths(path)
		if err != nil {
			return err
		}
		switch action {
		case "status":
			return pluginReport(c, path, false)
		case "update", "repair", "rollback":
			return refreshCatalog(c.Context(), action, root, path)
		}
		cfg, err := delegation.Load(path)
		if err != nil {
			return err
		}
		if action == "inspect" {
			view, err := delegation.InspectInterrupted(c.Context(), cfg, args[0])
			if err != nil {
				return err
			}
			return json.NewEncoder(c.OutOrStdout()).Encode(view)
		}
		if action == "cleanup" {
			ids, err := delegation.Cleanup(c.Context(), cfg, age, execute)
			fmt.Fprintf(c.OutOrStdout(), "execute=%t worktrees=%v\n", execute, ids)
			return err
		}
		rev := ""
		if len(args) == 2 {
			rev = args[1]
		}
		status, err := delegation.Resume(c.Context(), cfg, args[0], rev)
		if err != nil {
			return err
		}
		fmt.Fprintln(c.OutOrStdout(), status.ID, status.State, status.Revision, status.Error)
		if status.State != "review" {
			return fmt.Errorf("task requires inspection")
		}
		return nil
	}
	return c
}

func refreshCatalog(ctx context.Context, action, root, path string) error {
	unlock, err := localstate.LockFile(root)
	if err != nil {
		return err
	}
	defer unlock()
	if action == "rollback" {
		if _, err = os.Lstat(root + ".previous"); err != nil {
			return err
		}
		return swapCatalog(root, root+".previous", root+".replaced")
	}
	cfg, err := delegation.Load(path)
	if err != nil {
		return err
	}
	if err = cfg.ValidateInstallation(ctx); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(root), ".catalog-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = writeCatalog(stage, exe, path); err != nil {
		return err
	}
	return swapCatalog(root, stage, root+".previous")
}
func swapCatalog(root, next, backup string) error {
	if info, err := os.Lstat(next); err != nil || !info.IsDir() {
		return fmt.Errorf("invalid marketplace")
	}
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return os.Rename(next, root)
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("invalid marketplace root")
	}
	// Rotate only directories generated by Opcode.
	if _, err := os.Lstat(backup); err == nil {
		if _, err = os.Lstat(filepath.Join(backup, "plugins/opcode/.mcp.json")); err != nil {
			return fmt.Errorf("unknown backup; move it before updating")
		}
		if err = os.RemoveAll(backup); err != nil {
			return err
		}
	}
	if err := os.Rename(root, backup); err != nil {
		return err
	}
	if err := os.Rename(next, root); err != nil {
		if restore := os.Rename(backup, root); restore != nil {
			return fmt.Errorf("restore manually from %s", backup)
		}
		return err
	}
	return nil
}

func pluginReport(c *cobra.Command, path string, jsonOutput bool) error {
	root, path, err := pluginPaths(path)
	if err != nil {
		return err
	}
	report := doctorReport{Version: version.Version}
	report.inspectPlugin(c.Context(), root, path)
	if err := report.write(c, jsonOutput); err != nil {
		return err
	}
	for _, row := range report.Checks {
		if row.Status == "error" {
			return fmt.Errorf("plugin diagnostics found errors")
		}
	}
	return nil
}
func (r *doctorReport) inspectPlugin(ctx context.Context, root, path string) {
	for _, name := range []string{"git", "/usr/bin/prlimit", "/usr/bin/setsid", "codex", "claude"} {
		status, detail := "ok", "available"
		if _, err := exec.LookPath(name); err != nil {
			status, detail = "error", "missing"
			if name == "codex" || name == "claude" {
				status = "warning"
			}
		}
		r.add(name, status, detail)
	}
	if shell.SandboxProblem() != nil || shell.AlreadySandboxed() || !shell.SandboxActive() {
		r.add("sandbox", "error", "Bubblewrap unavailable")
	} else {
		r.add("sandbox", "ok", "Bubblewrap")
	}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.HasPrefix(line, "MemAvailable:") {
				r.add("memory", "ok", line)
			}
		}
	}
	cfg, err := delegation.Load(path)
	if err != nil || cfg.ValidateInstallation(ctx) != nil {
		r.add("registration", "error", "check server.json, agent.json, Git and checks")
		return
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Projects)) {
		project := cfg.Projects[id]
		stack, _ := detectCheck(project.Root)
		r.add("project", "ok", fmt.Sprintf("%s (%s), includeLocal=%t checks=%v validationChecks=%v autoRepairRounds=%d", id, stack, project.IncludeLocal, slices.Sorted(maps.Keys(project.Checks)), slices.Sorted(maps.Keys(project.ValidationChecks)), project.AutoRepairRounds))
	}
	r.inspectCatalogFiles(root, path)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	model, err := cfg.ProbeLocalModel(ctx)
	if err != nil {
		r.add("ollama", "error", err.Error())
	} else if model != "" {
		r.add("ollama", "ok", model+" supports tools")
	} else {
		r.add("model", "warning", "external provider not probed")
	}
}

func (r *doctorReport) inspectCatalogFiles(root, path string) {
	dir := filepath.Join(root, "plugins/opcode")
	var doc struct {
		Servers map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	err := localstate.Read(filepath.Join(dir, ".mcp.json"), 65536, &doc)
	server := doc.Servers["opcode"]
	exe, _ := os.Executable()
	if err != nil || server.Command != exe || !slices.Equal(server.Args, []string{"plugin", "connect", "--config", path}) {
		r.add("MCP", "error", "missing or stale .mcp.json, run plugin repair")
	} else {
		r.add("MCP", "ok", "local stdio configuration")
	}
	for _, name := range []string{".codex-plugin", ".claude-plugin"} {
		var manifest map[string]json.RawMessage
		if localstate.Read(filepath.Join(dir, name, "plugin.json"), 65536, &manifest) != nil || string(manifest["name"]) != `"opcode"` || string(manifest["version"]) != fmt.Sprintf("%q", version.Plugin()) {
			r.add(name, "error", "invalid manifest")
		} else {
			r.add(name, "ok", "manifest present")
		}
	}
}
