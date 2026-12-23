package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/billing"
)

type BillingHandler struct {
	svc    billing.Service
	logger logger.Logger
}

func NewBillingHandler(svc billing.Service, l logger.Logger) *BillingHandler {
	return &BillingHandler{
		svc:    svc,
		logger: l.With(logger.String("handler", "billing_admin")),
	}
}

func (h *AdminHandler) WithBilling(svc billing.Service) *AdminHandler {
	h.billingHandler = NewBillingHandler(svc, h.logger)
	return h
}

func (h *BillingHandler) RegisterRoutes(g *gin.RouterGroup) {
	g.GET("/billing/tasks", h.listFailures)
	g.POST("/billing/tasks/:id/retry", h.retry)
}

func (h *BillingHandler) listFailures(c *gin.Context) {
	if h.svc == nil {
		ginx.Fail(c, errs.CodeInternalError, "计费服务不可用")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
	items, total, err := h.svc.ListFailures(c.Request.Context(), page, size)
	if err != nil {
		h.logger.Error("cannot list failed settlements", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"data": items, "total": total, "page": page, "size": size})
}

func (h *BillingHandler) retry(c *gin.Context) {
	if h.svc == nil {
		ginx.Fail(c, errs.CodeInternalError, "计费服务不可用")
		return
	}
	id := c.Param("id")
	if err := h.svc.Retry(c.Request.Context(), id); err != nil {
		ginx.FromErr(c, err)
		return
	}
	h.logger.Info("admin retried billing task", logger.Int64("adminId", middleware.GetUserID(c)), logger.String("id", id))
	ginx.OK(c, gin.H{"settled": true})
}
