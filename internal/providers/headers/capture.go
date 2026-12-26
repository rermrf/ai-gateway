package headers

import (
	"net/http"
	"strings"

	"ai-gateway/internal/domain"
)

// Capture 只复制候选字段。路由尚未决定，实际透传范围由渠道策略收窄。
// Connection 声明的逐跳字段以及重复的单值字段不参与转发。
func Capture(src http.Header, raw *domain.InboundRequest) {
	hop := make(map[string]bool)
	for _, line := range src.Values("Connection") {
		for _, name := range strings.Split(line, ",") {
			hop[http.CanonicalHeaderKey(strings.TrimSpace(name))] = true
		}
	}
	isWS := strings.EqualFold(src.Get("Upgrade"), "websocket")
	// WebSocket 握手跨多个回合，不把握手时的状态反复带入每一轮。
	raw.CodexTurnState = ""
	if !isWS && raw.Protocol == domain.ProtocolResponses {
		raw.CodexTurnState = CodexTurnState(src)
	}

	raw.Headers = make(map[string]string)
	total := 0
	captureEntry := func(key string, values []string) bool {
		if _, exists := raw.Headers[key]; exists {
			return true
		}
		if isWS && key == "X-Client-Request-Id" {
			return true
		}
		if hop[key] || len(values) != 1 || !allowed(key) || !validValue(values[0]) {
			return true
		}
		entryLen := len(key) + len(values[0])
		if total+entryLen > maxTotalBytes || len(raw.Headers) >= 64 {
			return false
		}
		total += entryLen
		raw.Headers[key] = values[0]
		return true
	}

	// 优先保留已知核心与 Agent 标识头，避免大量自定义 X-* 头挤占配额导致识别失效。
	for _, key := range priorityCaptureHeaders {
		if values, ok := src[key]; ok {
			if !captureEntry(key, values) {
				break
			}
		}
	}
	for key, values := range src {
		if !captureEntry(key, values) {
			break
		}
	}

	if raw.Protocol == domain.ProtocolAnthropic {
		if !hop["Anthropic-Version"] && len(src.Values("Anthropic-Version")) == 1 {
			if v := src.Get("Anthropic-Version"); validValue(v) {
				raw.AnthropicVersion = v
			}
		}
		if !hop["Anthropic-Beta"] {
			if beta := strings.Join(src.Values("Anthropic-Beta"), ","); validValue(beta) {
				raw.Beta = beta
			}
		}
		return
	}
	if !hop["Openai-Beta"] {
		beta := strings.Join(src.Values("OpenAI-Beta"), ",")
		// 网关终止 WS 握手，上游是 HTTP SSE，不协商 WebSocket 传输。
		if isWS {
			var keep []string
			for _, token := range strings.Split(beta, ",") {
				if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(token)), "responses_websockets=") {
					keep = append(keep, token)
				}
			}
			beta = strings.Join(keep, ",")
		}
		if validValue(beta) {
			raw.Beta = beta
		}
	}
}

// CodexTurnState 校验单值、不透明的轮次头，独立于可自定义的透传白名单。
func CodexTurnState(h http.Header) string {
	const name = "X-Codex-Turn-State"
	values := h.Values(name)
	if len(values) != 1 || IsHopByHop(h, name) {
		return ""
	}
	return ValidTurnState(values[0])
}

// ValidTurnState 同时校验 HTTP 头和 WebSocket 当前帧内的轮次值。
func ValidTurnState(state string) string {
	if len(state) > 8192 {
		return ""
	}
	for _, ch := range state {
		if ch < 33 || ch > 126 {
			return ""
		}
	}
	return state
}

// IsHopByHop 判断字段是否被 Connection 指定为逐跳头。
func IsHopByHop(h http.Header, key string) bool {
	for _, line := range h.Values("Connection") {
		for _, token := range strings.Split(line, ",") {
			if strings.EqualFold(strings.TrimSpace(token), key) {
				return true
			}
		}
	}
	return false
}
