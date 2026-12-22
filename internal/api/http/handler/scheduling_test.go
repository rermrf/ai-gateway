package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache/scheduling"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/modelrate"
)

type scheduleRules struct {
	repository.RoutingRuleRepository
}

func (scheduleRules) List(context.Context) ([]domain.RoutingRule, error) { return nil, nil }

type schedulePool struct {
	repository.LoadBalanceRepository
}

func (schedulePool) ListGroups(context.Context) ([]domain.LoadBalanceGroup, error) {
	return []domain.LoadBalanceGroup{{ID: 1, ModelPattern: "example", Strategy: "round-robin", StickyEnabled: true, Enabled: true}}, nil
}
func (schedulePool) GetMembers(context.Context, int64) ([]domain.LoadBalanceMember, error) {
	return []domain.LoadBalanceMember{{ProviderName: "test", Weight: 1}}, nil
}

func TestScheduleHTTPProjectionAndAudit(t *testing.T) {
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer client.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Gateway-Session-Id"))
		assert.Empty(t, r.Header.Get("X-Session-Id"))
		_, _ = fmt.Fprint(w, exampleResponse)
	}))
	defer upstream.Close()
	cfg := config.DefaultConfig()
	p := domain.Provider{ID: 7, Type: "openai", Name: "test", APIKey: "test", Enabled: true, MaxConcurrency: 1, BaseURL: upstream.URL}
	l := logger.NewNopLogger()
	g := gateway.NewManagedGateway(responseProviders{provider: p}, scheduleRules{}, schedulePool{}, nil, nil, l, cfg, client, nil, turnRates{})
	engine := gin.New()
	logs := responseLogs{logs: make(chan domain.UsageLog, 8)}
	NewOpenAIHandler(g, chat.NewService(g, nil, logs, l), responseKeys{}, l).RegisterRoutes(engine)
	send := func(code int) domain.UsageLog {
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"example","input":"hello"}`))
		req.Header.Set("Authorization", "Bearer client")
		req.Header.Set("X-Gateway-Session-Id", "private-session")
		req.Header.Set("X-Session-Id", "other")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, code, w.Code)
		return logs.next(t)
	}
	require.False(t, send(http.StatusOK).StickyHit)
	require.True(t, send(http.StatusOK).StickyHit)
	_, lease, err := scheduling.New(client, cfg.Scheduler).Acquire(t.Context(), []redislease.Bucket{{Key: scheduling.Channel(7), Limit: 1}}, redislease.Affinity{})
	require.NoError(t, err)
	defer lease.Release()
	log := send(http.StatusTooManyRequests)
	require.Equal(t, "网关并发名额已满", log.ErrorMessage)
	require.Equal(t, "test", log.ChannelName)
	require.Equal(t, 1, log.CapacitySkips)
	require.Zero(t, log.InputTokens)
	require.Zero(t, log.OutputTokens)
	require.Empty(t, g.(gateway.HealthReporter).ChannelHealthMap())
}

type changingGroupKeys struct {
	responseKeys
	group     atomic.Pointer[domain.ProviderGroup]
	userLimit atomic.Int32
	keyLimit  atomic.Int32
}

func (k *changingGroupKeys) ValidateAPIKey(ctx context.Context, raw string) (*domain.APIKey, error) {
	key, err := k.responseKeys.ValidateAPIKey(ctx, raw)
	key.Group = k.group.Load()
	key.UserMaxConcurrency = int(k.userLimit.Load())
	key.MaxConcurrency = int(k.keyLimit.Load())
	key.AllowedModels = nil
	return key, err
}

type turnRates struct {
	modelrate.Service
}

func (turnRates) Resolve(_ context.Context, _ string) (domain.ModelRate, error) {
	return domain.ModelRate{PromptPrice: 2, CompletionPrice: 10}, nil
}

func TestWebSocketCapacityPerTurn(t *testing.T) {
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer client.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Gateway-Session-Id"))
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
	}))
	defer upstream.Close()
	cfg := config.DefaultConfig()
	p := domain.Provider{ID: 7, Type: "openai", Name: "test", APIKey: "test", Enabled: true, MaxConcurrency: 1, BaseURL: upstream.URL}
	l := logger.NewNopLogger()
	g := gateway.NewManagedGateway(responseProviders{provider: p}, scheduleRules{}, schedulePool{}, nil, nil, l, cfg, client, nil, turnRates{})
	engine := gin.New()
	logs := responseLogs{logs: make(chan domain.UsageLog, 8)}
	keys := &changingGroupKeys{}
	access := &domain.ProviderGroup{PriceMultiplier: 0.6, ID: 6, Name: "team", Enabled: true, ProviderIDs: []int64{7}, AllowedModels: []string{"example"}}
	keys.group.Store(access)
	NewOpenAIHandler(g, chat.NewService(g, nil, logs, l), keys, l).RegisterRoutes(engine)
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", http.Header{
		"Authorization": []string{"Bearer client"}, "X-Gateway-Session-Id": []string{"turns"},
	})
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	turn := func(previous bool) map[string]any {
		input := gin.H{"type": "response.create", "input": "hello", "model": "example"}
		if previous {
			input["previous_response_id"] = "resp_1"
		}
		require.NoError(t, conn.WriteJSON(input))
		var ev map[string]any
		require.NoError(t, conn.ReadJSON(&ev))
		return ev
	}
	require.Equal(t, "response.completed", turn(false)["type"])
	first := logs.next(t)
	require.False(t, first.StickyHit)
	require.Equal(t, access.ID, first.ProviderGroupID)
	require.NotNil(t, first.Pricing)
	require.Equal(t, 0.6, first.Pricing.Multiplier)
	require.Equal(t, access.Name, first.ProviderGroupName)
	keys.group.Store(&domain.ProviderGroup{ID: 8, Enabled: true, ProviderIDs: []int64{7}})
	require.Equal(t, float64(403), turn(true)["status"])
	keys.group.Store(&domain.ProviderGroup{ID: 6, Enabled: true})
	require.Equal(t, float64(403), turn(true)["status"])
	keys.group.Store(access)
	require.NoError(t, conn.WriteJSON(gin.H{"type": "response.create", "input": "hi", "model": "other", "generate": false}))
	var denied map[string]any
	require.NoError(t, conn.ReadJSON(&denied))
	require.Equal(t, float64(403), denied["status"])
	// 同一 WebSocket 连接的下一轮会读取新的上限。空闲期间不占用用户及密钥名额。
	store := scheduling.New(client, cfg.Scheduler)
	_, other, err := store.Acquire(t.Context(), []redislease.Bucket{{Key: scheduling.User(8)}, {Key: scheduling.APIKey(11)}}, redislease.Affinity{})
	require.NoError(t, err)
	defer other.Release()
	keys.userLimit.Store(1)
	require.Equal(t, float64(429), turn(true)["status"])
	require.Equal(t, "用户总并发已达上限", logs.next(t).ErrorMessage)
	keys.userLimit.Store(2)
	keys.keyLimit.Store(1)
	require.Equal(t, float64(429), turn(true)["status"])
	require.Equal(t, "密钥并发已达上限", logs.next(t).ErrorMessage)
	require.NoError(t, other.Release())
	// 空闲连接不占容量。历史会话仍受原渠道限制，失败后可再次请求。
	_, lease, err := scheduling.New(client, cfg.Scheduler).Acquire(t.Context(), []redislease.Bucket{{Key: scheduling.Channel(7), Limit: 1}}, redislease.Affinity{})
	require.NoError(t, err)
	defer lease.Release()
	require.Equal(t, float64(429), turn(true)["status"])
	log := logs.next(t)
	require.Equal(t, int64(7), log.ChannelID)
	require.Equal(t, 1, log.CapacitySkips)
	require.Equal(t, "网关并发名额已满", log.ErrorMessage)
	require.NoError(t, lease.Release())
	updated := *access
	updated.PriceMultiplier = 1.5
	keys.group.Store(&updated)
	require.Equal(t, "response.completed", turn(true)["type"])
	last := logs.next(t)
	require.Equal(t, 200, last.StatusCode)
	require.Equal(t, 1.5, last.Pricing.Multiplier)
	require.Equal(t, 0.6, first.Pricing.Multiplier)
}
