package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/diff"
	"github.com/raulaguila/opcode/internal/lsp"
	"github.com/raulaguila/opcode/internal/permission"
)

type WriteParams struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

type WritePermissionsParams struct {
	FilePath string `json:"file_path"`
	Diff     string `json:"diff"`
}

type writeTool struct {
	lspClients  map[string]*lsp.Client
	permissions permission.Service
}

type WriteResponseMetadata struct {
	Diff      string `json:"diff"`
	Additions int    `json:"additions"`
	Removals  int    `json:"removals"`
}

const (
	WriteToolName    = "write"
	writeDescription = `File writing tool that creates or updates files in the filesystem, allowing you to save or modify text content.

WHEN TO USE THIS TOOL:
- Use when you need to create a new file
- Helpful for updating existing files with modified content
- Perfect for saving generated code, configurations, or text data

HOW TO USE:
- Provide the path to the file you want to write
- Include the content to be written to the file
- The tool will create any necessary parent directories

FEATURES:
- Can create new files or overwrite existing ones
- Creates parent directories automatically if they don't exist
- Checks if the file has been modified since last read for safety
- Avoids unnecessary writes when content hasn't changed

LIMITATIONS:
- You should read a file before writing to it to avoid conflicts
- Cannot append to files (rewrites the entire file)


TIPS:
- Use the View tool first to examine existing files before modifying them
- Use the ls tool to verify the correct location when creating new files
- Combine with Glob and Grep tools to find and modify multiple files
- Always include descriptive comments when making changes to existing code`
)

func NewWriteTool(lspClients map[string]*lsp.Client, permissions permission.Service) BaseTool {
	return &writeTool{
		lspClients:  lspClients,
		permissions: permissions,
	}
}

func (w *writeTool) Info() ToolInfo {
	return ToolInfo{
		Name:        WriteToolName,
		Description: writeDescription,
		Parameters: map[string]any{
			"file_path": map[string]any{
				"type":        "string",
				"description": "The path to the file to write",
			},
			"sequence_start": map[string]any{"type": "integer", "description": "Optional first integer for a {n} line"},
			"sequence_end":   map[string]any{"type": "integer", "description": "Optional last integer (inclusive, at most 10000 rows)"},
			"content": map[string]any{
				"type":        "string",
				"description": "The complete file content. With sequence_start and sequence_end, repeat the line containing {n} once per integer, inclusive.",
			},
		},
		Required: []string{"file_path", "content"},
	}
}

func (w *writeTool) Run(ctx context.Context, call ToolCall) (ToolResponse, error) {
	params, invalid := parseWriteParams(call.Input)
	if invalid != nil {
		return *invalid, nil
	}

	filePath := writeTargetPath(params.FilePath)

	fileInfo, err := statFile(ctx, filePath)
	if err == nil {
		if response := checkExistingWrite(ctx, filePath, params.Content, fileInfo); response != nil {
			return *response, nil
		}
	} else if !os.IsNotExist(err) {
		return ToolResponse{}, fmt.Errorf("error checking file: %w", err)
	}
	oldContent := ""
	if fileInfo != nil && !fileInfo.IsDir() {
		oldBytes, readErr := readFile(ctx, filePath)
		if readErr == nil {
			oldContent = string(oldBytes)
		}
	}

	sessionID, messageID := GetContextValues(ctx)
	if sessionID == "" || messageID == "" {
		return ToolResponse{}, fmt.Errorf("session_id and message_id are required")
	}

	diff, additions, removals := diff.GenerateDiff(
		oldContent,
		params.Content,
		filePath,
	)

	permissionPath := filepath.Dir(filePath)
	p := permission.RequestProjectEdit(ctx, w.permissions,
		permission.CreatePermissionRequest{
			SessionID:   sessionID,
			Path:        permissionPath,
			ToolName:    WriteToolName,
			Action:      "write",
			Description: fmt.Sprintf("Create file %s", filePath),
			Params: WritePermissionsParams{
				FilePath: filePath,
				Diff:     diff,
			},
		}, filePath,
	)
	if !p {
		return ToolResponse{}, permission.ErrorPermissionDenied
	}

	var expected *string
	if fileInfo != nil {
		expected = &oldContent
	}
	if err = atomicWriteFile(ctx, filePath, params.Content, expected); err != nil {
		return ToolResponse{}, err
	}

	recordFileRead(filePath)
	waitForLspDiagnostics(ctx, filePath, w.lspClients)

	result := fmt.Sprintf("File successfully written: %s", filePath)
	result = fmt.Sprintf("<result>\n%s\n</result>", result)
	result += getDiagnostics(filePath, w.lspClients)
	return WithResponseMetadata(NewTextResponse(result),
		WriteResponseMetadata{
			Diff:      diff,
			Additions: additions,
			Removals:  removals,
		},
	), nil
}

func checkExistingWrite(ctx context.Context, filePath, newContent string, fileInfo os.FileInfo) *ToolResponse {
	if fileInfo.IsDir() {
		response := NewTextErrorResponse(fmt.Sprintf("Path is a directory, not a file: %s", filePath))
		return &response
	}

	modTime := fileInfo.ModTime()
	lastRead := getLastReadTime(filePath)
	if modTime.After(lastRead) {
		response := NewTextErrorResponse(fmt.Sprintf("File %s has been modified since it was last read.\nLast modification: %s\nLast read: %s\n\nPlease read the file again before modifying it.",
			filePath, modTime.Format(time.RFC3339), lastRead.Format(time.RFC3339)))
		return &response
	}

	oldContent, readErr := readFile(ctx, filePath)
	if readErr == nil && string(oldContent) == newContent {
		response := NewTextErrorResponse(fmt.Sprintf("File %s already contains the exact content. No changes made.", filePath))
		return &response
	}
	return nil
}

func parseWriteParams(raw string) (WriteParams, *ToolResponse) {
	var params WriteParams
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		response := NewTextErrorResponse(fmt.Sprintf("error parsing parameters: %s", err))
		return params, &response
	}

	if params.FilePath == "" {
		response := NewTextErrorResponse("file_path is required")
		return params, &response
	}

	// Empty content creates an empty file; only an omitted field is an error.
	var fields map[string]json.RawMessage
	_ = json.Unmarshal([]byte(raw), &fields) // raw already parsed as an object above
	if _, present := fields["content"]; !present {
		response := NewTextErrorResponse("content is required")
		return params, &response
	}

	if fields["sequence_start"] != nil || fields["sequence_end"] != nil {
		content, err := numberedLines(params.Content, fields["sequence_start"], fields["sequence_end"])
		if err != nil {
			response := NewTextErrorResponse(err.Error())
			return params, &response
		}
		params.Content = content
	}
	return params, nil
}

// Expand only an explicitly requested row, before computing the diff and
// asking for permission. Ordinary writes can contain literal {n} markers.
func numberedLines(content string, first, last json.RawMessage) (string, error) {
	var start, end *int32
	if json.Unmarshal(first, &start) != nil || json.Unmarshal(last, &end) != nil || start == nil || end == nil {
		return "", fmt.Errorf("provide sequence_start and sequence_end as 32-bit integers")
	}
	count := int64(*end) - int64(*start) + 1
	if count < 1 || count > 10000 {
		return "", fmt.Errorf("sequence must have 1 to 10000 ascending rows")
	}
	const marker = "{n}"
	index := strings.Index(content, marker)
	if index < 0 {
		return "", fmt.Errorf("include {n} on the line to repeat")
	}
	from := strings.LastIndexByte(content[:index], '\n') + 1
	row, tail, newline := strings.Cut(content[from:], "\n")
	if strings.Contains(tail, marker) {
		return "", fmt.Errorf("only one line may contain {n}")
	}
	const limit = 1 << 20
	if len(content) > limit || int64(len(row))*count > limit {
		return "", fmt.Errorf("sequence exceeds 1 MiB")
	}
	var out strings.Builder
	out.WriteString(content[:from])
	for n := int64(*start); n <= int64(*end); n++ {
		out.WriteString(strings.ReplaceAll(row, marker, strconv.FormatInt(n, 10)))
		if newline || n < int64(*end) {
			out.WriteByte('\n')
		}
		if out.Len()+len(tail) > limit {
			return "", fmt.Errorf("sequence exceeds 1 MiB")
		}
	}
	out.WriteString(tail)
	if redact(out.String()) != out.String() {
		return "", fmt.Errorf("expanded content contains a configured credential")
	}
	return out.String(), nil
}

func writeTargetPath(path string) string {
	filePath := path
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(config.WorkingDirectory(), filePath)
	}

	return filePath
}
