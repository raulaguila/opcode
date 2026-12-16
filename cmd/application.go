package cmd

import (
	"context"
	"database/sql"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/spf13/cobra"
)

type applicationRun struct {
	ctx         context.Context
	cancel      context.CancelFunc
	application *app.App
	conn        *sql.DB
	root        string
}

func withApplication(c *cobra.Command, cwd string, run func(applicationRun) error) error {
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
	return run(applicationRun{ctx, cancel, application, conn, root})
}
