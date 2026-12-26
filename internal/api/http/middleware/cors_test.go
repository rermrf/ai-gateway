package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCorsInferencePreflight(t *testing.T) {
	engine := gin.New()
	engine.Use(Cors())
	engine.POST("/v1/messages", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodOptions, "/v1/messages", nil)
	req.Header.Set("Origin", "https://example.invalid")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	requested := []string{"authorization", "x-api-key", "anthropic-version", "anthropic-beta", "openai-beta", "x-client-request-id", "session-id", "thread-id", "x-codex-turn-state"}
	req.Header.Set("Access-Control-Request-Headers", strings.Join(requested, ", "))
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNoContent, rec.Code)
	allowed := strings.Split(strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers")), ",")
	for i := range allowed {
		allowed[i] = strings.TrimSpace(allowed[i])
	}
	require.Subset(t, allowed, requested)
}
