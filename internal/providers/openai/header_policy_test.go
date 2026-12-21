package openai

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers/headers"
)

func TestSubscriptionHeaderPolicy(t *testing.T) {
	policy, err := headers.Compile(domain.HeaderPolicy{Mode: headers.Auto, Set: []domain.HeaderValue{{Name: "X-App-Name", Value: "gateway"}}}, domain.ProtocolOpenAI)
	require.NoError(t, err)
	p := NewSubscriptionProvider("", nil, nil, logger.NewNopLogger(), "").WithHeaderPolicy(policy)
	raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
	src := make(http.Header)
	src.Set("User-Agent", "codex-tui/test")
	src.Set("Originator", "codex-tui")
	src.Set("Authorization", "Bearer client")
	src.Set("ChatGPT-Account-Id", "client")
	headers.Capture(src, raw)
	req := &domain.ChatRequest{ChannelType: domain.ProtocolResponses, Inbound: raw}
	r := httptest.NewRequest("POST", "/responses", nil)
	p.setSubscriptionHeaders(r, &AuthCredential{AccountID: "account", AccessToken: "provider"}, req, true, true)
	require.Equal(t, "codex-tui/test", r.UserAgent())
	require.Equal(t, "codex-tui", r.Header.Get("originator"))
	require.Equal(t, "gateway", r.Header.Get("X-App-Name"))
	require.Equal(t, "Bearer provider", r.Header.Get("Authorization"))
	require.Equal(t, "account", r.Header.Get("ChatGPT-Account-Id"))
	require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
}
