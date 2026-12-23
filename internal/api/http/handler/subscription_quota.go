package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/errs"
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
