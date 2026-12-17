package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/workflow"
)

const quotedIdentifier = "[`'\"]?([a-zA-Z_][a-zA-Z_0-9]*)[`'\"]?"

var (
	renameRequest     = regexp.MustCompile(`(?i)^\s*(?:rename|renomeie|renomear)\s+(?:(?:the|a|o)\s+)?(?:(?:function|função|funcao|method|método|symbol|símbolo|class|classe|variable|variável)\s+)?` + quotedIdentifier + `\s+(?:to|para)\s+` + quotedIdentifier + `(?:\s|[.?!]?$)`)
	definitionRequest = regexp.MustCompile(`(?i)\b(?:defined|declared|definition|declaration|definid[ao]s?|declarad[ao]s?|definição|declaração)\b`)
	numberedRequest   = regexp.MustCompile(`(?i)(?:^|\s)(-?\d{1,9})\s*(?:a|até|to|through|\.\.)\s*(-?\d{1,9})\b`)
)

// The plugin sends a one-line round contract between worker instructions
// and project notes. Use only the original objective for first-round hints.
// Later rounds carry more specific feedback and must not replay old work.
func taskObjective(content string) string {
	objective, _ := taskContext(content)
	return objective
}
func taskContext(content string) (string, string) {
	if os.Getenv("OPCODE_DELEGATED_WORKER") != "1" {
		return content, ""
	}
	for line := range strings.SplitSeq(content, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var contract struct {
			Request  struct{ Objective string }
			Round    int
			Feedback string
		}
		if json.Unmarshal([]byte(line), &contract) == nil {
			if contract.Round == 1 {
				return contract.Request.Objective, ""
			}
			if contract.Round > 1 && contract.Feedback != "" {
				data, _ := tools.MarshalRedacted(tools.Clip(contract.Feedback, 1000))
				return "", string(data)
			}
		}
		break
	}
	return "", ""
}

// Application hints are separate from user instructions. Only bounded
// integers from the request may enter the write example.
func taskGuidance(run *generationRun, content string) string {
	if run.mode == workflow.Ask && definitionRequest.MatchString(content) {
		return "For definition lookups give the path:line followed by the exact short declaration (including its literal value) from the source as evidence. Respect any explicit output restrictions and never expose credentials."
	}
	if run.mode != workflow.Execute || !run.selected["write"] || !requestedToolAvailable(run, "write") {
		return ""
	}
	text := strings.ToLower(content)
	if !hasToolHint(text, "por linha", "per line", "each line", "per row", "numbered lines", "linhas numeradas") {
		return ""
	}
	if bounds := numberedRequest.FindStringSubmatch(content); bounds != nil {
		start, _ := strconv.ParseInt(bounds[1], 10, 64)
		end, _ := strconv.ParseInt(bounds[2], 10, 64)
		if start > end || end-start >= 10000 {
			return ""
		}
		return fmt.Sprintf(`For literal numbered rows, write supports a compact template. When creating the requested file, call write with sequence_start=%d, sequence_end=%d and content containing one row with {n}. For example a list uses content "items = [\n    {n},\n]\n". Use the requested name and format. This writes every integer literally, one per line, without any shell command or loop in the file.`, start, end)
	}
	return ""
}

// Only pre-search explicitly project-wide renames. A file-scoped request
// must not cause an extra traversal of the whole project.
func renameSource(run *generationRun, question string) string {
	if run.mode != workflow.Execute || !run.selected["edit"] {
		return ""
	}
	text := strings.ToLower(question)
	if !hasToolHint(text, "todos os arquivos", "todo o projeto", "all files", "across the project", "project-wide") ||
		hasToolHint(text, "não ", "nao ", "sem ", "do not ", "without ", "don't ") {
		return ""
	}
	if match := renameRequest.FindStringSubmatch(question); match != nil && match[1] != match[2] {
		return match[1]
	}
	return ""
}
