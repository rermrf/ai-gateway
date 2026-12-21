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
	AccountLock   = "account_lock"
	OfficialOnly  = "official_only"
	maxEntries    = 32
	maxValueBytes = 2048
	maxTotalBytes = 16 << 10
)

// 不含会话、安装标识和工作区元数据。这里只转发客户端实际提供的值。
var codexHeaders = []string{"User-Agent", "Originator", "X-Client-Request-Id", "X-Codex-Beta-Features", "X-Openai-Subagent"}
var codexIdentityHeaders = []string{"User-Agent", "Originator"}
var codexFunctionalHeaders = []string{"X-Client-Request-Id", "X-Codex-Beta-Features", "X-Openai-Subagent"}

var claudeStainlessHeaders = []string{
	"X-Stainless-Lang", "X-Stainless-Package-Version",
	"X-Stainless-Runtime", "X-Stainless-Runtime-Version", "X-Stainless-Os", "X-Stainless-Arch",
	"X-Stainless-Retry-Count", "X-Stainless-Timeout", "X-Stainless-Helper-Method",
}
var claudeHeaders = append([]string{"User-Agent", "X-App", "X-Client-Request-Id"}, claudeStainlessHeaders...)
var claudeIdentityHeaders = append([]string{"User-Agent", "X-App"}, claudeStainlessHeaders...)
var claudeFunctionalHeaders = []string{"X-Client-Request-Id"}

var priorityCaptureHeaders = []string{
	"User-Agent", "Originator", "X-App", "X-Client-Request-Id",
	"X-Codex-Beta-Features", "X-Openai-Subagent",
	"X-Stainless-Lang", "X-Stainless-Package-Version",
	"X-Stainless-Runtime", "X-Stainless-Runtime-Version", "X-Stainless-Os", "X-Stainless-Arch",
	"X-Stainless-Retry-Count", "X-Stainless-Timeout", "X-Stainless-Helper-Method",
	"Accept-Language", "Http-Referer",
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
	case "", Minimal, Auto, Custom, AccountLock, OfficialOnly:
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

// CompileForAuth 在基础策略编译上增加认证方式约束（如 OAuth 专属模式与身份头合规检查）。
func CompileForAuth(cfg domain.HeaderPolicy, kind, authType string) (Policy, error) {
	p, err := Compile(cfg, kind)
	if err != nil {
		return Policy{}, err
	}
	isOAuth := authType == domain.AuthTypeOpenAIOAuth || authType == domain.AuthTypeAnthropicOAuth
	if !isOAuth {
		if cfg.Mode == AccountLock || cfg.Mode == OfficialOnly {
			return Policy{}, invalid("仅 OAuth 订阅渠道支持该请求头策略")
		}
		return p, nil
	}
	for _, entry := range p.set {
		switch authType {
		case domain.AuthTypeOpenAIOAuth:
			if (entry.Name == "User-Agent" || entry.Name == "Originator") && !IsCodexIdentityValue(entry.Value) {
				return Policy{}, invalid("OpenAI OAuth 渠道固定的 User-Agent / Originator 必须符合 Codex 规范")
			}
		case domain.AuthTypeAnthropicOAuth:
			if entry.Name == "User-Agent" && !IsClaudeCodeUA(entry.Value) {
				return Policy{}, invalid("Anthropic OAuth 渠道固定的 User-Agent 必须以 claude-cli/ 或 claude-code/ 开头")
			}
		}
	}
	return p, nil
}

// Mode 返回编译后的策略模式名称。
func (p Policy) Mode() string {
	return p.mode
}

// RequiresOfficialClient 返回该策略是否只允许对应官方 CLI 客户端访问。
func (p Policy) RequiresOfficialClient() bool {
	return p.mode == OfficialOnly
}

// AllowsRequest 判断入站请求是否满足当前渠道策略的客户端准入要求。
func (p Policy) AllowsRequest(req *domain.ChatRequest, providerType string) bool {
	if p.mode != OfficialOnly {
		return true
	}
	switch providerType {
	case domain.ProtocolOpenAI:
		return IsOfficialCodex(req)
	case domain.ProtocolAnthropic:
		return IsOfficialClaudeCode(req)
	default:
		return false
	}
}

// IsOfficialCodex 判断入站请求是否为原生 Responses 协议下的官方 Codex 客户端。
func IsOfficialCodex(req *domain.ChatRequest) bool {
	if req == nil || req.Inbound == nil || req.Inbound.Protocol != domain.ProtocolResponses {
		return false
	}
	return IsCodexIdentityValue(req.Inbound.Headers["User-Agent"]) || IsCodexIdentityValue(req.Inbound.Headers["Originator"])
}

// IsOfficialClaudeCode 判断入站请求是否为原生 Anthropic 协议下的官方 Claude Code 客户端。
func IsOfficialClaudeCode(req *domain.ChatRequest) bool {
	if req == nil || req.Inbound == nil || req.Inbound.Protocol != domain.ProtocolAnthropic {
		return false
	}
	return IsClaudeCodeUA(req.Inbound.Headers["User-Agent"])
}

// IsCodexIdentityValue 判断 User-Agent 或 Originator 是否符合 Codex CLI/插件标识前缀。
func IsCodexIdentityValue(value string) bool {
	return isCodex(strings.ToLower(strings.TrimSpace(value)))
}

// IsClaudeCodeUA 判断 User-Agent 是否符合 Claude Code CLI 标识前缀。
func IsClaudeCodeUA(value string) bool {
	return isClaudeCodeUA(strings.ToLower(strings.TrimSpace(value)))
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

// ApplyOAuth 为 OAuth 订阅渠道安全组装出站请求头：
// 1. 先填充完整的官方默认画像（defaults），杜绝裸 Go-http-client 或缺失 SDK 头；
// 2. 仅当同协议原生请求识别为真实官方 CLI 且策略非锁定模式时，才整组替换为客户端身份头；
// 3. 普通 SDK（如 Go/Python SDK）或跨协议请求永远不会用自身 UA / X-Stainless-* 覆写官方画像；
// 4. 合法协议版本、Beta 与功能头在同协议请求下保持透传，渠道固定头最后覆写。
func (p Policy) ApplyOAuth(dst http.Header, req *domain.ChatRequest, providerType string, defaults []domain.HeaderValue) {
	for _, entry := range defaults {
		if entry.Name != "" && entry.Value != "" {
			dst.Set(entry.Name, entry.Value)
		}
	}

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

		official := false
		switch providerType {
		case domain.ProtocolOpenAI:
			official = IsOfficialCodex(req)
		case domain.ProtocolAnthropic:
			official = IsOfficialClaudeCode(req)
		}

		switch p.mode {
		case AccountLock, Minimal, "":
			// 锁定模式仅透传协议功能头，不透传任何客户端身份/环境头。
			if p.mode == AccountLock {
				p.applyFunctionalHeaders(dst, raw, providerType)
			}
		case Auto, OfficialOnly, Codex, Claude:
			if official {
				p.applyOfficialIdentityHeaders(dst, raw, providerType)
				p.applyFunctionalHeaders(dst, raw, providerType)
			}
		case Custom:
			if official {
				hasClientStainless := providerType == domain.ProtocolAnthropic && hasAnyHeader(raw.Headers, claudeStainlessHeaders) && hasAnyPass(p.pass, claudeStainlessHeaders)
				if hasClientStainless {
					for _, k := range claudeStainlessHeaders {
						dst.Del(k)
					}
				}
			}
			for _, key := range p.pass {
				value := raw.Headers[key]
				if value == "" || !matchesProtocol(key, raw.Protocol) {
					continue
				}
				if isOAuthIdentityHeader(key, providerType) && !official {
					continue
				}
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

func (p Policy) applyOfficialIdentityHeaders(dst http.Header, raw *domain.InboundRequest, providerType string) {
	switch providerType {
	case domain.ProtocolOpenAI:
		for _, key := range codexIdentityHeaders {
			if value := raw.Headers[key]; value != "" && matchesProtocol(key, raw.Protocol) {
				dst.Set(key, value)
			}
		}
	case domain.ProtocolAnthropic:
		if value := raw.Headers["User-Agent"]; value != "" {
			dst.Set("User-Agent", value)
		}
		if value := raw.Headers["X-App"]; value != "" {
			dst.Set("X-App", value)
		}
		// 客户端自带 Stainless SDK 头时整组替换，避免默认画像与客户端版本/OS 混拼。
		if hasAnyHeader(raw.Headers, claudeStainlessHeaders) {
			for _, key := range claudeStainlessHeaders {
				dst.Del(key)
			}
			for _, key := range claudeStainlessHeaders {
				if value := raw.Headers[key]; value != "" {
					dst.Set(key, value)
				}
			}
		}
	}
}

func (p Policy) applyFunctionalHeaders(dst http.Header, raw *domain.InboundRequest, providerType string) {
	var keys []string
	switch providerType {
	case domain.ProtocolOpenAI:
		keys = codexFunctionalHeaders
	case domain.ProtocolAnthropic:
		keys = claudeFunctionalHeaders
	}
	for _, key := range keys {
		if value := raw.Headers[key]; value != "" && matchesProtocol(key, raw.Protocol) {
			dst.Set(key, value)
		}
	}
}

func isOAuthIdentityHeader(key, providerType string) bool {
	switch providerType {
	case domain.ProtocolOpenAI:
		return slices.Contains(codexIdentityHeaders, key)
	case domain.ProtocolAnthropic:
		return slices.Contains(claudeIdentityHeaders, key)
	default:
		return false
	}
}

func hasAnyHeader(m map[string]string, keys []string) bool {
	for _, key := range keys {
		if m[key] != "" {
			return true
		}
	}
	return false
}

func hasAnyPass(pass, keys []string) bool {
	for _, key := range pass {
		if slices.Contains(keys, key) {
			return true
		}
	}
	return false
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
		if p.mode == Claude || (p.mode == Auto && isClaudeCodeUA(ua)) {
			return claudeHeaders
		}
	}
	return nil
}

func isClaudeCodeUA(ua string) bool {
	return strings.HasPrefix(ua, "claude-cli/") || strings.HasPrefix(ua, "claude-code/")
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
