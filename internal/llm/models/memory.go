package models

import (
	"bufio"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// kvBytesPerToken is the f16 key/value cache one token of context takes:
// 2 (keys and values) × layers × KV heads × head size × 2 bytes. A quantized
// cache takes less, so this errs on the safe side. 0 when model_info lacks
// a field.
func kvBytesPerToken(info map[string]json.RawMessage, arch string) int64 {
	number := func(key string) int64 {
		var n int64
		if json.Unmarshal(info[arch+"."+key], &n) == nil {
			return n
		}
		var per []int64 // some architectures give a value per layer
		if json.Unmarshal(info[arch+"."+key], &per) == nil {
			for _, v := range per {
				n = max(n, v)
			}
		}
		return n
	}
	layers, heads := number("block_count"), number("attention.head_count")
	kvHeads := number("attention.head_count_kv")
	if kvHeads == 0 {
		kvHeads = heads
	}
	keys, values := number("attention.key_length"), number("attention.value_length")
	if keys == 0 && heads > 0 {
		keys = number("embedding_length") / heads
	}
	if values == 0 {
		values = keys
	}
	if layers <= 0 || kvHeads <= 0 || keys <= 0 {
		return 0
	}
	return layers * kvHeads * (keys + values) * 2
}

// SystemMemory is this machine's RAM in bytes, or 0 where it cannot be read.
func SystemMemory() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if fields := strings.Fields(scanner.Text()); len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, _ := strconv.ParseInt(fields[1], 10, 64)
			return kb * 1024
		}
	}
	return 0
}

// ContextMemory is what a context size takes in the model's cache; 0 when
// the model does not say.
func (m Model) ContextMemory(window int64) int64 { return m.KVBytesPerToken * window }

// SafeContext is the largest context whose cache fits in a quarter of the
// machine's memory, the automatic choice for a local model; 0 when either is
// unknown. Weights, the system and other programs need the rest.
func (m Model) SafeContext(memory int64) int64 {
	if m.KVBytesPerToken <= 0 || memory <= 0 {
		return 0
	}
	return memory / 4 / m.KVBytesPerToken
}

// OnThisMachine says the server at baseURL runs here, so its cache takes this
// machine's memory; a server elsewhere on the network has its own.
func OnThisMachine(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
