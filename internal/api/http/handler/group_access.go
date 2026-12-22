package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/errs"
)

func (h *AdminHandler) userGroupAccess(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || uid <= 0 {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	access, err := h.groups.Access(c.Request.Context(), uid)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, access)
}

func (h *AdminHandler) groupUsers(c *gin.Context) {
	var query struct {
		Search      string `form:"q"`
		GrantedOnly bool   `form:"grantedOnly"`
		Page        int    `form:"page,default=1"`
		Size        int    `form:"pageSize,default=20"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindQuery(&query) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	users, total, err := h.groups.GroupUsers(c.Request.Context(), id, query.Search, query.GrantedOnly, query.Page, query.Size)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"data": users, "total": total, "page": query.Page, "size": query.Size})
}

func (h *AdminHandler) changeGroupUsers(c *gin.Context) {
	var req struct {
		Add    []int64 `json:"addUserIds" binding:"max=1024,dive,gt=0"`
		Remove []int64 `json:"removeUserIds" binding:"max=1024,dive,gt=0"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	if err := h.groups.ChangeGrants(c.Request.Context(), id, req.Add, req.Remove); err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"updated": true})
}
