package provideroauth

import (
	"context"
	"encoding/json"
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
)

func startTestHTTPProxy(t *testing.T, hits *atomic.Int32) *httptest.Server {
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

func TestOAuthRefreshAndTokenExchangeHonorPerChannelAndGlobalProxies(t *testing.T) {
	var global1Hits, global2Hits, customHits atomic.Int32
	globalProxy1 := startTestHTTPProxy(t, &global1Hits)
	defer globalProxy1.Close()
	globalProxy2 := startTestHTTPProxy(t, &global2Hits)
	defer globalProxy2.Close()
	customProxy := startTestHTTPProxy(t, &customHits)
	defer customProxy.Close()

	freshOpenAI := makeTestJWT(t, map[string]any{
		"email": "proxy@example.com",
		"exp":   time.Now().Add(48 * time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_proxy",
		},
	})
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshOpenAI,
				"refresh_token": "rt_openai_next",
				"expires_in":    48 * 3600,
			})
		case "/v1/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "sk-ant-oat01-next",
				"refresh_token": "sk-ant-ort01-next",
				"expires_in":    28800,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer authServer.Close()

	proxyMgr, err := upstreamproxy.NewManager(upstreamproxy.Config{
		Enabled: true,
		URL:     globalProxy1.URL,
	})
	require.NoError(t, err)

	providers := map[int64]*domain.Provider{
		1: {
			ID: 1, Name: "openai-custom-proxy", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth,
			ProxyMode: domain.ProxyModeCustom, ProxyURL: customProxy.URL, Enabled: true,
		},
		2: {
			ID: 2, Name: "claude-global-proxy", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth,
			ProxyMode: domain.ProxyModeGlobal, Enabled: true,
		},
		3: {
			ID: 3, Name: "openai-direct", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth,
			ProxyMode: domain.ProxyModeDirect, Enabled: true,
		},
	}

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "oauth-proxy-test-key"
	cfg.Auth.OpenAIOAuth.Issuer = authServer.URL
	cfg.Auth.AnthropicOAuth.TokenURL = authServer.URL + "/v1/oauth/token"
	cfg.Auth.OpenAIOAuth.RefreshBefore = 10 * time.Minute
	cfg.Auth.AnthropicOAuth.RefreshBefore = 10 * time.Minute

	oauthRepo := newStubOAuthRepo()
	svcRaw, err := NewServiceWithProxy(&stubProviderRepo{providers: providers}, oauthRepo, nil, cfg, proxyMgr, logger.NewNopLogger())
	require.NoError(t, err)
	svc := svcRaw.(*service)
	svc.sleepFn = func(context.Context, time.Duration) error { return nil }

	// 1. PKCE 换 Token（渠道 1：独立代理）必须走 customProxy
	startRes, err := svc.StartOpenAIPKCE(t.Context(), 1, 1)
	require.NoError(t, err)
	_, err = svc.CompleteOpenAIPKCE(t.Context(), 1, 1, "http://localhost:1455/auth/callback?code=c1&state="+startRes.State, "", "")
	require.NoError(t, err)
	require.Equal(t, int32(1), customHits.Load())
	require.Equal(t, int32(0), global1Hits.Load())

	// 2. 导入过期凭据触发即时刷新（渠道 2：全局代理）必须走 globalProxy1
	expiredMs := time.Now().Add(-time.Hour).UnixMilli()
	_, err = svc.ImportAnthropicAuth(t.Context(), 2, `{"claudeAiOauth":{"accessToken":"sk-ant-oat01-old","refreshToken":"sk-ant-ort01-init","expiresAt":`+jsonNumber(expiredMs)+`}}`)
	require.NoError(t, err)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(1), customHits.Load())

	// 3. 渠道 3（强制直连）导入过期凭据触发即时刷新：不得命中任何代理
	expiredJWT := makeTestJWT(t, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
	_, err = svc.ImportOpenAIAuthJSON(t.Context(), 3, `{"access_token":"`+expiredJWT+`","refresh_token":"rt_direct"}`)
	require.NoError(t, err)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(1), customHits.Load())

	// 4. 后台定时预刷新 RefreshExpiring：三个渠道同时临期，各自严格走自己的出口！
	for _, id := range []int64{1, 2, 3} {
		c, _ := oauthRepo.GetByProviderID(t.Context(), id)
		c.ExpiresAt = time.Now().Add(5 * time.Minute)
		require.NoError(t, oauthRepo.Upsert(t.Context(), c))
	}
	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(2), customHits.Load(), "渠道 1 后台刷新应走渠道独立代理")
	require.Equal(t, int32(2), global1Hits.Load(), "渠道 2 后台刷新应走全局代理")

	// 5. 热切换全局代理到 globalProxy2 后，渠道 2 再次强制刷新立即切到 globalProxy2
	require.NoError(t, proxyMgr.SetGlobalConfig(upstreamproxy.Config{
		Enabled: true,
		URL:     globalProxy2.URL,
	}))
	_, err = svc.ForceRefresh(t.Context(), 2, "")
	require.NoError(t, err)
	require.Equal(t, int32(2), global1Hits.Load())
	require.Equal(t, int32(1), global2Hits.Load(), "热更新全局代理后刷新链路应立即切至新全局代理")
}
