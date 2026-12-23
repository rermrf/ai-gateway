package middleware

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRequestIDUsesStableClientRequestIDWhenGatewayIDIsAbsent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(RequestID())
	engine.GET("/", func(c *gin.Context) {
		c.String(200, c.GetString("request_id"))
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Client-Request-Id", "codex-attempt-7")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, req)

	require.Equal(t, "codex-attempt-7", response.Header().Get("X-Request-ID"))
	require.Equal(t, "codex-attempt-7", response.Body.String())
}

func TestRequestIDPrefersGatewayHeaderAndBoundsClientValue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(RequestID())
	engine.GET("/", func(c *gin.Context) { c.String(200, c.GetString("request_id")) })

	for _, tc := range []struct {
		name, requestID, clientID string
		wantStable                bool
	}{
		{name: "gateway header preferred", requestID: "gateway-id", clientID: "client-id", wantStable: true},
		{name: "oversized client id replaced", clientID: strings.Repeat("x", 129)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			if tc.requestID != "" {
				req.Header.Set("X-Request-ID", tc.requestID)
			}
			if tc.clientID != "" {
				req.Header.Set("X-Client-Request-Id", tc.clientID)
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, req)
			if tc.wantStable {
				require.Equal(t, tc.requestID, response.Header().Get("X-Request-ID"))
				return
			}
			require.NotEmpty(t, response.Header().Get("X-Request-ID"))
			require.NotEqual(t, tc.clientID, response.Header().Get("X-Request-ID"))
		})
	}
}
