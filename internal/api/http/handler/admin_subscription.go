package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/provideroauth"
)

func (h *AdminHandler) startSubscription(c *gin.Context) {
	var req struct {
		Type string `json:"type" binding:"required,oneof=openai anthropic"`
	}
	if c.ShouldBindJSON(&req) != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请选择 ChatGPT 或 Claude 订阅")
		return
	}
	if h.providerOAuthSvc == nil {
		ginx.FromErr(c, errs.ErrProviderUnavailable)
		return
	}
	result, err := h.providerOAuthSvc.StartSubscription(c.Request.Context(), req.Type, middleware.GetUserID(c))
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	ginx.OK(c, result)
}

func (h *AdminHandler) createSubscription(c *gin.Context) {
	var req struct {
		provideroauth.SubscriptionInput
		Type             string   `json:"type" binding:"required,oneof=openai anthropic"`
		ProviderGroupIDs []int64  `json:"providerGroupIds" binding:"omitempty,max=1024,unique,dive,gt=0"`
		ProxyMode        string   `json:"proxyMode" binding:"omitempty,oneof=global direct custom"`
		ProxyURL         string   `json:"proxyURL" binding:"max=512"`
		CostMultiplier   *float64 `json:"costMultiplier"`
		MaxConcurrency   int      `json:"maxConcurrency" binding:"min=0,max=1000000"`
		Enabled          *bool    `json:"enabled"`
	}
	if c.ShouldBindJSON(&req) != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请检查订阅类型、分组、并发、采购倍率和代理设置")
		return
	}
	ctx := c.Request.Context()
	p, err := h.providerSvc.CreateSubscription(ctx, middleware.GetUserID(c), provider.SubscriptionOptions{
		Vendor: req.Type, ProviderGroupIDs: req.ProviderGroupIDs, MaxConcurrency: req.MaxConcurrency, CostMultiplier: req.CostMultiplier,
		ProxyMode: req.ProxyMode, ProxyURL: req.ProxyURL, Enabled: req.Enabled == nil || *req.Enabled, Input: req.SubscriptionInput,
	})
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	// 写入已提交。热重载失败也返回已创建的渠道，避免用户重复提交一次性授权。
	reloadErr := h.gatewaySvc.Reload(ctx)
	if reloadErr != nil {
		h.logger.Error("subscription saved but reload failed", logger.Int64("channelId", p.ID), logger.Error(reloadErr))
	}
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusCreated)
	ginx.OK(c, gin.H{"id": p.ID, "name": p.Name, "reloaded": reloadErr == nil})
}
