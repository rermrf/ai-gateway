package integration_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/billing"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

func TestBillingAdminAndAutomaticRetry(t *testing.T) {
	db, _, instance, log := billingFixture(t)
	ctx := t.Context()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_audit BEFORE INSERT ON usage_logs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='private-message'").Error)
	svc := instance()
	require.NoError(t, svc.LogRequest(ctx, log))
	var task dao.BillingTask
	require.Eventually(t, func() bool { return db.Where("attempts = 1").Take(&task).Error == nil }, 3*time.Second, 10*time.Millisecond)
	authSvc := auth.NewAuthService("local-billing-test", time.Hour)
	h := handler.NewAdminHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, authSvc, logger.NewNopLogger()).WithBilling(svc)
	engine := gin.New()
	h.RegisterRoutes(engine)
	do := func(role, method, path string, code int) string {
		t.Helper()
		token, err := authSvc.GenerateToken(1, "test", role)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/api/admin/billing/tasks"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, code, rec.Code)
		return rec.Body.String()
	}
	path := "/" + task.ID + "/retry"
	do("user", "GET", "", 403)
	do("user", "POST", path, 403)
	do("admin", "GET", "?pageSize=101", 400)
	body := do("admin", "GET", "", 200)
	require.Contains(t, body, task.ID)
	for _, hidden := range []string{"private-message", "pricing", "web_search_call", "group:1", "payload"} {
		require.NotContains(t, body, hidden)
	}
	do("admin", "POST", "/bad/retry", 400)
	require.NoError(t, db.Exec("DROP TRIGGER reject_audit").Error)
	require.NoError(t, db.Model(&task).Update("next_attempt_at", time.Now().Add(-time.Second)).Error)
	require.NoError(t, instance().Recover(ctx))
	require.NotContains(t, do("admin", "GET", "", 200), task.ID)
	do("admin", "POST", path, 200)
	do("admin", "POST", "/"+uuid.NewString()+"/retry", 404)
	var n int64
	require.NoError(t, db.Model(&dao.WalletTransaction{}).Count(&n).Error)
	require.EqualValues(t, 1, n)
}

func TestBillingManualUpgrade(t *testing.T) {
	db, _, _ := groupDatabase(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}))
	require.NoError(t, db.Exec("ALTER TABLE usage_logs DROP INDEX uk_usage_settlement, DROP COLUMN settlement_id").Error)
	require.NoError(t, db.Exec("INSERT INTO usage_logs(user_id) VALUES(1),(2)").Error)
	raw, err := os.ReadFile("../../scripts/mysql/029_billing_tasks.sql")
	require.NoError(t, err)
	for _, stmt := range strings.Split(string(raw), ";") {
		if strings.TrimSpace(stmt) != "" {
			require.NoError(t, db.Exec(stmt).Error)
		}
	}
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}, &dao.BillingTask{}))
	id := uuid.NewString()
	require.NoError(t, db.Create(&dao.UsageLog{UserID: 1, SettlementID: &id}).Error)
	require.Error(t, db.Create(&dao.UsageLog{UserID: 2, SettlementID: &id}).Error)
}

func billingFixture(t *testing.T) (*gorm.DB, *config.Config, func() billing.Service, *domain.UsageLog) {
	t.Helper()
	db, _, keys := groupDatabase(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}, &dao.BillingTask{}, &dao.Wallet{}, &dao.WalletTransaction{}))
	require.NoError(t, db.Create(&dao.Wallet{UserID: 8, Balance: 10}).Error)
	key := &dao.APIKey{UserID: 8, Name: "test", ProviderGroupID: 9}
	require.NoError(t, db.Create(key).Error)
	cfg := config.DefaultConfig()
	cfg.BillingSpoolDir = t.TempDir()
	l := logger.NewNopLogger()
	newService := func() billing.Service {
		w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
		logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
		u := usage.NewService(logs, w, nil, keys, l)
		return billing.NewService(repository.NewBillingRepository(dao.NewBillingDAO(db), cfg), u, l)
	}
	return db, cfg, newService, &domain.UsageLog{
		UserID: 8, APIKeyID: &key.ID, RequestID: "same-client-id", SharedKey: "group:1", ProviderGroupID: 9,
		InputTokens: 100000, OutputTokens: 10000, Model: "test", CreatedAt: time.Now(),
		ToolCalls: map[string]int{"web_search_call": 1}, Pricing: domain.NewPriceSnapshot(domain.ModelRate{
			PromptPrice: 2, CompletionPrice: 5, Tiers: []domain.RateTier{{AboveTokens: 90000, PromptPrice: 3, CompletionPrice: 10}},
		}, 1.5, map[string]float64{"web_search_call": 0.01}),
	}
}

func TestBillingRecoveryAndConcurrentReplay(t *testing.T) {
	db, cfg, instance, log := billingFixture(t)
	m := metrics.New(nil)
	ctx := metrics.WithMeter(t.Context(), m)
	repo := repository.NewBillingRepository(dao.NewBillingDAO(db), cfg)
	costMultiplier := 0.75
	log.Pricing.SubscriptionKey = "original"
	log.Pricing.CostMultiplier = &costMultiplier
	id := uuid.NewString()
	ready, err := repo.Enqueue(ctx, id, log)
	require.NoError(t, err)
	require.True(t, ready)
	log.Pricing.Multiplier = 4
	log.Pricing.SubscriptionKey = "rebound"
	costMultiplier = 2
	require.NoError(t, db.Exec("CREATE TRIGGER reject_bill BEFORE INSERT ON usage_logs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='unavailable'").Error)
	restarted := instance()
	require.NoError(t, restarted.Recover(ctx))
	rows, n, err := restarted.ListFailures(ctx, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Len(t, rows, 1)
	require.Equal(t, 1, rows[0].Attempts)
	require.True(t, rows[0].NextAttemptAt.After(time.Now()))
	check := func(balance, used float64, count int64) {
		t.Helper()
		var w dao.Wallet
		require.NoError(t, db.Where("user_id = ?", 8).First(&w).Error)
		require.Equal(t, balance, w.Balance)
		var key dao.APIKey
		require.NoError(t, db.First(&key, *log.APIKeyID).Error)
		require.Equal(t, used, key.UsedAmount)
		for _, model := range []any{&dao.WalletTransaction{}, &dao.UsageLog{}} {
			var total int64
			require.NoError(t, db.Model(model).Count(&total).Error)
			require.Equal(t, count, total)
		}
	}
	check(10, 0, 0)
	require.NoError(t, restarted.Recover(ctx))
	for range 7 {
		require.Error(t, restarted.Retry(ctx, id))
	}
	rows, _, err = restarted.ListFailures(ctx, 1, 10)
	require.NoError(t, err)
	require.Equal(t, 8, rows[0].Attempts)
	require.Nil(t, rows[0].NextAttemptAt)
	require.NoError(t, db.Exec("DROP TRIGGER reject_bill").Error)
	require.NoError(t, restarted.Recover(ctx))
	check(10, 0, 0)
	var wg errgroup.Group
	for range 12 {
		wg.Go(func() error { return instance().Retry(ctx, id) })
	}
	require.NoError(t, wg.Wait())
	check(9.39, 0.61, 1)
	var row dao.UsageLog
	require.NoError(t, db.First(&row).Error)
	require.Equal(t, id, *row.SettlementID)
	require.Equal(t, "group:1", row.SharedKey)
	require.Equal(t, "original", row.SubscriptionKey)
	require.Equal(t, 0.31, *row.UpstreamCost)
	require.Equal(t, 1.5, *row.PriceMultiplier)
	require.Equal(t, 0.01, *row.ToolCost)
	// 首次提交结果未知，重放同一个结算 ID 也不能重复扣费。
	_, err = repo.Enqueue(ctx, id, log)
	require.NoError(t, err)
	require.NoError(t, restarted.Recover(ctx))
	check(9.39, 0.61, 1)
	require.ErrorIs(t, restarted.Retry(ctx, uuid.NewString()), errs.ErrNotFound)
	body := billingMetrics(m)
	require.Contains(t, body, `aigw_billing_settlement_total{path="ordinary",result="committed"} 1`+"\n")
	require.Contains(t, body, `aigw_billing_settlement_total{path="ordinary",result="failed"} 8`+"\n")
	require.Contains(t, body, `aigw_billing_settlement_total{path="ordinary",result="skipped"} 12`+"\n")
}

func TestBillingDiskRecoveryAndRepeatedRequestID(t *testing.T) {
	db, cfg, instance, log := billingFixture(t)
	ctx := t.Context()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_queue BEFORE INSERT ON billing_tasks FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test'").Error)
	svc := instance()
	for range 2 {
		require.NoError(t, svc.LogRequest(ctx, log))
	}
	files, err := filepath.Glob(filepath.Join(cfg.BillingSpoolDir, "*.json"))
	require.NoError(t, err)
	require.Len(t, files, 2)
	info, err := os.Stat(files[0])
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	original, err := os.ReadFile(files[0])
	require.NoError(t, err)
	cfg.BillingSpoolDir = files[0]
	require.Error(t, instance().LogRequest(ctx, log))
	cfg.BillingSpoolDir = filepath.Dir(files[0])
	require.NoError(t, db.Exec("DROP TRIGGER reject_queue").Error)
	require.NoError(t, instance().Recover(ctx))
	entries, err := os.ReadDir(cfg.BillingSpoolDir)
	require.NoError(t, err)
	require.Empty(t, entries)
	// 模拟写入数据库已成功，实例在清理本地文件前退出。
	require.NoError(t, os.WriteFile(files[0], original, 0600))
	require.NoError(t, instance().Recover(ctx))
	var logs []dao.UsageLog
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, 2)
	require.NotEqual(t, *logs[0].SettlementID, *logs[1].SettlementID)
	require.Equal(t, logs[0].RequestID, logs[1].RequestID)
	var wallet dao.Wallet
	require.NoError(t, db.Where("user_id=8").First(&wallet).Error)
	require.Equal(t, 8.78, wallet.Balance)
}

func billingMetrics(m *metrics.Meter) string {
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestBillingBacklogSnapshots(t *testing.T) {
	db, cfg, _, _ := billingFixture(t)
	require.NoError(t, db.AutoMigrate(&dao.ResponseRef{}))
	now := time.Now()
	past, future := now.Add(-10*time.Minute), now.Add(time.Hour)
	for _, task := range []dao.BillingTask{
		{NextAttemptAt: &past},
		{Attempts: 1, NextAttemptAt: &past},
		{Attempts: 1, NextAttemptAt: &future},
		{Attempts: 8},
	} {
		task.ID, task.CreatedAt, task.Payload = uuid.NewString(), past, "{}"
		require.NoError(t, db.Create(&task).Error)
	}
	for _, ref := range []dao.ResponseRef{
		{ResponseID: "overdue", Pending: true, NextPoll: past},
		{ResponseID: "leased", Pending: true, NextPoll: future},
		{ResponseID: "finished", NextPoll: past},
	} {
		ref.CreatedAt = past
		require.NoError(t, db.Create(&ref).Error)
	}
	for _, file := range []string{uuid.NewString() + ".json", ".pending-1", "foreign.json"} {
		require.NoError(t, os.WriteFile(filepath.Join(cfg.BillingSpoolDir, file), []byte("{}"), 0600))
	}
	m := metrics.New(nil)
	ctx := metrics.WithMeter(t.Context(), m)
	s := billing.NewBacklogService(repository.NewBacklogRepository(dao.NewBacklogDAO(db), cfg))
	require.NoError(t, s.Refresh(ctx))
	body := billingMetrics(m)
	for _, state := range []string{"new", "retry_due", "backoff", "manual", "spool"} {
		require.Contains(t, body, `aigw_billing_tasks{state="`+state+`"} 1`+"\n")
	}
	require.Contains(t, body, `aigw_billing_tasks{state="due"} 2`)
	require.Contains(t, body, `aigw_responses_pending{state="overdue"} 1`)
	require.Contains(t, body, `aigw_responses_pending{state="pending"} 2`)
	require.Regexp(t, `aigw_billing_oldest_age_seconds\{state="due"\} 60[0-9]`, body)
	// 单个数据源失败不能显示为队列清空，也不能影响其他快照。
	require.NoError(t, db.Migrator().DropTable(&dao.BillingTask{}))
	require.Error(t, s.Refresh(ctx))
	body = billingMetrics(m)
	require.Contains(t, body, `aigw_snapshot_available{source="billing"} 0`)
	require.Contains(t, body, `aigw_snapshot_timestamp_seconds{source="billing"}`)
	require.NotContains(t, body, `aigw_billing_tasks{state="due"}`)
	require.Contains(t, body, `aigw_billing_tasks{state="spool"} 1`)
	require.Contains(t, body, `aigw_responses_pending{state="pending"} 2`)
	require.NoError(t, db.AutoMigrate(&dao.BillingTask{}))
	require.NoError(t, s.Refresh(ctx))
	require.Contains(t, billingMetrics(m), `aigw_billing_tasks{state="due"} 0`)
}
