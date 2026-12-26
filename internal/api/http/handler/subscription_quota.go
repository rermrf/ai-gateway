package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/gateway"
)

func (h *AdminHandler) subscriptionQuotas(c *gin.Context) {
	manager, ok := h.gatewaySvc.(gateway.QuotaManager)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	report, err := manager.SubscriptionQuotas(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, report)
}

func (h *AdminHandler) refreshSubscriptionQuota(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	manager, ok := h.gatewaySvc.(gateway.QuotaManager)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	if err := manager.RefreshQuota(c.Request.Context(), id); err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"updated": true})
}

func (h *AdminHandler) refreshQuotaBatch(c *gin.Context) {
	var req struct {
		ProviderIDs []int64 `json:"providerIds" binding:"required,min=1,max=12,unique,dive,gt=0"`
		MissingOnly bool    `json:"missingOnly"`
	}
	if c.ShouldBindJSON(&req) != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "每批请选择 1 至 12 个不同的渠道")
		return
	}
	manager, ok := h.gatewaySvc.(gateway.QuotaManager)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	result, err := manager.RefreshQuotaBatch(c.Request.Context(), req.ProviderIDs, req.MissingOnly)
	if err != nil {
		h.logger.Warn("batch quota query failed", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, result)
}
