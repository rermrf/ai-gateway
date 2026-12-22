package handler

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provideroauth"
)

const (
	oauthExpiringSoonWindow = 24 * time.Hour
	maxBatchProbeWorkers    = 3
)

type oauthProvidersSummary struct {
	Total        int `json:"total"`
	Connected    int `json:"connected"`
	Active       int `json:"active"`
	ExpiringSoon int `json:"expiringSoon"`
	Attention    int `json:"attention"`
	Unbound      int `json:"unbound"`
}

type batchProbeItem struct {
	ProviderID   int64    `json:"providerId"`
	ProviderName string   `json:"providerName"`
	ProviderType string   `json:"providerType"`
	Outcome      string   `json:"outcome"` // ok, skipped, failed
	Message      string   `json:"message,omitempty"`
	ModelCount   int      `json:"modelCount"`
	Models       []string `json:"models,omitempty"`
	LatencyMs    int64    `json:"latencyMs"`
}

type batchProbeResult struct {
	Total   int              `json:"total"`
	OK      int              `json:"ok"`
	Skipped int              `json:"skipped"`
	Failed  int              `json:"failed"`
	Items   []batchProbeItem `json:"items"`
}

// ListOAuthProviders 返回所有订阅 OAuth 渠道列表、健康统计和后台刷新任务状态。
func (h *AdminHandler) ListOAuthProviders(c *gin.Context) {
	allProviders, err := h.providerSvc.List(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list oauth providers", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}

	now := time.Now()
	var healthMap map[int64]gateway.ChannelHealth
	if reporter, ok := h.gatewaySvc.(gateway.HealthReporter); ok {
		healthMap = reporter.ChannelHealthMap()
	}

	items := make([]domain.Provider, 0)
	var summary oauthProvidersSummary

	for _, p := range allProviders {
		if !p.IsOAuth() {
			continue
		}
		if ch, ok := healthMap[p.ID]; ok {
			if p.OAuth == nil {
				p.OAuth = &domain.ProviderOAuthStatus{}
			} else {
				cp := *p.OAuth
				p.OAuth = &cp
			}
			p.OAuth.Isolated = ch.Isolated
			p.OAuth.IsolatedReason = ch.IsolatedReason
			p.OAuth.CooldownUntil = ch.CooldownUntil
			p.OAuth.CooldownReason = ch.CooldownReason
		}
		items = append(items, p)
		summary.Total++

		st := p.OAuth
		if st == nil || !st.Connected {
			summary.Unbound++
			continue
		}
		summary.Connected++

		isExpired := st.ExpiresAt != nil && !st.ExpiresAt.IsZero() && !st.ExpiresAt.After(now)
		if st.Status == domain.OAuthStatusError || st.Status == domain.OAuthStatusExpired || isExpired || st.Isolated {
			summary.Attention++
			continue
		}
		if st.ExpiresAt != nil && !st.ExpiresAt.IsZero() && st.ExpiresAt.Sub(now) <= oauthExpiringSoonWindow {
			summary.ExpiringSoon++
			continue
		}
		summary.Active++
	}

	var jobSnap provideroauth.RefreshJobSnapshot
	if h.providerOAuthSvc != nil {
		jobSnap = h.providerOAuthSvc.RefreshJobSnapshot()
	}

	ginx.OK(c, gin.H{
		"items":   items,
		"summary": summary,
		"job":     jobSnap,
	})
}

// BatchRefreshOAuthProviders 批量刷新 OAuth 订阅凭据（支持仅临期/异常或强制刷新）。
func (h *AdminHandler) BatchRefreshOAuthProviders(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "OAuth 服务未启用")
		return
	}
	var req struct {
		ProviderIDs   []int64 `json:"providerIds"`
		Mode          string  `json:"mode"`
		ExpiringHours int     `json:"expiringHours"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			ginx.Fail(c, errs.CodeInvalidParameter, "请求参数格式无效")
			return
		}
	}

	mode := provideroauth.BatchRefreshMode(req.Mode)
	if mode == "" {
		mode = provideroauth.BatchRefreshExpiring
	}
	window := oauthExpiringSoonWindow
	if req.ExpiringHours > 0 {
		hours := min(req.ExpiringHours, 720)
		window = time.Duration(hours) * time.Hour
	}

	res, err := h.providerOAuthSvc.BatchRefresh(c.Request.Context(), req.ProviderIDs, mode, window)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if res.Refreshed > 0 {
		if reloadErr := h.gatewaySvc.Reload(c.Request.Context()); reloadErr != nil {
			h.logger.Warn("failed to reload gateway after batch oauth refresh", logger.Error(reloadErr))
		}
	}
	ginx.OK(c, res)
}

// BatchProbeOAuthProviders 批量探测 OAuth 订阅渠道的端到端连通性与可用模型。
func (h *AdminHandler) BatchProbeOAuthProviders(c *gin.Context) {
	var req struct {
		ProviderIDs []int64 `json:"providerIds"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			ginx.Fail(c, errs.CodeInvalidParameter, "请求参数格式无效")
			return
		}
	}

	allProviders, err := h.providerSvc.List(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}

	filterSet := make(map[int64]bool, len(req.ProviderIDs))
	for _, id := range req.ProviderIDs {
		if id > 0 {
			filterSet[id] = true
		}
	}

	targets := make([]domain.Provider, 0)
	for _, p := range allProviders {
		if !p.IsOAuth() {
			continue
		}
		if len(filterSet) > 0 && !filterSet[p.ID] {
			continue
		}
		targets = append(targets, p)
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].ID < targets[j].ID })

	items := make([]batchProbeItem, len(targets))
	sem := make(chan struct{}, maxBatchProbeWorkers)
	var wg sync.WaitGroup

	for i, p := range targets {
		if p.OAuth == nil || !p.OAuth.Connected {
			items[i] = batchProbeItem{
				ProviderID:   p.ID,
				ProviderName: p.Name,
				ProviderType: p.Type,
				Outcome:      "skipped",
				Message:      "尚未完成 OAuth 授权",
			}
			continue
		}

		wg.Add(1)
		go func(idx int, prov domain.Provider) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-c.Request.Context().Done():
				items[idx] = batchProbeItem{
					ProviderID:   prov.ID,
					ProviderName: prov.Name,
					ProviderType: prov.Type,
					Outcome:      "failed",
					Message:      "请求已取消",
				}
				return
			}

			probeCtx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
			defer cancel()

			start := time.Now()
			models, probeErr := h.providerSvc.FetchModelsByProviderID(probeCtx, prov.ID)
			latency := time.Since(start).Milliseconds()

			item := batchProbeItem{
				ProviderID:   prov.ID,
				ProviderName: prov.Name,
				ProviderType: prov.Type,
				LatencyMs:    latency,
			}
			if probeErr != nil {
				item.Outcome = "failed"
				var appErr *errs.AppError
				if errors.As(probeErr, &appErr) {
					item.Message = appErr.Message
				} else {
					item.Message = "连通性探测失败，请检查代理或令牌状态"
				}
			} else {
				item.Outcome = "ok"
				item.ModelCount = len(models)
				item.Models = models
				item.Message = "连接正常"
			}
			items[idx] = item
		}(i, p)
	}
	wg.Wait()

	result := batchProbeResult{
		Total: len(items),
		Items: items,
	}
	for _, it := range items {
		switch it.Outcome {
		case "ok":
			result.OK++
		case "skipped":
			result.Skipped++
		default:
			result.Failed++
		}
	}
	ginx.OK(c, result)
}

// BatchSetOAuthProvidersEnabled 批量启用或禁用选中的 OAuth 订阅渠道。
func (h *AdminHandler) BatchSetOAuthProvidersEnabled(c *gin.Context) {
	var req struct {
		ProviderIDs []int64 `json:"providerIds" binding:"required,min=1"`
		Enabled     *bool   `json:"enabled" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请选择至少一个 OAuth 渠道并指定启用状态")
		return
	}

	targetSet := make(map[int64]bool, len(req.ProviderIDs))
	for _, id := range req.ProviderIDs {
		if id > 0 {
			targetSet[id] = true
		}
	}

	allProviders, err := h.providerSvc.List(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}

	updated := 0
	for i := range allProviders {
		p := allProviders[i]
		if !p.IsOAuth() || !targetSet[p.ID] {
			continue
		}
		if p.Enabled == *req.Enabled {
			continue
		}
		p.Enabled = *req.Enabled
		if err := h.providerSvc.Update(c.Request.Context(), &p); err != nil {
			h.logger.Error("failed to batch update provider enabled state",
				logger.Int64("providerId", p.ID),
				logger.Error(err),
			)
			ginx.FromErr(c, err)
			return
		}
		updated++
	}

	if updated > 0 {
		if reloadErr := h.gatewaySvc.Reload(c.Request.Context()); reloadErr != nil {
			h.logger.Warn("failed to reload gateway after batch enabled update", logger.Error(reloadErr))
		}
	}

	ginx.OK(c, gin.H{
		"updated": updated,
		"enabled": *req.Enabled,
	})
}
