package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Exit status comes from the runner. Text can distinguish failing cases,
// but never turn a failed command into a pass or authorize an operation.
type checkOutcome struct {
	passed     bool
	build      bool
	syntax     bool
	incomplete bool
	failures   map[string]bool
}

type checkOutcomes map[string]checkOutcome

type checkReport struct {
	Checks []struct {
		Name     string
		Output   string
		IsError  bool `json:"is_error"`
		Metadata struct {
			ExitCode  *int  `json:"exit_code"`
			Truncated bool  `json:"truncated"`
			TimedOut  bool  `json:"timed_out"`
			Cancelled bool  `json:"cancelled"`
			Start     int64 `json:"start_time"`
			End       int64 `json:"end_time"`
		}
	}
}

var (
	ansiStyle = regexp.MustCompile("\x1b\\[[0-9;]*m")
	// A location by itself (e.g. a Vitest stack frame) isn't a diagnostic.
	// Require a message following the last colon, separated by whitespace.
	compilerDiagnostic = regexp.MustCompile(`^(.+\.(?:go|ts|tsx|js|jsx|java|c|cc|cpp|rs|py))(?::[0-9]+(?::[0-9]+)?|\([0-9]+,[0-9]+\)):\s+(.+)$`)
	failedTest         = regexp.MustCompile(`^(?:--- FAIL:\s+|FAIL\s+|FAILED\s+)(.+?)(?:\s+\([0-9.]+s\))?$`)
)

func outcome(output string, passed bool) checkOutcome {
	o := checkOutcome{passed: passed, failures: map[string]bool{}}
	if passed {
		return o
	}
	for line := range strings.SplitSeq(ansiStyle.ReplaceAllString(output, ""), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "[build failed]") {
			o.build = true
			continue
		}
		if strings.Contains(line, "Transform failed with") || strings.HasPrefix(line, "SyntaxError:") || strings.HasPrefix(line, "error TS") {
			o.build = true
			o.syntax = true
			continue
		}
		if m := compilerDiagnostic.FindStringSubmatch(line); m != nil {
			if strings.HasSuffix(m[1], "_test.go") && !strings.Contains(output, "[build failed]") {
				continue
			}
			o.build = true
			o.failures[m[1]+": "+m[2]] = true
			continue
		}
		if m := failedTest.FindStringSubmatch(line); m != nil && !strings.Contains(m[1], "\t") {
			o.failures[m[1]] = true
		}
	}
	return o
}

func readOutcomes(raw string, names []string) (checkOutcomes, error) {
	var report checkReport
	if json.Unmarshal([]byte(raw), &report) != nil || len(report.Checks) != len(names) {
		return nil, fmt.Errorf("incomplete check report")
	}
	got := checkOutcomes{}
	for _, item := range report.Checks {
		meta := item.Metadata
		_, duplicate := got[item.Name]
		if duplicate || !slices.Contains(names, item.Name) || meta.ExitCode == nil || *meta.ExitCode < 0 || meta.TimedOut || meta.Cancelled {
			return nil, fmt.Errorf("check report missing, interrupted or invalid")
		}
		out := outcome(item.Output, *meta.ExitCode == 0 && !item.IsError)
		out.incomplete = meta.Truncated
		got[item.Name] = out
	}
	return got, nil
}

func (previous checkOutcomes) regression(next checkOutcomes) string {
	for name, old := range previous {
		now, ok := next[name]
		switch {
		case !ok:
			return "missing check result"
		case now.passed:
			continue
		case old.passed:
			return "a previously passing check failed"
		case !old.syntax && now.syntax:
			return "a new syntax error occurred"
		case !old.build && now.build:
			return "a new build error occurred"
		case old.build && !now.build:
			continue // tests can now run
		}
		if len(old.failures) > 0 {
			for problem := range now.failures {
				if !old.failures[problem] {
					if now.build {
						return "a new compiler diagnostic appeared"
					}
					return "a previously unreported test failed"
				}
			}
		}
	}
	return ""
}
