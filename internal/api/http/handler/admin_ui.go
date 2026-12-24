package handler

import (
	"net/http"
	"path/filepath"

	"github.com/gin-gonic/gin"
)

// RegisterAdminUI 注册 Vite 产物和 React Router 的可直接访问入口。
// 只处理已知页面，避免不存在的 API 路径返回 HTML。
func RegisterAdminUI(engine *gin.Engine) {
	registerAdminUI(engine, "./web/admin/dist")
}

func registerAdminUI(engine *gin.Engine, root string) {
	engine.Static("/assets", filepath.Join(root, "assets"))
	engine.Static("/admin/assets", filepath.Join(root, "assets"))
	for _, path := range []string{"/admin", "/admin/"} {
		engine.GET(path, func(c *gin.Context) { c.Redirect(http.StatusFound, "/") })
	}
	for _, path := range []string{
		"/", "/login", "/register", "/oauth/callback", "/settings",
		"/providers", "/provider-groups", "/oauth-credentials", "/routing-rules", "/load-balance", "/model-rates",
		"/api-keys", "/usage-logs", "/admin/api-keys", "/admin/users", "/admin/monitoring", "/admin/audit-logs", "/admin/leaderboard",
	} {
		engine.GET(path, func(c *gin.Context) {
			c.Header("Cache-Control", "no-cache")
			c.File(filepath.Join(root, "index.html"))
		})
	}
	engine.NoRoute(func(c *gin.Context) { c.JSON(http.StatusNotFound, gin.H{"error": "not found"}) })
}
