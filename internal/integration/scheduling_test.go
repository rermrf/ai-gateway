package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/job"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache/scheduling"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
	"ai-gateway/internal/service/loadbalance"
	"ai-gateway/internal/service/usage"
)

func TestSchedulingPersistence(t *testing.T) {
	db, _, _ := groupDatabase(t)
	require.NoError(t, dao.BootstrapProviderGroups(t.Context(), db))
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}, &dao.SystemSetting{}))
	ctx := t.Context()
	providers := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	repo := repository.NewLoadBalanceRepository(dao.NewGormLoadBalanceDAO(db))
	service := loadbalance.NewService(repo, providers, logger.NewNopLogger())
	shared := &domain.ConcurrencyGroup{Name: "shared", MaxConcurrency: 3}
	require.NoError(t, service.SaveConcurrencyGroup(ctx, shared))
	require.Positive(t, shared.ID)
	p := &domain.Provider{Name: "test", Type: "openai", APIKey: "test", MaxConcurrency: 2, ConcurrencyGroupID: shared.ID, Enabled: true}
	require.NoError(t, providers.Create(ctx, p))
	list, err := providers.List(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, list[0].MaxConcurrency)
	require.Equal(t, shared.ID, list[0].ConcurrencyGroupID)
	require.ErrorIs(t, service.DeleteConcurrencyGroup(ctx, shared.ID), errs.ErrInvalidParameter)
	group := &domain.LoadBalanceGroup{Name: "pool", ModelPattern: "gpt-*", Strategy: "least-utilization", StickyTTL: 120, StickyEnabled: true, StickyMode: "strict", Members: []domain.LoadBalanceMember{{ProviderName: "test", Weight: 5, Priority: 3}}}
	require.NoError(t, service.CreateGroup(ctx, group))
	groups, err := service.ListGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.False(t, groups[0].Enabled)
	require.Equal(t, 120, groups[0].StickyTTL)
	require.Equal(t, 5, groups[0].Members[0].Weight)
	group.Enabled = true
	group.Members[0].Weight = 8
	require.NoError(t, service.UpdateGroup(ctx, group))
	before, err := repo.GetMembers(ctx, group.ID)
	require.NoError(t, err)
	group.Members = nil
	group.StickyEnabled = false
	require.NoError(t, service.UpdateGroup(ctx, group))
	groups, err = service.ListGroups(ctx)
	require.NoError(t, err)
	require.True(t, groups[0].Enabled)
	require.False(t, groups[0].StickyEnabled)
	require.Len(t, groups[0].Members, 1)
	require.Equal(t, 8, groups[0].Members[0].Weight)
	require.Equal(t, before, groups[0].Members)
	duplicate := *group
	duplicate.ID, duplicate.Name, duplicate.Members = 0, "duplicate", before
	require.ErrorIs(t, repo.CreateGroup(ctx, &duplicate), errs.ErrInvalidParameter)
	require.NoError(t, service.DeleteGroup(ctx, group.ID))
	require.ErrorIs(t, repo.UpdateGroup(ctx, group), errs.ErrNotFound)
	require.NoError(t, providers.Delete(ctx, p.ID))
	require.ErrorIs(t, providers.Update(ctx, p), errs.ErrProviderNotFound)
	require.NoError(t, service.DeleteConcurrencyGroup(ctx, shared.ID))
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	require.NoError(t, logs.Create(ctx, &domain.UsageLog{UserID: 1, StickyHit: true, Failovers: 1, CapacitySkips: 3, ScheduleMs: 15}))
	rows, _, err := logs.List(ctx, 1, 10, nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].StickyHit)
	require.Equal(t, 3, rows[0].CapacitySkips)
	require.Equal(t, int64(15), rows[0].ScheduleMs)
	require.Equal(t, 1, rows[0].Failovers)
}

func TestSchedulingUsageSnapshot(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}, &dao.ResponseRef{}))
	ctx := t.Context()
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	repo := repository.NewSchedulingRepository(dao.NewGormSystemSettingDAO(db), dao.NewSchedulingDAO(db))
	now := time.Now().Truncate(5 * time.Minute).Add(-15 * time.Minute)
	cached, write := 90, 5
	cost, toolCost := 0.02345678, 0.01
	for _, row := range []dao.UsageLog{
		{UserID: 1, ProviderGroupID: 8, Cost: &cost, ChannelID: 1, Provider: "responses", SharedKey: "group:1", InputTokens: 100, CachedTokens: &cached, OutputTokens: 10, CreatedAt: now},
		{UserID: 1, ChannelID: 2, Provider: "anthropic", SharedKey: "group:1", InputTokens: 10, CachedTokens: &cached, CacheWriteTokens: &write, OutputTokens: 20, CreatedAt: now},
		{UserID: 1, ProviderGroupID: 8, ChannelID: 3, Cost: &toolCost, ToolCost: &toolCost, CreatedAt: now},
		{UserID: 1, ChannelID: 1, StatusCode: 429, CreatedAt: now},
		{UserID: 1, ChannelID: 2, InputTokens: 20, CreatedAt: now.Add(-3 * time.Hour)},
		{UserID: 1, ChannelID: 2, InputTokens: 200, CreatedAt: now.Add(-25 * time.Hour)},
	} {
		require.NoError(t, db.Create(&row).Error)
	}
	// 后台结算失败的记录必须和事务一起回滚。
	refs := dao.NewResponseRefDAO(db)
	ref := &dao.ResponseRef{ResponseID: "resp_test", Pending: true, CreatedAt: now, NextPoll: now}
	require.NoError(t, refs.Create(ctx, ref))
	require.Error(t, refs.Finish(ctx, ref.ResponseID, func(tx context.Context) error {
		require.NoError(t, logs.Create(tx, &domain.UsageLog{UserID: 1, ChannelID: 1, InputTokens: 1000, CreatedAt: now}))
		return errors.New("rollback")
	}))
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer client.Close()
	cfg := config.DefaultConfig()
	task := job.NewUsageSnapshotJob(usage.NewSnapshotService(repo, client, cfg))
	require.NoError(t, task.Run(ctx))
	store := scheduling.New(client, cfg.Scheduler)
	snapshot := store.RecentUsage(ctx)
	require.NotNil(t, snapshot)
	require.Equal(t, domain.UsageTotals{CacheInputTokens: 100, CacheReadTokens: 90, Cost: cost, Input: 10, Cached: 90, Output: 10, Requests: 1}, snapshot.Usage["channel:1"].Hour)
	require.Equal(t, int64(15), snapshot.Usage["channel:2"].Hour.Input)
	require.EqualValues(t, 105, snapshot.Usage["channel:2"].Day.CacheInputTokens)
	require.EqualValues(t, 90, snapshot.Usage["channel:2"].Day.CacheReadTokens)
	require.Equal(t, int64(35), snapshot.Usage["channel:2"].FiveHours.Input)
	require.Equal(t, int64(35), snapshot.Usage["channel:2"].Day.Input)
	require.Equal(t, int64(2), snapshot.Usage["group:1"].Hour.Requests)
	totals := snapshot.Usage[scheduling.ProviderGroup(8)]
	require.EqualValues(t, 2, totals.Hour.Requests)
	require.Equal(t, 0.03345678, totals.Hour.Cost)
	require.Equal(t, totals.Hour.Cost, totals.FiveHours.Cost)
	require.Equal(t, totals.Hour.Cost, totals.Day.Cost)
	r.FastForward(16 * time.Second)
	require.NoError(t, task.Run(ctx))
	require.Equal(t, snapshot.Usage, scheduling.New(client, cfg.Scheduler).RecentUsage(ctx).Usage)
}
