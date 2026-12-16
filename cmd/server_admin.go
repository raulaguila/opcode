package cmd

import (
	"fmt"
	"os/exec"
	"runtime"

	"github.com/raulaguila/opcode/scripts"
	"github.com/spf13/cobra"
)

func init() {
	for _, spec := range []struct{ name, description string }{
		{"server", "Manage the installed MCP service, backups, updates and monitoring"},
		{"project", "Manage dedicated Git clones and mandatory project checks"},
	} {
		rootCmd.AddCommand(&cobra.Command{Use: spec.name, Short: spec.description, DisableFlagParsing: true,
			RunE: func(cmd *cobra.Command, args []string) error {
				if runtime.GOOS != "linux" {
					return fmt.Errorf("server administration requires Linux")
				}
				if len(args) == 0 {
					args = []string{"--help"}
				}
				argv := append([]string{"-I", "-c", scripts.Administration(), cmd.Name()}, args...)
				child := exec.CommandContext(cmd.Context(), "/usr/bin/python3", argv...)
				child.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "LANG=C.UTF-8", "GIT_TERMINAL_PROMPT=0"}
				child.Stdin, child.Stdout, child.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
				return child.Run()
			}})
	}
}
