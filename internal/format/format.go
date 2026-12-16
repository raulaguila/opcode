package format

import (
	"encoding/json"
	"fmt"
	"strings"
)

// OutputFormat represents the output format type for non-interactive mode
type OutputFormat string

const (
	// Text format outputs the AI response as plain text.
	Text OutputFormat = "text"

	// JSON format outputs the AI response wrapped in a JSON object.
	JSON OutputFormat = "json"
)

// String returns the string representation of the OutputFormat
func (f OutputFormat) String() string {
	return string(f)
}

// SupportedFormats is a list of all supported output formats as strings
var SupportedFormats = []string{
	string(Text),
	string(JSON),
}

// Parse converts a string to an OutputFormat
func Parse(s string) (OutputFormat, error) {
	s = strings.ToLower(strings.TrimSpace(s))

	switch s {
	case string(Text):
		return Text, nil
	case string(JSON):
		return JSON, nil
	default:
		return "", fmt.Errorf("invalid format: %s", s)
	}
}

// IsValid checks if the provided format string is supported
func IsValid(s string) bool {
	_, err := Parse(s)
	return err == nil
}

// GetHelpText returns a formatted string describing all supported formats
func GetHelpText() string {
	return fmt.Sprintf(`Supported output formats:
- %s: Plain text output (default)
- %s: Output wrapped in a JSON object`,
		Text, JSON)
}

// Check is a validation's latest result, as automation reads it.
type Check struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

// ResultVersion changes only when a field changes meaning or goes away;
// new fields keep it.
const ResultVersion = 1

// Result is what a non-interactive run reports: the reply and, for
// automation, how the task ended and what it changed and verified. With
// --output-format json it is printed for every outcome, errors included.
type Result struct {
	Model        string   `json:"model,omitempty"`
	InputTokens  int64    `json:"input_tokens,omitempty"`
	OutputTokens int64    `json:"output_tokens,omitempty"`
	Requests     int      `json:"provider_requests,omitempty"`
	CPU          int64    `json:"worker_cpu_ms,omitempty"`
	PeakRSS      int64    `json:"worker_peak_rss_kib,omitempty"`
	Version      int      `json:"version"`
	Response     string   `json:"response"`
	Outcome      string   `json:"outcome"`           // completed, planned, partial, blocked, cost_limit, cancelled, error
	Error        string   `json:"error,omitempty"`   // why the run ended early, for the last three outcomes
	Summary      string   `json:"summary,omitempty"` // the task's own closing summary
	SessionID    string   `json:"session_id"`
	FilesChanged []string `json:"files_changed"`
	Checks       []Check  `json:"checks"`
	Resumes      int      `json:"resumes"`     // automatic resumes after the agent's own stops
	Compactions  int      `json:"compactions"` // automatic summaries of a full context
	Cost         float64  `json:"cost"`        // dollars the session has spent
	DurationMS   int64    `json:"duration_ms"`
}

// FormatOutput is the reply alone as text, or the whole result as JSON.
func FormatOutput(result Result, formatStr string) string {
	if format, _ := Parse(formatStr); format != JSON {
		return result.Response
	}
	if result.FilesChanged == nil {
		result.FilesChanged = []string{}
	}
	if result.Checks == nil {
		result.Checks = []Check{}
	}
	result.Version = ResultVersion
	raw, _ := json.MarshalIndent(result, "", "  ") // strings and slices always encode
	return string(raw)
}
