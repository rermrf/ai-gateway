package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provider"
	proxysvc "ai-gateway/internal/service/proxy"
)

type memSettingDAO struct {
	mu   sync.RWMutex
	rows map[string]string
}

func newMemSettingDAO() *memSettingDAO {
	return &memSettingDAO{rows: make(map[string]string)}
}

func (d *memSettingDAO) Get(_ context.Context, key string) (*dao.SystemSetting, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	v, ok := d.rows[key]
	if !ok {
		return nil, nil
	}
	return &dao.SystemSetting{SettingKey: key, SettingValue: v}, nil
}

func (d *memSettingDAO) Set(_ context.Context, key, value string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.rows[key] = value
	return nil
}

func startAdminTestProxy(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for k, vals := range r.Header {
			for _, v := range vals {
				outReq.Header.Add(k, v)
			}
		}
		tr := &http.Transport{Proxy: nil}
		defer tr.CloseIdleConnections()
		resp, err := tr.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for k, vals := range resp.Header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
}

func TestAdminProxySettingsPersistenceProbeAndChannelModelFetch(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var proxyHits atomic.Int32
	proxySrv := startAdminTestProxy(t, &proxyHits)
	defer proxySrv.Close()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.3"}]}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	l := logger.NewNopLogger()
	proxyMgr := upstreamproxy.NewDefaultManager()
	settingDAO := newMemSettingDAO()
	providerRepo := newMemProviderRepo()
	providerSvc := provider.NewServiceWithProxy(providerRepo, nil, proxyMgr, l)
	gwSvc := gateway.NewGatewayWithProxy(providerRepo, responseRules{}, responseGroups{}, nil, proxyMgr, l, config.DefaultConfig())
	authSvc := auth.NewAuthService("jwt-proxy-secret", time.Hour)
	adminToken, err := authSvc.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)

	proxyService := proxysvc.NewService(repository.NewProxySettingsRepository(settingDAO), proxyMgr, gwSvc, l)
	h := NewAdminHandler(providerSvc, nil, nil, nil, nil, nil, nil, gwSvc, nil, nil, authSvc, l).
		WithProxy(proxyService)
	engine := gin.New()
	h.RegisterRoutes(engine)

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	// 1. 初始获取全局代理（关闭状态）
	rec := doReq(http.MethodGet, "/api/admin/settings/proxy", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"enabled":false`)

	// 2. 非法代理协议应返回 400
	rec = doReq(http.MethodPut, "/api/admin/settings/proxy", map[string]any{
		"enabled": true,
		"url":     "ftp://127.0.0.1:21",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	// 3. 保存全局代理 -> 持久化到 system_settings 并热更新 proxyMgr
	rec = doReq(http.MethodPut, "/api/admin/settings/proxy", map[string]any{
		"enabled": true,
		"url":     proxySrv.URL,
		"noProxy": "localhost,.internal",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.True(t, proxyMgr.GlobalConfig().Enabled)
	require.Equal(t, proxySrv.URL, proxyMgr.GlobalConfig().URL)
	persisted, err := settingDAO.Get(t.Context(), repository.GlobalProxySettingKey)
	require.NoError(t, err)
	require.NotNil(t, persisted)
	require.Contains(t, persisted.SettingValue, proxySrv.URL)

	// 4. 连通性探测接口应通过全局代理打通上游
	rec = doReq(http.MethodPost, "/api/admin/settings/proxy/test", map[string]any{
		"mode":      "global",
		"targetURL": upstream.URL + "/health",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"ok":true`)
	require.Equal(t, int32(1), proxyHits.Load())

	// 5. 未保存前预览模型列表（指定单渠道独立代理）必须走该独立代理
	rec = doReq(http.MethodPost, "/api/admin/providers/fetch-models", map[string]any{
		"type":      "openai",
		"baseURL":   upstream.URL + "/v1",
		"apiKey":    "sk-test",
		"proxyMode": "custom",
		"proxyURL":  proxySrv.URL,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "gpt-5.3")
	require.Equal(t, int32(2), proxyHits.Load())

	// 6. 创建带独立代理的渠道并回读校验
	rec = doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name":      "openai-with-proxy",
		"type":      "openai",
		"authType":  "api_key",
		"apiKey":    "sk-123",
		"baseURL":   upstream.URL + "/v1",
		"proxyMode": "custom",
		"proxyURL":  proxySrv.URL,
		"enabled":   true,
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"proxyMode":"custom"`)
	require.Contains(t, rec.Body.String(), proxySrv.URL)
}
