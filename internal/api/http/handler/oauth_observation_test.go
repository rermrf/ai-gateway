package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/oauth/linuxdo"
	usermocks "ai-gateway/internal/service/user/mocks"
)

type callbackStub struct{ linuxdo.Service }

func (callbackStub) ExchangeToken(context.Context, string) (*linuxdo.TokenResponse, error) {
	return &linuxdo.TokenResponse{AccessToken: "test-upstream-token"}, nil
}

func (callbackStub) GetUserInfo(context.Context, string) (*linuxdo.UserInfo, error) {
	return &linuxdo.UserInfo{ID: 8, Active: true, Username: "example"}, nil
}

func TestOAuthCallbackLogsExcludeParameters(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	l := logger.NewZapLogger(zap.New(core))
	users := usermocks.NewMockService(gomock.NewController(t))
	users.EXPECT().FindOrCreateByLinuxDo(gomock.Any(), int64(8), "example", gomock.Any(), "").
		Return(&domain.User{ID: 9, Status: domain.UserStatusActive, Role: domain.UserRoleUser}, nil)
	e := gin.New()
	e.Use(middleware.RequestID(), middleware.Logger(l))
	NewOAuthHandler(callbackStub{}, users, auth.NewAuthService("callback-test", time.Hour), true, l).RegisterRoutes(e)
	for _, tc := range []struct {
		cookie string
		status int
	}{{"test-wrong-cookie", 400}, {"test-state-value", 200}} {
		req := httptest.NewRequest(http.MethodGet, "/api/oauth/linuxdo/callback?code=test-code-value&state=test-state-value", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: tc.cookie})
		w := httptest.NewRecorder()
		e.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code)
		records := logs.TakeAll()
		require.NotEmpty(t, records)
		for _, entry := range records {
			line := fmt.Sprint(entry.Message, entry.ContextMap())
			for _, private := range []string{"test-code-value", "test-state-value", "test-wrong-cookie", "test-upstream-token"} {
				require.NotContains(t, line, private)
			}
		}
	}
}
