package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	store "ai-gateway/internal/repository/monitoring"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/monitoring"
	"ai-gateway/internal/service/provider"
)

type monitoringGateway struct {
	gateway.GatewayService
	err error
}

func (g *monitoringGateway) ChannelLoads(context.Context) (map[int64]gateway.ChannelLoad, error) {
	return map[int64]gateway.ChannelLoad{1: {InFlight: 2, Limit: 2}}, g.err
}

func TestAdminMonitoringAuthorizationAndDegradation(t *testing.T) {
	log := logger.NewNopLogger()
	repo := newMemProviderRepo()
	require.NoError(t, repo.Create(t.Context(), &domain.Provider{
		Name: "main", Type: "openai", Enabled: true, APIKey: "private-value", ProxyURL: "private-value", BaseURL: "private-value",
	}))
	p := provider.NewService(repo, nil, log)
	gw := &monitoringGateway{}
	tokens := auth.NewAuthService("monitoring-test", time.Hour)
	admin, err := tokens.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)
	user, err := tokens.GenerateToken(2, "regular", "user")
	require.NoError(t, err)
	svc := monitoring.NewService(p, gw, store.New(&config.Config{}, nil), metrics.New(nil, 1), log)
	h := NewAdminHandler(p, nil, nil, nil, nil, nil, nil, gw, nil, nil, tokens, log).WithMonitoring(svc)
	engine := gin.New()
	h.RegisterRoutes(engine)
	get := func(path, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/monitoring/"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, path)
		return rec
	}
	for _, path := range []string{"channels", "channels/1", "models", "alerts", "summary", "traces"} {
		get(path, "", http.StatusUnauthorized)
		get(path, user, http.StatusForbidden)
		get(path+"?period=90d", admin, http.StatusBadRequest)
	}
	for _, path := range []string{"channels/0", "channels/-5", "channels/other"} {
		get(path, admin, http.StatusBadRequest)
	}
	get("channels/88", admin, http.StatusNotFound)
	for _, path := range []string{"live", "traces/0123456789abcdef0123456789abcdef"} {
		get(path, "", http.StatusUnauthorized)
		get(path, user, http.StatusForbidden)
		response := get(path, admin, http.StatusOK)
		require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	}
	for _, path := range []string{"traces/wrong", "traces?executionId=bad", "traces?filter=all", "traces?bucketEnd=1", "traces?bucketEnd=9999999999"} {
		get(path, admin, http.StatusBadRequest)
	}
	for _, tc := range []struct{ path, part string }{
		{"live", `"inFlight":2`}, {"live", `"rpm":null`}, {"live", `"input":null`}, {"traces", `"available":false`},
		{"alerts", `"active":null`}, {"alerts", `"resolved":null`}, {"summary", `"totals":null`}, {"summary", `"trend":null`},
	} {
		require.Contains(t, get(tc.path, admin, http.StatusOK).Body.String(), tc.part)
	}
	for _, period := range []string{"15m", "1h", "6h", "24h", "7d"} {
		res := get("channels?period="+period, admin, http.StatusOK)
		require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		body := res.Body.String()
		require.NotContains(t, body, "private-value")
		require.NotContains(t, body, "apiKey")
		require.NotContains(t, body, `"stats"`)
		require.Contains(t, body, `"metricsAvailable":false`)
		require.Contains(t, body, `"state":"full"`)
		require.Contains(t, body, `"inFlight":2`)
	}
	gw.err = errors.New("private-value")
	body := get("channels", admin, http.StatusOK).Body.String()
	require.NotContains(t, body, "private-value")
	require.NotContains(t, body, `"inFlight"`)
	require.Contains(t, body, `"state":"unknown"`)
}
