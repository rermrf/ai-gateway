package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodexClientVersion(t *testing.T) {
	t.Setenv("OPENAI_OAUTH_CLIENT_VERSION", "")
	t.Setenv("DB_PASSWORD", "test-db")
	t.Setenv("JWT_SECRET", "test-only")
	require.Equal(t, DefaultCodexClientVersion, DefaultConfig().Auth.OpenAIOAuth.ClientVersion)
	for _, path := range []string{"config.yaml", "../deploy/config.docker.yaml"} {
		cfg, err := Load(path)
		require.NoError(t, err)
		require.Equal(t, DefaultCodexClientVersion, cfg.Auth.OpenAIOAuth.ClientVersion, path)
	}
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	require.NoError(t, os.WriteFile(path, []byte("auth:\n  openaiOAuth:\n    clientVersion: '0.170.0'\n"), 0600))
	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, "0.170.0", cfg.Auth.OpenAIOAuth.ClientVersion)
	t.Setenv("OPENAI_OAUTH_CLIENT_VERSION", "0.180.0")
	cfg, err = Load(path)
	require.NoError(t, err)
	require.Equal(t, "0.180.0", cfg.Auth.OpenAIOAuth.ClientVersion)
}
