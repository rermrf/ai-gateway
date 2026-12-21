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
	walletmocks "ai-gateway/internal/service/wallet/mocks"
)

func TestMyWalletSummaryUsesAuthenticatedUser(t *testing.T) {
	svc := walletmocks.NewMockService(gomock.NewController(t))
	h := UserHandler{walletSvc: svc, logger: logger.NewNopLogger()}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/wallet/summary?userId=99", nil)
	c.Set(string(middleware.UserIDKey), int64(7))
	svc.EXPECT().GetUserSummary(c.Request.Context(), int64(7)).Return(
		&domain.WalletSummary{Balance: 12.5, UsedBalance: 0.00000001}, nil,
	)

	h.GetMyWalletSummary(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"code":0,"msg":"ok","data":{"balance":12.5,"usedBalance":0.00000001}}`, rec.Body.String())
}
