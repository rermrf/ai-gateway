package proxy

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository"
)

type settingsStub struct {
	config upstreamproxy.Config
	err    error
}

func (s *settingsStub) Get(context.Context) (*upstreamproxy.Config, error) {
	return &s.config, nil
}

func (s *settingsStub) Save(_ context.Context, cfg upstreamproxy.Config) error {
	if s.err != nil {
		return s.err
	}
	s.config = cfg
	return nil
}

type reloaderStub struct{ err error }

func (s reloaderStub) Reload(context.Context) error { return s.err }

var _ repository.ProxySettingsRepository = (*settingsStub)(nil)

func TestUpdatePersistsAndAppliesProxyBeforeReload(t *testing.T) {
	repo := &settingsStub{}
	manager := upstreamproxy.NewDefaultManager()
	reloader := reloaderStub{err: errors.New("reload failed")}
	svc := NewService(repo, manager, reloader, logger.NewNopLogger())
	cfg := upstreamproxy.Config{Enabled: true, URL: "http://127.0.0.1:8123"}

	require.NoError(t, svc.Update(t.Context(), cfg))
	require.Equal(t, cfg, repo.config)
	require.Equal(t, cfg, svc.Config())
}

func TestUpdateDoesNotApplyProxyWhenPersistenceFails(t *testing.T) {
	repo := &settingsStub{err: errors.New("storage unavailable")}
	manager := upstreamproxy.NewDefaultManager()
	svc := NewService(repo, manager, nil, logger.NewNopLogger())
	before := svc.Config()

	err := svc.Update(t.Context(), upstreamproxy.Config{Enabled: true, URL: "http://127.0.0.1:8123"})
	require.Error(t, err)
	require.Equal(t, before, svc.Config())
}

func TestUpdateRejectsInvalidProxyBeforePersistence(t *testing.T) {
	repo := &settingsStub{}
	manager := upstreamproxy.NewDefaultManager()
	svc := NewService(repo, manager, nil, logger.NewNopLogger())

	err := svc.Update(t.Context(), upstreamproxy.Config{Enabled: true, URL: "ftp://127.0.0.1:21"})
	require.Error(t, err)
	require.Empty(t, repo.config.URL)
	require.False(t, svc.Config().Enabled)
}
