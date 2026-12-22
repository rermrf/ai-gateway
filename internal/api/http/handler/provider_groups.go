package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/catalog"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/providergroup"
)

func (h *AdminHandler) WithProviderGroups(groups providergroup.Service, directory catalog.Service) *AdminHandler {
	h.groups = groups
	h.catalog = directory
	return h
}

func (h *AdminHandler) registerProviderGroups(g *gin.RouterGroup) {
	g.GET("/provider-groups", h.listProviderGroups)
	g.GET("/model-catalog", h.adminModelCatalog)
	g.GET("/provider-groups/load", h.providerGroupLoads)
	g.POST("/provider-groups", h.saveProviderGroup)
	g.PUT("/provider-groups/:id", h.saveProviderGroup)
	g.DELETE("/provider-groups/:id", h.deleteProviderGroup)
	g.GET("/provider-groups/:id/users", h.groupUsers)
	g.PATCH("/provider-groups/:id/users", h.changeGroupUsers)
	g.GET("/users/:id/provider-groups", h.userGroupAccess)
	g.PUT("/users/:id/provider-groups", h.setUserGroups)
	g.PUT("/api-keys/:id/provider-group", h.setKeyGroup)
}

func (h *AdminHandler) listProviderGroups(c *gin.Context) {
	groups, err := h.groups.List(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, groups)
}

func (h *AdminHandler) providerGroupLoads(c *gin.Context) {
	ctx := c.Request.Context()
	groups, err := h.groups.Memberships(ctx)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	reporter, ok := h.gatewaySvc.(gateway.GroupGateway)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	loads, err := reporter.GroupLoads(ctx, groups)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, loads)
}

func (h *AdminHandler) saveProviderGroup(c *gin.Context) {
	var req struct {
		domain.ProviderGroup
		PriceMultiplier *float64 `json:"priceMultiplier" binding:"omitempty,gt=0,lte=100"`
	}
	if c.ShouldBindJSON(&req) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	group := req.ProviderGroup
	if req.PriceMultiplier != nil {
		group.PriceMultiplier = *req.PriceMultiplier
	}
	group.ID = 0
	if c.Request.Method == http.MethodPut {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		group.ID = id
	}
	if err := h.groups.Save(c.Request.Context(), &group); err != nil {
		ginx.FromErr(c, err)
		return
	}
	if h.reloadScheduling(c) {
		ginx.OK(c, group)
	}
}

func (h *AdminHandler) deleteProviderGroup(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	if err := h.groups.Delete(c.Request.Context(), id); err != nil {
		ginx.FromErr(c, err)
		return
	}
	if h.reloadScheduling(c) {
		ginx.OK(c, gin.H{"deleted": true})
	}
}

func (h *AdminHandler) setUserGroups(c *gin.Context) {
	var req struct {
		Restrict *bool   `json:"restrictPublicGroups"`
		GroupIDs []int64 `json:"providerGroupIds" binding:"required,max=1024,dive,gt=0"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	// 旧客户端传入的是完整白名单，空列表仍表示全部撤销。
	restrict := req.Restrict == nil || *req.Restrict
	if err := h.groups.SetAccess(c.Request.Context(), id, restrict, req.GroupIDs); err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"updated": true})
}

func (h *AdminHandler) setKeyGroup(c *gin.Context) {
	var req struct {
		GroupID int64 `json:"providerGroupId" binding:"gt=0"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	if err := h.groups.SetKeyGroup(c.Request.Context(), id, req.GroupID); err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"updated": true})
}

func (h *UserHandler) availableGroups(c *gin.Context) {
	groups, err := h.groups.Available(c.Request.Context(), middleware.GetUserID(c))
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	out := make([]gin.H, 0, len(groups))
	for _, group := range groups {
		out = append(out, gin.H{"id": group.ID, "name": group.Name, "accessMode": group.AccessMode, "isDefault": group.IsDefault, "allowedModels": group.AllowedModels, "priceMultiplier": group.PriceMultiplier})
	}
	ginx.OK(c, out)
}
