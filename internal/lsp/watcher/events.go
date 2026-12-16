package watcher

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/lsp/protocol"
)

// debounceHandleFileEvent handles file events with debouncing to reduce notifications
func (w *WorkspaceWatcher) debounceHandleFileEvent(ctx context.Context, uri string, changeType protocol.FileChangeType) {
	w.debounceMu.Lock()
	defer w.debounceMu.Unlock()

	// Create a unique key based on URI and change type
	key := fmt.Sprintf("%s:%d", uri, changeType)

	// Cancel existing timer if any
	if timer, exists := w.debounceMap[key]; exists {
		timer.Stop()
	}

	// Create new timer
	w.debounceMap[key] = time.AfterFunc(w.debounceTime, func() {
		w.handleFileEvent(ctx, uri, changeType)

		// Cleanup timer after execution
		w.debounceMu.Lock()
		delete(w.debounceMap, key)
		w.debounceMu.Unlock()
	})
}

// handleFileEvent sends file change notifications
func (w *WorkspaceWatcher) handleFileEvent(ctx context.Context, uri string, changeType protocol.FileChangeType) {
	// If the file is open and it's a change event, use didChange notification
	filePath := uri[7:] // Remove "file://" prefix
	if changeType == protocol.FileChangeType(protocol.Deleted) {
		w.client.ClearDiagnosticsForURI(protocol.DocumentUri(uri))
	} else if changeType == protocol.FileChangeType(protocol.Changed) && w.client.IsFileOpen(filePath) {
		err := w.client.NotifyChange(ctx, filePath)
		if err != nil {
			logging.Error("Error notifying change", "error", err)
		}
		return
	}

	// Notify LSP server about the file event using didChangeWatchedFiles
	if err := w.notifyFileEvent(ctx, uri, changeType); err != nil {
		logging.Error("Error notifying LSP server about file event", "error", err)
	}
}

// notifyFileEvent sends a didChangeWatchedFiles notification for a file event
func (w *WorkspaceWatcher) notifyFileEvent(ctx context.Context, uri string, changeType protocol.FileChangeType) error {
	cnf := config.Get()
	if cnf.DebugLSP {
		logging.Debug("Notifying file event",
			"uri", uri,
			"changeType", changeType,
		)
	}

	params := protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{
			{
				URI:  protocol.DocumentUri(uri),
				Type: changeType,
			},
		},
	}

	return w.client.DidChangeWatchedFiles(ctx, params)
}

// getServerNameFromContext extracts the server name from the context
// This is a best-effort function that tries to identify which LSP server we're dealing with

func notifyRenamedFile(w *WorkspaceWatcher, ctx context.Context, event *fsnotify.Event, uri string, watchKind protocol.WatchKind) {
	if watchKind&protocol.WatchDelete != 0 {
		w.handleFileEvent(ctx, uri, protocol.FileChangeType(protocol.Deleted))
	}

	// Then check if the new file exists and create an event
	if info, err := os.Stat(event.Name); err == nil && !info.IsDir() {
		if watchKind&protocol.WatchCreate != 0 {
			w.debounceHandleFileEvent(ctx, uri, protocol.FileChangeType(protocol.Created))
		}
	}
}

func notifyCreatedFile(w *WorkspaceWatcher, ctx context.Context, event *fsnotify.Event, uri string, watchKind protocol.WatchKind) {
	info, err := os.Stat(event.Name)
	if err != nil {
		logging.Error("Error getting file info", "path", event.Name, "error", err)
		return
	}
	if !info.IsDir() && watchKind&protocol.WatchCreate != 0 {
		w.debounceHandleFileEvent(ctx, uri, protocol.FileChangeType(protocol.Created))
	}
}

func watchEvents(w *WorkspaceWatcher, ctx context.Context, cnf *config.Config, watcher *fsnotify.Watcher) (handled bool) {
	for {
		select {
		case <-ctx.Done():
			return true
		case event, ok := <-watcher.Events:
			if !ok {
				return true
			}

			uri := fmt.Sprintf("file://%s", event.Name)

			// Add new directories to the watcher
			handleCreation(w, ctx, watcher, &event)

			// Debug logging
			if cnf.DebugLSP {
				matched, kind := w.isPathWatched(event.Name)
				logging.Debug("File event",
					"path", event.Name,
					"operation", event.Op.String(),
					"watched", matched,
					"kind", kind,
				)

			}

			// Check if this path should be watched according to server registrations
			dispatchFileEvent(w, ctx, &event, uri)
		case err, ok := <-watcher.Errors:
			if !ok {
				return true
			}
			logging.Error("Error watching file", "error", err)
		}
	}
}

func handleCreation(w *WorkspaceWatcher, ctx context.Context, watcher *fsnotify.Watcher, event *fsnotify.Event) {
	if event.Op&fsnotify.Create != 0 {
		trackNewPath(w, ctx, watcher, event)
	}
}

func dispatchFileEvent(w *WorkspaceWatcher, ctx context.Context, event *fsnotify.Event, uri string) {
	if watched, watchKind := w.isPathWatched(event.Name); watched {
		switch {
		case event.Op&fsnotify.Write != 0:
			if watchKind&protocol.WatchChange != 0 {
				w.debounceHandleFileEvent(ctx, uri, protocol.FileChangeType(protocol.Changed))
			}
		case event.Op&fsnotify.Create != 0:
			// Already handled earlier in the event loop
			// Just send the notification if needed
			notifyCreatedFile(w, ctx, event, uri, watchKind)
		case event.Op&fsnotify.Remove != 0:
			if watchKind&protocol.WatchDelete != 0 {
				w.handleFileEvent(ctx, uri, protocol.FileChangeType(protocol.Deleted))
			}
		case event.Op&fsnotify.Rename != 0:
			// For renames, first delete
			notifyRenamedFile(w, ctx, event, uri, watchKind)
		}
	}
}

func trackNewPath(w *WorkspaceWatcher, ctx context.Context, watcher *fsnotify.Watcher, event *fsnotify.Event) {
	if info, err := os.Stat(event.Name); err == nil {
		if info.IsDir() {
			// Skip excluded directories
			if !shouldExcludeDir(event.Name) {
				if err := watcher.Add(event.Name); err != nil {
					logging.Error("Error adding directory to watcher", "path", event.Name, "error", err)
				}
			}
		} else {
			// For newly created files
			if !shouldExcludeFile(event.Name) {
				w.openMatchingFile(ctx, event.Name)
			}
		}
	}
}
