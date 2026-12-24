package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdminSchedulerDeepLink(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "assets"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "index.html"), []byte("app shell"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "assets", "app.js"), []byte("script"), 0600))
	engine := gin.New()
	registerAdminUI(engine, root)
	for _, path := range []string{"/provider-groups", "/settings?tab=scheduler", "/load-balance?edit=1", "/admin/users", "/admin/monitoring", "/assets/app.js", "/admin/assets/app.js", "/api/admin/not-found"} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		switch path {
		case "/api/admin/not-found":
			require.Equal(t, 404, rec.Code)
		case "/assets/app.js", "/admin/assets/app.js":
			require.Equal(t, "script", rec.Body.String())
		default:
			require.Equal(t, "app shell", rec.Body.String())
		}
	}
}
