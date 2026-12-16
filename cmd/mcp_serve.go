package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/raulaguila/opcode/internal/delegation"
	"github.com/spf13/cobra"
)

func newMCPServeCommand() *cobra.Command {
	var path string
	var stdio bool
	c := &cobra.Command{Use: "serve", Short: "Delegate coding to Opcode over MCP (Streamable HTTP or stdio)", Args: cobra.NoArgs,
		Example: "  opcode mcp serve --config /etc/opcode/server.json\n  opcode mcp serve --stdio --config /etc/opcode/server.json",
		RunE: func(c *cobra.Command, _ []string) error {
			cfg, err := delegation.Load(path)
			if err != nil {
				return err
			}
			ctx, cancel := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			service, err := delegation.New(ctx, cfg)
			if err != nil {
				return err
			}
			defer service.Close()
			err = service.Listen(ctx, stdio)
			if err == context.Canceled {
				return nil
			}
			return err
		}}
	c.Flags().StringVar(&path, "config", "", "Server configuration file (required)")
	_ = c.MarkFlagRequired("config")
	c.Flags().BoolVar(&stdio, "stdio", false, "Use local standard input/output instead of HTTP")
	return c
}

func newMCPApproveCommand() *cobra.Command {
	var path string
	c := &cobra.Command{Use: "approve TASK_ID commit|push REVISION", Short: "Authorize a reviewed MCP commit or push locally, once, for ten minutes", Args: cobra.ExactArgs(3),
		RunE: func(c *cobra.Command, args []string) error {
			cfg, err := delegation.Load(path)
			if err != nil {
				return err
			}
			if err := delegation.Approve(c.Context(), cfg, args[0], args[1], args[2]); err != nil {
				return err
			}
			fmt.Fprintf(c.OutOrStdout(), "Approved %s once for %s at %s (10 minutes)\n", args[1], args[0], args[2])
			return nil
		}}
	c.Flags().StringVar(&path, "config", "", "Server configuration file (required)")
	_ = c.MarkFlagRequired("config")
	return c
}
func newMCPValidateCommand() *cobra.Command {
	var path string
	c := &cobra.Command{Use: "validate", Short: "Validate project roots, agent and server settings without starting a listener", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		cfg, err := delegation.Load(path)
		if err != nil {
			return err
		}
		return cfg.ValidateInstallation(c.Context())
	}}
	c.Flags().StringVar(&path, "config", "", "Server configuration file (required)")
	_ = c.MarkFlagRequired("config")
	return c
}
