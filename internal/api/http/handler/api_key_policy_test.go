package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/gateway"
)

type policyKeys struct{ apikey.Service }

func (policyKeys) ValidateAPIKey(context.Context, string) (*domain.APIKey, error) {
	return &domain.APIKey{ID: 1, Enabled: true, AllowedIPs: []string{"192.0.2.0/24"}, AllowedModels: []string{"example"}}, nil
}

func (policyKeys) RecordUsage(context.Context, int64) error { return nil }

type policyGateway struct{ gateway.GatewayService }

func (policyGateway) ListModels(context.Context) ([]string, error) {
	return []string{"example", "example-large"}, nil
}

func TestAPIKeyPolicyRoutes(t *testing.T) {
	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	l := logger.NewNopLogger()
	NewOpenAIHandler(policyGateway{}, nil, policyKeys{}, l).RegisterRoutes(engine)
	NewAnthropicHandler(nil, policyKeys{}, l).RegisterRoutes(engine)
	for _, tc := range []struct {
		method, path, remote string
		want                 int
	}{
		{"GET", "/v1/models", "192.0.2.1:1234", 200},
		{"GET", "/v1/models", "198.51.100.2:1234", 403},
		{"POST", "/v1/chat/completions", "192.0.2.2:1234", 403},
		{"POST", "/v1/responses", "192.0.2.2:1234", 403},
		{"POST", "/v1/messages", "192.0.2.2:1234", 403},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"model":"example-large","stream":true,"input":"test"}`))
		req.RemoteAddr = tc.remote
		req.Header.Set("x-api-key", "test")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, tc.want, rec.Code, tc.path)
		if tc.want == http.StatusOK {
			require.Contains(t, rec.Body.String(), `"id":"example"`)
			require.NotContains(t, rec.Body.String(), "example-large")
		}
	}
}
