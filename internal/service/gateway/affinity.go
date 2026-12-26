package gateway

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/redislease"
)

func (g *gatewayService) affinity(req *domain.ChatRequest, plan routePlan) (redislease.Affinity, bool) {
	cfg := g.settings()
	if !cfg.Enabled || !g.store.Available() || req.Scheduling.APIKeyID <= 0 || req.Scheduling.UserID <= 0 {
		return redislease.Affinity{}, false
	}
	scope := "prefix"
	mode, ttl := cfg.Mode, time.Duration(cfg.TTL)*time.Second
	lifetime, granularity := cfg.MaxLifetime, cfg.Scope
	if plan.pool != nil {
		group := plan.pool.group
		if !group.StickyEnabled {
			return redislease.Affinity{}, false
		}
		scope = strconv.FormatInt(group.ID, 10)
		if group.StickyMaxLifetime != nil {
			lifetime = *group.StickyMaxLifetime
		}
		if group.StickyScope != "" {
			granularity = group.StickyScope
		}
		if group.StickyMode != "" {
			mode = group.StickyMode
		}
		if group.StickyTTL > 0 {
			ttl = time.Duration(group.StickyTTL) * time.Second
		}
	} else if !cfg.Prefix || !plan.prefix || len(plan.nodes) < 2 {
		return redislease.Affinity{}, false
	}
	meta := req.Scheduling
	session, source := meta.SessionID, "session"
	switch granularity {
	case "api_key":
		session, source = "", "key"
	case "thread":
		if meta.ThreadID != "" {
			session, source = meta.ThreadID, "thread"
		}
	}
	if session == "" && source != "key" && cfg.PromptCacheKey {
		fields := req.Responses
		if fields == nil && req.Inbound != nil {
			fields = req.Inbound.Fields
		}
		if v := fields["prompt_cache_key"]; len(v) > 0 && len(v) <= 1024 {
			_ = json.Unmarshal(v, &session)
			source = "cache"
		}
	}
	if session == "" {
		if source != "key" && !cfg.APIKeyFallback {
			return redislease.Affinity{}, false
		}
		source = "key"
	}
	var groupID int64
	if meta.Group != nil {
		groupID = meta.Group.ID
	}
	data, _ := json.Marshal([]any{groupID, scope, meta.UserID, meta.APIKeyID, meta.Protocol, req.Model, source, session})
	return redislease.Affinity{Key: fmt.Sprintf("%x", sha256.Sum256(data)), TTL: ttl, MaxLifetime: time.Duration(lifetime) * time.Second}, mode == "strict"
}

func (n *providerNode) binding() string {
	return strconv.FormatInt(n.channelID, 10) + ":" + n.fingerprint
}

// 与渠道粘性独立，审计仅记录固定前缀是否改变。没有明确的会话就不比较不同请求。
func (g *gatewayService) observeClaudePrefix(req *domain.ChatRequest, node *providerNode) {
	if req.ClaudePrefix == ([32]byte{}) {
		return
	}
	meta := req.Scheduling
	req.ClaudePrefixStatus = "unknown"
	if meta.UserID <= 0 || meta.APIKeyID <= 0 || meta.SessionID == "" {
		return
	}
	var groupID int64
	if meta.Group != nil {
		groupID = meta.Group.ID
	}
	scope, _ := json.Marshal([]any{"claude-prefix", meta.UserID, meta.APIKeyID, groupID, node.quotaKey, node.bindingID, req.ChannelFingerprint, meta.Protocol, req.Model, meta.SessionID, meta.ThreadID})
	req.ClaudePrefixStatus = g.store.ObservePrefix(sha256.Sum256(scope), req.ClaudePrefix)
}
