package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/errs"
)

func catalogGroupID(c *gin.Context) (int64, bool) {
	raw, ok := c.GetQuery("providerGroupId")
	if !ok {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return 0, false
	}
	return id, true
}

func (h *AdminHandler) adminModelCatalog(c *gin.Context) {
	items, err := h.catalog.Admin(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"groups": items})
}

func (h *UserHandler) ListAvailableModels(c *gin.Context) {
	id, ok := catalogGroupID(c)
	if !ok {
		return
	}
	items, err := h.catalog.Models(c.Request.Context(), middleware.GetUserID(c), id)
	if err != nil {
		h.handleError(c, err)
		return
	}
	ginx.OK(c, items)
}

func (h *UserHandler) userModelCatalog(c *gin.Context) {
	id, ok := catalogGroupID(c)
	if !ok {
		return
	}
	items, unavailable, err := h.catalog.Quotes(c.Request.Context(), middleware.GetUserID(c), id)
	if err != nil {
		h.handleError(c, err)
		return
	}
	ginx.OK(c, gin.H{"groups": items, "pricingUnavailable": unavailable})
}

func (h *UserHandler) ListModelsWithPricing(c *gin.Context) {
	id, ok := catalogGroupID(c)
	if !ok {
		return
	}
	items, err := h.catalog.Prices(c.Request.Context(), middleware.GetUserID(c), id)
	if err != nil {
		h.handleError(c, err)
		return
	}
	ginx.OK(c, items)
}
