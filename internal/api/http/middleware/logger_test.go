package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/pkg/logger"
)

func TestLoggerExecutionHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(RequestID(), Logger(logger.NewNopLogger()))
	engine.POST("/v1/chat/completions", func(c *gin.Context) { c.Status(http.StatusOK) })
	engine.GET("/v1/responses", func(c *gin.Context) { c.Status(http.StatusSwitchingProtocols) })

	regular := httptest.NewRecorder()
	engine.ServeHTTP(regular, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.NotEmpty(t, regular.Header().Get("X-Execution-ID"))

	websocket := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	request.Header.Set("Upgrade", "websocket")
	engine.ServeHTTP(websocket, request)
	require.Empty(t, websocket.Header().Get("X-Execution-ID"))
}
