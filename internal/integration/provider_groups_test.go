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
	"gorm.io/gorm"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/catalog"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/loadbalance"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/providergroup"
	"ai-gateway/internal/service/routingrule"
	usersvc "ai-gateway/internal/service/user"
)

func groupDatabase(t *testing.T) (*gorm.DB, providergroup.Service, apikey.Service) {
	t.Helper()
	db := repositorytest.NewMySQL(t)
	require.NoError(t, db.AutoMigrate(&dao.Provider{}, &dao.APIKey{}, &dao.ResponseRef{},
		&dao.ProviderGroup{}, &dao.ProviderGroupMember{}, &dao.UserProviderGroup{},
		&dao.RoutingRule{}, &dao.LoadBalanceGroup{}, &dao.LoadBalanceMember{}, &dao.ConcurrencyGroup{}))
	groups := providergroup.NewService(repository.NewProviderGroupRepository(dao.NewProviderGroupDAO(db)))
	keys := apikey.NewService(repository.NewAPIKeyRepository(dao.NewGormAPIKeyDAO(db), nil), groups, logger.NewNopLogger())
	return db, groups, keys
}

func TestProviderGroupUpgrade(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	users := dao.NewGormUserDAO(db)
	user := &dao.User{Status: dao.UserStatusActive, Username: "existing", Email: "existing@example.invalid"}
	require.NoError(t, users.Create(ctx, user))
	p := &dao.Provider{Name: "existing", HeaderPolicy: "{}", Type: "openai", Enabled: true}
	require.NoError(t, db.Create(p).Error)
	old := &dao.APIKey{UserID: user.ID, Key: "test-only", KeyHash: "test-only", Name: "legacy"}
	require.NoError(t, db.Create(old).Error)
	refs := dao.NewResponseRefDAO(db)
	require.NoError(t, refs.Create(ctx, &dao.ResponseRef{ResponseID: "resp_old", ChannelID: p.ID, UserID: user.ID, APIKeyID: old.ID, NextPoll: time.Now()}))
	_, err := keys.ValidateAPIKey(ctx, old.Key)
	require.ErrorIs(t, err, errs.ErrForbidden)

	bootstrap := make(chan error, 2)
	for range 2 {
		go func() { bootstrap <- dao.BootstrapProviderGroups(ctx, db) }()
	}
	require.NoError(t, <-bootstrap)
	require.NoError(t, <-bootstrap)
	list, err := groups.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	original := list[0]
	require.True(t, original.IsDefault)
	require.Equal(t, 1.0, original.PriceMultiplier)
	require.Equal(t, []int64{p.ID}, original.ProviderIDs)
	require.Equal(t, domain.GroupPublic, original.AccessMode)
	require.Zero(t, original.UserCount)
	require.EqualValues(t, 1, original.KeyCount)
	ref, err := refs.Get(ctx, "resp_old", user.ID, old.ID)
	require.NoError(t, err)
	require.Equal(t, original.ID, ref.ProviderGroupID)
	require.Equal(t, original.Name, ref.ProviderGroupName)
	k, err := keys.ValidateAPIKey(ctx, old.Key)
	require.NoError(t, err)
	require.True(t, k.Group.Contains(p.ID))
	require.ErrorIs(t, groups.Delete(ctx, original.ID), errs.ErrInvalidParameter)

	require.NoError(t, groups.SetAccess(ctx, user.ID, true, []int64{original.ID}))
	second := &domain.ProviderGroup{AccessMode: domain.GroupPublic, Name: "new", IsDefault: true, Enabled: true, ProviderIDs: []int64{p.ID}, AllowedModels: []string{"gpt-x"}}
	require.NoError(t, groups.Save(ctx, second))
	_, _, err = keys.Create(ctx, user.ID, domain.APIKeySettings{Name: "ungranted"})
	require.ErrorIs(t, err, errs.ErrForbidden)
	newcomer := &dao.User{Status: dao.UserStatusActive, Username: "new", Email: "new@example.invalid"}
	require.NoError(t, users.Create(ctx, newcomer))
	assigned, err := groups.Available(ctx, newcomer.ID)
	require.NoError(t, err)
	require.Len(t, assigned, 2)
	require.Equal(t, second.ID, assigned[0].ID)
	key, _, err := keys.Create(ctx, newcomer.ID, domain.APIKeySettings{Name: "my-key"})
	require.NoError(t, err)
	require.Equal(t, second.ID, key.ProviderGroupID)
	require.ErrorIs(t, keys.Update(ctx, newcomer.ID, key.ID, domain.APIKeySettings{Name: "bad", AllowedModels: []string{"gpt-y"}}), errs.ErrInvalidParameter)
	require.ErrorIs(t, groups.SetUserGroups(ctx, user.ID, []int64{second.ID, 999}), errs.ErrInvalidParameter)
	_, err = keys.ValidateAPIKey(ctx, old.Key)
	require.NoError(t, err)
	require.NoError(t, groups.SetUserGroups(ctx, user.ID, []int64{}))
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	_, err = keys.ValidateAPIKey(ctx, old.Key)
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.ErrorIs(t, groups.Delete(ctx, original.ID), errs.ErrInvalidParameter)
	require.NoError(t, groups.SetUserGroups(ctx, user.ID, []int64{second.ID}))
	require.NoError(t, keys.Update(ctx, user.ID, old.ID, domain.APIKeySettings{Name: "moved", ProviderGroupID: &second.ID}))
	require.NoError(t, groups.Delete(ctx, original.ID))
	second.ProviderIDs = []int64{}
	second.UserIDs = nil
	require.NoError(t, groups.Save(ctx, second))
	k, err = keys.ValidateAPIKey(ctx, old.Key)
	require.NoError(t, err)
	require.Empty(t, k.Group.ProviderIDs)
	require.Equal(t, []string{"gpt-x"}, k.Group.AllowedModels)
}

func TestProviderGroupEndpoints(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	require.NoError(t, dao.NewGormUserDAO(db).Create(ctx, &dao.User{Status: dao.UserStatusActive, Username: "reader", Email: "reader@example.invalid"}))
	repo := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	balancers := repository.NewLoadBalanceRepository(dao.NewGormLoadBalanceDAO(db))
	rules := repository.NewRoutingRuleRepository(dao.NewGormRoutingRuleDAO(db), nil)
	l := logger.NewNopLogger()
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer client.Close()
	gw := gateway.NewScheduledGateway(repo, rules, balancers, nil, nil, l, config.DefaultConfig(), client)
	require.NoError(t, dao.NewGormUserDAO(db).Create(ctx, &dao.User{Username: "admin", Email: "admin@example.invalid", Role: dao.UserRoleAdmin, Status: dao.UserStatusActive}))
	users := usersvc.NewService(repository.NewUserRepository(dao.NewGormUserDAO(db)), nil, l)
	authSvc := auth.NewAuthService("integration-test", time.Hour)
	admin, err := authSvc.GenerateToken(2, "admin", "admin")
	require.NoError(t, err)
	user, err := authSvc.GenerateToken(1, "reader", "user")
	require.NoError(t, err)
	engine := gin.New()
	require.NoError(t, db.AutoMigrate(&dao.ModelRate{}))
	rates := modelrate.NewService(repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil), l)
	require.NoError(t, rates.Create(ctx, &domain.ModelRate{ModelPattern: "gpt-*", PromptPrice: 3, CompletionPrice: 8, Enabled: true}))
	require.NoError(t, rates.Create(ctx, &domain.ModelRate{ModelPattern: "gpt-b", PromptPrice: 5, CompletionPrice: 12, Enabled: true}))
	require.NoError(t, rates.Create(ctx, &domain.ModelRate{ModelPattern: "gpt-a", PromptPrice: 100, Enabled: false}))
	directory := catalog.NewService(groups, gw, rates, l)
	handler.NewAdminHandler(provider.NewService(repo, nil, l), nil, routingrule.NewService(rules, l), loadbalance.NewService(balancers, repo, l), keys, users, nil, gw, nil, nil, authSvc, l).WithProviderGroups(groups, directory).RegisterRoutes(engine)
	handler.NewUserHandler(users, keys, nil, gw, directory, groups, nil, authSvc, l).RegisterRoutes(engine)
	handler.NewOpenAIHandler(gw, nil, keys, l).RegisterRoutes(engine)
	do := func(token, method, path, body string, status int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s", method, path)
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		return envelope.Data
	}
	const adminGroups = "/api/admin/provider-groups"
	const grants = "/api/admin/users/1/provider-groups"
	const pools = "/api/admin/load-balance-groups"
	const routes = "/api/admin/routing-rules"
	const myKeys = "/api/user/api-keys"
	do(user, "GET", adminGroups, "", 403)
	do(admin, "POST", "/api/admin/providers", `{"name":"one","type":"openai","apiKey":"test","baseURL":"https://example.invalid","enabled":true,"models":["gpt-a","gpt-b","gpt-c"],"providerGroupIds":[1]}`, 201)
	do(admin, "POST", "/api/admin/providers", `{"name":"outside","type":"openai","apiKey":"test","baseURL":"https://example.invalid","enabled":true,"models":["gpt-private"]}`, 201)
	do(admin, "POST", adminGroups, `{"name":"team","enabled":true,"allowedModels":["gpt-a","gpt-b","alias"],"providerIds":[1],"maxConcurrency":2}`, 200)
	var providerInfo domain.Provider
	require.NoError(t, json.Unmarshal(do(admin, "GET", "/api/admin/providers/1", "", 200), &providerInfo))
	require.Equal(t, []int64{1, 2}, providerInfo.ProviderGroupIDs)
	do(user, "POST", myKeys, `{"name":"new","providerGroupId":2}`, 403)
	do(user, "GET", "/api/user/models?providerGroupId=2", "", 403)
	const catalogPath = "/api/user/model-catalog"
	do(user, "GET", "/api/admin/model-catalog", "", 403)
	require.NotContains(t, string(do(user, "GET", catalogPath, "", 200)), "team")
	require.Contains(t, string(do(admin, "GET", "/api/admin/model-catalog", "", 200)), "team")
	do(user, "GET", grants, "", 403)
	require.JSONEq(t, `{"providerGroupIds":[],"availableGroupIds":[1],"status":"active","restrictPublicGroups":false}`, string(do(admin, "GET", grants, "", 200)))
	do(admin, "GET", adminGroups+"/1/users", "", 400)
	do(admin, "GET", adminGroups+"/2/users?pageSize=101", "", 400)
	do(admin, "PATCH", adminGroups+"/2/users", `{"addUserIds":[1],"removeUserIds":[1]}`, 400)
	do(admin, "PATCH", adminGroups+"/2/users", `{"addUserIds":[1]}`, 200)
	require.JSONEq(t, `{"data":[{"id":1,"username":"reader","granted":true,"status":"active"}],"page":1,"size":1,"total":1}`, string(do(admin, "GET", adminGroups+"/2/users?q=read&grantedOnly=true&pageSize=1", "", 200)))
	require.JSONEq(t, `{"data":[{"id":2,"username":"admin","granted":false,"status":"active"}],"page":2,"size":1,"total":2}`, string(do(admin, "GET", adminGroups+"/2/users?page=2&pageSize=1", "", 200)))
	do(admin, "PATCH", adminGroups+"/2/users", `{"removeUserIds":[1]}`, 200)
	do(admin, "PUT", grants, `{"providerGroupIds":[2],"restrictPublicGroups":false}`, 200)
	do(admin, "POST", adminGroups, `{"name":"team","enabled":true}`, 400)
	available := do(user, "GET", "/api/user/provider-groups", "", 200)
	require.NotContains(t, string(available), "providerIds")
	require.NotContains(t, string(available), "userIds")
	require.Contains(t, string(available), "team")
	do(admin, "POST", routes, `{"providerGroupId":2,"pattern":"alias","providerName":"outside","ruleType":"exact","enabled":true}`, 400)
	do(admin, "POST", routes, `{"providerGroupId":2,"pattern":"alias","providerName":"one","actualModel":"gpt-b","ruleType":"exact","enabled":true}`, 201)
	do(admin, "PUT", routes+"/1", `{"pattern":"alias","providerName":"one","actualModel":"gpt-b","ruleType":"exact","enabled":false}`, 200)
	var saved []domain.RoutingRule
	require.NoError(t, json.Unmarshal(do(admin, "GET", routes, "", 200), &saved))
	require.Len(t, saved, 1)
	require.EqualValues(t, 2, saved[0].ProviderGroupID)
	require.False(t, saved[0].Enabled)
	do(admin, "PUT", routes+"/1", `{"pattern":"alias","providerName":"one","actualModel":"gpt-b","ruleType":"exact","enabled":true}`, 200)
	do(admin, "POST", pools, `{"name":"bad","providerGroupId":2,"modelPattern":"gpt-*","enabled":true,"strategy":"failover","members":[{"providerName":"outside"}]}`, 400)
	do(admin, "POST", pools, `{"name":"auto","providerGroupId":2,"modelPattern":"gpt-*","enabled":true,"strategy":"least-usage","inheritProviders":true}`, 201)
	do(admin, "PUT", pools+"/1/sticky", `{"enabled":true}`, 200)
	do(admin, "POST", pools, `{"name":"global","modelPattern":"gpt-*","enabled":true,"strategy":"round-robin","members":[{"providerName":"one"}]}`, 201)
	do(admin, "DELETE", adminGroups+"/2", "", 400)
	require.JSONEq(t, `["alias","gpt-a","gpt-b"]`, string(do(user, "GET", "/api/user/models?providerGroupId=2", "", 200)))
	require.JSONEq(t, `["alias","gpt-a","gpt-b","gpt-c"]`, string(do(user, "GET", "/api/user/models", "", 200)))
	// 同一对外别名可在不同组路由至两个价格不同的模型，旧列表仍然只显示一次。
	do(admin, "POST", routes, `{"providerGroupId":1,"pattern":"alias","providerName":"one","actualModel":"gpt-a","ruleType":"exact","enabled":true}`, 201)
	require.JSONEq(t, `["alias","gpt-a","gpt-b","gpt-c"]`, string(do(user, "GET", "/api/user/models", "", 200)))
	body := do(user, "GET", catalogPath, "", 200)
	for _, private := range []string{"actualModel", "providerIds", "userIds", "gpt-private", "providerName"} {
		require.NotContains(t, string(body), private)
	}
	var catalog struct {
		Groups []struct {
			Name   string
			Models []struct {
				ModelName string
				Price     struct{ PromptPrice float64 }
			}
		}
	}
	require.NoError(t, json.Unmarshal(body, &catalog))
	require.Len(t, catalog.Groups, 2)
	require.Len(t, catalog.Groups[0].Models, 4)
	require.Equal(t, "alias", catalog.Groups[0].Models[0].ModelName)
	require.Equal(t, 3.0, catalog.Groups[0].Models[0].Price.PromptPrice)
	require.Equal(t, "team", catalog.Groups[1].Name)
	require.Len(t, catalog.Groups[1].Models, 3)
	require.Equal(t, "alias", catalog.Groups[1].Models[0].ModelName)
	require.Equal(t, 5.0, catalog.Groups[1].Models[0].Price.PromptPrice)
	require.Equal(t, 3.0, catalog.Groups[1].Models[1].Price.PromptPrice)
	require.Contains(t, string(do(admin, "GET", "/api/admin/model-catalog", "", 200)), `"actualModel":"gpt-b"`)
	for _, value := range []string{"0", "-1", "101", "0.1234567"} {
		do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":true,"priceMultiplier":`+value+`}`, 400)
	}
	do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":true,"priceMultiplier":0.6}`, 200)
	do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":true}`, 200)
	g, err := groups.Authorized(ctx, 1, 2)
	require.NoError(t, err)
	require.Equal(t, 0.6, g.PriceMultiplier)
	require.NoError(t, json.Unmarshal(do(user, "GET", catalogPath, "", 200), &catalog))
	require.Equal(t, 3.0, catalog.Groups[1].Models[0].Price.PromptPrice)
	require.Equal(t, 1.8, catalog.Groups[1].Models[1].Price.PromptPrice)
	require.Equal(t, 3.0, catalog.Groups[0].Models[0].Price.PromptPrice)
	var legacy []domain.ModelWithPricing
	require.NoError(t, json.Unmarshal(do(user, "GET", "/api/user/models-with-pricing?providerGroupId=2", "", 200), &legacy))
	require.Equal(t, 0.6, legacy[0].PriceMultiplier)
	require.Equal(t, 3.0, legacy[0].PromptPrice)
	require.Equal(t, 1.8, legacy[1].PromptPrice)
	var issued struct {
		Key string `json:"key"`
	}
	require.NoError(t, json.Unmarshal(do(user, "POST", myKeys, `{"name":"new","providerGroupId":2,"allowedModels":["gpt-b"]}`, 201), &issued))
	require.NotEmpty(t, issued.Key)
	const keyGroup = "/api/admin/api-keys/1/provider-group"
	do(user, "PUT", keyGroup, `{"providerGroupId":1}`, 403)
	do(admin, "PUT", keyGroup, `{"providerGroupId":1}`, 200)
	k, err := keys.ValidateAPIKey(ctx, issued.Key)
	require.NoError(t, err)
	require.EqualValues(t, 1, k.ProviderGroupID)
	require.Equal(t, []string{"gpt-b"}, k.AllowedModels)
	do(admin, "PUT", keyGroup, `{"providerGroupId":2}`, 200)
	require.JSONEq(t, `[{"id":"gpt-b","object":"model","created":0,"owned_by":"ai-gateway"}]`, string(do(issued.Key, "GET", "/v1/models", "", 200)))
	do(issued.Key, "POST", "/v1/chat/completions", `{"model":"gpt-a","messages":[{"role":"user","content":"test"}]}`, 403)
	do(user, "PUT", myKeys+"/1", `{"name":"new","allowedModels":[]}`, 200)
	do(issued.Key, "POST", "/v1/chat/completions", `{"model":"gpt-c","messages":[{"role":"user","content":"test"}]}`, 403)
	loads := do(admin, "GET", adminGroups+"/load", "", 200)
	require.Contains(t, string(loads), `"available":1`)
	var disabled domain.ProviderGroup
	require.NoError(t, json.Unmarshal(do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":false}`, 200), &disabled))
	require.Equal(t, []string{"gpt-a", "gpt-b", "alias"}, disabled.AllowedModels)
	require.NotContains(t, string(do(admin, "GET", "/api/admin/model-catalog", "", 200)), "team")
	do(issued.Key, "GET", "/v1/models", "", 403)
	do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":true,"allowedModels":["gpt-b"]}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 200)
	for _, status := range []string{"disabled", "pending"} {
		do(admin, "PUT", "/api/admin/users/1", `{"status":"`+status+`"}`, 200)
		do(issued.Key, "GET", "/v1/models", "", 403)
		do(user, "GET", catalogPath, "", 401)
		do(admin, "PUT", keyGroup, `{"providerGroupId":1}`, 403)
	}
	do(admin, "PUT", "/api/admin/users/1", `{"status":"active"}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 200)
	do(admin, "PUT", grants, `{"providerGroupIds":[]}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 403)
	do(admin, "PUT", keyGroup, `{"providerGroupId":1}`, 403)
	require.JSONEq(t, "[]", string(do(user, "GET", "/api/user/provider-groups", "", 200)))
	require.JSONEq(t, `{"groups":[],"pricingUnavailable":false}`, string(do(user, "GET", catalogPath, "", 200)))
	do(admin, "PUT", grants, `{"restrictPublicGroups":false,"providerGroupIds":[]}`, 200)
	do(admin, "PUT", keyGroup, `{"providerGroupId":1}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 200)
	do(admin, "PUT", adminGroups+"/1", `{"name":"标准组","enabled":true,"isDefault":true,"accessMode":"exclusive"}`, 400)
	do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":true,"accessMode":"public"}`, 200)
	require.Contains(t, string(do(user, "GET", "/api/user/provider-groups", "", 200)), "team")
	do(admin, "PUT", grants, `{"restrictPublicGroups":true,"providerGroupIds":[2]}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 403)
	do(user, "POST", myKeys, `{"name":"missing default"}`, 403)
	do(user, "GET", "/api/user/models-with-pricing?providerGroupId=1", "", 403)
	require.NotContains(t, string(do(user, "GET", catalogPath, "", 200)), "gpt-c")
	do(admin, "PUT", adminGroups+"/2", `{"name":"team","enabled":true,"accessMode":"exclusive"}`, 200)
	do(admin, "PUT", keyGroup, `{"providerGroupId":2}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 200)
	do(admin, "PATCH", adminGroups+"/2/users", `{"removeUserIds":[1]}`, 200)
	do(issued.Key, "GET", "/v1/models", "", 403)
	do(admin, "PUT", "/api/admin/users/2", `{"role":"user"}`, 200)
	do(admin, "GET", adminGroups, "", 401)
}
