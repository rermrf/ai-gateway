package domain

// CacheStats 将缓存读取和写入都计入上下文一次。命中率只统计明确报告读取量的有效输入。
type CacheStats struct {
	ContextTokens    int64 `json:"contextTokens"`
	CacheInputTokens int64 `json:"cacheInputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	CacheSamples     int64 `json:"cacheSamples"`
	CacheHits        int64 `json:"cacheHits"`
}

// CacheStats 以上游协议为准，与客户端入口协议及计费输入量无关。
func (u *UsageLog) CacheStats() CacheStats {
	s := CacheStats{ContextTokens: int64(max(0, u.InputTokens))}
	if u.CacheWriteTokens != nil {
		s.CacheWriteTokens = int64(max(0, *u.CacheWriteTokens))
	}
	var read int64
	if u.CachedTokens != nil {
		read = int64(max(0, *u.CachedTokens))
	}
	switch u.Provider {
	case ProtocolAnthropic:
		s.ContextTokens += read + s.CacheWriteTokens
	case ProtocolOpenAI, ProtocolChat, ProtocolResponses:
		// OpenAI 的输入已包含缓存读取。
	default:
		return s
	}
	if u.CachedTokens == nil || *u.CachedTokens < 0 || u.InputTokens < 0 ||
		(u.CacheWriteTokens != nil && *u.CacheWriteTokens < 0) ||
		s.ContextTokens <= 0 || read > s.ContextTokens {
		return s
	}
	s.CacheInputTokens = s.ContextTokens
	s.CacheReadTokens = read
	s.CacheSamples = 1
	if read > 0 {
		s.CacheHits = 1
	}
	return s
}

// ContextTokens 保持上游的 PromptTokens 不变，避免审计和结算再次加上缓存。
func (u TokenUsage) ContextTokens() int {
	n := u.PromptTokens
	if u.SeparateCache {
		if u.CachedTokens != nil {
			n += max(0, *u.CachedTokens)
		}
		if u.CacheWriteTokens != nil {
			n += max(0, *u.CacheWriteTokens)
		}
	}
	return n
}
