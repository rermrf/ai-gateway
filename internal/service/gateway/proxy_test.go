package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/service/provideroauth"
)

func startGWTestProxy(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for k, vals := range r.Header {
			for _, v := range vals {
				outReq.Header.Add(k, v)
			}
		}
		tr := &http.Transport{Proxy: nil}
		defer tr.CloseIdleConnections()
		resp, err := tr.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for k, vals := range resp.Header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
}

func TestGatewayInferenceAndOAuthRefreshRespectGlobalAndChannelProxies(t *testing.T) {
	var global1Hits, global2Hits, channelHits atomic.Int32
	globalProxy1 := startGWTestProxy(t, &global1Hits)
	defer globalProxy1.Close()
	globalProxy2 := startGWTestProxy(t, &global2Hits)
	defer globalProxy2.Close()
	channelProxy := startGWTestProxy(t, &channelHits)
	defer channelProxy.Close()

	freshJWT := makeGWTestJWT(t, time.Now().Add(48*time.Hour), "acct_proxy_gw")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshJWT,
				"refresh_token": "rt_new",
				"expires_in":    48 * 3600,
			})
		case "/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"event: response.completed\n"+
					`data: {"type":"response.completed","response":{"id":"resp_p1","model":"gpt-5.3-codex","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"codex-ok"}]}],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3}}}`+"\n\n",
			)
		case "/v1/messages":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"id":"msg_p1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"claude-ok"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	proxyMgr, err := upstreamproxy.NewManager(upstreamproxy.Config{
		Enabled: true,
		URL:     globalProxy1.URL,
	})
	require.NoError(t, err)

	providerRepo := &stubLookupProviderRepo{
		providers: []domain.Provider{
			{
				ID: 1, Name: "codex-custom", Models: []string{"gpt-5.3-codex"}, Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth,
				BaseURL: upstream.URL, ProxyMode: domain.ProxyModeCustom, ProxyURL: channelProxy.URL, Enabled: true,
			},
			{
				ID: 2, Name: "claude-global", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey,
				APIKey: "sk-g", BaseURL: upstream.URL, ProxyMode: domain.ProxyModeGlobal, Enabled: true,
			},
			{
				ID: 3, Name: "claude-direct", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey,
				APIKey: "sk-d", BaseURL: upstream.URL, ProxyMode: domain.ProxyModeDirect, Enabled: true,
			},
		},
	}

	rules := stubRoutingRuleRepo{
		rules: []domain.RoutingRule{
			{RuleType: "exact", Pattern: "model-codex", ProviderName: "codex-custom", ActualModel: "gpt-5.3-codex", Enabled: true},
			{RuleType: "exact", Pattern: "model-global", ProviderName: "claude-global", ActualModel: "claude-sonnet-4-5", Enabled: true},
			{RuleType: "exact", Pattern: "model-direct", ProviderName: "claude-direct", ActualModel: "claude-sonnet-4-5", Enabled: true},
		},
	}

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "gw-proxy-test-key"
	cfg.Auth.OpenAIOAuth.Issuer = upstream.URL
	cfg.Auth.OpenAIOAuth.RefreshBefore = 10 * time.Minute

	oauthRepo := newStubMemOAuthRepo()
	oauthSvc, err := provideroauth.NewServiceWithProxy(providerRepo, oauthRepo, nil, cfg, proxyMgr, logger.NewNopLogger())
	require.NoError(t, err)

	// 导入一条即将过期的 OAuth 令牌，验证推理前触发的懒刷新 + 推理请求双双走 channelProxy
	nearExpJWT := makeGWTestJWT(t, time.Now().Add(2*time.Minute), "acct_proxy_gw")
	_, err = oauthSvc.ImportOpenAIAuthJSON(t.Context(), 1, `{"access_token":"`+nearExpJWT+`","refresh_token":"rt_init"}`)
	require.NoError(t, err)
	require.Equal(t, int32(1), channelHits.Load(), "导入临期凭据触发的刷新应走 channelProxy")

	gw := NewGatewayWithProxy(providerRepo, rules, stubGWLBRepo{}, oauthSvc, proxyMgr, logger.NewNopLogger(), cfg)

	// 1. 渠道 1（独立代理）：推理请求走 channelProxy
	resp, err := gw.Chat(t.Context(), &domain.ChatRequest{
		Model:    "model-codex",
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}},
	})
	require.NoError(t, err)
	require.Equal(t, "codex-ok", resp.Content[0].Text)
	require.Equal(t, int32(2), channelHits.Load())
	require.Equal(t, int32(0), global1Hits.Load())

	// 2. 渠道 2（全局代理）：推理请求走 globalProxy1
	resp, err = gw.Chat(t.Context(), &domain.ChatRequest{
		Model:    "model-global",
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}},
	})
	require.NoError(t, err)
	require.Equal(t, "claude-ok", resp.Content[0].Text)
	require.Equal(t, int32(1), global1Hits.Load())

	// 3. 渠道 3（强制直连）：不经过任何代理
	resp, err = gw.Chat(t.Context(), &domain.ChatRequest{
		Model:    "model-direct",
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}},
	})
	require.NoError(t, err)
	require.Equal(t, "claude-ok", resp.Content[0].Text)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(2), channelHits.Load())

	// 4. 运行时热更新全局代理到 globalProxy2：不重启也不重载，渠道 2 立刻走新全局代理
	require.NoError(t, proxyMgr.SetGlobalConfig(upstreamproxy.Config{
		Enabled: true,
		URL:     globalProxy2.URL,
	}))
	_, err = gw.Chat(t.Context(), &domain.ChatRequest{
		Model:    "model-global",
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}},
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(1), global2Hits.Load())
}

type stubRoutingRuleRepo struct {
	stubGWRuleRepo
	rules []domain.RoutingRule
}

func (r stubRoutingRuleRepo) List(context.Context) ([]domain.RoutingRule, error) {
	return r.rules, nil
}
