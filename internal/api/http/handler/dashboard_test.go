package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository/mocks"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/usage"
)

func TestDashboardTrendWithoutMonitoring(t *testing.T) {
	log := logger.NewNopLogger()
	repo := mocks.NewMockUsageLogRepository(gomock.NewController(t))
	svc := usage.NewService(repo, nil, nil, nil, log)
	tokens := auth.NewAuthService("dashboard-test", time.Hour)
	admin, err := tokens.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)
	user, err := tokens.GenerateToken(2, "regular", "user")
	require.NoError(t, err)
	engine := gin.New()
	NewAdminHandler(nil, nil, nil, nil, nil, nil, svc, nil, nil, nil, tokens, log).RegisterRoutes(engine)
	get := func(token, query string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/trend"+query, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, query)
		return rec
	}
	get("", "", http.StatusUnauthorized)
	get(user, "", http.StatusForbidden)
	get(admin, "?period=90d", http.StatusBadRequest)
	for _, tc := range []struct {
		query string
		span  time.Duration
		step  time.Duration
	}{
		{"", 24 * time.Hour, time.Hour},
		{"?period=1h", time.Hour, 3 * time.Minute},
		{"?period=24h", 24 * time.Hour, time.Hour},
		{"?period=7d", 7 * 24 * time.Hour, 6 * time.Hour},
	} {
		repo.EXPECT().GetGlobalTrend(gomock.Any(), gomock.Any(), gomock.Any(), tc.step).
			DoAndReturn(func(_ context.Context, from, to time.Time, step time.Duration) ([]domain.UsageTrendPoint, error) {
				require.Equal(t, tc.span, to.Sub(from))
				points := make([]domain.UsageTrendPoint, tc.span/step)
				points[0].Requests = 3
				return points, nil
			})
		rec := get(admin, tc.query, http.StatusOK)
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		var result struct{ Data domain.UsageTrend }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Equal(t, tc.span, result.Data.To.Sub(result.Data.From))
		require.Equal(t, int(tc.step/time.Second), result.Data.StepSeconds)
		require.Len(t, result.Data.Points, int(tc.span/tc.step))
		require.EqualValues(t, 3, result.Data.Points[0].Requests)
	}
	repo.EXPECT().GetGlobalTrend(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, errors.New("private database error"))
	require.NotContains(t, get(admin, "", http.StatusInternalServerError).Body.String(), "private database error")
}
