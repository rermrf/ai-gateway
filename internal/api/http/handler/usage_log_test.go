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
		{"override ignored", 7, "?userId=99&apiKeyId=3&effort=high&pageSize=200", 200},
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
					"user_id": int64(7), "api_key_id": int64(3), "reasoning_effort": "high",
				}).Return([]*domain.UsageLog{}, int64(0), nil)
			}
			h.ListMyUsageLogs(c)
			require.Equal(t, tc.status, rec.Code)
		})
	}
}
