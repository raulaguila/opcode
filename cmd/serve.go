package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/server"
	"github.com/spf13/cobra"
)

func newServeCommand() *cobra.Command {
	var address, cwd string
	c := &cobra.Command{Use: "serve", Short: "Keep sessions and terminals running for clients to reconnect",
		Long: `Run a local server that keeps sessions and terminals alive while clients come and
go (see opcode attach). It listens on loopback only, requires the token in
OPCODE_SERVER_TOKEN and never approves tools on its own.`,
		Example: `  OPCODE_SERVER_TOKEN=$(openssl rand -hex 32) opcode serve
  opcode serve --listen 127.0.0.1:5000 -c ~/src/project`, Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
			return runServe(c, address, cwd)
		}}
	c.Flags().StringVar(&address, "listen", "127.0.0.1:4096", "Loopback address and port")
	c.Flags().StringVarP(&cwd, "cwd", "c", "", "Project directory served")
	return c
}

func init() { rootCmd.AddCommand(newServeCommand(), newAttachCommand(), newMCPCommand()) }

func runServe(c *cobra.Command, address, cwd string) error {

	c.SilenceUsage = true
	token := os.Getenv("OPCODE_SERVER_TOKEN")
	if len(token) < 32 {
		return fmt.Errorf("defina OPCODE_SERVER_TOKEN com pelo menos 32 caracteres; ele nunca é impresso")
	}
	if cwd == "" {
		cwd = "."
	}
	root, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	if _, err := config.Load(root, false); err != nil {
		return err
	}
	conn, err := db.Connect()
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	application, err := app.New(ctx, conn)
	if err != nil {
		return err
	}
	defer application.Shutdown()
	service, err := server.New(ctx, application, conn, token)
	if err != nil {
		return err
	}
	defer service.Close()
	listener, err := server.ListenLocal(address)
	if err != nil {
		return err
	}
	defer listener.Close()
	fmt.Fprintf(c.OutOrStdout(), "Opcode em http://%s · workspace %s\nReconecte com opcode attach --url http://%s\n", listener.Addr(), root, listener.Addr())
	return service.Serve(listener)
}
