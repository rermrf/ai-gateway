package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache/scheduling"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
)

func TestQuotaSnapshotsRestart(t *testing.T) {
	ctx := t.Context()
	db := repositorytest.NewMySQL(t)
	require.NoError(t, db.AutoMigrate(&dao.SubscriptionQuotaSnapshot{}))
	repo := repository.NewSchedulingRepository(nil, dao.NewSchedulingDAO(db))
	const key = "demo-subscription"
	now := time.Now().UTC()
	old := now.Add(-time.Hour)
	five := domain.NewQuotaWindow(41, now.Add(2*time.Hour), old, 5*time.Hour, domain.QuotaUsage)
	week := domain.NewQuotaWindow(95, now.Add(time.Hour), old, 7*24*time.Hour, domain.QuotaHeaders)
	g, _, _, _ := schedulerFixture(t, 2, "failover", "soft")
	g.scheduleRepo = repo
	record := g.observeQuota(1, key)
	record(ctx, domain.SubscriptionQuota{FiveHour: five})
	record(ctx, domain.SubscriptionQuota{SevenDay: week})
	record(ctx, domain.SubscriptionQuota{FiveHour: domain.NewQuotaWindow(62, time.Time{}, old.Add(-time.Minute), 5*time.Hour, domain.QuotaHeaders)})
	require.NoError(t, g.DrainQuotaSnapshots(ctx))

	// 同一时间戳只接受一次。更早发起的查询不能覆盖新百分比、重置时间和来源。
	late := domain.NewQuotaWindow(99, time.Time{}, old.Add(-time.Nanosecond), 5*time.Hour, domain.QuotaHeaders)
	require.NoError(t, repo.SaveQuotaSnapshots(ctx, map[string]domain.SubscriptionQuota{key: {FiveHour: late}}))
	loaded, err := repo.QuotaSnapshots(ctx, []string{key})
	require.NoError(t, err)
	require.Equal(t, five, loaded[key].FiveHour)
	require.Equal(t, week, loaded[key].SevenDay)

	cold, _, _, _ := schedulerFixture(t, 2, "failover", "soft")
	cold.store = scheduling.New(nil, config.DefaultScheduler())
	cold.scheduleRepo = repo
	src := &testQuotaSource{}
	for _, n := range cold.providers {
		n.quotaKey = key
		n.Provider = src
	}
	read := func() AccountQuota {
		t.Helper()
		r, err := cold.SubscriptionQuotas(ctx)
		require.NoError(t, err)
		require.False(t, r.HistoryUnavailable)
		require.Len(t, r.Accounts, 1)
		body, err := json.Marshal(r)
		require.NoError(t, err)
		require.NotContains(t, string(body), key)
		return r.Accounts[0]
	}
	account := read()
	require.Equal(t, []int64{1, 2}, account.Channels)
	require.Equal(t, domain.QuotaUnknown, account.State)
	require.Nil(t, account.ResumeAt)
	require.Nil(t, account.FiveHour)
	require.Equal(t, week, account.LastKnown.SevenDay)
	require.Equal(t, five, account.LastKnown.FiveHour)
	require.False(t, account.NeedsQuery)
	require.True(t, cold.store.Quotas(ctx, []string{key})[key].Empty())
	result, err := cold.RefreshQuotaBatch(ctx, []int64{1, 2}, true)
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)
	require.Zero(t, src.calls.Load())

	// 新窗口的明确 0% 必须保留，另一窗口的历史不消失。
	zero := domain.NewQuotaWindow(0, time.Time{}, now, 5*time.Hour, domain.QuotaUsage)
	require.NoError(t, repo.SaveQuotaSnapshots(ctx, map[string]domain.SubscriptionQuota{key: {FiveHour: zero}}))
	account = read()
	require.Equal(t, zero, account.FiveHour)
	require.Nil(t, account.LastKnown.FiveHour)
	require.Equal(t, week, account.LastKnown.SevenDay)
	require.Equal(t, domain.QuotaNormal, account.State)

	result, err = cold.RefreshQuotaBatch(ctx, []int64{1, 2}, false)
	require.NoError(t, err)
	require.Equal(t, 1, result.Updated)
	require.EqualValues(t, 1, src.calls.Load())
	cold.store = scheduling.New(nil, config.DefaultScheduler())
	account = read()
	require.Equal(t, 50.0, account.SevenDay.UsedPercent)
	require.Equal(t, zero, account.FiveHour)
	require.Nil(t, account.LastKnown)

	// 新账号不继承历史。首次打开页面只补查一次。
	for _, n := range cold.providers {
		n.quotaKey = "different"
	}
	account = read()
	require.True(t, account.NeedsQuery)
	require.True(t, account.Empty())
	require.Nil(t, account.LastKnown)
	result, err = cold.RefreshQuotaBatch(ctx, []int64{1, 2}, true)
	require.NoError(t, err)
	require.Equal(t, 1, result.Updated)
	result, err = cold.RefreshQuotaBatch(ctx, []int64{1}, true)
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)
	require.EqualValues(t, 2, src.calls.Load())
}

func TestQuotaQueryMissingWindows(t *testing.T) {
	now := time.Now()
	reset := now.Add(-time.Minute)
	expired := domain.NewQuotaWindow(100, reset, now.Add(-time.Hour), 5*time.Hour, domain.QuotaHeaders)
	q := domain.SubscriptionQuota{FiveHour: expired}
	require.True(t, needsQuotaQuery(q, now))
	q.SevenDay = domain.NewQuotaWindow(80, now.Add(time.Hour), now, 7*24*time.Hour, domain.QuotaUsage)
	require.False(t, needsQuotaQuery(q, now))
	require.False(t, needsQuotaQuery(domain.SubscriptionQuota{FiveHour: expired}, reset.Add(-time.Second)))
}

type quotaQuerySource struct {
	providers.Provider
	calls, running, peak atomic.Int64
	err                  error
}

func (*quotaQuerySource) SupportsQuotaQuery() bool { return true }
func (s *quotaQuerySource) FetchQuota(context.Context) (domain.SubscriptionQuota, error) {
	s.calls.Add(1)
	current := s.running.Add(1)
	defer s.running.Add(-1)
	for n := s.peak.Load(); current > n && !s.peak.CompareAndSwap(n, current); n = s.peak.Load() {
	}
	time.Sleep(25 * time.Millisecond)
	if s.err != nil {
		return domain.SubscriptionQuota{}, s.err
	}
	return domain.SubscriptionQuota{FiveHour: domain.NewQuotaWindow(10, time.Time{}, time.Now(), 5*time.Hour, domain.QuotaUsage)}, nil
}

func TestQuotaBatchConcurrencyAndBackoff(t *testing.T) {
	g, _, _, r := schedulerFixture(t, 8, "failover", "soft")
	ctx := t.Context()
	src := &quotaQuerySource{}
	for _, n := range g.providers {
		n.Provider = src
		n.quotaKey = fmt.Sprint(n.channelID)
	}
	var wg sync.WaitGroup
	for _, ids := range [][]int64{{1, 2, 3, 4}, {5, 6, 7, 8}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := g.RefreshQuotaBatch(ctx, ids, false)
			if err != nil || result.Updated != 4 {
				t.Errorf("batch failed: %+v, %v", result, err)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 8, src.calls.Load())
	require.LessOrEqual(t, src.peak.Load(), int64(3))
	r.FastForward(time.Minute)
	src.err = &errs.UpstreamError{Status: http.StatusTooManyRequests, Cause: errs.ErrRateLimited, RetryAfter: 12 * time.Minute}
	require.ErrorIs(t, g.RefreshQuota(ctx, 1), errs.ErrRateLimited)
	report, err := g.SubscriptionQuotas(ctx)
	require.NoError(t, err)
	require.NotNil(t, report.Accounts[0].RetryAt)
	require.True(t, report.Accounts[0].RetryAt.After(time.Now().Add(11*time.Minute)))
	require.Equal(t, 10.0, report.Accounts[0].FiveHour.UsedPercent)
	r.FastForward(11 * time.Minute)
	require.ErrorIs(t, g.RefreshQuota(ctx, 1), errs.ErrRateLimited)
	require.EqualValues(t, 9, src.calls.Load())
	r.FastForward(time.Minute)
	src.err = errors.New("network failure")
	require.ErrorIs(t, g.RefreshQuota(ctx, 1), errs.ErrProviderError)
	r.FastForward(3 * time.Minute)
	require.ErrorIs(t, g.RefreshQuota(ctx, 1), errs.ErrRateLimited)
	r.FastForward(time.Minute)
	src.err = nil
	require.NoError(t, g.RefreshQuota(ctx, 1))
	require.Empty(t, g.store.QuotaRetries(ctx, []string{"1"}))
}

type flakyQuotaRepo struct {
	repository.SchedulingRepository
	mu       sync.Mutex
	attempts int
	saved    map[string]domain.SubscriptionQuota
}

func (r *flakyQuotaRepo) SaveQuotaSnapshots(_ context.Context, rows map[string]domain.SubscriptionQuota) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts++
	if r.attempts == 1 {
		return errors.New("temporary MySQL failure")
	}
	r.saved = rows
	return nil
}

func (r *flakyQuotaRepo) QuotaSnapshots(context.Context, []string) (map[string]domain.SubscriptionQuota, error) {
	return nil, errors.New("temporary MySQL failure")
}

func TestQuotaWriteRetryAndShutdown(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 1, "failover", "soft")
	repo := &flakyQuotaRepo{}
	g.scheduleRepo = repo
	g.providers["p1"].quotaKey = "one"
	ctx := t.Context()
	record := g.observeQuota(1, "one")
	now := time.Now()
	week := domain.NewQuotaWindow(9, time.Time{}, now, 7*24*time.Hour, domain.QuotaHeaders)
	record(ctx, domain.SubscriptionQuota{SevenDay: week})
	report, err := g.SubscriptionQuotas(ctx)
	require.NoError(t, err)
	require.True(t, report.HistoryUnavailable)
	require.Equal(t, week, report.Accounts[0].SevenDay)
	require.False(t, report.Accounts[0].NeedsQuery)
	require.Eventually(t, func() bool {
		repo.mu.Lock()
		defer repo.mu.Unlock()
		return repo.attempts == 1
	}, 5*time.Second, 20*time.Millisecond)
	five := domain.NewQuotaWindow(0, time.Time{}, time.Now(), 5*time.Hour, domain.QuotaHeaders)
	record(ctx, domain.SubscriptionQuota{FiveHour: five})
	require.NoError(t, g.DrainQuotaSnapshots(ctx))
	require.Equal(t, 2, repo.attempts)
	require.Equal(t, week, repo.saved["one"].SevenDay)
	require.Equal(t, five, repo.saved["one"].FiveHour)
}
