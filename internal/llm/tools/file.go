package tools

import (
	"sync"
	"time"
)

// lastReads holds when each file was last read, for edits that require a read first.
var (
	lastReads     = map[string]time.Time{}
	lastReadMutex sync.RWMutex
)

func recordFileRead(path string) {
	lastReadMutex.Lock()
	defer lastReadMutex.Unlock()
	lastReads[path] = time.Now()
}

func getLastReadTime(path string) time.Time {
	lastReadMutex.RLock()
	defer lastReadMutex.RUnlock()
	return lastReads[path]
}
