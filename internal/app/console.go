package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/interaction"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/pubsub"
)

// console is the terminal a person runs a prompt from: each step as one line
// on out, and, when someone can answer on in, approvals and questions asked
// in plain text. Without in, requests are refused and questions are left to
// the agent, as in any unattended run.
type console struct {
	app     *App
	session string
	out     io.Writer
	in      *bufio.Reader // nil: nobody to ask
}

func (c *console) run(ctx context.Context) {
	if c.app.Messages != nil {
		go c.progress(ctx, c.app.Messages.Subscribe(ctx))
	}
	if c.in == nil {
		return
	}
	if c.app.Questions != nil {
		c.app.Questions.SetInteractive(true)
	}
	var requests <-chan pubsub.Event[permission.PermissionRequest]
	if c.app.Permissions != nil {
		requests = c.app.Permissions.Subscribe(ctx)
	}
	go func() {
		tick := time.NewTicker(300 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case event := <-requests:
				if event.Type == pubsub.CreatedEvent && event.Payload.SessionID == c.session {
					c.approve(event.Payload)
				}
			case <-tick.C:
				if c.app.Questions != nil {
					if q, ok := c.app.Questions.Pending(c.session); ok {
						c.answer(q)
					}
				}
			}
		}
	}()
}

// progress prints each tool call once its input is complete, and a failed
// result under it.
func (c *console) progress(ctx context.Context, events <-chan pubsub.Event[message.Message]) {
	shown := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			c.show(event.Payload, shown)
		}
	}
}

func (c *console) show(msg message.Message, shown map[string]bool) {
	if msg.SessionID != c.session {
		return
	}
	for _, call := range msg.ToolCalls() {
		if call.Finished && !shown[call.ID] {
			shown[call.ID] = true
			fmt.Fprintln(c.out, strings.TrimSpace("› "+call.Name+" "+brief(call.Input)))
		}
	}
	for _, result := range msg.ToolResults() {
		if result.IsError && !shown["result:"+result.ToolCallID] {
			shown["result:"+result.ToolCallID] = true
			fmt.Fprintln(c.out, "  ✗", firstLine(result.Content, 120))
		}
	}
}

func (c *console) approve(request permission.PermissionRequest) {
	what := strings.TrimSpace(request.ToolName + " " + firstLine(request.Description, 160))
	fmt.Fprintf(c.out, "? %s %s [s/N] ", config.Text("Permitir", "Allow"), what)
	switch strings.ToLower(c.line()) {
	case "s", "sim", "y", "yes":
		c.app.Permissions.Grant(request)
	default:
		c.app.Permissions.Deny(request)
	}
}

func (c *console) answer(q interaction.Question) {
	if len(q.Questions) == 0 {
		if err := c.app.Questions.Answer(c.session, q.ID, c.ask(q.Question, q.Choices)); err != nil {
			fmt.Fprintln(c.out, "  ✗", err)
		}
		return
	}
	var answers []interaction.AnswerItem
	for _, item := range q.Questions {
		answer := interaction.AnswerItem{QuestionID: item.ID}
		if text := c.ask(item.Question, item.Choices); slices.Contains(item.Choices, text) {
			answer.Choices = []string{text}
		} else {
			answer.Text = text
		}
		answers = append(answers, answer)
	}
	if err := c.app.Questions.AnswerBatch(c.session, q.ID, answers); err != nil {
		fmt.Fprintln(c.out, "  ✗", err)
	}
}

// ask shows a question and its numbered choices; a number picks one, any
// other text is the answer itself, and an empty line takes the first choice.
func (c *console) ask(question string, choices []string) string {
	fmt.Fprintln(c.out, "?", question)
	for i, choice := range choices {
		fmt.Fprintf(c.out, "  %d. %s\n", i+1, choice)
	}
	fmt.Fprint(c.out, "> ")
	text := c.line()
	if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(choices) {
		return choices[n-1]
	}
	if text == "" && len(choices) > 0 {
		return choices[0]
	}
	if text == "" {
		return config.Text("Sem resposta: decida você e registre a suposição.", "No answer: decide yourself and record the assumption.")
	}
	return text
}

func (c *console) line() string {
	text, _ := c.in.ReadString('\n')
	return strings.TrimSpace(text)
}

// brief is the part of a tool's input a person recognizes: the file, command
// or search.
func brief(input string) string {
	var fields map[string]any
	if json.Unmarshal([]byte(input), &fields) != nil {
		return ""
	}
	for _, key := range []string{"command", "file_path", "pattern", "query", "url", "path", "title"} {
		if value, ok := fields[key].(string); ok && value != "" {
			return firstLine(value, 100)
		}
	}
	return ""
}

func firstLine(text string, limit int) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	if runes := []rune(text); len(runes) > limit {
		text = string(runes[:limit]) + "…"
	}
	return text
}
