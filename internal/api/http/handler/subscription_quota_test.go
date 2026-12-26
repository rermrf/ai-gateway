package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/gateway"
)

type quotaBatchStub struct {
	gateway.GatewayService
	gateway.QuotaManager
	ids     []int64
	missing bool
}

func (s *quotaBatchStub) RefreshQuotaBatch(_ context.Context, ids []int64, missing bool) (gateway.QuotaRefreshResult, error) {
	s.ids, s.missing = ids, missing
	return gateway.QuotaRefreshResult{Updated: 1, Failed: 1}, nil
}

func TestQuotaRefreshBatchScope(t *testing.T) {
	s := &quotaBatchStub{}
	role := "user"
	h := AdminHandler{gatewaySvc: s, logger: logger.NewNopLogger(), jwtAuth: func(c *gin.Context) { c.Set(string(middleware.UserRoleKey), role) }}
	engine := gin.New()
	h.RegisterRoutes(engine)
	post := func(body string, code int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/oauth-providers/batch-quota", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.String()
	}
	const valid = `{"providerIds":[2,4],"missingOnly":true}`
	post(valid, http.StatusForbidden)
	role = "admin"
	for _, ids := range []string{"null", "[]", "[3,3]", "[0]", "[-1]", "[1,2,3,4,5,6,7,8,9,10,11,12,13]"} {
		post(`{"providerIds":`+ids+`}`, 400)
	}
	require.Nil(t, s.ids)
	require.Contains(t, post(valid, http.StatusOK), `"updated":1`)
	require.Equal(t, []int64{2, 4}, s.ids)
	require.True(t, s.missing)
}
