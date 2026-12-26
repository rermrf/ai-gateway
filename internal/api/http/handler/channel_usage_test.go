package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	providermocks "ai-gateway/internal/service/provider/mocks"
	"ai-gateway/internal/service/usage"
	usagemocks "ai-gateway/internal/service/usage/mocks"
)

func TestChannelUsageScopeAndAudit(t *testing.T) {
	ctrl := gomock.NewController(t)
	providers, reports := providermocks.NewMockService(ctrl), usagemocks.NewMockService(ctrl)
	role := "user"
	h := &AdminHandler{providerSvc: providers, usageSvc: reports, logger: logger.NewNopLogger(),
		jwtAuth: func(c *gin.Context) { c.Set(string(middleware.UserRoleKey), role) }}
	r := gin.New()
	h.RegisterRoutes(r)
	get := func(path string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/admin/usage"+path, nil))
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.String()
	}
	for _, path := range []string{"/channels", "/channels/7", "/channels/7/trend", "/channels/7/breakdown", "/leaderboard?dimension=channel_id"} {
		get(path, http.StatusForbidden)
	}
	role = "admin"
	for _, path := range []string{"/channels/0", "/channels?scope=account", "/channels/7?scope=other", "/channels/7?from=2025-01-01", "/channels/7/breakdown?dimension=channel_id", "/channels/7/breakdown?dimension=client_ip", "/channels/7/breakdown?limit=101", "-logs?channelId=-1"} {
		get(path, http.StatusBadRequest)
	}
	p := &domain.Provider{ID: 7, Type: "anthropic", AuthType: domain.AuthTypeAnthropicOAuth, OAuth: &domain.ProviderOAuthStatus{
		Connected: true, AccountID: "demo", OrganizationID: "org",
	}}
	key, err := usage.AccountScope(p)
	require.NoError(t, err)
	providers.EXPECT().GetByID(gomock.Any(), int64(7)).Return(p, nil).Times(2)
	reports.EXPECT().UsageReport(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, q domain.UsageQuery) (*domain.UsageReport, error) {
		require.Equal(t, key, q.SubscriptionKey)
		require.EqualValues(t, 7, q.ChannelID)
		require.Equal(t, "channel_id", q.Dimension)
		require.Equal(t, 5*time.Hour, q.To.Sub(q.From))
		require.Equal(t, 10, q.Limit)
		return &domain.UsageReport{From: q.From, To: q.To}, nil
	})
	body := get("/channels/7/breakdown?scope=account&dimension=channel_id&limit=10&from=2025-01-01T07:00:00Z&to=2025-01-01T07:00:00-05:00", http.StatusOK)
	require.NotContains(t, body, key)
	cost := 0.2
	reports.EXPECT().ListLogs(gomock.Any(), 1, 20, map[string]any{"channel_id": int64(9), "subscription_key": key, "attributed": true}).
		Return([]*domain.UsageLog{{ChannelID: 9, SubscriptionKey: key, UpstreamCost: &cost, Pricing: &domain.PriceSnapshot{SubscriptionKey: key}}}, int64(1), nil)
	body = get("-logs?accountChannelId=7&channelId=9&attributed=1&subscriptionKey=fake", http.StatusOK)
	require.NotContains(t, body, key)
	require.NotContains(t, body, "upstreamCost")
	require.Contains(t, body, `"channelId":9`)
	unbound := &domain.Provider{ID: 8, Type: "openai"}
	providers.EXPECT().GetByID(gomock.Any(), int64(8)).Return(unbound, nil)
	get("/channels/8?scope=account", http.StatusBadRequest)
}

func TestChannelUsageRangeAndSortValidation(t *testing.T) {
	h := &AdminHandler{usageSvc: usage.NewService(nil, nil, nil, nil, logger.NewNopLogger()), logger: logger.NewNopLogger()}
	r := gin.New()
	r.GET("/channels", h.channelUsage("channel_id"))
	r.GET("/leaderboard", h.GetUsageLeaderboard)
	for _, path := range []string{
		"/channels?from=2025-01-01T00:00:00Z&to=2025-01-01T00:00:00Z",
		"/channels?from=2023-01-01T00:00:00Z&to=2025-01-01T00:00:00Z",
		"/channels?sort=unsupported", "/leaderboard?dimension=model", "/leaderboard?dimension=channel_id&sort=other",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusBadRequest, w.Code, path)
	}
}
