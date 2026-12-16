package watcher

import (
	"github.com/bmatcuk/doublestar/v4"
	"github.com/raulaguila/opcode/internal/lsp/protocol"
	"net/url"
	"path/filepath"
)

func (w *WorkspaceWatcher) isPathWatched(path string) (bool, protocol.WatchKind) {
	w.registrationMu.RLock()
	defer w.registrationMu.RUnlock()
	const all = protocol.WatchKind(protocol.WatchCreate | protocol.WatchChange | protocol.WatchDelete)
	if len(w.registrations) == 0 {
		return true, all
	}
	var kinds protocol.WatchKind
	for _, reg := range w.registrations {
		if !matchesPattern(path, reg.GlobPattern) {
			continue
		}
		if reg.Kind == nil {
			return true, all
		}
		kinds |= *reg.Kind
	}
	return kinds != 0, kinds
}

func matchesGlob(pattern, path string) bool {
	ok, err := doublestar.Match(pattern, filepath.ToSlash(path))
	return err == nil && ok
}
func matchesPattern(path string, pattern protocol.GlobPattern) bool {
	info, err := pattern.AsPattern()
	if err != nil {
		return false
	}
	glob, base := info.GetPattern(), info.GetBasePath()
	if base == "" {
		return matchesGlob(glob, path) || matchesGlob(glob, filepath.Base(path))
	}
	base, err = url.PathUnescape(base)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(filepath.FromSlash(base), path)
	return err == nil && filepath.IsLocal(rel) && matchesGlob(glob, rel)
}
