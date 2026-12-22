package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/gateway"
)

func (h *AdminHandler) ChannelLoads(c *gin.Context) {
	reporter, ok := h.gatewaySvc.(gateway.LoadReporter)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	loads, err := reporter.ChannelLoads(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, loads)
}

func (h *AdminHandler) ListConcurrencyGroups(c *gin.Context) {
	groups, err := h.loadBalanceSvc.ListConcurrencyGroups(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, groups)
}

func (h *AdminHandler) SaveConcurrencyGroup(c *gin.Context) {
	var group domain.ConcurrencyGroup
	if c.ShouldBindJSON(&group) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	group.ID = 0
	if raw := c.Param("id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		group.ID = id
	}
	if err := h.loadBalanceSvc.SaveConcurrencyGroup(c.Request.Context(), &group); err != nil {
		ginx.FromErr(c, err)
		return
	}
	if h.reloadScheduling(c) {
		ginx.OK(c, group)
	}
}

func (h *AdminHandler) DeleteConcurrencyGroup(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	if err := h.loadBalanceSvc.DeleteConcurrencyGroup(c.Request.Context(), id); err != nil {
		ginx.FromErr(c, err)
		return
	}
	if h.reloadScheduling(c) {
		ginx.OK(c, gin.H{"deleted": true})
	}
}

func (h *AdminHandler) reloadScheduling(c *gin.Context) bool {
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Error("failed to reload scheduling configuration", logger.Error(err))
		ginx.Fail(c, errs.CodeSchedulerUnavailable, "配置已保存，但网关重载失败，请检查服务日志")
		return false
	}
	return true
}

func (h *AdminHandler) SchedulingSettings(c *gin.Context) {
	manager, ok := h.gatewaySvc.(gateway.SettingsManager)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	ctx := c.Request.Context()
	settings, err := manager.SchedulingSettings(ctx)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if c.Request.Method == http.MethodPut {
		if err := c.ShouldBindJSON(&settings); err != nil {
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		if err := manager.SaveSchedulingSettings(ctx, settings); err != nil {
			ginx.FromErr(c, err)
			return
		}
	}
	ginx.OK(c, settings)
}

func (h *AdminHandler) SetStickyEnabled(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Enabled *bool `json:"enabled" binding:"required"`
	}
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	if err := h.loadBalanceSvc.SetStickyEnabled(c.Request.Context(), id, *req.Enabled); err != nil {
		ginx.FromErr(c, err)
		return
	}
	if h.reloadScheduling(c) {
		ginx.OK(c, gin.H{"enabled": *req.Enabled})
	}
}
