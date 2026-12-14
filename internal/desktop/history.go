package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/raulaguila/opcode/internal/message"
)

const historyPageSize = 100

func (s *Server) historyPage(ctx context.Context, id string, before *message.HistoryCursor) (message.HistoryPage, error) {
	if pager, ok := s.app.Messages.(message.HistoryPager); ok {
		return pager.ListPage(ctx, id, before, historyPageSize)
	}
	// Other message stores may only support a complete history.
	if before != nil {
		return message.HistoryPage{}, errors.New("history paging unavailable")
	}
	messages, err := s.app.Messages.List(ctx, id)
	return message.HistoryPage{Messages: messages}, err
}

// A preview needs only the last human turn. Walk back another page only
// when that turn spans more than one page.
func (s *Server) lastTurn(ctx context.Context, id string) ([]message.Message, error) {
	var turn []message.Message
	var cursor *message.HistoryCursor
	for {
		page, err := s.historyPage(ctx, id, cursor)
		if err != nil {
			return nil, err
		}
		for _, msg := range slices.Backward(page.Messages) {
			turn = append(turn, msg)
			if msg.Role == message.User && !msg.IsApplication() && msg.Content().Text != "" {
				slices.Reverse(turn)
				return turn, nil
			}
		}
		if !page.More || page.Before == nil {
			slices.Reverse(turn)
			return turn, nil
		}
		cursor = page.Before
	}
}

func historyCursor(page message.HistoryPage) string {
	if !page.More || page.Before == nil {
		return ""
	}
	raw, _ := json.Marshal(page.Before)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func parseHistoryCursor(id, raw string) (*message.HistoryCursor, error) {
	if raw == "" {
		return nil, nil
	}
	var cursor message.HistoryCursor
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.SessionID != id || cursor.RowID < 1 {
		return nil, errors.New("invalid history cursor")
	}
	return &cursor, nil
}

// Only the current window's latest page participates in incremental updates.
// Older pages and previews never replace the live Markdown cache.
type historyCache struct {
	mu               sync.Mutex
	session          string
	revision         uint64
	replies          map[string]renderedReply
	messages         []Message
	stamp            historyStamp
	refreshed        time.Time
	before, thinking string
}

type historyStamp struct {
	version        uint64
	count, updated int64
}

func (s *Server) recentHistory(ctx context.Context, view *Conversation, since string) error {
	id := view.Session.ID
	var stamp historyStamp
	if store, ok := s.app.Messages.(interface{ HistoryVersion() uint64 }); ok {
		// Sample before reading. A concurrent write invalidates the next reuse.
		stamp = historyStamp{store.HistoryVersion(), view.Session.MessageCount, view.Session.UpdatedAt}
		if since != "" && s.history.reuse(view, since, stamp) {
			return nil
		}
	}
	page, err := s.historyPage(ctx, id, nil)
	if err != nil {
		return err
	}
	view.Before = historyCursor(page)
	s.history.update(view, page.Messages, since, stamp)
	return nil
}

func (h *historyCache) reuse(view *Conversation, since string, stamp historyStamp) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Other processes may write to SQLite without advancing this service's
	// counter. Bound reuse from the last actual read, never from a cache hit.
	if h.session != view.Session.ID || h.messages == nil || h.stamp != stamp ||
		since != strconv.FormatUint(h.revision, 10) || time.Since(h.refreshed) >= 2*time.Second {
		return false
	}
	view.Before, view.Keep, view.Messages = h.before, len(h.messages), []Message{}
	if view.Busy {
		view.Thinking = h.thinking
	}
	h.revision++
	view.Revision = strconv.FormatUint(h.revision, 10)
	return true
}

func (h *historyCache) update(view *Conversation, messages []message.Message, since string, stamp historyStamp) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session != view.Session.ID {
		h.replies = nil
		h.messages = nil
		h.session = view.Session.ID
	}
	pass := newRenderPass(h.replies)
	entries := pass.project(messages)
	h.replies = pass.current
	// A missed response or another reader simply causes a full page refresh.
	if since == strconv.FormatUint(h.revision, 10) {
		for i, old := range h.messages {
			if i >= len(entries) || !sameEntry(old, entries[i]) {
				break
			}
			view.Keep++
		}
	}
	view.Messages = entries[view.Keep:]
	h.revision++
	h.messages = nil
	h.thinking = ""
	thinking := message.LiveThought(messages, 2000)
	if view.Busy {
		view.Thinking = thinking
	}
	if fitsHistoryCache(entries) {
		h.stamp, h.refreshed = stamp, time.Now()
		h.before, h.thinking = view.Before, strings.Clone(thinking)
		h.messages = entries
		view.Revision = strconv.FormatUint(h.revision, 10)
	}
}

func sameEntry(a, b Message) bool {
	return a.ID == b.ID && a.Role == b.Role && a.Text == b.Text && a.HTML == b.HTML &&
		a.Model == b.Model && a.Seconds == b.Seconds && a.Cites == b.Cites && a.Finished == b.Finished && slices.Equal(a.Reads, b.Reads) && slices.Equal(a.Steps, b.Steps)
}

func fitsHistoryCache(entries []Message) bool {
	remaining := renderBudget
	for _, m := range entries {
		remaining -= len(m.ID) + len(m.Text) + len(m.HTML) + len(m.Cites) + len(m.Model)
		for _, path := range m.Reads {
			remaining -= len(path)
		}
		for _, s := range m.Steps {
			remaining -= len(s.Name) + len(s.Target) + len(s.State)
		}
		if remaining < 0 {
			return false
		}
	}
	return true
}
