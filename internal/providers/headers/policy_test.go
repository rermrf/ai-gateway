package headers

import (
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
	raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
	Capture(src, raw)
	require.Equal(t, "other=1", raw.Beta)
}
