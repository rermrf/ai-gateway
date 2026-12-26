package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"ai-gateway/internal/domain"
)

// 按选定渠道的真实账号、绑定版本与租户隔离。OAuth 刷新不会改变作用域。
// 即使路由只有一个候选或未启用 Redis 粘性，也要维护上游会话。
func (g *gatewayService) prepareCodex(ctx context.Context, req *domain.ChatRequest, node *providerNode) {
	req.Codex = domain.CodexRouting{}
	meta := req.Scheduling
	if node.quotaKey == "" || node.providerType != domain.ProtocolOpenAI || !req.IsNative() ||
		req.ChannelType != domain.ProtocolResponses || meta.UserID <= 0 || meta.APIKeyID <= 0 {
		return
	}
	var group int64
	if meta.Group != nil {
		group = meta.Group.ID
	}
	namespace, _ := json.Marshal([]any{"codex-v1", meta.UserID, meta.APIKeyID, group, node.fingerprint, node.bindingID})
	scope := uuid.NewHash(sha256.New(), uuid.NameSpaceOID, namespace, 8)
	isolate := func(id string) string {
		if id == "" {
			return ""
		}
		return uuid.NewHash(sha256.New(), scope, []byte(id), 8).String()
	}

	// 显式空键不自动补齐。不能用每次都不同的 request_id，也不把整把密钥合并为一个会话。
	raw, supplied := req.Responses["prompt_cache_key"]
	var key string
	if supplied {
		_ = json.Unmarshal(raw, &key)
		key = strings.TrimSpace(key)
	}
	session, thread := meta.SessionID, meta.ThreadID
	if raw := req.Responses["client_metadata"]; len(raw) != 0 && (session == "" || thread == "") {
		var ids struct {
			Session string `json:"session_id"`
			Thread  string `json:"thread_id"`
		}
		if json.Unmarshal(raw, &ids) == nil {
			if session == "" && len(ids.Session) <= 256 {
				session = strings.TrimSpace(ids.Session)
			}
			if thread == "" && len(ids.Thread) <= 256 {
				thread = strings.TrimSpace(ids.Thread)
			}
		}
	}
	if session == "" {
		session = key
	}
	if session == "" {
		session = thread
	}
	if session == "" {
		return
	}
	if !supplied {
		key = session
	}
	req.Codex = domain.CodexRouting{SessionID: isolate(session), ThreadID: isolate(thread), CacheKey: isolate(key)}
	if state := req.Inbound.CodexTurnState; state != "" && g.store.KnowsCodexTurn(ctx, codexTurnDigest(req, state)) {
		req.Codex.TurnState = state
	}
}

func codexTurnDigest(req *domain.ChatRequest, state string) [32]byte {
	c := req.Codex
	data, _ := json.Marshal([]any{"turn", req.Model, c.SessionID, c.ThreadID, c.CacheKey, state})
	return sha256.Sum256(data)
}

// 失败的尝试不能给下一渠道提供轮次状态，也不计入成功请求的前缀观测。
func (g *gatewayService) observeCodex(ctx context.Context, req *domain.ChatRequest) {
	c := req.Codex
	if c.SessionID == "" {
		return
	}
	if c.ResponseTurnState != "" {
		g.store.RememberCodexTurn(ctx, codexTurnDigest(req, c.ResponseTurnState))
	}
	data, _ := json.Marshal([]string{"prefix", req.Model, c.SessionID, c.ThreadID})
	state := g.store.ObservePrefix(sha256.Sum256(data), c.Prefix)
	g.meter.CodexCache(req.ChannelID, state, c.TurnState != "", req.Inbound.CodexTurnState != "")
}
