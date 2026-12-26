package scheduling

import (
	"context"
	"encoding/hex"
	"sync"
	"time"
)

const digestTTL = 30 * time.Minute

// 只保存摘要。轮次归属跨实例共享，前缀变化只用于本机观测。
type digestCache struct {
	mu      sync.Mutex
	entries map[[32]byte]digestEntry
}

type digestEntry struct {
	prefix [32]byte
	until  time.Time
}

func (c *digestCache) lookup(key [32]byte, update *[32]byte) ([32]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	prev, found := c.entries[key]
	if update != nil {
		if c.entries == nil {
			c.entries = make(map[[32]byte]digestEntry)
		}
		// 这些都是可丢弃的提示。限制内存，未命中时继续正常推理。
		if !found && len(c.entries) >= 8192 {
			for k := range c.entries {
				delete(c.entries, k)
				break
			}
		}
		c.entries[key] = digestEntry{prefix: *update, until: now.Add(digestTTL)}
	}
	return prev.prefix, found && now.Before(prev.until)
}

func (s *Store) ObservePrefix(scope, digest [32]byte) string {
	prev, found := s.prefixes.lookup(scope, &digest)
	if !found {
		return "first"
	}
	if prev == digest {
		return "same"
	}
	return "changed"
}

func codexTurnKey(key [32]byte) string {
	return prefix + "codex-turn:" + hex.EncodeToString(key[:])
}

func (s *Store) RememberCodexTurn(ctx context.Context, key [32]byte) {
	s.codex.lookup(key, &[32]byte{})
	if s.Available() {
		ctx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		// 写入失败时仍能用本机的归属记录。
		_ = s.client.Set(ctx, codexTurnKey(key), 1, digestTTL).Err()
	}
}

func (s *Store) KnowsCodexTurn(ctx context.Context, key [32]byte) bool {
	if _, ok := s.codex.lookup(key, nil); ok {
		return true
	}
	if !s.Available() {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	n, err := s.client.Exists(ctx, codexTurnKey(key)).Result()
	return err == nil && n == 1
}
