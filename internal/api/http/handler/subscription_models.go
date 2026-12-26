package handler

import (
	"context"
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/gateway"
)

// 编辑页和连通性探测显式刷新相同目录。未装载的渠道沿用独立探测。
func (h *AdminHandler) fetchChannelModels(ctx context.Context, id int64, force bool) ([]string, error) {
	if manager, ok := h.gatewaySvc.(gateway.SubscriptionModelManager); ok {
		row, err := manager.SubscriptionModels(ctx, id, force)
		if !errors.Is(err, errs.ErrProviderNotFound) || row.ID != 0 {
			if err != nil {
				return nil, err
			}
			if row.Failure == "auth" {
				return nil, errs.ErrProviderUnavailable
			}
			if row.Failure != "" && len(row.Models) == 0 {
				return nil, errs.New(errs.CodeProviderError, "暂时没有可用目录，请查看 OAuth 模型管理")
			}
			return domain.SubscriptionModelIDs(row.Models), nil
		}
	}
	return h.providerSvc.FetchModelsByProviderID(ctx, id)
}

func (h *AdminHandler) subscriptionModelList(c *gin.Context) {
	manager, ok := h.gatewaySvc.(gateway.SubscriptionModelManager)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	rows, err := manager.SubscriptionModelSummaries(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, rows)
}

func (h *AdminHandler) subscriptionModelAction(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	ctx := c.Request.Context()
	manager, ok := h.gatewaySvc.(gateway.SubscriptionModelManager)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	switch c.Request.Method {
	case "PUT":
		var req struct {
			Models []string `json:"models" binding:"required,max=512"`
		}
		if c.ShouldBindJSON(&req) != nil {
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		if err := h.providerSvc.SetSubscriptionModels(ctx, id, req.Models); err != nil {
			ginx.FromErr(c, err)
			return
		}
		if !h.reloadScheduling(c) {
			return
		}
		ginx.OK(c, gin.H{"updated": true})
	case "POST":
		var req struct {
			Action  string `json:"action" binding:"required,oneof=load refresh test"`
			Model   string `json:"model" binding:"max=255"`
			Confirm bool   `json:"confirm"`
		}
		if c.ShouldBindJSON(&req) != nil {
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		if req.Action == "test" {
			if !req.Confirm {
				ginx.Fail(c, errs.CodeInvalidParameter, "请确认本次验证会消耗订阅额度")
				return
			}
			if err := manager.TestSubscriptionModel(ctx, id, req.Model); err != nil {
				ginx.FromErr(c, err)
				return
			}
			ginx.OK(c, gin.H{"verified": true})
			return
		}
		row, err := manager.SubscriptionModels(ctx, id, req.Action == "refresh")
		if err != nil && (row.ID == 0 || row.Failure == "") {
			ginx.FromErr(c, err)
			return
		}
		ginx.OK(c, row)
	}
}
