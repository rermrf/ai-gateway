package headers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

func TestAgentPolicies(t *testing.T) {
	for _, tc := range []struct {
		name, mode, protocol, upstream, ua, origin string
		wantUA, wantCodex, wantClaude              bool
	}{
		{"legacy", "", "responses", "responses", "codex-tui/test", "codex-tui", false, false, false},
		{"minimal", Minimal, "responses", "responses", "codex-tui/test", "codex-tui", false, false, false},
		{"auto codex", Auto, "responses", "responses", "codex-tui/test", "codex-tui", true, true, false},
		{"auto originator", Auto, "responses", "responses", "test-client", "codex_vscode", true, true, false},
		{"auto claude", Auto, "anthropic", "anthropic", "claude-cli/test", "", true, false, true},
		{"ordinary SDK", Auto, "responses", "responses", "python/test", "", false, false, false},
		{"explicit codex", Codex, "responses", "responses", "local/test", "local", true, true, false},
		{"explicit claude", Claude, "anthropic", "anthropic", "local/test", "", true, false, true},
		{"codex to chat", Codex, "responses", "openai", "codex/test", "codex", false, false, false},
		{"messages to responses", Auto, "anthropic", "responses", "claude-cli/test", "", false, false, false},
		{"chat native", Auto, "openai", "openai", "codex/test", "codex", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := domain.ProtocolOpenAI
			if tc.upstream == domain.ProtocolAnthropic {
				kind = tc.upstream
			}
			policy, err := Compile(domain.HeaderPolicy{Mode: tc.mode}, kind)
			require.NoError(t, err)
			source := make(http.Header)
			for k, v := range map[string]string{"user-agent": tc.ua, "originator": tc.origin, "x-client-request-id": "trace", "x-app": "cli", "x-stainless-lang": "js", "x-codex-beta-features": "test", "x-codex-turn-state": "opaque", "x-codex-turn-metadata": "private", "x-other": "extra"} {
				source.Set(k, v)
			}
			for _, beta := range []string{"anthropic-beta", "openai-beta"} {
				source.Add(beta, "a")
				source.Add(beta, "b")
			}
			req := &domain.ChatRequest{Inbound: &domain.InboundRequest{Protocol: tc.protocol}, ChannelType: tc.upstream}
			Capture(source, req.Inbound)
			source.Set("User-Agent", "changed")
			out := make(http.Header)
			policy.Apply(out, req)
			require.Equal(t, tc.wantUA, out.Get("User-Agent") != "")
			if tc.wantUA {
				require.Equal(t, tc.ua, out.Get("User-Agent"))
			}
			require.Equal(t, tc.wantCodex, out.Get("Originator") != "")
			require.Equal(t, tc.wantCodex, out.Get("X-Codex-Beta-Features") != "")
			require.Equal(t, tc.wantClaude, out.Get("X-Stainless-Lang") != "")
			require.Equal(t, tc.wantClaude, out.Get("X-App") != "")
			require.Equal(t, tc.wantUA, out.Get("X-Client-Request-Id") != "")
			for _, k := range []string{"X-Codex-Turn-State", "X-Codex-Turn-Metadata", "X-Other"} {
				require.Empty(t, out.Get(k))
			}
			require.Equal(t, req.IsNative() && kind == domain.ProtocolOpenAI, out.Get("OpenAI-Beta") == "a,b")
			require.Equal(t, req.IsNative() && kind == domain.ProtocolAnthropic, out.Get("Anthropic-Beta") == "a,b")
		})
	}
}

func TestProtectedAndInvalidHeaders(t *testing.T) {
	for _, key := range []string{
		"Authorization", "x-aPi-KeY", "x_Auth_token", "cookie", "Proxy-Authorization", "x-goog-api-key",
		"X-Custom-Secret", "X-Token", "X-Access-Key", "ChatGPT-Account-Id", "OpenAI-Organization", "OpenAI-Project",
		"Connection", "Transfer-Encoding", "Host", "Content-Length", "Content-Type", "Accept", "Accept-Encoding", "Upgrade", "Sec-WebSocket-Key",
		"Forwarded", "X-Forwarded-For", "X-Real-IP", "X-Client-IP", "X-Original-URL", "X-Http-Method-Override",
		"Session-Id", "Thread-Id", "Session_id", "X-Codex-Turn-State", "X-Codex-Installation-Id", "X-Codex-Turn-Metadata", "X-Claude-Code-Session-Id",
		"*", "X-*", "X-Foo\r\n", "X-Invalid Name", "X-Empty:", "X-" + strings.Repeat("a", 100),
	} {
		t.Run(key, func(t *testing.T) {
			_, err := Compile(domain.HeaderPolicy{Mode: Custom, Pass: []string{key}}, "openai")
			require.ErrorIs(t, err, errs.ErrInvalidParameter)
			_, err = Compile(domain.HeaderPolicy{Mode: Auto, Set: []domain.HeaderValue{{Name: key, Value: "private"}}}, "openai")
			require.ErrorIs(t, err, errs.ErrInvalidParameter)
			require.NotContains(t, err.Error(), "private")
			source := make(http.Header)
			source.Set(key, "private")
			raw := &domain.InboundRequest{Protocol: "responses"}
			Capture(source, raw)
			require.Empty(t, raw.Headers)
		})
	}
	for _, cfg := range []domain.HeaderPolicy{
		{Mode: "unknown"}, {Mode: Claude}, {Mode: Auto, Pass: []string{"X-Extra"}},
		{Mode: Custom, Pass: []string{"X-Extra", "x-extra"}}, {Mode: Custom, Pass: []string{"X-App"}},
		{Mode: Custom, Pass: make([]string, 33)},
		{Set: []domain.HeaderValue{{Name: "X-Feature", Value: "1"}, {Name: "x-feature", Value: "2"}}},
		{Set: []domain.HeaderValue{{Name: "X-Feature", Value: "\ntest"}}},
		{Set: []domain.HeaderValue{{Name: "X-Feature", Value: " "}}},
		{Set: []domain.HeaderValue{{Name: "X-Feature", Value: strings.Repeat("a", 2049)}}},
		{Set: []domain.HeaderValue{{Name: "Anthropic-Beta", Value: "x"}}},
	} {
		_, err := Compile(cfg, "openai")
		require.ErrorIs(t, err, errs.ErrInvalidParameter)
	}
}

func TestCustomPolicyPrecedenceAndConnection(t *testing.T) {
	cfg := domain.HeaderPolicy{Mode: Custom, Pass: []string{"User-agent", "x-client-tag", "X-Feature", "X-Duplicate", "X-Hop"},
		Set: []domain.HeaderValue{{Name: "x-feature", Value: " configured "}, {Name: "OpenAI-Beta", Value: "beta2"}}}
	policy, err := Compile(cfg, "openai")
	require.NoError(t, err)
	cfg.Set[0].Value = "modified"
	src := make(http.Header)
	src.Set("Connection", "keep-alive, x-hop")
	src.Set("X-Hop", "local")
	src.Set("X-Feature", "original")
	src.Set("X-Client-Tag", "trace")
	src.Add("X-Duplicate", "a")
	src.Add("X-Duplicate", "b")
	src.Set("OpenAI-Beta", "beta1")
	src.Set("User-Agent", "test")
	req := &domain.ChatRequest{ChannelType: "responses", Inbound: &domain.InboundRequest{Protocol: "responses"}}
	Capture(src, req.Inbound)
	out := make(http.Header)
	policy.Apply(out, req)
	require.Equal(t, http.Header{"X-Feature": {"configured"}, "X-Client-Tag": {"trace"}, "User-Agent": {"test"}, "Openai-Beta": {"beta2"}}, out)
	req.ChannelType = "openai"
	for _, r := range []*domain.ChatRequest{nil, req} {
		out = make(http.Header)
		policy.Apply(out, r)
		require.Equal(t, http.Header{"X-Feature": {"configured"}, "Openai-Beta": {"beta2"}}, out)
	}
}

func TestWebSocketBetaIsNotHTTPNegotiation(t *testing.T) {
	src := make(http.Header)
	src.Set("Upgrade", "websocket")
	src.Set("OpenAI-Beta", "responses_websockets=example,other=1")
	src.Set("X-Client-Request-Id", "ws-handshake-id")
	raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
	Capture(src, raw)
	require.Equal(t, "other=1", raw.Beta)
	require.Empty(t, raw.Headers["X-Client-Request-Id"])
}

func TestCapturePreservesCoreHeadersWhenExtensionHeadersOverflow(t *testing.T) {
	src := make(http.Header)
	src.Set("User-Agent", "codex-tui/0.104.0")
	src.Set("Originator", "codex_cli_rs")
	for i := range 80 {
		src.Set(fmt.Sprintf("X-Trace-Extra-%02d", i), "value")
	}
	raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
	Capture(src, raw)
	require.Equal(t, "codex-tui/0.104.0", raw.Headers["User-Agent"])
	require.Equal(t, "codex_cli_rs", raw.Headers["Originator"])
	require.LessOrEqual(t, len(raw.Headers), 64)
}

func TestCompileForAuthConstraints(t *testing.T) {
	// 普通 API Key 渠道不允许使用 OAuth 专属模式
	for _, mode := range []string{AccountLock, OfficialOnly} {
		_, err := CompileForAuth(domain.HeaderPolicy{Mode: mode}, domain.ProtocolOpenAI, domain.AuthTypeAPIKey)
		require.ErrorIs(t, err, errs.ErrInvalidParameter)
		_, err = CompileForAuth(domain.HeaderPolicy{Mode: mode}, domain.ProtocolAnthropic, "")
		require.ErrorIs(t, err, errs.ErrInvalidParameter)
	}
	// OAuth 渠道允许 account_lock / official_only
	for _, mode := range []string{Auto, AccountLock, OfficialOnly} {
		_, err := CompileForAuth(domain.HeaderPolicy{Mode: mode}, domain.ProtocolOpenAI, domain.AuthTypeOpenAIOAuth)
		require.NoError(t, err)
		_, err = CompileForAuth(domain.HeaderPolicy{Mode: mode}, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
		require.NoError(t, err)
	}
	// OAuth 固定身份头合规校验
	_, err := CompileForAuth(domain.HeaderPolicy{
		Mode: AccountLock,
		Set:  []domain.HeaderValue{{Name: "User-Agent", Value: "OpenAI/Go 1.0"}},
	}, domain.ProtocolOpenAI, domain.AuthTypeOpenAIOAuth)
	require.ErrorIs(t, err, errs.ErrInvalidParameter)

	_, err = CompileForAuth(domain.HeaderPolicy{
		Mode: AccountLock,
		Set:  []domain.HeaderValue{{Name: "Originator", Value: "my-custom-app"}},
	}, domain.ProtocolOpenAI, domain.AuthTypeOpenAIOAuth)
	require.ErrorIs(t, err, errs.ErrInvalidParameter)

	_, err = CompileForAuth(domain.HeaderPolicy{
		Mode: AccountLock,
		Set:  []domain.HeaderValue{{Name: "User-Agent", Value: "Anthropic/Go 1.0"}},
	}, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
	require.ErrorIs(t, err, errs.ErrInvalidParameter)

	// 合规的官方固定画像通过校验
	_, err = CompileForAuth(domain.HeaderPolicy{
		Mode: AccountLock,
		Set:  []domain.HeaderValue{{Name: "User-Agent", Value: "codex_cli_rs/0.105.0 (Linux; x86_64)"}, {Name: "Originator", Value: "codex_cli_rs"}},
	}, domain.ProtocolOpenAI, domain.AuthTypeOpenAIOAuth)
	require.NoError(t, err)

	_, err = CompileForAuth(domain.HeaderPolicy{
		Mode: AccountLock,
		Set:  []domain.HeaderValue{{Name: "User-Agent", Value: "claude-cli/2.1.50 (external, cli)"}, {Name: "X-Stainless-Os", Value: "Linux"}},
	}, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
	require.NoError(t, err)
}

func TestApplyOAuthProtectsIdentityFromNonOfficialSDK(t *testing.T) {
	claudeDefaults := []domain.HeaderValue{
		{Name: "User-Agent", Value: "claude-cli/2.1.0 (external, cli)"},
		{Name: "X-App", Value: "cli"},
		{Name: "Anthropic-Version", Value: "2023-06-01"},
		{Name: "X-Stainless-Lang", Value: "js"},
		{Name: "X-Stainless-Runtime", Value: "node"},
		{Name: "X-Stainless-Os", Value: "MacOS"},
		{Name: "X-Stainless-Arch", Value: "arm64"},
	}

	// Go SDK 发往 Claude OAuth 渠道，在任何模式下都绝不能用 Anthropic/Go 或 X-Stainless-Lang: go 覆盖默认画像
	for _, mode := range []string{Auto, AccountLock, Claude, Minimal, Custom} {
		t.Run("go-sdk-"+mode, func(t *testing.T) {
			cfg := domain.HeaderPolicy{Mode: mode}
			if mode == Custom {
				cfg.Pass = []string{"User-Agent", "X-Stainless-Lang", "X-Custom-Tag"}
			}
			policy, err := CompileForAuth(cfg, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
			require.NoError(t, err)

			src := make(http.Header)
			src.Set("User-Agent", "Anthropic/Go 1.2.0")
			src.Set("X-Stainless-Lang", "go")
			src.Set("X-Stainless-Runtime", "go")
			src.Set("X-Stainless-Os", "Linux")
			src.Set("X-Custom-Tag", "from-go")
			src.Set("Anthropic-Version", "2023-06-01")
			src.Set("Anthropic-Beta", "prompt-caching-2024-07-31")

			raw := &domain.InboundRequest{Protocol: domain.ProtocolAnthropic}
			Capture(src, raw)
			req := &domain.ChatRequest{ChannelType: domain.ProtocolAnthropic, Inbound: raw}

			out := make(http.Header)
			policy.ApplyOAuth(out, req, domain.ProtocolAnthropic, claudeDefaults)
			require.Equal(t, "claude-cli/2.1.0 (external, cli)", out.Get("User-Agent"))
			require.Equal(t, "cli", out.Get("X-App"))
			require.Equal(t, "js", out.Get("X-Stainless-Lang"))
			require.Equal(t, "node", out.Get("X-Stainless-Runtime"))
			require.Equal(t, "MacOS", out.Get("X-Stainless-Os"))
			require.Equal(t, "prompt-caching-2024-07-31", out.Get("Anthropic-Beta"))
			if mode == Custom {
				require.Equal(t, "from-go", out.Get("X-Custom-Tag"))
			}
		})
	}

	// 真实 Claude Code CLI：auto 整组替换不混拼；account_lock 锁死账号画像但保留协议 beta
	src := make(http.Header)
	src.Set("User-Agent", "claude-cli/2.2.0 (external, cli)")
	src.Set("X-App", "cli")
	src.Set("X-Stainless-Lang", "js")
	src.Set("X-Stainless-Os", "Linux")
	src.Set("Anthropic-Beta", "interleaved-thinking-2025-05-14")
	raw := &domain.InboundRequest{Protocol: domain.ProtocolAnthropic}
	Capture(src, raw)
	req := &domain.ChatRequest{ChannelType: domain.ProtocolAnthropic, Inbound: raw}

	autoPolicy, err := CompileForAuth(domain.HeaderPolicy{Mode: Auto}, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
	require.NoError(t, err)
	outAuto := make(http.Header)
	autoPolicy.ApplyOAuth(outAuto, req, domain.ProtocolAnthropic, claudeDefaults)
	require.Equal(t, "claude-cli/2.2.0 (external, cli)", outAuto.Get("User-Agent"))
	require.Equal(t, "Linux", outAuto.Get("X-Stainless-Os"))
	// 整组替换后不应残留默认画像里的 X-Stainless-Arch
	require.Empty(t, outAuto.Get("X-Stainless-Arch"))
	require.Equal(t, "interleaved-thinking-2025-05-14", outAuto.Get("Anthropic-Beta"))

	lockPolicy, err := CompileForAuth(domain.HeaderPolicy{Mode: AccountLock}, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
	require.NoError(t, err)
	outLock := make(http.Header)
	lockPolicy.ApplyOAuth(outLock, req, domain.ProtocolAnthropic, claudeDefaults)
	require.Equal(t, "claude-cli/2.1.0 (external, cli)", outLock.Get("User-Agent"))
	require.Equal(t, "MacOS", outLock.Get("X-Stainless-Os"))
	require.Equal(t, "arm64", outLock.Get("X-Stainless-Arch"))
	require.Equal(t, "interleaved-thinking-2025-05-14", outLock.Get("Anthropic-Beta"))
}

func TestCodexTurnStateCapture(t *testing.T) {
	for _, tc := range []struct {
		headers http.Header
		want    string
	}{
		{http.Header{"X-Codex-Turn-State": {"opaque"}}, "opaque"},
		{http.Header{"X-Codex-Turn-State": {"opaque", "other"}}, ""},
		{http.Header{"X-Codex-Turn-State": {"opaque"}, "Connection": {"close, X-Codex-Turn-State"}}, ""},
		{http.Header{"X-Codex-Turn-State": {"opaque"}, "Upgrade": {"websocket"}}, ""},
		{http.Header{"X-Codex-Turn-State": {"bad\r\nvalue"}}, ""},
		{http.Header{"X-Codex-Turn-State": {strings.Repeat("x", 8193)}}, ""},
	} {
		req := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
		Capture(tc.headers, req)
		require.Equal(t, tc.want, req.CodexTurnState)
		require.Empty(t, req.Headers)
	}
}
