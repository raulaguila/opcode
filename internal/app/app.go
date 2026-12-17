package app

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/interaction"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/lsp"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
)

type App struct {
	workspace       string
	InitialContract *workflow.Contract
	ResumeMode      workflow.Mode
	// HeadlessApproval and MaxCost bound a non-interactive run.
	HeadlessApproval permission.ApprovalPolicy
	MaxCost          float64
	Sessions         session.Service
	Messages         message.Service
	Permissions      permission.Service

	CoderAgent   agent.Service
	Processes    *tools.ProcessManager
	IndexWatcher *tools.IndexWatcher
	Workflows    *workflow.Store
	Questions    *interaction.Questions

	LSPClients map[string]*lsp.Client

	clientsMutex  sync.RWMutex
	lspStartMu    sync.Mutex
	lspStop       context.CancelFunc
	lspUnregister func()

	watcherCancelFuncs []context.CancelFunc
	cancelFuncsMutex   sync.Mutex
	coderSetupMu       sync.Mutex
	watcherWG          sync.WaitGroup
}

func New(ctx context.Context, conn *sql.DB) (*App, error) {
	q := db.New(conn)
	sessions := session.NewService(q)
	tools.AdoptDetectedChecks(ctx)
	cfg := config.Get()
	messages := message.NewService(q, message.WithSearchIndex(cfg.Data.Directory, cfg.WorkingDir, tools.RedactCredentials))

	app := &App{
		workspace:   cfg.WorkingDir,
		Sessions:    sessions,
		Messages:    messages,
		Permissions: permission.NewPermissionService(),
		LSPClients:  make(map[string]*lsp.Client),
		Processes:   tools.NewProcessManager(),
		Workflows:   workflow.New(conn, cfg.WorkingDir, workflow.Mode(cfg.Runtime.Defaults().Mode)),
		Questions:   interaction.NewQuestions(),
	}

	// Initialize theme based on configuration

	if trimmed, err := shell.TrimCommandCache(cfg.WorkingDir); err != nil {
		logging.Warn("Command cache could not be trimmed", "error", err)
	} else if trimmed {
		logging.Info("Command cache was over its limit and has been emptied")
	}

	app.IndexWatcher = tools.StartIndexWatcher(ctx)

	// Initialize LSP clients in the background
	app.initLSPClients(ctx)

	app.CoderAgent = newConfigurableCoder(ctx, app)
	if cfg.Agents[config.AgentCoder].Model != "" {
		if err := app.ConfigureCoderAgent(); err != nil {
			app.Shutdown()
			return nil, err
		}
	}

	return app, nil
}

// ConfigureCoderAgent initializes or rebuilds the idle agent after settings
// change. The stable service keeps UI subscriptions attached during first setup.
func (app *App) ConfigureCoderAgent() error {
	app.coderSetupMu.Lock()
	defer app.coderSetupMu.Unlock()
	if app.CoderAgent != nil && app.CoderAgent.IsBusy() {
		return fmt.Errorf("cannot change provider while processing requests")
	}
	if err := config.Get().ValidateStartup(); err != nil {
		return err
	}
	candidate, err := agent.NewAgent(config.AgentCoder, app.Sessions, app.Messages,
		agent.CoderAgentTools(app.Permissions, app.Sessions, app.Messages, app.LSPClients, app.Processes),
		agent.WithWorkflow(app.Workflows, app.Questions),
		agent.WithPermissions(app.Permissions),
		agent.WithModeChange(func(id string) { app.Processes.CancelSession(id); app.Permissions.RevokeSession(id) }))
	if err != nil {
		return err
	}
	if proxy, ok := app.CoderAgent.(*configurableCoder); ok {
		return proxy.bind(candidate)
	}
	previous := app.CoderAgent
	app.CoderAgent = candidate
	if closer, ok := previous.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	return nil
}

// RunNonInteractive handles the execution flow when a prompt is provided via CLI flag.
func (a *App) RunNonInteractive(ctx context.Context, prompt string, outputFormat string, quiet, autoApprove bool, resumeIDs ...string) error {
	logging.Info("Running in non-interactive mode")
	started := time.Now()
	// A run that cannot start still gives automation its report.
	failed := func(session string, err error) error {
		if json, _ := format.Parse(outputFormat); json == format.JSON {
			fmt.Println(format.FormatOutput(format.Result{Outcome: "error", Error: err.Error(), SessionID: session, DurationMS: time.Since(started).Milliseconds()}, outputFormat))
		}
		return err
	}

	sess, err := a.nonInteractiveSession(ctx, prompt, resumeIDs)
	if err != nil {
		return failed("", fmt.Errorf("failed to create session: %w", err))
	}
	logging.Info("Created session for non-interactive run", "session_id", sess.ID)

	if a.MaxCost > 0 && sess.Cost > a.MaxCost {
		report := format.Result{SessionID: sess.ID, Cost: sess.Cost}
		exit := a.runOutcome(agent.AgentEvent{}, sess.ID, &report, true)
		return a.printRunReport(ctx, report, started, outputFormat, quiet, exit)
	}
	if a.ResumeMode != "" && len(resumeIDs) > 0 && resumeIDs[0] != "" {
		if err := a.CoderAgent.SetMode(ctx, sess.ID, a.ResumeMode); err != nil {
			return failed(sess.ID, err)
		}
	}
	if a.InitialContract != nil {
		if _, err := a.Workflows.SetContract(ctx, sess.ID, a.InitialContract); err != nil {
			return failed(sess.ID, err)
		}
	}
	if err := a.configureRunApproval(sess.ID, autoApprove); err != nil {
		return failed(sess.ID, err)
	}
	watchCtx, stopWatching := context.WithCancel(ctx)
	defer stopWatching()
	overBudget := a.watchCost(watchCtx, sess.ID)
	// A person at a terminal sees each step and answers what the run asks;
	// a pipe or another program gets the report alone.
	if !quiet && term.IsTerminal(os.Stderr.Fd()) {
		consoleCtx, stop := context.WithCancel(ctx)
		defer stop()
		c := &console{app: a, session: sess.ID, out: os.Stderr}
		if !autoApprove && term.IsTerminal(os.Stdin.Fd()) {
			c.in = bufio.NewReader(os.Stdin)
		}
		c.run(consoleCtx)
	}

	done, err := a.startRun(ctx, sess.ID, prompt)
	if err != nil {
		return failed(sess.ID, fmt.Errorf("failed to start the agent: %w", err))
	}

	result, ok := <-done
	if !ok {
		return failed(sess.ID, errors.New("agent stopped without a result"))
	}
	report := finalReport(result, sess.ID)
	a.recordAutonomy(ctx, sess.ID, &report)
	exit := a.runOutcome(result, sess.ID, &report, overBudget.Load())
	return a.printRunReport(ctx, report, started, outputFormat, quiet, exit)
}

func (a *App) printRunReport(ctx context.Context, report format.Result, started time.Time, outputFormat string, quiet bool, exit error) error {
	a.addWorkflowReport(ctx, report.SessionID, &report)
	report.DurationMS = time.Since(started).Milliseconds()
	// A failed run says why on stderr; automation reading JSON gets the report too.
	if json, _ := format.Parse(outputFormat); json == format.JSON || report.Error == "" {
		fmt.Println(format.FormatOutput(report, outputFormat))
	}
	if !quiet && (report.Resumes > 0 || report.Compactions > 0) {
		fmt.Fprintf(os.Stderr, "opcode: %d automatic resume(s), %d compaction(s), $%.2f spent; session %s\n", report.Resumes, report.Compactions, report.Cost, report.SessionID)
	}
	logging.Info("Non-interactive run completed", "session_id", report.SessionID, "outcome", report.Outcome)
	return exit
}

func (a *App) configureRunApproval(sessionID string, autoApprove bool) error {
	if autoApprove {
		a.Permissions.AutoApproveSession(sessionID)
	}
	if policies, ok := a.Permissions.(permission.ApprovalPolicies); ok && a.HeadlessApproval != "" {
		return policies.SetApprovalPolicy(sessionID, a.HeadlessApproval, a.Workspace())
	}
	return nil
}

// latestChecks is each check's last result, in the order checks first ran.
func latestChecks(receipts []workflow.Receipt) []format.Check {
	var checks []format.Check
	for _, receipt := range receipts {
		i := slices.IndexFunc(checks, func(c format.Check) bool { return c.Name == receipt.Name })
		if i < 0 {
			checks = append(checks, format.Check{Name: receipt.Name})
			i = len(checks) - 1
		}
		checks[i].Passed = receipt.Passed
	}
	return checks
}

// recordAutonomy adds what kept the run going on its own: the notes the agent
// left when it resumed or compacted, and what the session spent.
func (a *App) recordAutonomy(ctx context.Context, session string, report *format.Result) {
	if control, ok := a.CoderAgent.(agent.UsageControl); ok {
		if u, err := control.Usage(ctx, session); err == nil {
			report.Model = string(u.LastModel)
			report.InputTokens, report.OutputTokens, report.Requests = u.InputTokens, u.OutputTokens, u.Requests
		}
	}
	if saved, err := a.Sessions.Get(ctx, session); err == nil {
		report.Cost = saved.Cost
	}
	if a.Messages == nil {
		return
	}
	if msgs, err := a.Messages.List(ctx, session); err == nil {
		for _, msg := range msgs {
			text := msg.Content().String()
			switch {
			case !msg.IsApplication():
			case strings.HasPrefix(text, "Automatic resume "):
				report.Resumes++
			case strings.HasPrefix(text, "Automatic compaction:"):
				report.Compactions++
			}
		}
	}
}

// finalReport says what a run left. A refused operation ends it without a
// reply, which must not read as success.
func finalReport(result agent.AgentEvent, session string) format.Result {
	report := format.Result{Response: result.Message.Content().String(), Outcome: result.Outcome, SessionID: session}
	if result.Message.FinishReason() == message.FinishReasonPermissionDenied {
		report.Outcome = "blocked"
		report.Response = strings.TrimSpace(report.Response + "\nPermission denied: the run stopped at an operation it may not perform.")
	}
	if report.Response == "" {
		report.Response = "No content available"
	}
	return report
}

// watchCost cancels the run once the session's estimated cost passes MaxCost.
func (a *App) watchCost(ctx context.Context, id string) *atomic.Bool {
	over := &atomic.Bool{}
	if a.MaxCost <= 0 {
		return over
	}
	events := a.Sessions.Subscribe(ctx)
	go func() {
		for event := range events {
			if event.Payload.ID == id && event.Payload.Cost > a.MaxCost && !over.Swap(true) {
				a.CoderAgent.Cancel(id)
			}
		}
	}()
	return over
}

// ExitError ends the process with Code; Err, when set, is printed first.
// Non-interactive runs exit 2 for a partial or blocked task and 130 when
// cancelled, so scripts can tell them from success (0) and failure (1).
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit %d", e.Code)
	}
	return e.Err.Error()
}

// Shutdown performs a clean shutdown of the application
func (app *App) Shutdown() {
	if app.lspUnregister != nil {
		app.lspUnregister()
	}
	if app.lspStop != nil {
		app.lspStop()
	}
	app.lspStartMu.Lock()
	defer app.lspStartMu.Unlock()
	if app.IndexWatcher != nil {
		app.IndexWatcher.Close()
	}
	if closer, ok := app.CoderAgent.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil {
			logging.Error("failed to stop tool processes", "error", err)
		}
	}
	if app.Processes != nil {
		_ = app.Processes.Close()
	}
	// Cancel all watcher goroutines
	app.cancelFuncsMutex.Lock()
	for _, cancel := range app.watcherCancelFuncs {
		cancel()
	}
	app.cancelFuncsMutex.Unlock()
	app.watcherWG.Wait()
	if closer, ok := app.Messages.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil {
			logging.Error("failed to close message search projection", "error", err)
		}
	}

	// Perform additional cleanup for LSP clients
	app.clientsMutex.RLock()
	clients := make(map[string]*lsp.Client, len(app.LSPClients))
	maps.Copy(clients, app.LSPClients)
	app.clientsMutex.RUnlock()

	for name, client := range clients {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := client.Shutdown(shutdownCtx); err != nil {
			logging.Error("Failed to shutdown LSP client", "name", name, "error", err)
		}
		cancel()
	}
}

func (a *App) nonInteractiveSession(ctx context.Context, prompt string, resumeIDs []string) (session.Session, error) {
	const maxPromptLengthForTitle = 100
	titlePrefix := "Non-interactive: "
	var titleSuffix string

	if len(prompt) > maxPromptLengthForTitle {
		titleSuffix = prompt[:maxPromptLengthForTitle] + "..."
	} else {
		titleSuffix = prompt
	}
	title := titlePrefix + titleSuffix

	var sess session.Session
	var err error
	if len(resumeIDs) > 0 && resumeIDs[0] != "" {
		sess, err = a.Sessions.Get(ctx, resumeIDs[0])
	} else {
		sess, err = a.Sessions.Create(ctx, title)
	}
	return sess, err
}

func (a *App) addWorkflowReport(ctx context.Context, id string, report *format.Result) {
	if a.Workflows != nil {
		if task, err := a.Workflows.Get(ctx, id); err == nil {
			report.Summary = task.Summary
			for _, file := range task.FileChanges {
				report.FilesChanged = append(report.FilesChanged, file.Path)
			}
			report.Checks = latestChecks(task.Validation)
		}
	}
}

// Workspace is fixed at startup even when preferences are reloaded.
func (a *App) Workspace() string {
	if a.workspace != "" {
		return a.workspace
	}
	if cfg := config.Get(); cfg != nil {
		return cfg.WorkingDir
	}
	return ""
}

func (a *App) startRun(ctx context.Context, sessionID, prompt string) (<-chan agent.AgentEvent, error) {
	if control, ok := a.CoderAgent.(agent.AuditControl); ok && agent.IsAuditCommand(prompt) {
		return control.Audit(ctx, sessionID)
	}
	if skill, ok := strings.CutPrefix(strings.TrimSpace(prompt), "/skill "); ok {
		control, ok := a.CoderAgent.(agent.ExtensionControl)
		if !ok {
			return nil, errors.New("skills are not available")
		}
		name, args, _ := strings.Cut(strings.TrimSpace(skill), " ")
		done, _, err := control.InvokeSkill(ctx, sessionID, name, strings.TrimSpace(args))
		return done, err
	}
	return a.CoderAgent.Run(ctx, sessionID, prompt)
}

// The last usage event can still be buffered. Check the persisted cost too.
func (a *App) runOutcome(result agent.AgentEvent, sessionID string, report *format.Result, overBudget bool) error {
	var exit error
	switch {
	case overBudget || a.MaxCost > 0 && report.Cost > a.MaxCost:
		report.Outcome, report.Error = "cost_limit", fmt.Sprintf("cost limit of $%.2f reached; session %s kept", a.MaxCost, sessionID)
		exit = &ExitError{Code: 3, Err: errors.New(report.Error)}
	case errors.Is(result.Error, context.Canceled) || errors.Is(result.Error, agent.ErrRequestCancelled):
		logging.Info("Agent processing cancelled", "session_id", sessionID)
		report.Outcome, report.Error = "cancelled", "cancelled"
		exit = &ExitError{Code: 130, Err: errors.New("cancelled")}
	case result.Error != nil:
		report.Outcome, report.Error = "error", result.Error.Error()
		exit = fmt.Errorf("agent processing failed: %w", result.Error)
	case report.Outcome == "partial" || report.Outcome == "blocked":
		exit = &ExitError{Code: 2} // the reply printed; the task did not finish
	}
	return exit
}
