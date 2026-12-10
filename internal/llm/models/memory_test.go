package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKVCacheSizeFromOllamaModelInfo(t *testing.T) {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	// Llama 3.1 8B: 32 layers, 8 KV heads, 4096/32 = 128 per head.
	llama := map[string]json.RawMessage{"llama.block_count": raw(32), "llama.attention.head_count": raw(32), "llama.attention.head_count_kv": raw(8), "llama.embedding_length": raw(4096)}
	require.EqualValues(t, 32*8*256*2, kvBytesPerToken(llama, "llama")) // 128 KiB a token
	// Explicit key/value sizes and a per-layer head count take the largest.
	gemma := map[string]json.RawMessage{"gemma.block_count": raw(10), "gemma.attention.head_count": raw(8), "gemma.attention.head_count_kv": raw([]int{2, 4}), "gemma.attention.key_length": raw(256), "gemma.attention.value_length": raw(128)}
	require.EqualValues(t, 10*4*384*2, kvBytesPerToken(gemma, "gemma"))
	require.Zero(t, kvBytesPerToken(map[string]json.RawMessage{}, "llama"), "missing fields: unknown, never a guess")
}

func TestSafeContextKeepsTheCacheToAQuarterOfMemory(t *testing.T) {
	m := Model{KVBytesPerToken: 128 << 10}
	require.EqualValues(t, 131072, m.SafeContext(64<<30)) // 16 GiB of cache
	require.Zero(t, m.SafeContext(0))
	require.Zero(t, Model{}.SafeContext(64<<30))
}

func TestOnlyALoopbackServerUsesThisMachinesMemory(t *testing.T) {
	require.True(t, OnThisMachine("http://127.0.0.1:11434/v1"))
	require.True(t, OnThisMachine("http://localhost:11434"))
	require.True(t, OnThisMachine("http://[::1]:11434"))
	require.False(t, OnThisMachine("http://192.168.0.10:11434"))
	require.False(t, OnThisMachine("https://ollama.com"))
}

func TestOllamaShowCarriesTheCacheCostToTheModel(t *testing.T) {
	var details ollamaMetadata
	require.NoError(t, json.Unmarshal([]byte(`{"model_info":{"general.architecture":"llama","llama.context_length":131072,"llama.block_count":32,"llama.attention.head_count":32,"llama.attention.head_count_kv":8,"llama.embedding_length":4096}}`), &details))
	local := localModel{ID: "llama3.1:8b"}
	applyOllamaMetadata(&local, details)
	model := convertLocalModel(local)
	require.EqualValues(t, 131072, model.TrainedContext)
	require.EqualValues(t, 128<<10, model.KVBytesPerToken)
}
