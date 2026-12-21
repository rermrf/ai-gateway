package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHTTPTimeoutSettings(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "http.yaml")
	load := func(body string) (*Config, error) {
		require.NoError(t, os.WriteFile(filename, []byte(body), 0600))
		return Load(filename)
	}
	cfg, err := load("http: {}")
	require.NoError(t, err)
	require.Equal(t, 15*time.Second, cfg.HTTP.SSEHeartbeat)
	require.Zero(t, cfg.HTTP.FirstTokenTimeout)
	require.Zero(t, cfg.HTTP.StreamIdleTimeout)
	cfg, err = load("http: {firstTokenTimeout: 3m, streamIdleTimeout: 45s, sseHeartbeat: 10s}")
	require.NoError(t, err)
	require.Equal(t, 3*time.Minute, cfg.HTTP.FirstTokenTimeout)
	require.Equal(t, 45*time.Second, cfg.HTTP.StreamIdleTimeout)
	require.Equal(t, 10*time.Second, cfg.HTTP.SSEHeartbeat)
	for _, key := range []string{"firstTokenTimeout", "streamIdleTimeout", "sseHeartbeat", "readTimeout", "writeTimeout"} {
		_, err = load("http: {" + key + ": -1s}")
		require.Error(t, err)
	}
}
