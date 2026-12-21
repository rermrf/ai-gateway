package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// RegisterAdminUI 注册管理后台静态文件和 SPA 入口。
func RegisterAdminUI(engine *gin.Engine) {
	engine.Static("/admin", "./web/admin/dist")
	engine.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/admin") {
			c.File("./web/admin/dist/index.html")
			return
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	})
}
