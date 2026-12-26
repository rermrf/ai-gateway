package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	usagemocks "ai-gateway/internal/service/usage/mocks"
)

func TestPersonalUsageScope(t *testing.T) {
	svc := usagemocks.NewMockService(gomock.NewController(t))
	h := UserHandler{usageSvc: svc, logger: logger.NewNopLogger()}
	for _, tc := range []struct {
		name   string
		id     int64
		query  string
		status int
	}{
		{"no identity", 0, "?userId=99", 401},
		{"invalid page", 7, "?page=-1", 400},
		{"invalid cache status", 7, "?cache=invalid", 400},
		{"override ignored", 7, "?userId=99&apiKeyId=3&effort=high&pageSize=200&channelId=42&accountChannelId=7&subscriptionKey=fake", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/user/usage-logs"+tc.query, nil)
			if tc.id != 0 {
				c.Set(string(middleware.UserIDKey), tc.id)
			}
			if tc.status == 200 {
				svc.EXPECT().ListLogs(gomock.Any(), 1, 100, map[string]any{
					"user_id": int64(7), "api_key_id": int64(3), "reasoning_effort": "high", "channel_id": int64(42),
				}).Return([]*domain.UsageLog{}, int64(0), nil)
			}
			h.ListMyUsageLogs(c)
			require.Equal(t, tc.status, rec.Code)
		})
	}
}

func TestUsageIDFiltersRespectVisibility(t *testing.T) {
	speed, reasoning, reported := 54.95, 4400, true
	row := &domain.UsageLog{
		ExecutionID: "execution-id", UpstreamRequestID: "private-upstream-id", StatusCode: 200,
		OutputTokens: 5500, LatencyMs: 100000, ReasoningTokens: &reasoning, OutputTokensReported: &reported, DecodeTokensPerSecond: &speed,
	}
	userSvc := usagemocks.NewMockService(gomock.NewController(t))
	userHandler := UserHandler{usageSvc: userSvc, logger: logger.NewNopLogger()}
	userID := int64(7)
	userSvc.EXPECT().ListLogs(gomock.Any(), 1, 20, map[string]any{
		"user_id": int64(7), "request_id": "client-request", "execution_id": "execution-id",
	}).Return([]*domain.UsageLog{row}, int64(1), nil)
	userRec := httptest.NewRecorder()
	userCtx, _ := gin.CreateTestContext(userRec)
	userCtx.Request = httptest.NewRequest(http.MethodGet,
		"/api/user/usage-logs?requestId=client-request&executionId=execution-id", nil)
	userCtx.Set(string(middleware.UserIDKey), userID)
	userHandler.ListMyUsageLogs(userCtx)
	require.Equal(t, http.StatusOK, userRec.Code)
	require.Contains(t, userRec.Body.String(), "execution-id")
	require.Contains(t, userRec.Body.String(), `"outputTokensPerSecond":55`)
	require.Contains(t, userRec.Body.String(), `"decodeTokensPerSecond":54.95`)
	require.Contains(t, userRec.Body.String(), `"reasoningTokens":4400`)
	require.NotContains(t, userRec.Body.String(), "private-upstream-id")

	adminSvc := usagemocks.NewMockService(gomock.NewController(t))
	adminHandler := AdminHandler{usageSvc: adminSvc, logger: logger.NewNopLogger()}
	adminSvc.EXPECT().ListLogs(gomock.Any(), 1, 20, map[string]any{
		"request_id": "client-request", "execution_id": "execution-id", "upstream_request_id": "upstream-id",
	}).Return([]*domain.UsageLog{row}, int64(1), nil)
	adminRec := httptest.NewRecorder()
	adminCtx, _ := gin.CreateTestContext(adminRec)
	adminCtx.Request = httptest.NewRequest(http.MethodGet,
		"/api/admin/usage-logs?requestId=client-request&executionId=execution-id&upstreamRequestId=upstream-id", nil)
	adminHandler.ListUsageLogs(adminCtx)
	require.Equal(t, http.StatusOK, adminRec.Code)
	require.Contains(t, adminRec.Body.String(), "private-upstream-id")
	require.Contains(t, adminRec.Body.String(), `"outputTokensPerSecond":55`)
	require.Contains(t, adminRec.Body.String(), `"decodeTokensPerSecond":54.95`)
	require.Contains(t, adminRec.Body.String(), `"reasoningTokens":4400`)

	deniedRec := httptest.NewRecorder()
	deniedCtx, _ := gin.CreateTestContext(deniedRec)
	deniedCtx.Request = httptest.NewRequest(http.MethodGet,
		"/api/user/usage-logs?upstreamRequestId=upstream-id", nil)
	deniedCtx.Set(string(middleware.UserIDKey), userID)
	userHandler.ListMyUsageLogs(deniedCtx)
	require.Equal(t, http.StatusBadRequest, deniedRec.Code)
}

func TestPersonalCacheSummaryAndLog(t *testing.T) {
	svc := usagemocks.NewMockService(gomock.NewController(t))
	h := UserHandler{usageSvc: svc, logger: logger.NewNopLogger()}
	read := func(query string) string {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/user/usage-logs?userId=99&apiKeyId=3&page=2"+query, nil)
		c.Set(string(middleware.UserIDKey), int64(7))
		h.ListMyUsageLogs(c)
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.String()
	}
	filters := map[string]any{"user_id": int64(7), "api_key_id": int64(3)}
	svc.EXPECT().GetFilteredStats(gomock.Any(), filters).Return(&domain.UsageStats{
		CacheStats: domain.CacheStats{CacheInputTokens: 400, CacheReadTokens: 300},
	}, nil)
	require.Contains(t, read("&summary=1"), `"cacheInputTokens":400`)
	zero, write := 0, 80
	svc.EXPECT().ListLogs(gomock.Any(), 2, 20, filters).Return([]*domain.UsageLog{
		{Provider: "anthropic", InputTokens: 20, CachedTokens: &zero, CacheWriteTokens: &write},
		{Provider: "openai", InputTokens: 20, ReasoningTokens: &zero},
	}, int64(22), nil)
	body := read("")
	require.Contains(t, body, `"cacheInputTokens":100`)
	require.Contains(t, body, `"cacheInputTokens":0`)
	require.Contains(t, body, `"cachedTokens":0`)
	require.NotContains(t, body, `"outputTokensPerSecond"`)
	require.NotContains(t, body, `"decodeTokensPerSecond"`)
	require.Contains(t, body, `"reasoningTokens":0`)
}
