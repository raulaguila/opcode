package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/permission"
)

type BashParams struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
	PTY     bool   `json:"pty,omitempty"`
	Network bool   `json:"network,omitempty"`
}

type BashPermissionsParams struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
	PTY     bool   `json:"pty,omitempty"`
	Network bool   `json:"network,omitempty"`
}

type BashResponseMetadata struct {
	ProcessID      string `json:"process_id,omitempty"`
	StartTime      int64  `json:"start_time"`
	EndTime        int64  `json:"end_time"`
	ExitCode       int    `json:"exit_code"`
	TimedOut       bool   `json:"timed_out"`
	Cancelled      bool   `json:"cancelled"`
	Truncated      bool   `json:"truncated"`
	NetworkEnabled bool   `json:"network_enabled"`
}
type bashTool struct {
	permissions permission.Service
	manager     *ProcessManager
	ownsManager bool
}

const (
	BashToolName = "bash"

	DefaultTimeout  = 1 * 60 * 1000  // 1 minutes in milliseconds
	MaxTimeout      = 10 * 60 * 1000 // 10 minutes in milliseconds
	MaxOutputLength = 30000
)

var bannedCommands = []string{
	"alias", "curl", "curlie", "wget", "axel", "aria2c",
	"nc", "telnet", "lynx", "w3m", "links", "httpie", "xh",
	"http-prompt", "chrome", "firefox", "safari",
}

func bashDescription() string {
	return `Execute an authorized command in an independent process rooted in the workspace. Shell state does not persist between calls. Commands use the user-global security policy: filtered environment, bounded output and, by default on Linux, a Bubblewrap sandbox with no network and credential paths masked. Failure to start the sandbox is an error. Every execution needs permission unless explicitly approved for the session.
Use grep/glob/view for file exploration, typed Git tools for inspection, run_checks for configured verification commands, and process_start/status/stop for background work. Run related shell setup and commands in one invocation. Results include exit_code, timed_out, cancelled and truncated metadata; nonzero exits and interruptions are errors. Timeout is in milliseconds (default 60000, maximum 600000).`
}

func NewBashTool(permission permission.Service, managers ...*ProcessManager) BaseTool {
	var manager *ProcessManager
	owned := len(managers) == 0 || managers[0] == nil
	if owned {
		manager = NewProcessManager()
	} else {
		manager = managers[0]
	}
	return &bashTool{
		permissions: permission,
		manager:     manager,
		ownsManager: owned,
	}
}

func (b *bashTool) Info() ToolInfo {
	return ToolInfo{
		Name:        BashToolName,
		Description: bashDescription(),
		Parameters: map[string]any{
			"network": commandNetworkParameter(),
			"pty":     map[string]any{"type": "boolean", "description": "Allocate a PTY for interactive commands. The user can enter input in the terminal panel. Use process_start for work that should return immediately."},
			"command": map[string]any{
				"type":        "string",
				"description": "The command to execute",
			},
			"timeout": map[string]any{
				"type":        "number",
				"description": "Optional timeout in milliseconds (max 600000)",
			},
		},
		Required: []string{"command"},
	}
}

func (b *bashTool) Run(ctx context.Context, call ToolCall) (ToolResponse, error) {
	var params BashParams
	if err := json.Unmarshal([]byte(call.Input), &params); err != nil {
		return NewTextErrorResponse("invalid parameters"), nil
	}

	if params.Timeout > MaxTimeout {
		params.Timeout = MaxTimeout
	} else if params.Timeout <= 0 {
		params.Timeout = DefaultTimeout
	}

	if strings.TrimSpace(params.Command) == "" {
		return NewTextErrorResponse("missing command"), nil
	}

	baseCmd := strings.Fields(params.Command)[0]
	for _, banned := range bannedCommands {
		if strings.EqualFold(baseCmd, banned) {
			return NewTextErrorResponse(fmt.Sprintf("command '%s' is not allowed", baseCmd)), nil
		}
	}

	sessionID, messageID := GetContextValues(ctx)
	if sessionID == "" || messageID == "" {
		return ToolResponse{}, fmt.Errorf("session ID and message ID are required for creating a new file")
	}
	request := permission.CreatePermissionRequest{
		SessionID:   sessionID,
		Path:        config.WorkingDirectory(),
		ToolName:    BashToolName,
		Action:      "execute",
		Description: fmt.Sprintf("Execute command: %s", params.Command),
		Params:      BashPermissionsParams(params),
	}
	if !permission.RequestAtLevel(ctx, b.permissions, request, permission.ApprovalSandboxed) {
		return ToolResponse{}, permission.ErrorPermissionDenied
	}
	if params.Network && !shell.NetworkEnabled(ctx) {
		network := permission.CreatePermissionRequest{
			SessionID: sessionID, Path: config.WorkingDirectory(), ToolName: BashToolName, Action: "network",
			Description: "Allow network for this command only (including access to local services): " + params.Command,
			Params:      BashPermissionsParams(params),
		}
		// A declared fetch needs no grant: the egress proxy already serves the
		// allowed registries, while a granted network would also reach localhost,
		// cloud metadata and any host an install script picks.
		if !packageFetchCommand(params.Command) || !packageFetchDeclared(ctx) {
			if !permission.RequestAtLevel(ctx, b.permissions, network, permission.ApprovalFull) {
				return ToolResponse{}, permission.ErrorPermissionDenied
			}
			ctx = shell.WithApprovedNetwork(ctx)
		}
	}
	if permission.FullAccess(b.permissions, sessionID) {
		ctx = shell.WithoutSandbox(ctx)
	}
	return b.executeApprovedCommand(ctx, sessionID, params)
}

type rawCommandOutputKey struct{}

// WithRawCommandOutput keeps a command's output whole for a caller that parses
// it line by line, where the digest would drop the lines that matter.
func WithRawCommandOutput(ctx context.Context) context.Context {
	return context.WithValue(ctx, rawCommandOutputKey{}, true)
}

func commandNetworkParameter() map[string]any {
	return map[string]any{"type": "boolean", "description": "Request network for this command only, e.g. dependency downloads. Requires separate approval when global command networking is disabled. Default false; never bypass a denial."}
}

func (b *bashTool) executeApprovedCommand(ctx context.Context, sessionID string, params BashParams) (ToolResponse, error) {
	startTime := time.Now()
	record, err := b.manager.startProcess(ctx, sessionID, ProcessParams{Command: params.Command, Timeout: params.Timeout, PTY: params.PTY}, false)
	if err != nil {
		if ctx.Err() != nil {
			return ToolResponse{}, fmt.Errorf("error executing command: %w", err)
		}
		return NewTextErrorResponse(err.Error()), nil // the model must read why
	}
	<-record.done
	stdout, stdoutDropped := record.stdout.Snapshot()
	stderr, stderrDropped := record.stderr.Snapshot()
	exitCode, interrupted := record.exit, record.timedOut || ctx.Err() != nil
	// The process buffers already dropped the middle of long output, so an
	// artifact can only hold what they retained.
	dropped := stdoutDropped || stderrDropped
	full := stdout + "\n" + stderr
	compacted := false
	if _, raw := ctx.Value(rawCommandOutputKey{}).(bool); !interrupted && !params.PTY && !raw {
		stdout, stderr, compacted = digestCommandOutput(params.Command, stdout, stderr)
	}
	truncated := dropped || len(stdout) > MaxOutputLength || len(stderr) > MaxOutputLength

	artifactNote := ""
	if compacted {
		artifactNote = fmt.Sprintf("\n[Output compacted from %d to %d bytes, keeping errors; exit code %d is the result]", len(full), len(stdout)+len(stderr), exitCode)
	}
	if compacted || len(full) > MaxOutputLength {
		if snapshot, snapshotErr := SnapshotOutput(ctx, "bash", full); snapshotErr == nil {
			label := "[Command output saved as artifact]"
			if dropped {
				label = "[Partial command output saved as artifact; the middle of the output was not retained]"
			}
			artifactNote += "\n" + label + "\n" + snapshot
		}
	}
	stdout = truncateOutput(stdout)
	stderr = truncateOutput(stderr)

	stdout = commandOutputText(stdout, stderr, exitCode, interrupted)
	stdout += dependencyNetworkHint(ctx, exitCode, stdout)

	metadata := BashResponseMetadata{
		ProcessID: record.id,
		StartTime: startTime.UnixMilli(),
		EndTime:   time.Now().UnixMilli(),
		ExitCode:  exitCode, TimedOut: interrupted && ctx.Err() == nil, Cancelled: ctx.Err() != nil, Truncated: truncated,
		NetworkEnabled: shell.NetworkEnabled(ctx),
	}
	if stdout == "" && artifactNote == "" {
		return WithResponseMetadata(NewTextResponse("no output"), metadata), nil
	}
	if artifactNote != "" {
		stdout = artifactNote + "\n" + stdout
	}
	response := NewTextResponse(stdout)
	response.IsError = exitCode != 0 || interrupted
	return WithResponseMetadata(response, metadata), nil
}

func dependencyNetworkHint(ctx context.Context, exitCode int, output string) string {
	if exitCode == 0 || ctx.Err() != nil || shell.NetworkEnabled(ctx) || !hasDependencyNetworkFailure(output) {
		return ""
	}
	return "\nNetwork is disabled for this command. If dependencies are missing, retry with network=true to request separate user approval. Project Go caches persist between calls. Do not repeat an unchanged offline download or disable the sandbox."
}

func hasDependencyNetworkFailure(output string) bool {
	for _, marker := range []string{"go: downloading", "proxy.golang.org", "dial tcp", "network is unreachable", "Temporary failure in name resolution", "ENETUNREACH", "EAI_AGAIN"} {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}

// Only the creator owns shutdown. App-provided managers also serve the PTY and
// checks and must survive rebuilding an idle provider agent.
func (b *bashTool) Close() error {
	if b.ownsManager {
		return b.manager.Close()
	}
	return nil
}
func (b *bashTool) CancelSession(session string) { b.manager.CancelSession(session) }

func truncateOutput(content string) string {
	if len(content) <= MaxOutputLength {
		return content
	}

	halfLength := MaxOutputLength / 2
	start := content[:halfLength]
	end := content[len(content)-halfLength:]

	truncatedLinesCount := countLines(content[halfLength : len(content)-halfLength])
	return fmt.Sprintf("%s\n\n... [%d lines truncated] ...\n\n%s", start, truncatedLinesCount, end)
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func commandOutputText(stdout, stderr string, exitCode int, interrupted bool) string {
	errorMessage := stderr
	if interrupted {
		if errorMessage != "" {
			errorMessage += "\n"
		}
		errorMessage += "Command was aborted before completion"
	} else if exitCode != 0 {
		if errorMessage != "" {
			errorMessage += "\n"
		}
		errorMessage += fmt.Sprintf("Exit code %d", exitCode)
	}

	hasBothOutputs := stdout != "" && stderr != ""

	if hasBothOutputs {
		stdout += "\n"
	}

	if errorMessage != "" {
		stdout += "\n" + errorMessage
	}

	return stdout
}
