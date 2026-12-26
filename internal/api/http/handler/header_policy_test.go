package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/provideroauth"
)

func TestProviderHeaderPolicyReload(t *testing.T) {
	upstreamHeaders := make(chan http.Header, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHeaders <- r.Header.Clone()
		switch r.URL.Path {
		case "/models":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"example"}]}`)
		case "/responses":
			data := make(map[string]any)
			_ = json.NewDecoder(r.Body).Decode(&data)
			if data["stream"] == true {
				_, _ = fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
			} else {
				_, _ = fmt.Fprint(w, exampleResponse)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	l := logger.NewNopLogger()
	repo := newMemProviderRepo()
	// 与生产环境一样注册 OAuth 观察者，编辑 API Key 渠道不能触发解绑隔离。
	cfg := config.DefaultConfig()
	oauth, err := provideroauth.NewService(repo, newMemOAuthRepo(), nil, cfg, l)
	require.NoError(t, err)
	gw := gateway.NewConfiguredGateway(repo, responseRules{}, responseGroups{}, oauth, l, cfg)
	admin := &AdminHandler{providerSvc: provider.NewService(repo, oauth, l), providerOAuthSvc: oauth, gatewaySvc: gw, logger: l}
	engine := gin.New()
	engine.POST("/providers", admin.CreateProvider)
	engine.PUT("/providers/:id", admin.UpdateProvider)
	engine.POST("/providers/fetch-models", admin.FetchProviderModels)
	engine.POST("/providers/:id/fetch-models", admin.FetchProviderModelsByID)
	logs := responseLogs{logs: make(chan domain.UsageLog, 10)}
	NewOpenAIHandler(gw, chat.NewService(gw, nil, logs, l), responseKeys{}, l).RegisterRoutes(engine)
	form := gin.H{"type": "openai", "name": "test", "baseURL": srv.URL, "apiKey": "upstream", "enabled": true, "timeoutMs": 2000, "models": []string{"upstream-model"}}
	do := func(method, path string, code int) string {
		t.Helper()
		body, err := json.Marshal(form)
		require.NoError(t, err)
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", "admin-browser")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.String()
	}
	infer := func(stream bool) http.Header {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(fmt.Sprintf(`{"model":"example","input":"hi","stream":%t}`, stream)))
		for key, value := range map[string]string{"Authorization": "Bearer client", "X-Api-Key": "client", "Cookie": "test", "ChatGPT-Account-Id": "client", "User-Agent": "codex-tui/test", "Originator": "codex-tui", "X-App-Name": "from-client", "X-Codex-Turn-State": "opaque", "X-Custom": "client-tag", "OpenAI-Beta": "feature"} {
			r.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code, w.Body.String())
		h := <-upstreamHeaders
		require.Equal(t, "Bearer upstream", h.Get("Authorization"))
		require.Equal(t, "feature", h.Get("OpenAI-Beta"))
		for _, key := range []string{"Cookie", "X-Api-Key", "ChatGPT-Account-Id", "X-Codex-Turn-State"} {
			require.Empty(t, h.Get(key))
		}
		require.Equal(t, "codex-tui/test", logs.next(t).UserAgent)
		return h
	}
	require.Contains(t, do("POST", "/providers", 201), `"mode":"auto"`)
	h := infer(true)
	require.Equal(t, "codex-tui/test", h.Get("User-Agent"))
	require.Equal(t, "codex-tui", h.Get("originator"))
	require.Equal(t, "text/event-stream", h.Get("Accept"))
	require.Empty(t, h.Get("X-App-Name"))
	form["headerPolicy"] = domain.HeaderPolicy{Mode: "custom", Pass: []string{"X-Custom", "X-App-Name"}, Set: []domain.HeaderValue{{Name: "X-App-Name", Value: "gateway"}}}
	do("PUT", "/providers/1", 200)
	for _, path := range []string{"/providers/fetch-models", "/providers/1/fetch-models"} {
		do("POST", path, 200)
		h = <-upstreamHeaders
		require.Equal(t, "gateway", h.Get("X-App-Name"))
		require.NotEqual(t, "admin-browser", h.Get("User-Agent"))
	}
	delete(form, "headerPolicy")
	require.Contains(t, do("PUT", "/providers/1", 200), `"mode":"custom"`)
	form["headerPolicy"] = domain.HeaderPolicy{Mode: "custom", Set: []domain.HeaderValue{{Name: "X-API-Key", Value: "private"}}}
	require.NotContains(t, do("PUT", "/providers/1", 400), "private")
	do("POST", "/providers/fetch-models", 400)
	h = infer(false)
	require.Equal(t, "client-tag", h.Get("X-Custom"))
	require.Equal(t, []string{"gateway"}, h.Values("X-App-Name"))
	require.Empty(t, h.Get("originator"))
	require.NotEqual(t, "codex-tui/test", h.Get("User-Agent"))
}

func TestRejectionAuditSanitized(t *testing.T) {
	for _, tc := range []struct {
		status       int
		body, reason string
	}{
		{401, "credential", "上游认证失败"},
		{403, "only Codex clients", "限制客户端类型"},
		{403, "missing header", "请求头缺失"},
		{403, "denied", "上游拒绝访问"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, tc.body+" private-content", tc.status)
			}))
			defer srv.Close()
			engine, logs := responsesEngine("openai", "auto", srv.URL, nil)
			body := serveResponse(t, engine, "responses", `{"model":"example","input":"hi","stream":true}`, 502)
			log := logs.next(t)
			require.Equal(t, 502, log.StatusCode)
			require.Contains(t, log.ErrorMessage, tc.reason)
			for _, v := range []string{body, log.ErrorMessage} {
				require.Contains(t, v, fmt.Sprintf("HTTP %d", tc.status))
				require.NotContains(t, v, "private-content")
			}
		})
	}
}
