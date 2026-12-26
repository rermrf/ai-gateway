package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/billing"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

func TestGroupPricingAtomicSettlement(t *testing.T) {
	db, _, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.Wallet{}, &dao.WalletTransaction{}, &dao.UsageLog{}))
	require.NoError(t, db.Create(&dao.Wallet{UserID: 8, Balance: 10}).Error)
	key := &dao.APIKey{UserID: 8, Name: "test", ProviderGroupID: 9}
	require.NoError(t, db.Create(key).Error)
	l := logger.NewNopLogger()
	w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	u := usage.NewService(logs, w, nil, keys, l)
	post := func(id string) error {
		return u.LogRequest(ctx, &domain.UsageLog{
			RequestID: id, UserID: 8, APIKeyID: &key.ID, ProviderGroupID: 5, ChannelID: 3, Model: "priced",
			InputTokens: 1, OutputTokens: 10, ToolCalls: map[string]int{"web_search_call": 1},
			Pricing: domain.NewPriceSnapshot(domain.ModelRate{PromptPrice: 0.005, CompletionPrice: 1}, 1.5, map[string]float64{"web_search_call": 0.01}),
		})
	}
	assertBalances := func(balance, used float64, count int64) {
		t.Helper()
		var k dao.APIKey
		require.NoError(t, db.First(&k, key.ID).Error)
		require.Equal(t, used, k.UsedAmount)
		var walletRow dao.Wallet
		require.NoError(t, db.Where("user_id=8").First(&walletRow).Error)
		require.Equal(t, balance, walletRow.Balance)
		for _, table := range []any{&dao.WalletTransaction{}, &dao.UsageLog{}} {
			var n int64
			require.NoError(t, db.Model(table).Count(&n).Error)
			require.Equal(t, count, n)
		}
	}
	// 在扣减余额后的每个步骤注入错误，检查所有表均已回滚。
	for _, step := range []string{"INSERT ON wallet_transactions", "UPDATE ON api_keys", "INSERT ON usage_logs"} {
		require.NoError(t, db.Exec("CREATE TRIGGER reject_write BEFORE "+step+" FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test'").Error)
		require.Error(t, post("rollback"))
		assertBalances(10, 0, 0)
		require.NoError(t, db.Exec("DROP TRIGGER reject_write").Error)
	}
	var wg errgroup.Group
	for i := range 10 {
		wg.Go(func() error { return post(fmt.Sprint(i)) })
	}
	require.NoError(t, wg.Wait())
	assertBalances(9.89984990, 0.10015010, 10)
	rows, total, err := logs.List(ctx, 1, 10, map[string]any{"provider_group_id": 5})
	require.NoError(t, err)
	require.EqualValues(t, 10, total)
	for _, row := range rows {
		require.Equal(t, 1.5, *row.PriceMultiplier)
		require.Equal(t, 0.000010005, *row.BaseCost)
		require.Equal(t, 0.01001501, *row.Cost)
		require.Equal(t, 0.01, *row.ToolCost)
	}
	var broken int64
	require.NoError(t, db.Model(&dao.WalletTransaction{}).Where("balance_before + amount <> balance_after").Count(&broken).Error)
	require.Zero(t, broken)
}

type finishedResponseGateway struct{ gateway.GatewayService }

func (finishedResponseGateway) ResponseAction(context.Context, domain.ResponseRef, domain.ResponseAction) (*domain.ChatResponse, error) {
	return &domain.ChatResponse{Status: "completed", Usage: &domain.TokenUsage{
		PromptTokens: 100001, CompletionTokens: 10000, ToolCalls: map[string]int{"web_search_call": 1},
	}}, nil
}

func TestBackgroundPricingSnapshotSurvivesRestart(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.ResponseRef{}, &dao.Wallet{}, &dao.WalletTransaction{}, &dao.UsageLog{}, &dao.APIKey{}, &dao.ModelRate{}))
	require.NoError(t, db.Create(&dao.Wallet{UserID: 7, Balance: 5}).Error)
	require.NoError(t, db.Create(&dao.APIKey{ID: 4, UserID: 7, ProviderGroupID: 99}).Error)
	ref := domain.ResponseRef{
		ResponseID: "resp_pricing", ProviderGroupID: 5, ProviderGroupName: "original", ChannelID: 3, Model: "alias", ActualModel: "priced",
		UserID: 7, APIKeyID: 4, Pending: true, CreatedAt: time.Now(), NextPoll: time.Now().Add(-time.Second),
		Pricing: domain.NewPriceSnapshot(domain.ModelRate{PromptPrice: 1, CompletionPrice: 5, Tiers: []domain.RateTier{
			{AboveTokens: 100000, PromptPrice: 2, CompletionPrice: 10},
		}}, 0.6, map[string]float64{"web_search_call": 0.01}),
	}
	zero := 0.0
	ref.Pricing.CostMultiplier = &zero
	ref.Pricing.SubscriptionKey = "background"
	require.NoError(t, repository.NewResponseRefRepository(dao.NewResponseRefDAO(db)).Create(ctx, &ref))
	// 模拟进程重启，管理员已修改模型单价、工具单价和密钥分组。
	require.NoError(t, db.Create(&dao.ModelRate{ModelPattern: "priced", PromptPrice: 200, CompletionPrice: 100}).Error)
	l := logger.NewNopLogger()
	w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
	keys := apikey.NewService(repository.NewAPIKeyRepository(dao.NewGormAPIKeyDAO(db), nil), nil, l)
	rates := modelrate.NewService(repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil), l)
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	u := usage.NewPricedService(logs, w, rates, keys, l, &config.Config{ResponsesToolPrices: map[string]float64{"web_search_call": 0.9}})
	refs := repository.NewResponseRefRepository(dao.NewResponseRefDAO(db))
	svc := chat.NewPersistentService(finishedResponseGateway{}, w, u, l, refs, config.DefaultConfig().Responses)
	require.NoError(t, svc.PollPendingResponses(ctx))
	require.NoError(t, svc.PollPendingResponses(ctx))
	rows, _, err := logs.List(ctx, 1, 10, nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 0.1900012, *rows[0].Cost)
	require.Equal(t, "background", rows[0].SubscriptionKey)
	require.Equal(t, 0.01, *rows[0].UpstreamCost)
	require.Equal(t, 0.6, *rows[0].PriceMultiplier)
	require.Equal(t, 0.01, *rows[0].ToolCost)
	require.Equal(t, 100000, *rows[0].TierAboveTokens)
	require.EqualValues(t, 5, rows[0].ProviderGroupID)
	balance, err := w.GetBalance(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 4.8099988, balance.Balance)
}

// 在上游收到请求后修改分组和费率，返回时由真实 HTTP、钱包和用量服务完成结算。
func TestPriceChangeDuringRequest(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.Wallet{}, &dao.WalletTransaction{}, &dao.UsageLog{}, &dao.ModelRate{}, &dao.BillingTask{}))
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	require.NoError(t, dao.NewGormUserDAO(db).Create(ctx, &dao.User{Status: dao.UserStatusActive, Username: "tester", Email: "tester@example.invalid"}))
	require.NoError(t, db.Create(&dao.Wallet{UserID: 1, Balance: 10}).Error)
	l := logger.NewNopLogger()
	rates := modelrate.NewService(repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil), l)
	rate := &domain.ModelRate{ModelPattern: "target", PromptPrice: 2, CompletionPrice: 10, Enabled: true}
	require.NoError(t, rates.Create(ctx, rate))
	repo := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	rules := repository.NewRoutingRuleRepository(dao.NewGormRoutingRuleDAO(db), nil)
	balancers := repository.NewLoadBalanceRepository(dao.NewGormLoadBalanceDAO(db))
	received, release := make(chan struct{}, 1), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "Provider-A")
		received <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = fmt.Fprint(w, `{"id":"chatcmpl-demo","object":"chat.completion","model":"target","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100000,"completion_tokens":10000,"total_tokens":110000}}`)
	}))
	defer server.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	p := &domain.Provider{Name: "test", Models: []string{"target"}, Type: "openai", BaseURL: server.URL, APIKey: "test", Enabled: true}
	require.NoError(t, repo.Create(ctx, p))
	group := &domain.ProviderGroup{Name: "pricing", Enabled: true, PriceMultiplier: 0.6, ProviderIDs: []int64{p.ID}, UserIDs: []int64{1}}
	require.NoError(t, groups.Save(ctx, group))
	require.NoError(t, rules.Create(ctx, &domain.RoutingRule{RuleType: "exact", ProviderName: p.Name, Pattern: "alias", ActualModel: "target", Enabled: true, ProviderGroupID: group.ID}))
	key, raw, err := keys.Create(ctx, 1, domain.APIKeySettings{Name: "demo", ProviderGroupID: &group.ID})
	require.NoError(t, err)
	g := gateway.NewManagedGateway(repo, rules, balancers, nil, nil, l, config.DefaultConfig(), nil, nil, rates)
	w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	u := usage.NewService(logs, w, rates, keys, l)
	engine := gin.New()
	engine.Use(middleware.RequestID(), middleware.Logger(l))
	cfg := config.DefaultConfig()
	cfg.BillingSpoolDir = t.TempDir()
	bills := billing.NewService(repository.NewBillingRepository(dao.NewBillingDAO(db), cfg), u, l)
	handler.NewOpenAIHandler(g, chat.NewPersistentService(g, w, bills, l, nil, cfg.Responses), keys, l).RegisterRoutes(engine)
	clientID := strings.Repeat("ReqA", 32)
	send := func() int {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"alias","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+raw)
		req.Header.Set("User-Agent", strings.Repeat("agent", 150))
		req.Header.Set("X-Request-ID", clientID)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec.Code
	}
	first := make(chan int, 1)
	go func() { first <- send() }()
	select {
	case <-received:
	case code := <-first:
		t.Fatalf("request ended before dispatch, HTTP %d", code)
	case <-time.After(4 * time.Second):
		t.Fatal("missing upstream request")
	}
	group.PriceMultiplier = 1.5
	require.NoError(t, groups.Save(ctx, group))
	rate.PromptPrice = 4
	require.NoError(t, rates.Update(ctx, rate))
	close(release)
	require.Equal(t, 200, <-first)
	check := func(n int64) {
		require.Eventually(t, func() bool {
			var count int64
			return db.Model(&dao.UsageLog{}).Count(&count).Error == nil && count == n
		}, 3*time.Second, 10*time.Millisecond)
	}
	check(1)
	require.Equal(t, 200, send())
	check(2)
	var rows []dao.UsageLog
	require.NoError(t, db.Order("id").Find(&rows).Error)
	require.Equal(t, "target", rows[0].Model)
	require.NotNil(t, rows[0].SettlementID)
	require.NotNil(t, rows[1].SettlementID)
	require.NotEqual(t, *rows[0].SettlementID, *rows[1].SettlementID)
	require.Len(t, rows[0].UserAgent, 512)
	require.Equal(t, clientID, rows[0].RequestID)
	require.Equal(t, clientID, rows[1].RequestID)
	require.Len(t, rows[0].ExecutionID, 36)
	require.Len(t, rows[1].ExecutionID, 36)
	require.NotEqual(t, rows[0].ExecutionID, rows[1].ExecutionID)
	require.Equal(t, "Provider-A", rows[0].UpstreamRequestID)
	for _, tc := range []struct {
		column, value string
		want          int64
	}{
		{"request_id", clientID, 2}, {"request_id", strings.ToLower(clientID), 0},
		{"execution_id", rows[0].ExecutionID, 1}, {"upstream_request_id", "Provider-A", 2},
	} {
		_, n, err := u.ListLogs(ctx, 1, 10, map[string]any{tc.column: tc.value, "user_id": int64(1)})
		require.NoError(t, err)
		require.Equal(t, tc.want, n)
	}
	require.Equal(t, 0.6, *rows[0].PriceMultiplier)
	require.Equal(t, 0.18, *rows[0].Cost)
	require.Equal(t, 1.5, *rows[1].PriceMultiplier)
	require.Equal(t, 0.75, *rows[1].Cost)
	balance, err := w.GetBalance(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 9.07, balance.Balance)
	var saved dao.APIKey
	require.NoError(t, db.First(&saved, key.ID).Error)
	require.Equal(t, 0.93, saved.UsedAmount)
}

func TestGroupPriceUpgrade(t *testing.T) {
	db, _, _ := groupDatabase(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}))
	// 模拟 025 版已有分组、浮点密钥用量和缺少快照的历史账单。
	require.NoError(t, db.Exec("ALTER TABLE provider_groups DROP COLUMN price_multiplier").Error)
	require.NoError(t, db.Exec("ALTER TABLE api_keys MODIFY COLUMN used_amount DOUBLE DEFAULT 0").Error)
	require.NoError(t, db.Exec("ALTER TABLE response_refs DROP COLUMN pricing").Error)
	require.NoError(t, db.Exec("ALTER TABLE usage_logs DROP COLUMN base_cost, DROP COLUMN price_multiplier").Error)
	require.NoError(t, db.Exec("INSERT INTO provider_groups(name,enabled,is_default) VALUES('original',1,1)").Error)
	require.NoError(t, db.Create(&dao.APIKey{Name: "existing", UserID: 7, UsedAmount: 3.12345678}).Error)
	require.NoError(t, db.Exec("INSERT INTO usage_logs(user_id,cost) VALUES(7,0.12345678)").Error)
	for range 2 {
		require.NoError(t, db.AutoMigrate(&dao.ProviderGroup{}, &dao.APIKey{}, &dao.ResponseRef{}, &dao.UsageLog{}))
	}
	var group dao.ProviderGroup
	require.NoError(t, db.First(&group).Error)
	require.Equal(t, 1.0, group.PriceMultiplier)
	var key dao.APIKey
	require.NoError(t, db.First(&key).Error)
	require.Equal(t, 3.12345678, key.UsedAmount)
	var column string
	require.NoError(t, db.Raw("SELECT column_type FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='api_keys' AND column_name='used_amount'").Scan(&column).Error)
	require.Equal(t, "decimal(20,8)", column)
	require.NoError(t, db.Exec("ALTER TABLE api_keys MODIFY COLUMN used_amount DECIMAL(15,6) DEFAULT 0").Error)
	require.NoError(t, db.AutoMigrate(&dao.APIKey{}))
	require.NoError(t, db.Raw("SELECT column_type FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='api_keys' AND column_name='used_amount'").Scan(&column).Error)
	require.Equal(t, "decimal(20,8)", column)
	var log dao.UsageLog
	require.NoError(t, db.First(&log).Error)
	require.Equal(t, 0.12345678, *log.Cost)
	require.Nil(t, log.BaseCost)
	require.Nil(t, log.PriceMultiplier)
}
