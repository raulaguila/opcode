package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/diff"
	"github.com/raulaguila/opcode/internal/lsp"
	"github.com/raulaguila/opcode/internal/permission"
)

type EditParams struct {
	FilePath  string `json:"file_path"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

type EditPermissionsParams struct {
	FilePath string `json:"file_path"`
	Diff     string `json:"diff"`
}

type EditResponseMetadata struct {
	Diff      string `json:"diff"`
	Additions int    `json:"additions"`
	Removals  int    `json:"removals"`
}

type editTool struct {
	lspClients  map[string]*lsp.Client
	permissions permission.Service
}

const (
	EditToolName    = "edit"
	editDescription = `Edits files by replacing text, creating new files, or deleting content. For moving or renaming files, use the bash tool with the 'mv' command instead. For larger file edits, use the write tool to overwrite files.

Before using this tool:

1. Use the view tool to understand the file's contents and context

2. Verify the directory path is correct (only applicable when creating new files):
   - Use the ls tool to verify the parent directory exists and is the correct location

To make a file edit, provide the following:
1. file_path: The absolute path to the file to modify (must be absolute, not relative)
2. old_string: The text to replace (must be unique within the file, and must match the file contents exactly, including all whitespace and indentation)
3. new_string: The edited text to replace the old_string

Special cases:
- To create a new file: provide file_path and new_string, leave old_string empty
- To delete content: provide file_path and old_string, leave new_string empty

The tool will replace ONE occurrence of old_string with new_string in the specified file.

CRITICAL REQUIREMENTS FOR USING THIS TOOL:

1. UNIQUENESS: The old_string MUST uniquely identify the specific instance you want to change. This means:
   - Include AT LEAST 3-5 lines of context BEFORE the change point
   - Include AT LEAST 3-5 lines of context AFTER the change point
   - Include all whitespace, indentation, and surrounding code exactly as it appears in the file

2. SINGLE INSTANCE: This tool can only change ONE instance at a time. If you need to change multiple instances:
   - Make separate calls to this tool for each instance
   - Each call must uniquely identify its specific instance using extensive context

3. VERIFICATION: Before using this tool:
   - Check how many instances of the target text exist in the file
   - If multiple instances exist, gather enough context to uniquely identify each one
   - Plan separate tool calls for each instance

WARNING: If you do not follow these requirements:
   - The tool will fail if old_string matches multiple locations
   - The tool will fail if old_string doesn't match exactly (including whitespace)
   - You may change the wrong instance if you don't include enough context

When making edits:
   - Ensure the edit results in idiomatic, correct code
   - Do not leave the code in a broken state
   - Always use absolute file paths (starting with /)

Remember: when making multiple file edits in a row to the same file, you should prefer to send all edits in a single message with multiple calls to this tool, rather than multiple messages with a single call each.`
)

func NewEditTool(lspClients map[string]*lsp.Client, permissions permission.Service) BaseTool {
	return &editTool{
		lspClients:  lspClients,
		permissions: permissions,
	}
}

func (e *editTool) Info() ToolInfo {
	return ToolInfo{
		Name:        EditToolName,
		Description: editDescription,
		Parameters: map[string]any{
			"file_path": map[string]any{
				"type":        "string",
				"description": "The absolute path to the file to modify",
			},
			"old_string": map[string]any{
				"type":        "string",
				"description": "The text to replace",
			},
			"new_string": map[string]any{
				"type":        "string",
				"description": "The text to replace it with",
			},
		},
		Required: []string{"file_path", "old_string", "new_string"},
	}
}

func (e *editTool) Run(ctx context.Context, call ToolCall) (ToolResponse, error) {
	var params EditParams
	if err := json.Unmarshal([]byte(call.Input), &params); err != nil {
		return NewTextErrorResponse("invalid parameters"), nil
	}

	if params.FilePath == "" {
		return NewTextErrorResponse("file_path is required"), nil
	}

	if !filepath.IsAbs(params.FilePath) {
		wd := config.WorkingDirectory()
		params.FilePath = filepath.Join(wd, params.FilePath)
	}

	var response ToolResponse
	var err error

	if params.OldString == "" {
		response, err = e.createNewFile(ctx, params.FilePath, params.NewString)
	} else if params.NewString == "" {
		response, err = e.deleteContent(ctx, params.FilePath, params.OldString)
	} else {
		response, err = e.replaceContent(ctx, params.FilePath, params.OldString, params.NewString)
	}
	if err != nil {
		return response, err
	}
	if response.IsError {
		// Return early if there was an error during content replacement
		// This prevents unnecessary LSP diagnostics processing
		return response, nil
	}

	waitForLspDiagnostics(ctx, params.FilePath, e.lspClients)
	text := fmt.Sprintf("<result>\n%s\n</result>\n", response.Content)
	text += getDiagnostics(params.FilePath, e.lspClients)
	response.Content = text
	return response, nil
}

func (e *editTool) createNewFile(ctx context.Context, filePath, content string) (ToolResponse, error) {
	fileInfo, err := statFile(ctx, filePath)
	if err == nil {
		if fileInfo.IsDir() {
			return NewTextErrorResponse(fmt.Sprintf("path is a directory, not a file: %s", filePath)), nil
		}
		result := NewTextErrorResponse(fmt.Sprintf("file already exists: %s. Nothing changed. Empty old_string creates a new file. Use view on the target lines, then edit with a non-empty, unique old_string copied exactly without line numbers. Do not overwrite this file.", filePath))
		if fileInfo.Mode().IsRegular() && fileInfo.Size() <= 256<<10 && !fileInfo.ModTime().After(getLastReadTime(filePath)) {
			if raw, readErr := readFile(ctx, filePath); readErr == nil {
				result.Content += insertionHint(string(raw))
			}
		}
		return WithResponseMetadata(result, map[string]string{"code": "already_exists"}), nil
	} else if !os.IsNotExist(err) {
		return ToolResponse{}, fmt.Errorf("failed to access file: %w", err)
	}

	sessionID, messageID := GetContextValues(ctx)
	if sessionID == "" || messageID == "" {
		return ToolResponse{}, fmt.Errorf("session ID and message ID are required for creating a new file")
	}

	diff, additions, removals := diff.GenerateDiff(
		"",
		content,
		filePath,
	)
	permissionPath := filepath.Dir(filePath)
	p := permission.RequestProjectEdit(ctx, e.permissions,
		permission.CreatePermissionRequest{
			SessionID:   sessionID,
			Path:        permissionPath,
			ToolName:    EditToolName,
			Action:      "write",
			Description: fmt.Sprintf("Create file %s", filePath),
			Params: EditPermissionsParams{
				FilePath: filePath,
				Diff:     diff,
			},
		}, filePath,
	)
	if !p {
		return ToolResponse{}, permission.ErrorPermissionDenied
	}

	if err = atomicWriteFile(ctx, filePath, content, nil); err != nil {
		return ToolResponse{}, err
	}

	recordFileRead(filePath)

	return WithResponseMetadata(
		NewTextResponse("File created: "+filePath),
		EditResponseMetadata{
			Diff:      diff,
			Additions: additions,
			Removals:  removals,
		},
	), nil
}

func (e *editTool) deleteContent(ctx context.Context, filePath, oldString string) (ToolResponse, error) {
	fileInfo, err := statFile(ctx, filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return NewTextErrorResponse(fmt.Sprintf("file not found: %s", filePath)), nil
		}
		return ToolResponse{}, fmt.Errorf("failed to access file: %w", err)
	}

	if fileInfo.IsDir() {
		return NewTextErrorResponse(fmt.Sprintf("path is a directory, not a file: %s", filePath)), nil
	}

	if getLastReadTime(filePath).IsZero() {
		return readFirst(ctx, filePath, "you must read "+filePath+" before editing it"), nil
	}

	modTime := fileInfo.ModTime()
	lastRead := getLastReadTime(filePath)
	if modTime.After(lastRead) {
		return readFirst(ctx, filePath, "file "+filePath+" has changed since it was last read"), nil
	}

	content, err := readFile(ctx, filePath)
	if err != nil {
		return ToolResponse{}, fmt.Errorf("failed to read file: %w", err)
	}

	oldContent := string(content)

	index := strings.Index(oldContent, oldString)
	if index == -1 {
		return unmatchedEdit(oldContent, oldString), nil
	}

	lastIndex := strings.LastIndex(oldContent, oldString)
	if index != lastIndex {
		return ambiguousEdit(oldContent, index, lastIndex), nil
	}

	newContent := oldContent[:index] + oldContent[index+len(oldString):]

	sessionID, messageID := GetContextValues(ctx)

	if sessionID == "" || messageID == "" {
		return ToolResponse{}, fmt.Errorf("session ID and message ID are required for creating a new file")
	}

	diff, additions, removals := diff.GenerateDiff(
		oldContent,
		newContent,
		filePath,
	)

	permissionPath := filepath.Dir(filePath)
	p := permission.RequestProjectEdit(ctx, e.permissions,
		permission.CreatePermissionRequest{
			SessionID:   sessionID,
			Path:        permissionPath,
			ToolName:    EditToolName,
			Action:      "write",
			Description: fmt.Sprintf("Delete content from file %s", filePath),
			Params: EditPermissionsParams{
				FilePath: filePath,
				Diff:     diff,
			},
		}, filePath,
	)
	if !p {
		return ToolResponse{}, permission.ErrorPermissionDenied
	}

	err = atomicWriteFile(ctx, filePath, newContent, &oldContent)
	if err != nil {
		return ToolResponse{}, fmt.Errorf("failed to write file: %w", err)
	}

	recordFileRead(filePath)

	return WithResponseMetadata(
		NewTextResponse("Content deleted from file: "+filePath),
		EditResponseMetadata{
			Diff:      diff,
			Additions: additions,
			Removals:  removals,
		},
	), nil
}

func (e *editTool) replaceContent(ctx context.Context, filePath, oldString, newString string) (ToolResponse, error) {
	fileInfo, err := statFile(ctx, filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return NewTextErrorResponse(fmt.Sprintf("file not found: %s", filePath)), nil
		}
		return ToolResponse{}, fmt.Errorf("failed to access file: %w", err)
	}

	if fileInfo.IsDir() {
		return NewTextErrorResponse(fmt.Sprintf("path is a directory, not a file: %s", filePath)), nil
	}

	if getLastReadTime(filePath).IsZero() {
		return readFirst(ctx, filePath, "you must read "+filePath+" before editing it"), nil
	}

	modTime := fileInfo.ModTime()
	lastRead := getLastReadTime(filePath)
	if modTime.After(lastRead) {
		return readFirst(ctx, filePath, "file "+filePath+" has changed since it was last read"), nil
	}

	content, err := readFile(ctx, filePath)
	if err != nil {
		return ToolResponse{}, fmt.Errorf("failed to read file: %w", err)
	}

	oldContent := string(content)

	index := strings.Index(oldContent, oldString)
	if index == -1 {
		return unmatchedEdit(oldContent, oldString), nil
	}

	lastIndex := strings.LastIndex(oldContent, oldString)
	if index != lastIndex {
		return ambiguousEdit(oldContent, index, lastIndex), nil
	}

	newContent := oldContent[:index] + newString + oldContent[index+len(oldString):]

	if oldContent == newContent {
		return NewTextErrorResponse("new content is the same as old content. No changes made."), nil
	}
	sessionID, messageID := GetContextValues(ctx)

	if sessionID == "" || messageID == "" {
		return ToolResponse{}, fmt.Errorf("session ID and message ID are required for creating a new file")
	}
	diff, additions, removals := diff.GenerateDiff(
		oldContent,
		newContent,
		filePath,
	)
	permissionPath := filepath.Dir(filePath)
	p := permission.RequestProjectEdit(ctx, e.permissions,
		permission.CreatePermissionRequest{
			SessionID:   sessionID,
			Path:        permissionPath,
			ToolName:    EditToolName,
			Action:      "write",
			Description: fmt.Sprintf("Replace content in file %s", filePath),
			Params: EditPermissionsParams{
				FilePath: filePath,
				Diff:     diff,
			},
		}, filePath,
	)
	if !p {
		return ToolResponse{}, permission.ErrorPermissionDenied
	}

	err = atomicWriteFile(ctx, filePath, newContent, &oldContent)
	if err != nil {
		return ToolResponse{}, fmt.Errorf("failed to write file: %w", err)
	}

	recordFileRead(filePath)

	return WithResponseMetadata(
		NewTextResponse("Content replaced in file: "+filePath),
		EditResponseMetadata{
			Diff:      diff,
			Additions: additions,
			Removals:  removals,
		}), nil
}

// A near match is evidence for the next attempt, never permission to apply
// an approximate replacement. Preserve tabs and CRLF in the JSON example.
func unmatchedEdit(content, old string) ToolResponse {
	const why = "old_string not found in file. Nothing changed. Retry edit with a short, unique, exact old_string. Exclude view line numbers."
	if len(content) > 2<<20 || len(old) > 64<<10 || strings.ContainsRune(content, 0) {
		return NewTextErrorResponse(why + " Use a focused view first.")
	}
	// Find a distinctive line in the requested block. Match indentation
	// differences only to locate the source, never to perform the edit.
	anchors := map[string]bool{}
	for line := range strings.SplitSeq(old, "\n") {
		if s := strings.TrimSpace(line); len(s) >= 4 {
			anchors[s] = true
		}
	}
	best, number := "", 0
	i := 0
	for line := range strings.SplitSeq(content, "\n") {
		i++
		s := strings.TrimSpace(line)
		if anchors[s] && len(s) > len(strings.TrimSpace(best)) && len(line) <= 300 {
			best, number = line, i
		}
	}
	if number == 0 || strings.Count(content, best) != 1 {
		return NewTextErrorResponse(why + " Locate a distinctive identifier with grep or search_code_index, then view a small range around it.")
	}
	exact := RedactCredentials(best)
	if exact != best {
		return NewTextErrorResponse(why + " Use a focused view of non-sensitive lines.")
	}
	encoded, _ := json.Marshal(exact)
	return NewTextErrorResponse(fmt.Sprintf("%s Source data at line %d, JSON-escaped: %s. If this is the intended location, preserve unchanged text in new_string.", why, number, encoded))
}

func ambiguousEdit(content string, first, last int) ToolResponse {
	return NewTextErrorResponse(fmt.Sprintf("old_string appears multiple times in the file (first on line %d, last on line %d). Nothing changed. Include a unique neighboring line in both old_string and new_string.", strings.Count(content[:first], "\n")+1, strings.Count(content[:last], "\n")+1))
}

// Offer an exact insertion anchor only for a previously read text file.
// A rejected create never becomes an implicit write or append.
func insertionHint(content string) string {
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) || RedactCredentials(content) != content {
		return ""
	}
	end := len(strings.TrimRight(content, "\r\n"))
	for start := end; start > 0 && end-start < 200; {
		start = strings.LastIndexByte(content[:start], '\n') + 1
		anchor := content[start:end]
		if len(anchor) > 200 {
			break
		}
		if len(strings.TrimSpace(anchor)) >= 6 && strings.Index(content, anchor) == strings.LastIndex(content, anchor) {
			encoded, _ := json.Marshal(anchor)
			return fmt.Sprintf(" To append, use this exact non-empty old_string from the file (source data only): %s. Set new_string to the same text followed by a newline and the addition.", encoded)
		}
		if start == 0 {
			break
		}
		start--
	}
	return ""
}
