package watcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/lsp"
)

// openHighPriorityFiles opens important files for the server type
// Returns the number of files opened
func (w *WorkspaceWatcher) openHighPriorityFiles(ctx context.Context, serverName string) int {
	cnf := config.Get()
	filesOpened := 0

	// Define patterns for high-priority files based on server type
	var patterns []string

	switch serverName {
	case "typescript", "typescript-language-server", "tsserver", "vtsls":
		patterns = []string{
			"**/tsconfig.json",
			"**/package.json",
			"**/jsconfig.json",
			"**/index.ts",
			"**/index.js",
			"**/main.ts",
			"**/main.js",
		}
	case "gopls":
		patterns = []string{
			"**/go.mod",
			"**/go.sum",
			"**/main.go",
		}
	case "rust-analyzer":
		patterns = []string{
			"**/Cargo.toml",
			"**/Cargo.lock",
			"**/src/lib.rs",
			"**/src/main.rs",
		}
	case "python", "pyright", "pylsp":
		patterns = []string{
			"**/pyproject.toml",
			"**/setup.py",
			"**/requirements.txt",
			"**/__init__.py",
			"**/__main__.py",
		}
	case "clangd":
		patterns = []string{
			"**/CMakeLists.txt",
			"**/Makefile",
			"**/compile_commands.json",
		}
	case "java", "jdtls":
		patterns = []string{
			"**/pom.xml",
			"**/build.gradle",
			"**/src/main/java/**/*.java",
		}
	default:
		// For unknown servers, use common configuration files
		patterns = []string{
			"**/package.json",
			"**/Makefile",
			"**/CMakeLists.txt",
			"**/.editorconfig",
		}
	}

	// For each pattern, find and open matching files
	openPriorityPatterns(w, ctx, serverName, cnf, &filesOpened, patterns)

	return filesOpened
}

func shouldPreloadFiles(serverName string) bool {
	// TypeScript/JavaScript servers typically need some files preloaded
	// to properly resolve imports and provide intellisense
	switch serverName {
	case "typescript", "typescript-language-server", "tsserver", "vtsls":
		return true
	case "java", "jdtls":
		// Java servers often need to see source files to build the project model
		return true
	default:
		// For most servers, we'll use lazy loading by default
		return false
	}
}

// Common patterns for directories and files to exclude
// TODO: make configurable
var (
	excludedDirNames = map[string]bool{
		".git":         true,
		"node_modules": true,
		"dist":         true,
		"build":        true,
		"out":          true,
		"bin":          true,
		".idea":        true,
		".vscode":      true,
		".cache":       true,
		"coverage":     true,
		"target":       true, // Rust build output
		"vendor":       true, // Go vendor directory
	}

	excludedFileExtensions = map[string]bool{
		".swp":   true,
		".swo":   true,
		".tmp":   true,
		".temp":  true,
		".bak":   true,
		".log":   true,
		".o":     true, // Object files
		".so":    true, // Shared libraries
		".dylib": true, // macOS shared libraries
		".dll":   true, // Windows shared libraries
		".a":     true, // Static libraries
		".exe":   true, // Windows executables
		".lock":  true, // Lock files
	}

	// Large binary files that shouldn't be opened
	largeBinaryExtensions = map[string]bool{
		".png":  true,
		".jpg":  true,
		".jpeg": true,
		".gif":  true,
		".bmp":  true,
		".ico":  true,
		".zip":  true,
		".tar":  true,
		".gz":   true,
		".rar":  true,
		".7z":   true,
		".pdf":  true,
		".mp3":  true,
		".mp4":  true,
		".mov":  true,
		".wav":  true,
		".wasm": true,
	}

	// Maximum file size to open (5MB)
	maxFileSize int64 = 5 * 1024 * 1024
)

// openMatchingFile opens a file if it matches any of the registered patterns
func (w *WorkspaceWatcher) openMatchingFile(ctx context.Context, path string) {
	cnf := config.Get()
	// Skip directories
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}

	// Skip excluded files
	if shouldExcludeFile(path) {
		return
	}

	// Check if this path should be watched according to server registrations
	if handled := openRegisteredFile(w, ctx, path, cnf, info); handled {
		return
	}
}

// isHighPriorityFile determines if a file should be opened immediately
// regardless of the preloading strategy
func isHighPriorityFile(path string, serverName string) bool {
	fileName := filepath.Base(path)
	ext := filepath.Ext(path)

	switch serverName {
	case "typescript", "typescript-language-server", "tsserver", "vtsls":
		// For TypeScript, we want to open configuration files immediately
		return fileName == "tsconfig.json" ||
			fileName == "package.json" ||
			fileName == "jsconfig.json" ||
			// Also open main entry points
			fileName == "index.ts" ||
			fileName == "index.js" ||
			fileName == "main.ts" ||
			fileName == "main.js"
	case "gopls":
		// For Go, we want to open go.mod files immediately
		return fileName == "go.mod" ||
			fileName == "go.sum" ||
			// Also open main.go files
			fileName == "main.go"
	case "rust-analyzer":
		// For Rust, we want to open Cargo.toml files immediately
		return fileName == "Cargo.toml" ||
			fileName == "Cargo.lock" ||
			// Also open lib.rs and main.rs
			fileName == "lib.rs" ||
			fileName == "main.rs"
	case "python", "pyright", "pylsp":
		// For Python, open key project files
		return fileName == "pyproject.toml" ||
			fileName == "setup.py" ||
			fileName == "requirements.txt" ||
			fileName == "__init__.py" ||
			fileName == "__main__.py"
	case "clangd":
		// For C/C++, open key project files
		return fileName == "CMakeLists.txt" ||
			fileName == "Makefile" ||
			fileName == "compile_commands.json"
	case "java", "jdtls":
		// For Java, open key project files
		return fileName == "pom.xml" ||
			fileName == "build.gradle" ||
			ext == ".java" // Java servers often need to see source files
	}

	// For unknown servers, prioritize common configuration files
	return fileName == "package.json" ||
		fileName == "Makefile" ||
		fileName == "CMakeLists.txt" ||
		fileName == ".editorconfig"
}

func matchTypeScriptExtension(ext string, shouldOpen *bool) {
	(*shouldOpen) = ext == ".ts" || ext == ".js" || ext == ".tsx" || ext == ".jsx"
}

func matchClangExtension(ext string, shouldOpen *bool) {
	(*shouldOpen) = ext == ".c" || ext == ".cpp" || ext == ".h" || ext == ".hpp"
}

func openRegisteredFile(w *WorkspaceWatcher, ctx context.Context, path string, cnf *config.Config, info os.FileInfo) (handled bool) {
	if watched, _ := w.isPathWatched(path); watched {
		// Get server name for specialized handling
		serverName := getServerNameFromContext(ctx)

		// Check if the file is a high-priority file that should be opened immediately
		// This helps with project initialization for certain language servers
		if isHighPriorityFile(path, serverName) {
			if cnf.DebugLSP {
				logging.Debug("Opening high-priority file", "path", path, "serverName", serverName)
			}
			if err := w.client.OpenFile(ctx, path); err != nil && cnf.DebugLSP {
				logging.Error("Error opening high-priority file", "path", path, "error", err)
			}
			return true
		}

		// For non-high-priority files, we'll use different strategies based on server type
		if result0, handled := preloadForServer(w, ctx, path, cnf, info, serverName); handled {
			return result0
		}
	}
	return false
}

func preloadForServer(w *WorkspaceWatcher, ctx context.Context, path string, cnf *config.Config, info os.FileInfo, serverName string) (extractedResult0 bool, handled bool) {
	if shouldPreloadFiles(serverName) {
		// For servers that benefit from preloading, open files but with limits

		// Check file size - for preloading we're more conservative
		if info.Size() > (1 * 1024 * 1024) { // 1MB limit for preloaded files
			if cnf.DebugLSP {
				logging.Debug("Skipping large file for preloading", "path", path, "size", info.Size())
			}
			return true, true
		}

		// Check file extension for common source files
		ext := strings.ToLower(filepath.Ext(path))

		// Only preload source files for the specific language
		shouldOpen := false

		switch serverName {
		case "typescript", "typescript-language-server", "tsserver", "vtsls":
			matchTypeScriptExtension(ext, &shouldOpen)
		case "gopls":
			shouldOpen = ext == ".go"
		case "rust-analyzer":
			shouldOpen = ext == ".rs"
		case "python", "pyright", "pylsp":
			shouldOpen = ext == ".py"
		case "clangd":
			matchClangExtension(ext, &shouldOpen)
		case "java", "jdtls":
			shouldOpen = ext == ".java"
		default:
			// For unknown servers, be conservative
			shouldOpen = false
		}

		if shouldOpen {
			// Don't need to check if it's already open - the client.OpenFile handles that
			if err := w.client.OpenFile(ctx, path); err != nil && cnf.DebugLSP {
				logging.Error("Error opening file", "path", path, "error", err)
			}
		}
	}
	return extractedResult0, false
}

func openPriorityPatterns(w *WorkspaceWatcher, ctx context.Context, serverName string, cnf *config.Config, filesOpened *int, patterns []string) {
	for _, pattern := range patterns {
		// Use doublestar.Glob to find files matching the pattern (supports ** patterns)
		matches, err := doublestar.Glob(os.DirFS(w.workspacePath), pattern)
		if err != nil {
			if cnf.DebugLSP {
				logging.Debug("Error finding high-priority files", "pattern", pattern, "error", err)
			}
			continue
		}

		openPriorityMatches(w, ctx, serverName, cnf, filesOpened, matches)
	}
}

func openPriorityMatches(w *WorkspaceWatcher, ctx context.Context, serverName string, cnf *config.Config, filesOpened *int, matches []string) {
	for _, match := range matches {
		// Convert relative path to absolute
		fullPath := filepath.Join(w.workspacePath, match)

		// Skip directories and excluded files
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() || shouldExcludeFile(fullPath) {
			continue
		}

		// Open the file
		openPriorityFile(w, ctx, cnf, filesOpened, fullPath)

		// Add a small delay to prevent overwhelming the server
		time.Sleep(20 * time.Millisecond)

		// Limit the number of files opened per pattern
		if (*filesOpened) >= 5 && (serverName != "java" && serverName != "jdtls") {
			break
		}
	}
}

func openPriorityFile(w *WorkspaceWatcher, ctx context.Context, cnf *config.Config, filesOpened *int, fullPath string) {
	if err := w.client.OpenFile(ctx, fullPath); err != nil {
		if cnf.DebugLSP {
			logging.Debug("Error opening high-priority file", "path", fullPath, "error", err)
		}
	} else {
		(*filesOpened)++
		if cnf.DebugLSP {
			logging.Debug("Opened high-priority file", "path", fullPath)
		}
	}
}

// preloadFileLimit stays within the client's open-file bound, or preloading
// would close what it just opened.
func preloadFileLimit(string) int { return lsp.MaxOpenFiles }
func (w *WorkspaceWatcher) preloadWorkspace(ctx context.Context, cnf *config.Config, serverName string) {
	start := time.Now()
	maximum := preloadFileLimit(serverName)
	opened := w.openHighPriorityFiles(ctx, serverName)
	if cnf.DebugLSP {
		logging.Debug("Opened high-priority files", "count", opened, "serverName", serverName)
	}
	if opened >= maximum {
		if cnf.DebugLSP {
			logging.Debug("High-priority files filled preload limit", "count", opened, "maximum", maximum)
		}
		return
	}
	err := filepath.WalkDir(w.workspacePath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return w.preloadEntry(ctx, cnf, path, d, &opened, maximum)
	})
	if cnf.DebugLSP {
		logging.Debug("Limited workspace scan complete", "filesOpened", opened, "maxFiles", maximum, "elapsedTime", time.Since(start).Seconds(), "workspacePath", w.workspacePath)
	}
	if err != nil && err != filepath.SkipAll && cnf.DebugLSP {
		logging.Debug("Error during limited workspace scan", "error", err)
	}
}
func (w *WorkspaceWatcher) preloadEntry(ctx context.Context, cnf *config.Config, path string, d os.DirEntry, opened *int, maximum int) error {
	if d.IsDir() {
		if path != w.workspacePath && shouldExcludeDir(path) {
			if cnf.DebugLSP {
				logging.Debug("Skipping excluded directory", "path", path)
			}
			return filepath.SkipDir
		}
		return nil
	}
	if *opened >= maximum {
		return filepath.SkipAll
	}
	if w.client.IsFileOpen(path) {
		return nil
	}
	w.openMatchingFile(ctx, path)
	*opened++
	if *opened%10 == 0 {
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}
