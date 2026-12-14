package agent

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/pubsub"
)

// What the conversation shows of the report; the file holds all of it.
const (
	auditChatGroups    = 20
	auditChatLocations = 5
)

var auditWords = regexp.MustCompile("[`'\"]|\\d+")

func (r *auditRun) progress(ctx context.Context, text string) {
	r.reply.Parts = []message.ContentPart{message.TextContent{Text: text}}
	_ = r.agent.messages.Update(context.WithoutCancel(ctx), *r.reply)
}

func (r *auditRun) finish(ctx context.Context, events chan AgentEvent) {
	a, session := r.agent, r.session
	a.activeRequests.Delete(session + "-summarize")
	r.report.drop(auditDismissed(filepath.Join(auditDirectory(), "ignored.txt")))
	layout := r.report.prepare()
	if err := r.cache.save(ctx.Err() == nil && len(r.report.missed) == 0); err != nil {
		logging.Warn("audit cache not saved", "error", err)
	}
	path := filepath.Join(auditDirectory(), "report.md")
	if err := writeAuditFile(path, []byte(layout.render(false, ""))); err != nil {
		logging.Warn("audit report not saved", "error", err)
		path = ""
	}
	if data, err := json.MarshalIndent(r.report.findings, "", "  "); err == nil {
		_ = writeAuditFile(filepath.Join(auditDirectory(), "findings.json"), data)
	}
	if data, err := json.MarshalIndent(r.report.refused, "", "  "); err == nil {
		_ = writeAuditFile(filepath.Join(auditDirectory(), "refused.json"), data)
	}
	r.progress(ctx, layout.render(true, path))
	r.reply.AddFinish(message.FinishReasonEndTurn)
	result := AgentEvent{Type: AgentEventTypeResponse, Message: *r.reply, SessionID: session, Done: true, Outcome: "completed"}
	if err := a.messages.Update(context.WithoutCancel(ctx), *r.reply); err != nil {
		result.Type, result.Error = AgentEventTypeError, err
	}
	if len(r.report.missed) > 0 || r.report.unreviewed > 0 {
		result.Outcome = "partial"
	}
	if ctx.Err() != nil {
		result.Error = ErrRequestCancelled
	}
	a.Publish(pubsub.CreatedEvent, result)
	events <- result
}

// auditDismissed reads the findings someone dismissed, one "path: code" a line,
// the way the report prints them, so a dismissed finding survives moved lines.
func auditDismissed(path string) map[string]bool {
	ignored := map[string]bool{}
	file, err := os.Open(path)
	if err != nil {
		return ignored
	}
	defer file.Close()
	for lines := bufio.NewScanner(file); lines.Scan(); {
		ignored[strings.TrimSpace(lines.Text())] = true
	}
	return ignored
}

func (f auditFinding) key() string {
	return f.Path + ": " + strings.Join(strings.Fields(f.Code), " ")
}

func (r *auditReport) drop(ignored map[string]bool) {
	r.findings = slices.DeleteFunc(r.findings, func(finding auditFinding) bool {
		if ignored[finding.key()] {
			r.ignored++
			return true
		}
		return false
	})
}

// rank sorts by severity and leaves one finding per line,
// an analyzer's when there is one.
func (r *auditReport) rank() {
	type location struct {
		path string
		line int
	}
	positions := make(map[location]int, len(r.findings))
	unique := r.findings[:0]
	for _, f := range r.findings {
		key := location{f.Path, f.Line}
		if i, ok := positions[key]; ok {
			if preferFinding(f, unique[i]) {
				unique[i] = f
			}
			continue
		}
		positions[key] = len(unique)
		unique = append(unique, f)
	}
	clear(r.findings[len(unique):])
	r.findings = unique
	r.sortFindings()
}

var auditSeverities = []string{"high", "medium", "low"}

func preferFinding(a, b auditFinding) bool {
	if (a.Source == "") != (b.Source == "") {
		return a.Source != ""
	}
	if a.Severity != b.Severity {
		return slices.Index(auditSeverities, a.Severity) < slices.Index(auditSeverities, b.Severity)
	}
	return a.Source > b.Source
}

func (r *auditReport) sortFindings() {
	slices.SortStableFunc(r.findings, func(a, b auditFinding) int {
		return cmp.Or(cmp.Compare(slices.Index(auditSeverities, a.Severity), slices.Index(auditSeverities, b.Severity)), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
	})
}

type auditGroup struct {
	findings []*auditFinding
}

// groups joins what repeats: forty ignored errors are one thing to decide.
func (r *auditReport) groups(severity string) []auditGroup {
	var groups []auditGroup
	indices := make(map[string]int)
	for i := range r.findings {
		finding := &r.findings[i]
		if finding.Severity != severity {
			continue
		}
		label := strings.ToLower(auditWords.ReplaceAllString(finding.Problem, ""))
		if linter := auditLinter.FindStringSubmatch(finding.Problem); linter != nil {
			label = linter[1]
		}
		index, ok := indices[label]
		if !ok {
			groups = append(groups, auditGroup{})
			index = len(groups) - 1
			indices[label] = index
		}
		groups[index].findings = append(groups[index].findings, finding)
	}
	// What review kept comes first: the conversation cuts the tail of the list.
	slices.SortStableFunc(groups, func(a, b auditGroup) int {
		if (a.findings[0].State == auditReviewed) != (b.findings[0].State == auditReviewed) {
			if a.findings[0].State == auditReviewed {
				return -1
			}
			return 1
		}
		return cmp.Compare(len(b.findings), len(a.findings))
	})
	return groups
}

func (f auditFinding) mark() string {
	mark := ""
	if f.State == auditUnreviewed {
		mark = config.Text("sem revisão · ", "unreviewed · ")
	}
	if f.State == auditReviewed {
		mark = config.Text("revisado · ", "reviewed · ")
	}
	if f.Source != "" {
		mark += f.Source + " · "
	}
	return mark
}

type auditLayout struct {
	*auditReport
	readCount  int
	bySeverity map[string][]auditGroup
}

func (r *auditReport) prepare() auditLayout {
	// review already deduplicated the findings and may have changed severities.
	r.sortFindings()
	slices.Sort(r.missed)
	r.missed = slices.Compact(r.missed)
	slices.Sort(r.read)
	r.read = slices.DeleteFunc(slices.Compact(r.read), func(path string) bool { _, found := slices.BinarySearch(r.missed, path); return found })
	layout := auditLayout{r, len(r.read), make(map[string][]auditGroup)}
	for _, severity := range auditSeverities {
		layout.bySeverity[severity] = r.groups(severity)
	}
	return layout
}

func (r auditLayout) render(brief bool, file string) string {
	var text strings.Builder
	fmt.Fprintf(&text, config.Text("## Auditoria\n\n%d partes, %d arquivos lidos, %d achados, %d descartados sem evidência, %d reprovados na revisão, em %s.\n",
		"## Audit\n\n%d parts, %d files read, %d findings, %d dropped without evidence, %d refuted in review, in %s.\n"),
		r.parts, r.readCount, len(r.findings), r.rejected, r.refuted, time.Since(r.started).Round(time.Second))
	if r.cached > 0 {
		fmt.Fprintf(&text, config.Text("%d respostas vieram do cache.\n", "%d replies came from the cache.\n"), r.cached)
	}
	if r.ignored > 0 {
		fmt.Fprintf(&text, config.Text("%d achados dispensados.\n", "%d findings dismissed.\n"), r.ignored)
	}
	if r.noSandbox {
		text.WriteString(config.Text("Sandbox indisponível: verificações, e analisadores não rodaram; /sandbox mostra a causa.\n", "Sandbox unavailable: checks, analyzers and proofs did not run; /sandbox shows the cause.\n"))
	}
	if len(r.tools) > 0 {
		fmt.Fprintf(&text, config.Text("Analisadores: %s.\n", "Analyzers: %s.\n"), strings.Join(r.tools, ", "))
	}
	if file != "" {
		fmt.Fprintf(&text, config.Text("Relatório completo: `%s`\n", "Full report: `%s`\n"), file)
	}
	if r.checks != "" {
		fmt.Fprintf(&text, "\n### %s\n\n%s\n", config.Text("Verificações", "Checks"), strings.TrimSpace(r.checks))
	}
	hidden := r.writeFindings(&text, brief)
	if len(r.findings) == 0 {
		text.WriteString(config.Text("\nNenhum achado com evidência.\n", "\nNo finding with evidence.\n"))
	}
	if hidden > 0 {
		fmt.Fprintf(&text, config.Text("\n%d achados de média e baixa severidade só no relatório completo.\n", "\n%d medium and low findings only in the full report.\n"), hidden)
	}
	fmt.Fprintf(&text, "\n### %s\n\n%s\n", config.Text("Não coberto", "Not covered"), config.Text("Testes e código gerado não entram nas partes. Só achados de severidade alta passam pela revisão.", "Tests and generated code are left out of the parts. Only high findings go through review."))
	if r.unread > 0 {
		fmt.Fprintf(&text, config.Text("%d arquivos ficaram de fora por isso.\n", "%d files stayed out for that.\n"), r.unread)
	}
	if r.unreviewed > 0 {
		fmt.Fprintf(&text, config.Text("%d achados de severidade alta ficaram sem revisão.\n", "%d high findings stayed unreviewed.\n"), r.unreviewed)
	}
	if len(r.missed) > 0 {
		fmt.Fprintf(&text, config.Text("Sem resposta do modelo: %s\n", "No answer from the model: %s\n"), strings.Join(r.missed, ", "))
	}
	if !brief {
		text.WriteString(config.Text("\nPara dispensar um achado, copie a linha abaixo dele para `ignored.txt`, nesta pasta.\n", "\nTo dismiss a finding, copy its key below to `ignored.txt`, in this folder.\n"))
		for _, finding := range r.findings {
			fmt.Fprintf(&text, "    %s\n", finding.key())
		}
	}
	return text.String()
}

func (r auditLayout) writeFindings(text *strings.Builder, brief bool) int {
	headings := map[string]string{"high": config.Text("Alta", "High"), "medium": config.Text("Média", "Medium"), "low": config.Text("Baixa", "Low")}
	number, hidden := 0, 0
	for _, severity := range auditSeverities {
		groups := r.bySeverity[severity]
		if len(groups) > 0 {
			fmt.Fprintf(text, "\n### %s\n\n", headings[severity])
		}
		for g, group := range groups {
			if brief && severity != "high" && g >= auditChatGroups {
				hidden += len(group.findings)
				continue
			}
			number++
			if len(group.findings) == 1 {
				finding := group.findings[0]
				fmt.Fprintf(text, "%d. %s`%s:%d`: %s\n   `%s`\n", number, finding.mark(), finding.Path, finding.Line, finding.Problem, finding.Code)
				continue
			}
			fmt.Fprintf(text, "%d. %s (×%d)\n", number, group.findings[0].Problem, len(group.findings))
			for i, finding := range group.findings {
				if brief && i == auditChatLocations {
					fmt.Fprintf(text, config.Text("   mais %d\n", "   %d more\n"), len(group.findings)-i)
					break
				}
				fmt.Fprintf(text, "   - %s`%s:%d`\n", finding.mark(), finding.Path, finding.Line)
			}
		}
	}
	return hidden
}
