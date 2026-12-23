package integration_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/loadbalance"
	"ai-gateway/internal/service/provider"
)

func TestSchedulingAdminEndpoints(t *testing.T) {
	db, _, _ := groupDatabase(t)
	require.NoError(t, dao.BootstrapProviderGroups(t.Context(), db))
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}, &dao.SystemSetting{}))
	repo := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	balancers := repository.NewLoadBalanceRepository(dao.NewGormLoadBalanceDAO(db))
	rules := repository.NewRoutingRuleRepository(dao.NewGormRoutingRuleDAO(db), nil)
	l := logger.NewNopLogger()
	redisServer := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: redisServer.Addr(), MaxRetries: -1})
	defer client.Close()
	schedulingRepo := repository.NewSchedulingRepository(dao.NewGormSystemSettingDAO(db), dao.NewSchedulingDAO(db))
	g := gateway.NewManagedGateway(repo, rules, balancers, nil, nil, l, config.DefaultConfig(), client, schedulingRepo, nil)
	peer := gateway.NewManagedGateway(repo, rules, balancers, nil, nil, l, config.DefaultConfig(), client, schedulingRepo, nil).(gateway.SettingsManager)
	authSvc := auth.NewAuthService("integration-test", time.Hour)
	token, err := authSvc.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)
	h := handler.NewAdminHandler(provider.NewService(repo, nil, l), nil, nil, loadbalance.NewService(balancers, repo, l), nil, nil, nil, g, nil, nil, authSvc, l)
	engine := gin.New()
	h.RegisterRoutes(engine)
	do := func(method, path, body string, status int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "unexpected HTTP status for %s %s", method, path)
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		return envelope.Data
	}
	var settings domain.SchedulingSettings
	require.NoError(t, json.Unmarshal(do("GET", "settings/scheduler", "", 200), &settings))
	require.Equal(t, 7200, settings.MaxLifetime)
	require.Equal(t, "session", settings.Scope)
	require.False(t, settings.QuotaMonitorOnly)
	require.False(t, settings.QuotaAutoRefresh)
	do("PUT", "settings/scheduler", `{"quotaMonitorOnly":true,"quotaAutoRefresh":true}`, 200)
	do("PUT", "settings/scheduler", `{"ttl":-1}`, 400)
	do("PUT", "settings/scheduler", `{"scope":"invalid"}`, 400)
	do("PUT", "settings/scheduler", `{"cachedWeight":0,"inputWeight":0,"outputWeight":0}`, 400)
	do("PUT", "settings/scheduler", `{"maxLifetime":3600,"scope":"thread","enabled":false,"mode":"strict","inputWeight":2.5}`, 200)
	fromPeer, err := peer.SchedulingSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, 3600, fromPeer.MaxLifetime)
	require.Equal(t, 2.5, fromPeer.InputWeight)
	require.Equal(t, "strict", fromPeer.Mode)
	require.Equal(t, "thread", fromPeer.Scope)
	require.False(t, fromPeer.Enabled)
	require.True(t, fromPeer.QuotaMonitorOnly)
	require.True(t, fromPeer.QuotaAutoRefresh)
	persisted, err := schedulingRepo.Settings(t.Context())
	require.NoError(t, err)
	require.Equal(t, fromPeer, *persisted)
	do("POST", "concurrency-groups", `{"name":"test-group","maxConcurrency":5}`, 200)
	do("POST", "providers", `{"name":"one","type":"openai","baseURL":"https://example.invalid","apiKey":"test","enabled":true,"maxConcurrency":3,"concurrencyGroupId":1}`, 201)
	do("POST", "load-balance-groups", `{"name":"pool","modelPattern":"gpt-*","strategy":"least-usage","stickyScope":"api_key","stickyMaxLifetime":7200,"stickyEnabled":true,"stickyMode":"strict","stickyTTL":200,"enabled":true,"members":[{"providerName":"one","weight":10,"priority":1}]}`, 201)
	var groups []domain.LoadBalanceGroup
	require.NoError(t, json.Unmarshal(do("GET", "load-balance-groups", "", 200), &groups))
	require.Len(t, groups, 1)
	require.True(t, groups[0].StickyEnabled)
	require.Equal(t, "least-usage", groups[0].Strategy)
	require.Equal(t, "api_key", groups[0].StickyScope)
	require.Equal(t, 7200, *groups[0].StickyMaxLifetime)
	do("PUT", "load-balance-groups/1", `{"name":"pool","modelPattern":"gpt-*","strategy":"least-usage","enabled":true,"stickyMaxLifetime":-1}`, 200)
	group, err := balancers.GetGroupByID(t.Context(), 1)
	require.NoError(t, err)
	require.Nil(t, group.StickyMaxLifetime)
	do("PUT", "load-balance-groups/1/sticky", `{}`, 400)
	do("PUT", "load-balance-groups/1/sticky", `{"enabled":false}`, 200)
	updated, err := balancers.GetGroupByID(t.Context(), 1)
	require.NoError(t, err)
	require.False(t, updated.StickyEnabled)
	require.True(t, updated.Enabled)
	require.Equal(t, group.StickyScope, updated.StickyScope)
	members, err := balancers.GetMembers(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.Equal(t, 10, groups[0].Members[0].Weight)
	var loads map[int64]gateway.ChannelLoad
	require.NoError(t, json.Unmarshal(do("GET", "providers/load", "", 200), &loads))
	require.Equal(t, 3, loads[1].Limit)
	require.Equal(t, 5, loads[1].SharedLimit)
	do("DELETE", "concurrency-groups/1", "", 400)
	do("PUT", "concurrency-groups/1", `{"name":"smaller","maxConcurrency":2}`, 200)
	require.NoError(t, json.Unmarshal(do("GET", "providers/load", "", 200), &loads))
	require.Equal(t, 2, loads[1].SharedLimit)
	do("PUT", "load-balance-groups/1", `{"name":"pool","modelPattern":"gpt-*","strategy":"least-connections","enabled":true,"members":[{"providerName":"missing"}]}`, 400)
	do("PUT", "load-balance-groups/1", `{"name":"pool","modelPattern":"gpt-*","strategy":"least-connections","enabled":true,"members":[{"providerName":"one"},{"providerName":"one"}]}`, 400)
	do("PUT", "providers/1", `{"name":"one","type":"openai","baseURL":"https://example.invalid","apiKey":"test","enabled":true,"concurrencyGroupId":0}`, 200)
	do("DELETE", "concurrency-groups/1", "", 200)
	do("DELETE", "load-balance-groups/1", "", 200)
}
