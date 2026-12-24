package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache/scheduling"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/catalog"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/user"
)

func TestRequestConcurrencyAPI(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.SystemSetting{}, &dao.UsageLog{}, &dao.ModelRate{}))
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	for i, role := range []dao.UserRole{dao.UserRoleAdmin, dao.UserRoleUser} {
		require.NoError(t, db.Create(&dao.User{Username: fmt.Sprint(i), Email: fmt.Sprintf("user%d@example.invalid", i), Role: role, Status: dao.UserStatusActive}).Error)
	}
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"model":"gpt-test","id":"demo","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	providers := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	require.NoError(t, providers.Create(ctx, &domain.Provider{ProviderGroupIDs: []int64{1}, Name: "one", Type: "openai", Enabled: true, APIKey: "test", Models: []string{"gpt-test"}, BaseURL: upstream.URL}))
	l := logger.NewNopLogger()
	cfg := config.DefaultConfig()
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer func() { _ = client.Close() }()
	users := user.NewService(repository.NewUserRepository(dao.NewGormUserDAO(db)), nil, l)
	rates := modelrate.NewService(repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil), l)
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	u := usage.NewService(logs, nil, rates, keys, l)
	repo := repository.NewSchedulingRepository(dao.NewGormSystemSettingDAO(db), dao.NewSchedulingDAO(db))
	g := gateway.NewManagedGateway(providers, repository.NewRoutingRuleRepository(dao.NewGormRoutingRuleDAO(db), nil), repository.NewLoadBalanceRepository(dao.NewGormLoadBalanceDAO(db)), nil, nil, l, cfg, client, repo, rates)
	a := auth.NewAuthService("test-only", time.Hour)
	admin, err := a.GenerateToken(1, "0", "admin")
	require.NoError(t, err)
	owner, err := a.GenerateToken(2, "1", "user")
	require.NoError(t, err)
	engine := gin.New()
	directory := catalog.NewService(groups, g, rates, l)
	handler.NewAdminHandler(nil, nil, nil, nil, keys, users, u, g, rates, nil, a, l).WithProviderGroups(groups, directory).RegisterRoutes(engine)
	handler.NewUserHandler(users, keys, nil, g, directory, groups, u, a, l).RegisterRoutes(engine)
	chatSvc := chat.NewService(g, nil, u, l)
	handler.NewOpenAIHandler(g, chatSvc, keys, l).RegisterRoutes(engine)
	handler.NewAnthropicHandler(chatSvc, keys, l).RegisterRoutes(engine)
	do := func(token, method, path, body string, code int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, code, rec.Code, "%s %s", method, path)
		var result struct {
			Data  json.RawMessage
			Error json.RawMessage
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		if code == 429 {
			return result.Error
		}
		return result.Data
	}
	const myKeys = "/api/user/api-keys"
	const limit = "/api/admin/api-keys/1/concurrency"
	const account = "/api/admin/users/2"
	do(owner, "PUT", account, `{"maxConcurrency":20}`, 403)
	do(admin, "PUT", account, `{"maxConcurrency":-1}`, 400)
	do(admin, "PUT", account, `{"maxConcurrency":2}`, 200)
	do(admin, "PUT", account, `{"role":"user"}`, 200)
	do(owner, "POST", myKeys, `{"name":"bad","maxConcurrency":-1}`, 400)
	var issued struct{ Key string }
	require.NoError(t, json.Unmarshal(do(owner, "POST", myKeys, `{"name":"mine","maxConcurrency":4}`, 201), &issued))
	require.NotEmpty(t, issued.Key)
	_, _, err = keys.Create(ctx, 1, domain.APIKeySettings{Name: "another owner"})
	require.NoError(t, err)
	do(owner, "PUT", limit, `{"maxConcurrency":1}`, 403)
	do(admin, "PUT", limit, `{}`, 400)
	do(admin, "PUT", limit, `{"maxConcurrency":1000001}`, 400)
	do(admin, "PUT", limit, `{"maxConcurrency":1}`, 200)
	do(admin, "PUT", limit, `{"maxConcurrency":1}`, 200)
	do(owner, "PUT", myKeys+"/1", `{"name":"edited","quota":9.25,"expiresAt":"2099-01-01T00:00:00Z"}`, 200)
	do(owner, "PUT", myKeys+"/1", `{"name":"edited","adminMaxConcurrency":0,"maxConcurrency":4}`, 200)
	valid, err := keys.ValidateAPIKey(ctx, issued.Key)
	require.NoError(t, err)
	require.Equal(t, 4, valid.MaxConcurrency)
	require.NotNil(t, valid.Quota)
	require.Equal(t, 9.25, *valid.Quota)
	require.NotNil(t, valid.ExpiresAt)
	require.Equal(t, 2099, valid.ExpiresAt.Year())
	do(owner, "PUT", myKeys+"/1", `{"name":"edited","quota":null,"expiresAt":null}`, 200)
	valid, err = keys.ValidateAPIKey(ctx, issued.Key)
	require.NoError(t, err)
	require.Nil(t, valid.Quota)
	require.Nil(t, valid.ExpiresAt)
	require.Equal(t, domain.ConcurrencyLimits{User: 2, APIKey: 1}, valid.ConcurrencyLimits())
	store := scheduling.New(client, cfg.Scheduler)
	_, lease, err := store.Acquire(ctx, []redislease.Bucket{{Key: scheduling.User(2)}, {Key: scheduling.APIKey(1)}}, redislease.Affinity{})
	require.NoError(t, err)
	defer func() { _ = lease.Release() }()
	require.JSONEq(t, `{"users":{"2":{"limit":2,"inFlight":1}},"keys":{"1":{"limit":1,"inFlight":1}},"enabled":true,"available":true}`, string(do(owner, "GET", myKeys+"/load?userId=1", "", 200)))
	do(owner, "GET", "/api/admin/users/load", "", 403)
	require.Contains(t, string(do(admin, "GET", "/api/admin/users/load", "", 200)), `"2":{"limit":2,"inFlight":1,"rpm":0}`)
	require.Contains(t, string(do(admin, "GET", "/api/admin/api-keys/load", "", 200)), `"2":{"limit":0,"inFlight":0}`)
	const messages = `{"model":"gpt-test","messages":[{"role":"user","content":"hi"}],"max_tokens":10}`
	require.Contains(t, string(do(issued.Key, "POST", "/v1/chat/completions", messages, 429)), "API key concurrency")
	do(issued.Key, "GET", "/v1/models", "", 200)
	do(admin, "PUT", account, `{"maxConcurrency":1}`, 200)
	require.Contains(t, string(do(issued.Key, "POST", "/v1/messages", messages, 429)), "user concurrency")
	require.Contains(t, string(do(issued.Key, "POST", "/v1/responses", `{"model":"gpt-test","input":"test","stream":true}`, 429)), "user concurrency")
	require.Zero(t, calls.Load())
	do(admin, "PUT", limit, `{"maxConcurrency":0}`, 200)
	do(admin, "PUT", account, `{"maxConcurrency":0}`, 200)
	do(owner, "PUT", myKeys+"/1", `{"name":"mine","maxConcurrency":1}`, 200)
	require.Contains(t, string(do(issued.Key, "POST", "/v1/chat/completions", messages, 429)), "API key concurrency")
	do(owner, "PUT", myKeys+"/1", `{"name":"mine","maxConcurrency":0}`, 200)
	do(issued.Key, "POST", "/v1/chat/completions", messages, 200)
	require.EqualValues(t, 1, calls.Load())
	require.NoError(t, lease.Release())
	require.Eventually(t, func() bool {
		var rows []dao.UsageLog
		if db.Where("status_code=429").Find(&rows).Error != nil || len(rows) != 4 {
			return false
		}
		for _, row := range rows {
			if row.Cost != nil || row.Failovers != 0 || row.CapacitySkips != 0 || row.ChannelID != 0 {
				return false
			}
		}
		return true
	}, time.Second*3, 10*time.Millisecond)
	r.Close()
	require.Contains(t, string(do(owner, "GET", myKeys+"/load", "", 200)), `"available":false`)
	do(admin, "PUT", account, `{"maxConcurrency":1}`, 200)
	do(issued.Key, "POST", "/v1/chat/completions", messages, 503)
	require.EqualValues(t, 1, calls.Load())
}
