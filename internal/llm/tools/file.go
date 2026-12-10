package tools

import (
	"context"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"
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

// readFirst refuses a change to a file not read since it last changed, and
// carries the current text so the model's next try can succeed: a bare
// refusal cost models several turns of guessing. A text this small then
// counts as read; a larger or binary one still needs the view tool.
func readFirst(ctx context.Context, path, why string) ToolResponse {
	content, err := readFile(ctx, path)
	if err != nil || len(content) > 32<<10 || !utf8.Valid(content) {
		return NewTextErrorResponse(why + ". Use the view tool on it, then repeat this change.")
	}
	recordFileRead(path)
	return NewTextErrorResponse(fmt.Sprintf("%s. Its current text follows and now counts as read: repeat the change against it, without the line-number prefixes.\n\n%s", why, addLineNumbers(string(content), 1)))
}
