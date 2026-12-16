package desktop

import (
	"net/http"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/fileutil"
)

// files lists the workspace's files for an @ mention, best matches first.
// It reads names only, through the same listing the terminal's file picker
// uses, which honors .gitignore.
func (s *Server) files(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	files := s.workspaceFiles()
	if len(files) >= fileutil.WorkspaceLimit && strings.TrimSpace(query) != "" {
		files = s.searchFiles(query) // the listing stopped short in a large workspace
	}
	reply(w, http.StatusOK, fileutil.MatchFiles(files, query, 20))
}

// searchFiles searches the whole workspace for query. Searches run one at a
// time, and the last one's matches answer any longer query that contains
// it, so fast typing does not start a walk per key.
func (s *Server) searchFiles(query string) []string {
	const limit = 2000
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	lower := strings.ToLower(strings.TrimSpace(query))
	if s.searched != "" && strings.Contains(lower, s.searched) && len(s.found) < limit && time.Since(s.searchedAt) < 10*time.Second {
		return s.found
	}
	s.found, s.searched, s.searchedAt = fileutil.SearchWorkspace(s.app.Workspace(), lower, limit), lower, time.Now()
	return s.found
}

// workspaceFiles keeps the listing for a few seconds; @ asks on every key.
func (s *Server) workspaceFiles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.filesAt) < 10*time.Second {
		return s.filesCache
	}
	list := fileutil.WorkspaceFiles(s.app.Workspace())
	s.filesCache, s.filesAt = list, time.Now()
	return list
}
