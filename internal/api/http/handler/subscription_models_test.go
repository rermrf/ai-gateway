package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/gateway"
)

type modelAdminStub struct {
	gateway.GatewayService
	gateway.SubscriptionModelManager
	tests int
}

func (m *modelAdminStub) TestSubscriptionModel(_ context.Context, id int64, model string) error {
	m.tests++
	return nil
}

func TestSubscriptionModelsAdminAndConsent(t *testing.T) {
	m := &modelAdminStub{}
	role := "user"
	h := AdminHandler{gatewaySvc: m, logger: logger.NewNopLogger(), jwtAuth: func(c *gin.Context) { c.Set(string(middleware.UserRoleKey), role) }}
	r := gin.New()
	h.RegisterRoutes(r)
	send := func(method, path, body string, code int) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/oauth-providers/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, code, w.Code, w.Body.String())
	}
	const valid = `{"action":"test","model":"claude-demo","confirm":true}`
	send("POST", "1/models", valid, 403)
	send("GET", "models", "", 403)
	send("PUT", "1/models", `{"models":[]}`, 403)
	role = "admin"
	send("POST", "1/models", `{"action":"test","model":"claude-demo"}`, 400)
	send("POST", "0/models", valid, 400)
	send("PUT", "1/models", `{}`, 400)
	require.Zero(t, m.tests)
	send("POST", "1/models", valid, 200)
	require.Equal(t, 1, m.tests)
}

type manifestGateway struct {
	gateway.GatewayService
	gateway.GroupGateway
}

func (manifestGateway) GroupCatalog(context.Context, ...*domain.ProviderGroup) (map[int64][]gateway.CatalogModel, error) {
	return map[int64][]gateway.CatalogModel{9: {
		{Name: "alias", ActualModel: "private-id", Metadata: &domain.SubscriptionModel{ID: "private-id", DisplayName: "alias", ContextWindow: 12345, ReasoningLevels: []string{"low", "high"}, DefaultReasoning: "high"}},
		{Name: "other", ActualModel: "other"},
	}}, nil
}
func (manifestGateway) GroupModels(context.Context, ...*domain.ProviderGroup) ([]string, error) {
	return []string{"alias", "other"}, nil
}

func TestCodexManifestFiltersAndConditionalGet(t *testing.T) {
	h := NewOpenAIHandler(manifestGateway{}, nil, policyKeys{}, logger.NewNopLogger())
	engine := gin.New()
	h.RegisterRoutes(engine)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("GET", "/backend-api/codex/models", nil))
	require.Equal(t, 401, w.Code)
	h.apiKeyAuth = func(c *gin.Context) {
		c.Set("api_key_group", &domain.ProviderGroup{ID: 9, Enabled: true})
		c.Set("api_key_models", []string{"alias"})
	}
	engine = gin.New()
	h.RegisterRoutes(engine)
	get := func(path, etag string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		require.NotContains(t, w.Body.String(), "private-id")
		require.NotContains(t, w.Body.String(), "other")
		return w
	}
	plain := get("/v1/models", "")
	require.Contains(t, plain.Body.String(), `"data":[`)
	require.NotContains(t, plain.Body.String(), `"slug"`)
	for _, path := range []string{"/v1/models?client_version=0.144.0", "/backend-api/codex/models", "/v1/models?format=codex"} {
		response := get(path, "")
		require.Equal(t, 200, response.Code)
		var result struct {
			Models []map[string]any `json:"models"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.Len(t, result.Models, 1)
		entry := result.Models[0]
		require.Equal(t, "alias", entry["slug"])
		require.Equal(t, float64(12345), entry["context_window"])
		require.Len(t, entry["supported_reasoning_levels"], 2)
		require.Equal(t, "high", entry["default_reasoning_level"])
		require.NotEmpty(t, response.Header().Get("ETag"))
		require.Equal(t, http.StatusNotModified, get(path, response.Header().Get("ETag")).Code)
	}
}
