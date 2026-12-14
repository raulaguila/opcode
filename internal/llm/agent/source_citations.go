package agent

import (
	"fmt"
	"strings"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
)

// SourceCitation is a reference written in a response, not proof of a source read.
type SourceCitation struct {
	Path               string
	StartLine, EndLine int
}

// SourceCitations shares native citation recognition with consumers such as the
// source browser. Provenance, line coverage and freshness still need validation.
func SourceCitations(answer string) []SourceCitation {
	refs := sourceReferences(answer)
	out := make([]SourceCitation, len(refs))
	for i, ref := range refs {
		out[i] = SourceCitation{Path: ref.path, StartLine: ref.first, EndLine: ref.last}
	}
	return out
}

// ReadSources collects successful reads in call order, once per file.
// The caller has already decoded the path for the tool step.
type ReadSources struct {
	Paths []string
	seen  map[string]bool
}

func (r *ReadSources) Add(tool, path string) {
	if path == "" || (tool != tools.ViewToolName && tool != "read_lines" && tool != "read_symbol") {
		return
	}
	if config.Get() != nil {
		path = citationDisplayPath(path)
	}
	if r.seen == nil {
		r.seen = make(map[string]bool)
	}
	if !r.seen[path] {
		r.seen[path] = true
		r.Paths = append(r.Paths, path)
	}
}

// SourcesLabel names up to three sources, "main.go, cmd/root.go +2".
func SourcesLabel(paths []string) string {
	label := strings.Join(paths[:min(3, len(paths))], ", ")
	if len(paths) > 3 {
		label += fmt.Sprintf(" +%d", len(paths)-3)
	}
	return label
}
