package provider

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
)

type ollamaClient struct {
	*httpProvider
	opts providerClientOptions
}

const ollamaFinalAnswer = "final_answer"

func newOllamaClient(opts providerClientOptions, endpoint string) *ollamaClient {
	c := &ollamaClient{opts: opts}
	transport := newAPITransport(strings.TrimSuffix(endpoint, "/v1"))
	if opts.apiKey != "" {
		transport.headers.Set("Authorization", "Bearer "+opts.apiKey)
	}
	c.httpProvider = &httpProvider{transport: transport, protocol: c}
	return c
}

func (o *ollamaClient) convertMessages(history []message.Message) ([]object, error) {
	result := []object{{"role": "system", "content": o.opts.systemMessage}}
	names := map[string]string{}
	for _, msg := range history {
		item := object{"role": msg.Role, "content": msg.Content().String()}
		switch msg.Role {
		case message.User:
			images := ollamaHistoryImages(msg)
			if len(images) > 0 {
				item["images"] = images
			}
		case message.Assistant:
			if thinking := msg.ReasoningContent().String(); thinking != "" {
				item["thinking"] = thinking
			}
			calls, err := ollamaHistoryCalls(msg, names)
			if err != nil {
				return nil, err
			}
			if len(calls) > 0 {
				item["tool_calls"] = calls
			}
		case message.Tool:
			result = append(result, ollamaHistoryResults(msg, names)...)
			continue
		}
		result = append(result, item)
	}
	return result, nil
}

func (o *ollamaClient) request(history []message.Message, definitions []tools.BaseTool, stream bool) (string, any, error) {
	messages, err := o.convertMessages(history)
	if err != nil {
		return "", nil, err
	}
	params := object{"model": o.opts.model.APIModel, "messages": messages, "stream": stream, "truncate": false,
		"options": object{"num_ctx": cmp.Or(o.opts.model.ContextWindow, 16384), "num_predict": cmp.Or(o.opts.maxTokens, 2048), "temperature": 0}}
	if o.opts.noThinking {
		params["think"] = false
	} else if o.opts.model.CanReason {
		params["think"] = true
	}
	var functions []object
	for _, tool := range definitions {
		info := tool.Info()
		if info.Name == ollamaFinalAnswer {
			return "", nil, fmt.Errorf("provider Ollama tool name final_answer is reserved for replies")
		}
		functions = append(functions, object{"type": "function", "function": object{"name": info.Name, "description": info.Description, "parameters": toolSchema(tool)}})
	}
	if len(functions) > 0 {
		// Some Ollama templates request a function for every trailing user
		// message. Give them a way to answer without inventing a shell action.
		final := object{
			"name": ollamaFinalAnswer, "description": "Reply to the user with your final answer after gathering needed facts or completing the requested work. This only sends your answer; it does not execute a command. Use this when no further tool operation is needed.",
			"parameters": object{"type": "object", "properties": object{"answer": object{"type": "string", "description": "The complete answer to the original user request in its language, including the requested facts and inspected path:line citations for code explanations."}}, "required": []string{"answer"}},
		}
		instruction := "\nWhen the required facts or work are complete, call final_answer with your answer text to finish the turn. A request to reply or acknowledge something uses final_answer, never bash echo/printf or another operation."
		functions = append(functions, object{"type": "function", "function": final})
		messages[0]["content"] = o.opts.systemMessage + instruction
		params["tools"] = functions
	}
	return "/api/chat", params, nil
}

type ollamaCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type ollamaResponse struct {
	Message struct {
		Content   string       `json:"content"`
		Thinking  string       `json:"thinking"`
		ToolCalls []ollamaCall `json:"tool_calls"`
	} `json:"message"`
	Done            bool            `json:"done"`
	DoneReason      string          `json:"done_reason"`
	PromptEvalCount int64           `json:"prompt_eval_count"`
	EvalCount       int64           `json:"eval_count"`
	EvalDuration    int64           `json:"eval_duration"`
	Error           json.RawMessage `json:"error"`
}

func ollamaResult(value ollamaResponse) (*ProviderResponse, error) {
	if len(value.Error) > 0 && string(value.Error) != "null" {
		return nil, ollamaFailure(value.Error)
	}
	if !value.Done {
		return nil, fmt.Errorf("provider Ollama response ended without done=true")
	}
	response := &ProviderResponse{Content: value.Message.Content, FinishReason: message.FinishReasonEndTurn, Usage: TokenUsage{InputTokens: value.PromptEvalCount, OutputTokens: value.EvalCount, OutputDurationNS: value.EvalDuration, DurationSource: "provider"}}
	if value.EvalDuration <= 0 {
		response.Usage.DurationSource = ""
		response.Usage.OutputDurationNS = 0
	}
	if value.DoneReason == "length" {
		response.FinishReason = message.FinishReasonMaxTokens
	} else if value.DoneReason != "" && value.DoneReason != "stop" {
		return nil, fmt.Errorf("provider Ollama returned an unexpected completion reason")
	}
	finalAnswer, err := appendOllamaCalls(response, value.Message.ToolCalls)
	if err != nil {
		return nil, err
	}
	if len(response.ToolCalls) > 0 {
		response.FinishReason = message.FinishReasonToolUse
	} else {
		response.Content = mergeOllamaFinalContent(ollamaWithoutTextFinal(response.Content), finalAnswer)
	}
	return response, nil
}

func mergeOllamaFinalContent(content, final string) string {
	if final == "" || strings.TrimSpace(content) == strings.TrimSpace(final) {
		return content
	}
	if strings.HasPrefix(final, content) {
		return final
	}
	if strings.Contains(content, strings.TrimSpace(final)) {
		return content
	}
	if strings.TrimSpace(content[len(content)-1:]) != "" {
		content += "\n\n"
	}
	return content + final
}

// Some models write the final_answer call as text instead of making it.
var (
	ollamaDelimitedFinal = regexp.MustCompile(`(?ms)^[ \t]*final_answer\{answer:\s*<\|"\|>(.*?)<\|"\|>\}<tool_call\|>\s*\z`)
	ollamaTextFinalStart = regexp.MustCompile(`(?m)^[ \t]*final_answer[ \t]*[({]`)
	ollamaTextFinal      = regexp.MustCompile(`(?ms)^[ \t]*final_answer[ \t]*[({][ \t]*(?:answer[ \t]*[:=][ \t]*)?(".*")[ \t]*[)}][ \t]*\z`)
)

func ollamaWithoutTextFinal(content string) string {
	// Some templates delimit raw text with special tokens instead of JSON quotes.
	if match := ollamaDelimitedFinal.FindStringSubmatchIndex(content); match != nil {
		before := strings.TrimRight(content[:match[0]], " \t\r\n")
		return mergeOllamaFinalContent(before, content[match[2]:match[3]])
	}
	match := ollamaTextFinal.FindStringSubmatchIndex(content)
	if match == nil {
		return content
	}
	before := strings.TrimRight(content[:match[0]], " \t\r\n")
	var answer string
	if json.Unmarshal([]byte(content[match[2]:match[3]]), &answer) != nil {
		if before == "" {
			return content
		}
		return before
	}
	return mergeOllamaFinalContent(before, answer)
}

func (o *ollamaClient) decodeResponse(raw json.RawMessage) (*ProviderResponse, error) {
	var value ollamaResponse
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return ollamaResult(value)
}

func (o *ollamaClient) readStream(ctx context.Context, reader io.Reader, events chan<- ProviderEvent) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), maxProviderBytes)
	s := ollamaStreamState{ctx: ctx, events: events}
	for scanner.Scan() {
		done, err := s.line(scanner.Bytes())
		if err != nil || done {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return fmt.Errorf("provider Ollama stream ended without done=true")
}

// Retain a safe classification without exposing the provider's raw error body.
func ollamaFailure(raw json.RawMessage) error {
	text := strings.ToLower(string(raw))
	for _, term := range []string{"out of memory", "requires more system memory", "unable to allocate"} {
		if strings.Contains(text, term) {
			return fmt.Errorf("provider Ollama out of memory; reduce context or select a smaller model")
		}
	}
	for _, term := range []string{"context length", "context window", "too many tokens"} {
		if strings.Contains(text, term) {
			return fmt.Errorf("provider Ollama context window exceeded")
		}
	}
	return fmt.Errorf("provider Ollama returned an error")
}

func appendOllamaCalls(response *ProviderResponse, calls []ollamaCall) (string, error) {
	finalAnswer := ""
	for _, call := range calls {
		if err := validateOllamaCall(call, response.FinishReason); err != nil {
			return "", err
		}
		if call.Function.Name == ollamaFinalAnswer {
			answer, err := ollamaFinalText(call, finalAnswer)
			if err != nil {
				return "", err
			}
			finalAnswer = answer
			continue
		}
		response.ToolCalls = append(response.ToolCalls, message.ToolCall{ID: cmp.Or(call.ID, uuid.NewString()), Name: call.Function.Name, Input: string(call.Function.Arguments), Type: "function", Finished: true})
	}
	return finalAnswer, nil
}
func validateOllamaCall(call ollamaCall, finish message.FinishReason) error {
	if finish == message.FinishReasonMaxTokens {
		return fmt.Errorf("%w: incomplete Ollama tool call; increase the output token budget before retrying", ErrOutputLimit)
	}
	if call.Function.Name != "" && functionArgumentsValid(call.Function.Arguments) {
		return nil
	}
	if call.Function.Name == ollamaFinalAnswer {
		return fmt.Errorf("%w: incomplete Ollama reply arguments", ErrInvalidFinalAnswer)
	}
	return fmt.Errorf("provider Ollama returned an incomplete tool call")
}
func ollamaFinalText(call ollamaCall, previous string) (string, error) {
	var args struct {
		Answer    string `json:"answer"`
		Citations string `json:"citations_text"`
	}
	if previous != "" || json.Unmarshal(call.Function.Arguments, &args) != nil {
		return "", fmt.Errorf("%w: invalid Ollama final answer", ErrInvalidFinalAnswer)
	}
	if strings.TrimSpace(args.Answer) == "" {
		return "", fmt.Errorf("%w: invalid Ollama final answer", ErrInvalidFinalAnswer)
	}
	if len(args.Citations) > 2048 {
		return "", fmt.Errorf("%w: Ollama final answer citations exceed limit", ErrInvalidFinalAnswer)
	}
	return appendOllamaCitations(args.Answer, args.Citations), nil
}

// Only exact displayed duplicates are redundant. Avoid breaking a trailing Markdown code fence.
func appendOllamaCitations(answer, citations string) string {
	for citation := range strings.SplitSeq(citations, "\n") {
		citation = strings.TrimSpace(citation)
		if citation == "" || strings.Contains(answer, "("+citation+")") || strings.Contains(answer, "`"+citation+"`") {
			continue
		}
		separator := " "
		trimmed := strings.TrimSpace(answer)
		if strings.HasSuffix(trimmed, "```") || strings.HasSuffix(trimmed, "~~~") {
			separator = "\n\n"
		}
		answer += separator + "(" + citation + ")"
	}
	return answer
}

type ollamaStreamState struct {
	ctx     context.Context
	events  chan<- ProviderEvent
	content strings.Builder
	sent    int // bytes of content already published
	calls   []ollamaCall
	total   int
}

// unsent is the content safe to show now: from a line that may be a written
// final_answer on, text waits for the end of the reply.
func (s *ollamaStreamState) unsent() string {
	text := s.content.String()
	end := len(text)
	start := strings.LastIndexByte(text[:s.sent], '\n') + 1
	line := strings.LastIndexByte(text, '\n') + 1
	if found := ollamaTextFinalStart.FindStringIndex(text[start:]); found != nil {
		end = max(start+found[0], s.sent)
	} else if rest := strings.TrimLeft(text[line:], " \t"); rest != "" && strings.HasPrefix(ollamaFinalAnswer, rest) {
		end = max(line, s.sent)
	}
	unsent := text[s.sent:end]
	s.sent = end
	return unsent
}

func (s *ollamaStreamState) line(raw []byte) (bool, error) {
	if err := s.ctx.Err(); err != nil {
		return false, err
	}
	s.total += len(raw)
	if s.total > maxProviderBytes {
		return false, fmt.Errorf("provider Ollama stream exceeds maximum size")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return false, nil
	}
	var value ollamaResponse
	if json.Unmarshal(raw, &value) != nil {
		return false, fmt.Errorf("invalid Ollama stream JSON")
	}
	if len(value.Error) > 0 && string(value.Error) != "null" {
		return false, ollamaFailure(value.Error)
	}
	s.content.WriteString(value.Message.Content)
	s.calls = append(s.calls, value.Message.ToolCalls...)
	if err := s.publishDeltas(value); err != nil {
		return false, err
	}
	if value.Done {
		return true, s.complete(value)
	}
	return false, nil
}
func (s *ollamaStreamState) publishDeltas(value ollamaResponse) error {
	for _, event := range []ProviderEvent{{Type: EventContentDelta, Content: s.unsent()}, {Type: EventThinkingDelta, Content: value.Message.Thinking, Thinking: value.Message.Thinking}} {
		if event.Content != "" && !publishEvent(s.ctx, s.events, event) {
			return s.ctx.Err()
		}
	}
	return nil
}
func (s *ollamaStreamState) complete(value ollamaResponse) error {
	value.Message.Content = s.content.String()
	value.Message.ToolCalls = s.calls
	response, err := ollamaResult(value)
	if err != nil {
		return err
	}
	if answer, ok := strings.CutPrefix(response.Content, value.Message.Content[:s.sent]); ok && answer != "" {
		if !publishEvent(s.ctx, s.events, ProviderEvent{Type: EventContentDelta, Content: answer}) {
			return s.ctx.Err()
		}
	}
	if !publishEvent(s.ctx, s.events, ProviderEvent{Type: EventComplete, Response: response}) {
		return s.ctx.Err()
	}
	return nil
}

func ollamaHistoryCalls(msg message.Message, names map[string]string) ([]object, error) {
	var calls []object
	for _, call := range msg.ToolCalls() {
		if !functionArgumentsValid(json.RawMessage(call.Input)) {
			return nil, fmt.Errorf("invalid Ollama tool arguments in history")
		}
		names[call.ID] = call.Name
		calls = append(calls, object{"id": call.ID, "type": "function", "function": object{"name": call.Name, "arguments": json.RawMessage(call.Input)}})
	}
	return calls, nil
}

func ollamaHistoryImages(msg message.Message) [][]byte {
	var images [][]byte
	for _, image := range msg.BinaryContent() {
		images = append(images, base64ImageBytes(image.Data))
	}
	return images
}
func ollamaHistoryResults(msg message.Message, names map[string]string) []object {
	var result []object
	for _, value := range msg.ToolResults() {
		result = append(result, object{"role": "tool", "tool_call_id": value.ToolCallID, "tool_name": cmp.Or(value.Name, names[value.ToolCallID]), "content": value.Content})
	}
	return result
}
