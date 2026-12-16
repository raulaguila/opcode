package delegation

import (
	"strings"
	"sync"
)

// Only bases issued by this host for the same project can be pinned. Do not
// turn read_file into a reader for arbitrary historical Git objects.
type snapshotCache struct {
	mu      sync.Mutex
	entries []snapshotEntry
}
type snapshotEntry struct {
	project, base string
	paths         []string
}

func (c *snapshotCache) authorized(project, base string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.find(project, base) != nil
}
func (c *snapshotCache) files(project, base string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.find(project, base); e != nil {
		return e.paths
	}
	return nil
}
func (c *snapshotCache) find(project, base string) *snapshotEntry {
	for i, e := range c.entries {
		if e.project == project && e.base == base {
			return &c.entries[i]
		}
	}
	return nil
}
func (c *snapshotCache) remember(project, base string, paths []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.find(project, base)
	if entry == nil {
		if len(c.entries) == 16 {
			copy(c.entries, c.entries[1:])
			c.entries = c.entries[:15]
		}
		c.entries = append(c.entries, snapshotEntry{project: project, base: base})
		entry = &c.entries[len(c.entries)-1]
	}
	if paths == nil || entry.paths != nil {
		return
	}
	// Cache at most 512 KiB per tree. Avoid retaining the whole ls-tree response.
	size := len(paths) * 16
	for _, p := range paths {
		size += len(p)
	}
	if size > 512<<10 {
		return
	}
	copied := make([]string, len(paths))
	for i, p := range paths {
		copied[i] = strings.Clone(p)
	}
	entry.paths = copied
}
