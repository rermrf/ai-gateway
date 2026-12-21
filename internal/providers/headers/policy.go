// Package headers 管理渠道请求头白名单和非敏感固定值。
package headers

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

const (
	Auto          = "auto"
	Minimal       = "minimal"
	Codex         = "codex"
	Claude        = "claude_code"
	Custom        = "custom"
	maxEntries    = 32
	maxValueBytes = 2048
	maxTotalBytes = 16 << 10
)

// 不含会话、安装标识和工作区元数据。这里只转发客户端实际提供的值。
var codexHeaders = []string{"User-Agent", "Originator", "X-Client-Request-Id", "X-Codex-Beta-Features", "X-Openai-Subagent"}
var claudeHeaders = []string{
	"User-Agent", "X-App", "X-Client-Request-Id", "X-Stainless-Lang", "X-Stainless-Package-Version",
	"X-Stainless-Runtime", "X-Stainless-Runtime-Version", "X-Stainless-Os", "X-Stainless-Arch",
	"X-Stainless-Retry-Count", "X-Stainless-Timeout", "X-Stainless-Helper-Method",
}

// Policy 在渠道加载时编译，只读且不引用表单的切片。零值仍应用基础协议头。
type Policy struct {
	mode string
	pass []string
	set  []domain.HeaderValue
}

func invalid(msg string) error {
	return errs.New(errs.CodeInvalidParameter, msg)
}

func Compile(cfg domain.HeaderPolicy, kind string) (Policy, error) {
	p := Policy{mode: cfg.Mode}
	switch cfg.Mode {
	case "", Minimal, Auto, Custom:
	case Codex:
		if kind != domain.ProtocolOpenAI {
			return Policy{}, invalid("Codex 请求头仅适用于 OpenAI Responses 渠道")
		}
	case Claude:
		if kind != domain.ProtocolAnthropic {
			return Policy{}, invalid("Claude Code 请求头仅适用于 Anthropic 渠道")
		}
	default:
		return Policy{}, invalid("无效的请求头策略")
	}
	if len(cfg.Pass) > 0 && cfg.Mode != Custom {
		return Policy{}, invalid("仅自定义策略支持指定透传请求头")
	}
	if len(cfg.Pass)+len(cfg.Set) > maxEntries {
		return Policy{}, invalid("请求头规则总数不能超过 32 条")
	}
	seen := make(map[string]bool)
	for i, name := range cfg.Pass {
		key := http.CanonicalHeaderKey(name)
		if !allowed(key) || !matchesProvider(key, kind) || seen[key] {
			return Policy{}, invalid(fmt.Sprintf("第 %d 个透传名称无效、重复或受保护", i+1))
		}
		seen[key] = true
		p.pass = append(p.pass, key)
	}
	clear(seen)
	total := 0
	for i, entry := range cfg.Set {
		key := http.CanonicalHeaderKey(entry.Name)
		protocolHeader := key == "Openai-Beta" || key == "Anthropic-Version" || key == "Anthropic-Beta"
		if (!allowed(key) && !protocolHeader) || !matchesProvider(key, kind) || seen[key] {
			return Policy{}, invalid(fmt.Sprintf("第 %d 个固定请求头名称无效、重复或受保护", i+1))
		}
		value := strings.TrimSpace(entry.Value)
		total += len(key) + len(value)
		if value == "" || !validValue(entry.Value) {
			return Policy{}, invalid(fmt.Sprintf("第 %d 个固定值不能为空或含控制字符，每项最多 2 KB", i+1))
		}
		if total > maxTotalBytes {
			return Policy{}, invalid("固定请求头合计最多 16 KB")
		}
		seen[key] = true
		p.set = append(p.set, domain.HeaderValue{Name: key, Value: value})
	}
	return p, nil
}

func matchesProvider(name, kind string) bool {
	switch {
	case name == "Openai-Beta", name == "Originator", strings.HasPrefix(name, "X-Codex-"), strings.HasPrefix(name, "X-Openai-"):
		return kind == domain.ProtocolOpenAI
	case strings.HasPrefix(name, "Anthropic-"), name == "X-App", strings.HasPrefix(name, "X-Stainless-"):
		return kind == domain.ProtocolAnthropic
	default:
		return true
	}
}

// Apply 在填入渠道凭据前执行。模型探测、后台轮询等无客户端的请求仅使用固定值。
func (p Policy) Apply(dst http.Header, req *domain.ChatRequest) {
	if req != nil && req.IsNative() {
		raw := req.Inbound
		if raw.Protocol == domain.ProtocolAnthropic {
			if raw.AnthropicVersion != "" {
				dst.Set("Anthropic-Version", raw.AnthropicVersion)
			}
			if raw.Beta != "" {
				dst.Set("Anthropic-Beta", raw.Beta)
			}
		} else if raw.Beta != "" {
			dst.Set("OpenAI-Beta", raw.Beta)
		}
		for _, key := range p.names(raw) {
			if value := raw.Headers[key]; value != "" && matchesProtocol(key, raw.Protocol) {
				dst.Set(key, value)
			}
		}
	}
	for _, entry := range p.set {
		if req == nil || matchesProtocol(entry.Name, req.ChannelType) {
			dst.Set(entry.Name, entry.Value)
		}
	}
}

func matchesProtocol(key, protocol string) bool {
	if key == "Originator" || strings.HasPrefix(key, "X-Codex-") || strings.HasPrefix(key, "X-Openai-") {
		return protocol == domain.ProtocolResponses
	}
	if protocol == domain.ProtocolResponses {
		protocol = domain.ProtocolOpenAI
	}
	return matchesProvider(key, protocol)
}

func (p Policy) names(raw *domain.InboundRequest) []string {
	if p.mode == Custom {
		return p.pass
	}
	ua := strings.ToLower(raw.Headers["User-Agent"])
	switch raw.Protocol {
	case domain.ProtocolResponses:
		if p.mode == Codex || (p.mode == Auto && (isCodex(ua) || isCodex(strings.ToLower(raw.Headers["Originator"])))) {
			return codexHeaders
		}
	case domain.ProtocolAnthropic:
		if p.mode == Claude || (p.mode == Auto && (strings.HasPrefix(ua, "claude-cli/") || strings.HasPrefix(ua, "claude-code/"))) {
			return claudeHeaders
		}
	}
	return nil
}

func isCodex(value string) bool {
	name, _, _ := strings.Cut(value, "/")
	return name == "codex" || strings.HasPrefix(name, "codex_") || strings.HasPrefix(name, "codex-") || strings.HasPrefix(name, "codex ")
}

// 只接受明确的通用名称、已知 Agent 头和非敏感 X- 扩展。禁止下划线等代理别名。
func allowed(key string) bool {
	if key == "Accept-Language" || key == "Http-Referer" || slices.Contains(codexHeaders, key) || slices.Contains(claudeHeaders, key) {
		return true
	}
	if !strings.HasPrefix(key, "X-") || len(key) < 3 || len(key) > 100 || strings.Contains(key, "--") {
		return false
	}
	for _, c := range key {
		valid := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
		if !valid {
			return false
		}
	}
	for _, prefix := range []string{
		"X-Codex-", "X-Claude-", "X-Openai-", "X-Anthropic-", "X-Oai-", "X-Stainless-",
		"X-Forward", "X-Real-", "X-Original-", "X-Proxy-", "X-Envoy-", "X-Http-", "X-Rewrite-",
		"X-Amz-", "X-Goog-", "X-Internal-", "X-Accel-", "X-Csrf-", "X-Xsrf-",
	} {
		if strings.HasPrefix(key, prefix) {
			return false
		}
	}
	lower := strings.ToLower(key)
	for _, part := range []string{
		"auth", "cookie", "token", "secret", "key", "password", "credential", "signature",
		"session", "account", "conversation", "thread", "attestation", "cert", "-ip", "remote-addr",
	} {
		if strings.Contains(lower, part) {
			return false
		}
	}
	return true
}

func validValue(value string) bool {
	if len(value) > maxValueBytes {
		return false
	}
	for i := range len(value) {
		if value[i] < 32 || value[i] == 127 {
			return false
		}
	}
	return true
}
