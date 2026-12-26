package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeConvertedCacheTTL(t *testing.T) {
	require.Equal(t, "5m", DefaultConfig().Auth.AnthropicOAuth.ConvertedCacheTTL)
	path := filepath.Join(t.TempDir(), "cache.yaml")
	for _, value := range []string{"off", "5m", "1h", "2h"} {
		require.NoError(t, os.WriteFile(path, []byte("auth:\n  anthropicOAuth:\n    convertedCacheTTL: "+value+"\n"), 0600))
		cfg, err := Load(path)
		if value == "2h" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, value, cfg.Auth.AnthropicOAuth.ConvertedCacheTTL)
	}
}
