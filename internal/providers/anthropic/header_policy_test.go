package anthropic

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
	policy, err := headers.Compile(domain.HeaderPolicy{Mode: headers.Auto, Set: []domain.HeaderValue{{Name: "Anthropic-Beta", Value: "configured,required"}}}, domain.ProtocolAnthropic)
	require.NoError(t, err)
	p := NewSubscriptionProvider("", nil, nil, logger.NewNopLogger(), SubscriptionOptions{OAuthBeta: "required"}).WithHeaderPolicy(policy)
	raw := &domain.InboundRequest{Protocol: domain.ProtocolAnthropic}
	src := make(http.Header)
	src.Set("User-Agent", "claude-cli/test")
	src.Set("X-Stainless-Lang", "js")
	src.Set("Anthropic-Beta", "client")
	src.Set("X-Api-Key", "client")
	headers.Capture(src, raw)
	req := &domain.ChatRequest{ChannelType: domain.ProtocolAnthropic, Inbound: raw}
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	p.setSubscriptionHeaders(r, &AuthCredential{AccessToken: "provider"}, req, true, false)
	require.Equal(t, "claude-cli/test", r.UserAgent())
	require.Equal(t, "js", r.Header.Get("X-Stainless-Lang"))
	require.Equal(t, "required,configured", r.Header.Get("Anthropic-Beta"))
	require.Equal(t, "Bearer provider", r.Header.Get("Authorization"))
	require.Empty(t, r.Header.Get("X-Api-Key"))
	require.Equal(t, "application/json", r.Header.Get("Accept"))
}
