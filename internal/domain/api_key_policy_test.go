package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPIKeyRules(t *testing.T) {
	key := APIKey{Enabled: true}
	require.True(t, key.AllowsIP("192.0.2.1"))
	err := key.ApplySettings(APIKeySettings{
		Name: " test ", AllowedIPs: []string{" 127.0.0.1 ", "127.0.0.1", "192.0.2.12/24", "2001:db8::/48", "::1"},
		AllowedModels: []string{"example", " example "},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"127.0.0.1", "192.0.2.0/24", "2001:db8::/48", "::1"}, key.AllowedIPs)
	require.Equal(t, []string{"example"}, key.AllowedModels)
	for _, ip := range []string{"127.0.0.1", "::ffff:127.0.0.1", "192.0.2.200", "2001:db8::1234", "::1"} {
		require.True(t, key.AllowsIP(ip), ip)
	}
	for _, ip := range []string{"", "192.0.3.1", "2001:db8:1::1"} {
		require.False(t, key.AllowsIP(ip), ip)
	}
	for _, rule := range []string{"", "localhost", "127.0.0.1/33", "0.0.0.0/invalid"} {
		require.Error(t, key.ApplySettings(APIKeySettings{Name: "test", AllowedIPs: []string{rule}}))
	}
	require.Error(t, key.ApplySettings(APIKeySettings{Name: "test", AllowedModels: []string{"*"}}))
	require.NoError(t, key.ApplySettings(APIKeySettings{Name: "renamed"}))
	require.NotEmpty(t, key.AllowedIPs)
	require.NotEmpty(t, key.AllowedModels)
	require.NoError(t, key.ApplySettings(APIKeySettings{Name: "renamed", AllowedIPs: []string{}, AllowedModels: []string{}}))
	require.Empty(t, key.AllowedIPs)
	require.Empty(t, key.AllowedModels)
}
