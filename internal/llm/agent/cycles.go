package agent

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"math/bits"
	"slices"

	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
)

// Count batches, not calls. A batch containing a new observation is useful
// even if another call in it overlaps an earlier read. Keep only a bounded
// window of evidence; never keep raw tool output here.
type cycleWatch struct {
	reads   []tools.SourceReadReceipt
	results [][32]byte
	window  uint8
	warned  bool
}

// Test coverage against the union of previously visible ranges for this
// exact version of a file. A new line or a new hash is new evidence.
func (w *cycleWatch) covered(r tools.SourceReadReceipt) bool {
	start := r.StartLine
	for {
		end := start - 1
		for _, prev := range w.reads {
			if prev.Path == r.Path && prev.Hash == r.Hash && prev.StartLine <= start {
				end = max(end, prev.EndLine)
			}
		}
		if end >= r.EndLine {
			return true
		}
		if end < start {
			break
		}
		start = end + 1
	}
	if len(w.reads) == 64 {
		w.reads = w.reads[1:]
	}
	w.reads = append(w.reads, r)
	return false
}

func (w *cycleWatch) repeated(call message.ToolCall, result message.ToolResult) bool {
	if !result.IsError {
		if r, ok := tools.VisibleSourceReadReceipt(call.Name, result.Content, result.Metadata); ok {
			return w.covered(r)
		}
	}
	value := result.Content
	switch call.Name {
	case "run_checks":
		// Timestamps and elapsed time vary even for the very same failure.
		var report checkReport
		if json.Unmarshal([]byte(value), &report) == nil && len(report.Checks) > 0 {
			checks := checkOutcomes{}
			for _, c := range report.Checks {
				checks[c.Name] = outcome(c.Output, !c.IsError && c.Metadata.ExitCode != nil && *c.Metadata.ExitCode == 0)
			}
			names, _ := json.Marshal(slices.Sorted(maps.Keys(checks)))
			value = string(names) + checkEvidence(checks)
		}
	case tools.EditToolName, tools.WriteToolName, tools.PatchToolName:
		// Accepted new workspace digests are handled by the caller. A
		// different replacement that gets rolled back is not progress.
		if !result.IsError {
			return true
		}
		var meta struct{ Code string }
		if json.Unmarshal([]byte(result.Metadata), &meta) == nil && meta.Code != "" {
			var path tools.ViewParams
			_ = json.Unmarshal([]byte(call.Input), &path)
			value = meta.Code + "\x00" + path.FilePath
		}
	}
	key := sha256.Sum256([]byte(call.Name + "\x00" + value))
	for _, prev := range w.results {
		if key == prev {
			return true
		}
	}
	if len(w.results) == 64 {
		w.results = w.results[1:]
	}
	w.results = append(w.results, key)
	return false
}

// Two recurrent batches in six warrant a correction. Four warrant a
// different context. Alternating tools and changing call IDs do not help.
func (w *cycleWatch) observe(calls []message.ToolCall, results []message.ToolResult) (warn, stalled bool) {
	if len(calls) == 0 || len(calls) != len(results) {
		return false, false
	}
	repeated := true
	for i, c := range calls {
		if c.ID != results[i].ToolCallID || !w.repeated(c, results[i]) {
			repeated = false
		}
	}
	w.window = (w.window << 1) & 0x3f
	if repeated {
		w.window++
	}
	count := bits.OnesCount8(w.window)
	if count < 2 {
		w.warned = false
	}
	warn = repeated && count >= 2 && !w.warned
	w.warned = w.warned || warn
	return warn, repeated && count >= 4
}
