package provideroauth

import (
	"context"
	"sort"
	"sync"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

// BatchRefreshMode 控制批量刷新策略。
type BatchRefreshMode string

const (
	// BatchRefreshExpiring 仅刷新临期、已过期或异常状态的凭据（默认推荐）。
	BatchRefreshExpiring BatchRefreshMode = "expiring"
	// BatchRefreshForce 强制立即刷新所有选中且含 refresh_token 的凭据。
	BatchRefreshForce BatchRefreshMode = "force"

	defaultExpiringWindow  = 24 * time.Hour
	maxBatchRefreshWorkers = 3
)

// BatchRefreshItem 表示批量刷新中单个渠道的处理结果。
type BatchRefreshItem struct {
	ProviderID   int64                       `json:"providerId"`
	ProviderName string                      `json:"providerName"`
	ProviderType string                      `json:"providerType"`
	Outcome      string                      `json:"outcome"` // refreshed, skipped, failed
	Message      string                      `json:"message,omitempty"`
	Status       *domain.ProviderOAuthStatus `json:"status,omitempty"`
}

// BatchRefreshResult 汇总批量刷新执行情况。
type BatchRefreshResult struct {
	Total     int                `json:"total"`
	Refreshed int                `json:"refreshed"`
	Skipped   int                `json:"skipped"`
	Failed    int                `json:"failed"`
	Items     []BatchRefreshItem `json:"items"`
}

// RefreshJobSnapshot 展示后台定时预刷新任务的最近运行状态。
type RefreshJobSnapshot struct {
	Enabled         bool       `json:"enabled"`
	IntervalSeconds int        `json:"intervalSeconds"`
	LastRunAt       *time.Time `json:"lastRunAt,omitempty"`
	LastChecked     int        `json:"lastChecked"`
	LastRefreshed   int        `json:"lastRefreshed"`
	LastFailed      int        `json:"lastFailed"`
	LastError       string     `json:"lastError,omitempty"`
}

func (s *service) RefreshJobSnapshot() RefreshJobSnapshot {
	s.jobMu.RLock()
	defer s.jobMu.RUnlock()
	snap := s.jobSnap
	if snap.LastRunAt != nil {
		t := *snap.LastRunAt
		snap.LastRunAt = &t
	}
	return snap
}

func (s *service) recordRefreshRun(checked, refreshed, failed int, lastErr string) {
	now := time.Now()
	s.jobMu.Lock()
	s.jobSnap.LastRunAt = &now
	s.jobSnap.LastChecked = checked
	s.jobSnap.LastRefreshed = refreshed
	s.jobSnap.LastFailed = failed
	s.jobSnap.LastError = truncateError(lastErr, 240)
	s.jobMu.Unlock()
}

func (s *service) BatchRefresh(
	ctx context.Context,
	providerIDs []int64,
	mode BatchRefreshMode,
	expiringWithin time.Duration,
) (*BatchRefreshResult, error) {
	if mode == "" {
		mode = BatchRefreshExpiring
	}
	if mode != BatchRefreshExpiring && mode != BatchRefreshForce {
		return nil, errs.New(errs.CodeInvalidParameter, "不支持的刷新模式，仅支持 expiring 或 force")
	}
	if expiringWithin <= 0 {
		expiringWithin = defaultExpiringWindow
	}

	allProviders, err := s.providerRepo.List(ctx)
	if err != nil {
		return nil, err
	}

	filterSet := make(map[int64]bool, len(providerIDs))
	for _, id := range providerIDs {
		if id > 0 {
			filterSet[id] = true
		}
	}

	targets := make([]domain.Provider, 0, len(allProviders))
	targetIDs := make([]int64, 0, len(allProviders))
	for _, p := range allProviders {
		if !p.IsOAuth() {
			continue
		}
		if len(filterSet) > 0 && !filterSet[p.ID] {
			continue
		}
		targets = append(targets, p)
		targetIDs = append(targetIDs, p.ID)
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].ID < targets[j].ID })

	creds, err := s.oauthRepo.ListByProviderIDs(ctx, targetIDs)
	if err != nil {
		return nil, err
	}

	items := make([]BatchRefreshItem, len(targets))
	sem := make(chan struct{}, maxBatchRefreshWorkers)
	var wg sync.WaitGroup
	scheduled := 0

	for i, p := range targets {
		cred := creds[p.ID]
		item := BatchRefreshItem{
			ProviderID:   p.ID,
			ProviderName: p.Name,
			ProviderType: p.Type,
			Status:       cred.ToStatus(),
		}

		if cred == nil || (cred.AccessTokenEnc == "" && cred.RefreshTokenEnc == "") {
			item.Outcome = "skipped"
			item.Message = "尚未完成 OAuth 授权"
			items[i] = item
			continue
		}
		if cred.RefreshTokenEnc == "" {
			item.Outcome = "skipped"
			if cred.AuthMethod == domain.OAuthMethodSetupToken {
				item.Message = "setup-token 为长期令牌，无需刷新"
			} else {
				item.Message = "缺少 refresh_token，无法自动刷新"
			}
			items[i] = item
			continue
		}
		if mode == BatchRefreshExpiring {
			needsRefresh := cred.Status != domain.OAuthStatusActive ||
				cred.ExpiresAt.IsZero() ||
				time.Until(cred.ExpiresAt) <= expiringWithin
			if !needsRefresh {
				item.Outcome = "skipped"
				item.Message = "令牌有效期充足，已跳过"
				items[i] = item
				continue
			}
		}

		delay := time.Duration(0)
		if scheduled > 0 {
			delay = s.staggerDelay(batchStaggerMin, batchStaggerMax)
		}
		scheduled++

		wg.Add(1)
		go func(idx int, prov domain.Provider, stagger time.Duration) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				items[idx] = BatchRefreshItem{
					ProviderID:   prov.ID,
					ProviderName: prov.Name,
					ProviderType: prov.Type,
					Outcome:      "failed",
					Message:      "请求已取消",
				}
				return
			}

			if stagger > 0 {
				if err := s.sleepWithContext(ctx, stagger); err != nil {
					items[idx] = BatchRefreshItem{
						ProviderID:   prov.ID,
						ProviderName: prov.Name,
						ProviderType: prov.Type,
						Outcome:      "failed",
						Message:      "请求已取消",
					}
					return
				}
			}

			itemCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()

			_, refreshErr := s.refreshSingleflight(itemCtx, cred)
			latestStatus, _ := s.GetStatus(itemCtx, prov.ID)
			res := BatchRefreshItem{
				ProviderID:   prov.ID,
				ProviderName: prov.Name,
				ProviderType: prov.Type,
				Status:       latestStatus,
			}
			if refreshErr != nil {
				res.Outcome = "failed"
				res.Message = refreshErr.Error()
			} else {
				res.Outcome = "refreshed"
				res.Message = "令牌已刷新"
			}
			items[idx] = res
		}(i, p, delay)
	}
	wg.Wait()

	result := &BatchRefreshResult{
		Total: len(items),
		Items: items,
	}
	for _, it := range items {
		switch it.Outcome {
		case "refreshed":
			result.Refreshed++
		case "skipped":
			result.Skipped++
		default:
			result.Failed++
		}
	}
	return result, nil
}
