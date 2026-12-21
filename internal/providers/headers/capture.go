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
	raw.Headers = make(map[string]string)
	total := 0
	for key, values := range src {
		if hop[key] || len(values) != 1 || !allowed(key) || !validValue(values[0]) {
			continue
		}
		total += len(key) + len(values[0])
		if total > maxTotalBytes || len(raw.Headers) >= 64 {
			raw.Headers = nil
			break
		}
		raw.Headers[key] = values[0]
	}
	if raw.Protocol == domain.ProtocolAnthropic {
		if !hop["Anthropic-Version"] && len(src.Values("Anthropic-Version")) == 1 {
			raw.AnthropicVersion = src.Get("Anthropic-Version")
		}
		if !hop["Anthropic-Beta"] {
			raw.Beta = strings.Join(src.Values("Anthropic-Beta"), ",")
		}
		return
	}
	if !hop["Openai-Beta"] {
		raw.Beta = strings.Join(src.Values("OpenAI-Beta"), ",")
	}
	// 网关终止 WS 握手，上游是 HTTP SSE，不协商 WebSocket 传输。
	if strings.EqualFold(src.Get("Upgrade"), "websocket") {
		var keep []string
		for _, token := range strings.Split(raw.Beta, ",") {
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(token)), "responses_websockets=") {
				keep = append(keep, token)
			}
		}
		raw.Beta = strings.Join(keep, ",")
	}
}
