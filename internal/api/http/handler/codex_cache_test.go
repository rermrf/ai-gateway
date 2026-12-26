package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provideroauth"
)

type codexTestOAuth struct{ provideroauth.Service }

func (codexTestOAuth) RegisterObserver(provideroauth.CredentialObserver) {}
func (codexTestOAuth) OpenAIConfig() config.OpenAIOAuthConfig            { return config.OpenAIOAuthConfig{} }
func (codexTestOAuth) GetStatusMap(context.Context, []int64) (map[int64]*domain.ProviderOAuthStatus, error) {
	return map[int64]*domain.ProviderOAuthStatus{3: {Connected: true, AccountID: "account"}}, nil
}
func (codexTestOAuth) GetAccessToken(context.Context, int64) (*provideroauth.AccessToken, error) {
	return &provideroauth.AccessToken{AccessToken: "fake", AccountID: "account"}, nil
}

func TestCodexHTTPRouting(t *testing.T) {
	type attempt struct {
		header http.Header
		body   map[string]any
	}
	sent := make(chan attempt, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent <- attempt{r.Header, body}
		if body["instructions"] == "limit" {
			w.Header().Set("X-Codex-Turn-State", "failed-turn")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = fmt.Fprint(w, `{"error":{"type":"usage_limit_reached","resets_in_seconds":7200,"message":"private"}}`)
			return
		}
		w.Header().Set("X-Codex-Turn-State", "opaque-state")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
	}))
	defer upstream.Close()
	engine, logs, m := codexEngine(upstream.URL)
	send := func(stream bool, session, state, extra string, status int) attempt {
		t.Helper()
		body := fmt.Sprintf(`{"model":"example","stream":%t,"input":[{"role":"developer","content":"fixed"},{"role":"user","content":"question"}]%s}`, stream, extra)
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer client")
		req.Header.Set("Session-Id", session)
		req.Header.Set("Thread-Id", "local-thread")
		req.Header.Set("X-Codex-Turn-State", state)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		log := logs.next(t)
		if status == 200 {
			require.Equal(t, "opaque-state", w.Header().Get("X-Codex-Turn-State"))
			require.Equal(t, 4, *log.CachedTokens)
		} else {
			require.Empty(t, w.Header().Get("X-Codex-Turn-State"))
			require.Equal(t, "7200", w.Header().Get("Retry-After"))
			require.NotContains(t, w.Body.String(), "private")
			require.Contains(t, log.ErrorMessage, "额度已耗尽")
		}
		return <-sent
	}
	first := send(true, "client-session", "untrusted", "", 200)
	id := first.header.Get("Session-Id")
	require.NotEmpty(t, id)
	require.NotEqual(t, "client-session", id)
	require.NotEmpty(t, first.header.Get("Thread-Id"))
	require.NotEqual(t, "local-thread", first.header.Get("Thread-Id"))
	require.Equal(t, id, first.body["prompt_cache_key"])
	require.Empty(t, first.header.Get("X-Codex-Turn-State"))
	second := send(false, "client-session", "opaque-state", "", 200)
	require.Equal(t, id, second.header.Get("Session-Id"))
	require.Equal(t, "opaque-state", second.header.Get("X-Codex-Turn-State"))
	other := send(true, "new-session", "opaque-state", "", 200)
	require.NotEqual(t, id, other.header.Get("Session-Id"))
	require.Empty(t, other.header.Get("X-Codex-Turn-State"))
	changed := send(true, "client-session", "opaque-state", `,"prompt_cache_key":"custom"`, 200)
	require.NotEqual(t, "custom", changed.body["prompt_cache_key"])
	require.NotEqual(t, id, changed.body["prompt_cache_key"])
	require.Empty(t, changed.header.Get("X-Codex-Turn-State"))
	send(true, "client-session", "", `,"instructions":"limit"`, 429)
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{`prefix="first",turn="dropped"`, `prefix="same",turn="reused"`, `prefix="changed",turn="dropped"`} {
		require.Contains(t, w.Body.String(), want)
	}
	require.NotContains(t, w.Body.String(), "client-session")
	require.NotContains(t, w.Body.String(), "opaque-state")
}

func codexEngine(url string) (*gin.Engine, responseLogs, *metrics.Meter) {
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Models: []string{"example"}, Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: url, Name: "test", Enabled: true}
	m := metrics.New(nil, 3)
	gw := gateway.NewMonitoredGateway(responseProviders{provider: p}, scheduleRules{}, responseGroups{}, codexTestOAuth{}, nil, l, config.DefaultConfig(), nil, nil, nil, m)
	logs := responseLogs{logs: make(chan domain.UsageLog, 8)}
	engine := gin.New()
	NewOpenAIHandler(gw, chat.NewService(gw, nil, logs, l), responseKeys{}, l).RegisterRoutes(engine)
	return engine, logs, m
}

func TestCodexTurnWebSocket(t *testing.T) {
	seen := make(chan string, 3)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("X-Codex-Turn-State")
		w.Header().Set("X-Codex-Turn-State", "upstream-turn")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
	}))
	defer upstream.Close()
	engine, logs, _ := codexEngine(upstream.URL)
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", http.Header{
		"Authorization": {"Bearer client"}, "Session-Id": {"native"}, "User-Agent": {"codex-tui/test"}, "X-Codex-Turn-State": {"stale"},
	})
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	for _, state := range []string{"", "upstream-turn", ""} {
		msg := gin.H{"type": "response.create", "model": "example", "input": "hi"}
		if state != "" {
			msg["client_metadata"] = gin.H{"x-codex-turn-state": state}
		}
		require.NoError(t, conn.WriteJSON(msg))
		var metadata struct {
			Type    string
			Headers map[string]string
		}
		require.NoError(t, conn.ReadJSON(&metadata))
		require.Equal(t, "codex.response.metadata", metadata.Type)
		require.Equal(t, "upstream-turn", metadata.Headers["x-codex-turn-state"])
		var terminal struct{ Type string }
		require.NoError(t, conn.ReadJSON(&terminal))
		require.Equal(t, "response.completed", terminal.Type)
		require.Equal(t, state, <-seen)
		logs.next(t)
	}
}

func TestCodexLocalQuotaPause(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Codex-Primary-Window-Minutes", "300")
		w.Header().Set("X-Codex-Primary-Used-Percent", "100")
		w.Header().Set("X-Codex-Primary-Reset-After-Seconds", "7200")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
	}))
	defer upstream.Close()
	engine, logs, _ := codexEngine(upstream.URL)
	for _, status := range []int{200, 429} {
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"example","input":"hi","stream":true}`))
		req.Header.Set("Authorization", "Bearer client")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
		entry := logs.next(t)
		if status == 429 {
			require.Contains(t, []string{"7200", "7199"}, w.Header().Get("Retry-After"))
			require.Empty(t, entry.ChannelName)
			require.Equal(t, "上游订阅额度已耗尽", entry.ErrorMessage)
		}
	}
}
