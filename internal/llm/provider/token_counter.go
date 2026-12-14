package provider

import (
	"bytes"
	"crypto/sha256"
	"sync"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/tiktoken-go/tokenizer"
)

// One connection/codec owns its counter; request-scoped clones share it. Only
// exact byte digests and counts survive a call, never prompt or key text.
type requestTokenCounter struct {
	provider models.ModelProvider
	model    string
	once     sync.Once
	codec    tokenizer.Codec
	name     string
	mu       sync.Mutex
	entries  [2]tokenCountEntry
	prefix   tokenCountEntry
	next     int
}

type tokenCountEntry struct {
	digest [32]byte
	bytes  int
	tokens int
	valid  bool
}

func newRequestTokenCounter(model models.Model) *requestTokenCounter {
	return &requestTokenCounter{provider: model.Provider, model: model.APIModel}
}

func (c *requestTokenCounter) matches(model models.Model) bool {
	return c != nil && c.provider == model.Provider && c.model == model.APIModel
}

func (c *requestTokenCounter) initialize() {
	c.once.Do(func() {
		if c.provider != models.ProviderOpenAI {
			return
		}
		c.codec, _ = tokenizer.ForModel(tokenizer.Model(c.model))
		if c.codec != nil {
			c.name = c.codec.GetName()
		}
	})
}

func (c *requestTokenCounter) GetName() string { c.initialize(); return c.name }

func (c *requestTokenCounter) count(raw []byte) (int, error) {
	c.initialize()
	if c.codec == nil {
		return 0, tokenizer.ErrModelNotSupported
	}
	digest := sha256.Sum256(raw)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.entries {
		if entry.valid && entry.bytes == len(raw) && entry.digest == digest {
			c.next = (i + 1) % len(c.entries)
			return entry.tokens, nil
		}
	}
	count, err := c.countChanged(raw)
	if err != nil {
		return 0, err
	}
	c.entries[c.next] = tokenCountEntry{digest: digest, bytes: len(raw), tokens: count, valid: true}
	c.next = (c.next + 1) % len(c.entries)
	return count, nil
}

// Both encodings split the ASCII word "content" from its closing double
// quote before BPE. Splitting at a message boundary *between* punctuation
// marks would be incorrect. Keep the full serialized suffix, including tools.
func (c *requestTokenCounter) countChanged(raw []byte) (int, error) {
	const minPrefix = 4096
	if len(raw) < minPrefix || (c.name != "o200k_base" && c.name != "cl100k_base") {
		return c.codec.Count(string(raw))
	}
	const field = `"content":`
	cut := bytes.LastIndex(raw, []byte(field)) + len(field) - 2
	if cut < minPrefix {
		return c.codec.Count(string(raw))
	}
	digest := sha256.Sum256(raw[:cut])
	if !c.prefix.valid || c.prefix.bytes != cut || c.prefix.digest != digest {
		n, err := c.codec.Count(string(raw[:cut]))
		if err != nil {
			return 0, err
		}
		c.prefix = tokenCountEntry{digest: digest, bytes: cut, tokens: n, valid: true}
	}
	tail, err := c.codec.Count(string(raw[cut:]))
	return c.prefix.tokens + tail, err
}
