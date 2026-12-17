package cmd

import (
	"context"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/term"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/llm/mcp"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/permission"

	"github.com/raulaguila/opcode/internal/version"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "opcode [flags] TASK",
	Short: "An agent you run by command: it reads the project, does the task and reports",
	Long: `Opcode does a task on the current project and reports: it reads the code, makes the
changes it is allowed to, runs the checks and prints the answer. People, scripts, CI and
other agents call it the same way.

  opcode "TASK"                 run a task (also -p TASK, or TASK on stdin)
  opcode continue [ID] "TASK"   go on with the last conversation, or a given one

First time: opcode provider add, then opcode model use.
Modes, approvals, the JSON report, exit codes and every flag: opcode help run`,
	Example: `  opcode "explain how the cache is invalidated"
  opcode --mode execute --approval sandbox "fix the failing test in internal/app"
  opcode continue "now run the linter and fix what it reports"
  git diff | opcode "review this diff"
  opcode -f json "list the TODOs" | jq -r .response`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Help, also for a bare "opcode" at a terminal; a pipe may carry the task.
		if cmd.Flag("help").Changed || (cmd.Flags().NFlag() == 0 && len(args) == 0 && term.IsTerminal(os.Stdin.Fd())) {
			return cmd.Help()
		}
		if cmd.Flag("version").Changed {
			fmt.Println(version.Version)
			return nil
		}

		// Load the config
		debug, _ := cmd.Flags().GetBool("debug")
		cwd, _ := cmd.Flags().GetString("cwd")
		prompt, _ := cmd.Flags().GetString("prompt")
		outputFormat, _ := cmd.Flags().GetString("output-format")
		quiet, _ := cmd.Flags().GetBool("quiet")
		autoApprove, _ := cmd.Flags().GetBool("auto-approve")
		resumeID, words, err := resumeRequest(cmd, args)
		if err != nil {
			return err
		}
		// "opcode TASK" is -p TASK; "opcode continue [ID] TASK" goes on with
		// that conversation, or the last one.
		if len(words) > 0 && words[0] == "continue" && resumeID == "" {
			resumeID, words = continueRequest(words[1:])
		}
		if kind, _ := cmd.Flags().GetString("task-kind"); kind == "" && (cmd.Flags().Changed("target") || cmd.Flags().Changed("accept") || cmd.Flags().Changed("check")) {
			return fmt.Errorf("--target, --accept and --check require --task-kind")
		}
		piped, err := pipedInput(os.Stdin)
		if err != nil {
			return err
		}
		for _, part := range []string{strings.Join(words, " "), piped} {
			if part = strings.TrimSpace(part); part != "" {
				prompt = strings.TrimSpace(prompt + "\n\n" + part)
			}
		}
		approval, _ := cmd.Flags().GetString("approval")
		maxCost, _ := cmd.Flags().GetFloat64("max-cost")
		if (autoApprove || approval != "" || maxCost != 0) && prompt == "" {
			return fmt.Errorf("--auto-approve, --approval and --max-cost require a prompt")
		}
		policy := permission.ApprovalPolicy("")
		switch approval {
		case "":
		case "sandbox":
			policy = permission.ApprovalSandboxed
		case "auto":
			policy = permission.ApprovalAuto
		default:
			return fmt.Errorf("--approval must be sandbox or auto")
		}
		if maxCost < 0 || math.IsNaN(maxCost) || math.IsInf(maxCost, 0) {
			return fmt.Errorf("--max-cost must be a finite non-negative amount")
		}

		// Validate format option
		if !format.IsValid(outputFormat) {
			return fmt.Errorf("invalid format option: %s\n%s", outputFormat, format.GetHelpText())
		}

		if cwd != "" {
			if err := os.Chdir(cwd); err != nil {
				return fmt.Errorf("failed to change directory: %v", err)
			}
		}
		// Always absolute: approvals compare file paths against this root.
		cwd, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current working directory: %v", err)
		}
		// Runtime setup errors should explain the problem without flag usage.
		cmd.SilenceUsage = true
		if reset, _ := cmd.Flags().GetBool("reset"); reset {
			path, backup, err := config.ResetGlobalConfig()
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Global configuration reset: %s\n", path)
			if backup != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "Private backup: %s\n", backup)
			}
		}
		if prompt == "" {
			// opcode runs a request; a screen of its own is another program's job.
			if reset, _ := cmd.Flags().GetBool("reset"); !reset {
				if f, _ := format.Parse(outputFormat); f == format.JSON {
					return errors.New("a task is required")
				}
				fmt.Fprintln(cmd.ErrOrStderr(), config.Text(`Diga o que fazer: opcode "pedido" · opcode continue "pedido" · opcode provider add / opcode model use para configurar · opcode --help`, `Say what to do: opcode "task" · opcode continue "task" · opcode provider add / opcode model use to set up · opcode --help`))
				return &app.ExitError{Code: 1}
			}
			return nil
		}
		loadedConfig, err := config.Load(cwd, debug)
		if err != nil {
			return err
		}
		if debug {
			// It holds prompts and tool output: say where, so it can be found and removed.
			fmt.Fprintf(cmd.ErrOrStderr(), "debug log: %s\n", filepath.Join(loadedConfig.Data.Directory, "debug.log"))
		}
		if err := loadedConfig.ValidateStartup(); err != nil {
			return err
		}

		if cmd.Flags().Changed("mode") {
			loadedConfig.Runtime.Mode, _ = cmd.Flags().GetString("mode")
		}
		for _, entry := range []struct {
			flag   string
			target *int
		}{{"max-steps", &loadedConfig.Runtime.MaxSteps}, {"max-seconds", &loadedConfig.Runtime.MaxSeconds}, {"tool-budget", &loadedConfig.Runtime.ToolBudget}, {"first-token-timeout", &loadedConfig.Runtime.FirstTokenTimeout}, {"idle-timeout", &loadedConfig.Runtime.IdleTimeout}} {
			if cmd.Flags().Changed(entry.flag) {
				value, _ := cmd.Flags().GetInt(entry.flag)
				// 0 lifts the step and time caps, as in the configuration.
				if value < 0 || value == 0 && entry.flag != "max-steps" && entry.flag != "max-seconds" {
					return fmt.Errorf("--%s must be positive", entry.flag)
				}
				*entry.target = value
			}
		}
		if err := loadedConfig.Runtime.Validate(); err != nil {
			return err
		}
		// Connect DB, this will also run migrations
		conn, err := db.Connect()
		if err != nil {
			return err
		}

		// Create main context for the application
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if os.Getenv("OPCODE_DELEGATED_WORKER") == "1" {
			var stop context.CancelFunc
			ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
			defer stop()
		}

		app, err := app.New(ctx, conn)
		if err != nil {
			logging.Error("Failed to create app: %v", err)
			return err
		}
		defer app.Shutdown()
		kind, _ := cmd.Flags().GetString("task-kind")
		if kind != "" {
			targets, _ := cmd.Flags().GetStringArray("target")
			criteria, _ := cmd.Flags().GetStringArray("accept")
			checks, _ := cmd.Flags().GetStringArray("check")
			contract := &workflow.Contract{Kind: kind, Targets: targets, Acceptance: criteria, Checks: checks}
			if err := contract.Validate(); err != nil {
				return err
			}
			for _, name := range checks {
				if loadedConfig.Checks[name].Command == "" {
					return fmt.Errorf("--check must name a configured check")
				}
			}
			app.InitialContract = contract
		}
		app.HeadlessApproval, app.MaxCost = policy, maxCost

		if resumeID != "" {
			saved, err := resolveResumeSession(ctx, loadedConfig, resumeID, app.Sessions.Get, app.Sessions.List)
			if err != nil {
				return fmt.Errorf("resume session: %w", err)
			}
			resumeID = saved.ID
			if resumeID == "" {
				fmt.Fprintln(cmd.ErrOrStderr(), config.Text("Nenhuma conversa anterior disponível neste projeto; iniciando uma nova conversa.", "No previous conversation available in this project; starting a new conversation."))
			} else {
				if _, err := app.Workflows.Get(ctx, resumeID); err != nil {
					return err
				}
				if cmd.Flags().Changed("mode") {
					app.ResumeMode = workflow.Mode(loadedConfig.Runtime.Mode)
				}
			}
		}
		// MCP tools load while the run starts.
		initMCPTools(ctx, app)

		if err := app.RunNonInteractive(ctx, prompt, outputFormat, quiet, autoApprove, resumeID); err != nil {
			return reportedRunError{err}
		}
		return nil
	},
}

// pipedInput reads a request piped or redirected on standard input, up to
// 1 MiB; alone it is the prompt, beside -p it follows it. A terminal or
// /dev/null is not read.
// shortcut: a pipe the caller keeps open blocks here, as with any filter.
func pipedInput(stdin *os.File) (string, error) {
	info, err := stdin.Stat()
	if err != nil || info.Mode()&(os.ModeNamedPipe) == 0 && !info.Mode().IsRegular() {
		return "", nil
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20+1))
	if err != nil {
		return "", fmt.Errorf("read standard input: %w", err)
	}
	if len(raw) > 1<<20 {
		return "", errors.New(config.Text("entrada padrão maior que 1 MiB", "standard input exceeds 1 MiB"))
	}
	return strings.TrimSpace(string(raw)), nil
}

func initMCPTools(ctx context.Context, app *app.App) {
	go func() {
		defer logging.RecoverPanic("MCP-goroutine", nil)

		// Create a context with timeout for the initial MCP tools fetch
		ctxWithTimeout, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		// Set this up once with proper error handling
		mcp.GetMcpTools(ctxWithTimeout, app.Permissions)
		logging.Info("MCP message handling goroutine exiting")
	}()
}

// RunNonInteractive prints its own report, including on non-zero exits.
type reportedRunError struct{ error }

func executeRoot() error {
	started := time.Now()
	rootCmd.SilenceErrors, rootCmd.SilenceUsage = true, true // printed here, so an exit code can come without a message
	cmd, err := rootCmd.ExecuteC()
	if reported, ok := err.(reportedRunError); ok {
		return reported.error
	}
	if err != nil && cmd == rootCmd {
		output, _ := cmd.Flags().GetString("output-format")
		if f, _ := format.Parse(output); f == format.JSON {
			report := format.Result{Outcome: "error", Error: err.Error(), DurationMS: time.Since(started).Milliseconds()}
			fmt.Fprintln(cmd.OutOrStdout(), format.FormatOutput(report, output))
		}
	}
	return err
}

func Execute() {
	organizeHelp(rootCmd)
	err := executeRoot()
	if err == nil {
		return
	}
	var exit *app.ExitError
	if errors.As(err, &exit) {
		if exit.Err != nil {
			fmt.Fprintln(os.Stderr, "Error:", exit.Err)
		}
		os.Exit(exit.Code)
	}
	fmt.Fprintln(os.Stderr, "Error:", err)
	os.Exit(1)
}

func init() {
	rootCmd.Flags().BoolP("help", "h", false, "Help")
	rootCmd.Flags().String("task-kind", "", "Explicit outcome: explain, plan, change, verify (with --prompt)")
	rootCmd.Flags().StringArray("target", nil, "Relative task target (repeatable; advisory, never permission)")
	rootCmd.Flags().StringArray("accept", nil, "Acceptance criterion (repeatable)")
	rootCmd.Flags().StringArray("check", nil, "Required configured check (repeatable)")
	rootCmd.Flags().BoolP("version", "v", false, "Version")
	rootCmd.Flags().BoolP("debug", "d", false, "Write a debug log to debug.log in the data directory")
	rootCmd.Flags().Bool("reset", false, "Back up and reset global configuration before starting (preserves project data)")
	rootCmd.Flags().StringP("cwd", "c", "", "Project directory (default: current)")
	rootCmd.Flags().StringP("prompt", "p", "", "The request (also accepted as words after the flags, or on stdin)")

	// Add format flag with validation logic
	rootCmd.Flags().StringP("output-format", "f", format.Text.String(),
		"Output format: text, or json for a versioned report")

	// -q: no progress lines and no prompts (requests needing approval are refused)
	rootCmd.Flags().BoolP("quiet", "q", false, "No progress and no questions; what needs approval is refused")
	rootCmd.Flags().String("mode", "", "Mode: ask (reads), plan (prepares) or execute (changes files)")
	addResumeFlag(rootCmd)
	rootCmd.Flags().Int("max-steps", 0, "Maximum model requests per attempt (0–500; 0: no cap)")
	rootCmd.Flags().Int("max-seconds", 0, "Maximum turn duration including user waits (seconds, 0–86400; 0: no cap)")
	rootCmd.Flags().Int("tool-budget", 0, "Maximum bytes of tool results per attempt (4096–1048576)")
	rootCmd.Flags().Int("first-token-timeout", 0, "Maximum wait for initial model output (seconds, 1–1800)")
	rootCmd.Flags().Int("idle-timeout", 0, "Maximum model streaming inactivity (seconds, 1–600)")
	rootCmd.Flags().Bool("auto-approve", false, "Approve all tool permissions (unsafe)")
	rootCmd.Flags().String("approval", "", "Approve without asking: sandbox (edits and sandboxed commands) or auto (also restores dependencies)")
	rootCmd.Flags().Float64("max-cost", 0, "Stop once the estimated session cost passes this many dollars (exit 3)")

	// Register custom validation for the format flag
	rootCmd.RegisterFlagCompletionFunc("output-format", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return format.SupportedFormats, cobra.ShellCompDirectiveNoFileComp
	})
}
