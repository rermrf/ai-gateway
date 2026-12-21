package provideroauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

func newRefreshPair(t *testing.T, endpoint string) (*service, *service) {
	t.Helper()
	repo := &stubProviderRepo{providers: map[int64]*domain.Provider{
		1: {ID: 1, Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth},
		2: {ID: 2, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth},
	}}
	store := newStubOAuthRepo()
	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "test-only"
	cfg.Auth.OpenAIOAuth.Issuer = endpoint
	cfg.Auth.OpenAIOAuth.RefreshBefore = 5 * time.Minute
	cfg.Auth.AnthropicOAuth.TokenURL = endpoint + "/v1/oauth/token"
	instance := func() *service {
		svc, err := NewService(repo, store, nil, cfg, logger.NewNopLogger())
		require.NoError(t, err)
		return svc.(*service)
	}
	return instance(), instance()
}

func bindForRefresh(t *testing.T, svc *service, id int64, token string) {
	t.Helper()
	payload := fmt.Sprintf(`{"access_token":%q,"refresh_token":"test-refresh"}`, token)
	var err error
	if id == 1 {
		_, err = svc.ImportOpenAIAuthJSON(t.Context(), id, payload)
	} else {
		_, err = svc.ImportAnthropicAuth(t.Context(), id, payload)
	}
	require.NoError(t, err)
}

func TestRefreshCannotOverwriteBindingChange(t *testing.T) {
	for _, id := range []int64{1, 2} {
		for _, tc := range []struct {
			name   string
			rebind bool
			status int
		}{
			{"disconnect", false, http.StatusOK},
			{"rebind", true, http.StatusOK},
			{"old_failure", true, http.StatusBadRequest},
		} {
			t.Run(fmt.Sprintf("%d/%s", id, tc.name), func(t *testing.T) {
				started, release := make(chan struct{}), make(chan struct{})
				var calls atomic.Int32
				finish := sync.OnceFunc(func() { close(release) })
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if calls.Add(1) > 1 {
						w.WriteHeader(http.StatusConflict)
						return
					}
					close(started)
					<-release
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprint(w, `{"access_token":"late-result","expires_in":86400}`)
				}))
				defer upstream.Close()
				defer finish()
				a, b := newRefreshPair(t, upstream.URL)
				bindForRefresh(t, a, id, "original")
				observer := &recordingObserver{}
				a.RegisterObserver(observer)
				result := make(chan error, 1)
				go func() {
					_, err := a.ForceRefresh(t.Context(), id, "")
					result <- err
				}()
				select {
				case <-started:
				case <-time.After(3 * time.Second):
					t.Fatal("refresh did not start")
				}
				// 两个实例均未配置 Redis，数据库租约仍须阻止第二次刷新。
				_, err := b.ForceRefresh(t.Context(), id, "")
				require.ErrorIs(t, err, errs.ErrProviderUnavailable)
				require.NoError(t, b.Disconnect(t.Context(), id))
				if tc.rebind {
					bindForRefresh(t, b, id, "replacement")
				}
				finish()
				require.Error(t, <-result)
				require.Equal(t, int32(1), calls.Load())
				require.Empty(t, observer.invalidated)
				require.Empty(t, observer.recovered)
				status, err := a.GetStatus(t.Context(), id)
				require.NoError(t, err)
				require.Equal(t, tc.rebind, status.Connected)
				token, err := a.GetAccessToken(t.Context(), id)
				if tc.rebind {
					require.NoError(t, err)
					require.Equal(t, "replacement", token.AccessToken)
					require.Equal(t, domain.OAuthStatusActive, status.Status)
				} else {
					require.ErrorIs(t, err, errs.ErrProviderUnavailable)
				}
			})
		}
	}
}

func TestOtherInstanceObservesRevocation(t *testing.T) {
	a, b := newRefreshPair(t, "https://example.invalid")
	token := makeTestJWT(t, map[string]any{"exp": time.Now().Add(48 * time.Hour).Unix()})
	bindForRefresh(t, a, 1, token)
	_, err := b.GetAccessToken(t.Context(), 1)
	require.NoError(t, err)
	require.NoError(t, a.Disconnect(t.Context(), 1))
	_, err = b.GetAccessToken(t.Context(), 1)
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
}

type testRefreshLock struct {
	redis.Cmdable
	attempts int
	failure  error
}

func (l *testRefreshLock) SetNX(context.Context, string, any, time.Duration) *redis.BoolCmd {
	l.attempts++
	return redis.NewBoolResult(l.attempts > 1, l.failure)
}

func (l *testRefreshLock) Eval(context.Context, string, []string, ...any) *redis.Cmd {
	return redis.NewCmdResult(int64(1), nil)
}

func TestRefreshRequiresDistributedLock(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"access_token":"rotated","expires_in":86400}`)
	}))
	defer server.Close()
	a, b := newRefreshPair(t, server.URL)
	bindForRefresh(t, a, 1, "original")

	// 取锁失败和等待超时均不能降级为无锁刷新。
	for _, lockErr := range []error{errors.New("redis unavailable"), nil} {
		a.rdb = &testRefreshLock{failure: lockErr}
		a.sleepFn = func(context.Context, time.Duration) error { return context.DeadlineExceeded }
		_, err := a.ForceRefresh(t.Context(), 1, "")
		require.ErrorIs(t, err, errs.ErrProviderUnavailable)
		require.Zero(t, calls.Load())
	}

	// 模拟首个实例在另一个实例等待期间完成刷新。拿到锁后必须重新读库。
	lock := &testRefreshLock{}
	a.rdb = lock
	a.sleepFn = func(ctx context.Context, _ time.Duration) error {
		_, err := b.ForceRefresh(ctx, 1, "")
		return err
	}
	token, err := a.ForceRefresh(t.Context(), 1, "")
	require.NoError(t, err)
	require.Equal(t, "rotated", token.AccessToken)
	require.Equal(t, 2, lock.attempts)
	require.Equal(t, int32(1), calls.Load())
}
