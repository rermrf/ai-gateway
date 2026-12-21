package repository

import (
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

func TestProviderHeaderPolicyRoundTrip(t *testing.T) {
	r := &providerRepository{}
	p := &domain.Provider{HeaderPolicy: domain.HeaderPolicy{Mode: "custom", Pass: []string{"X-Extra"}, Set: []domain.HeaderValue{{Name: "X-App-Name", Value: "local"}}}}
	require.Equal(t, p.HeaderPolicy, r.toDomain(r.toDAO(p)).HeaderPolicy)
	for _, legacy := range []string{"", "null", "{}"} {
		require.Empty(t, r.toDomain(&dao.Provider{HeaderPolicy: legacy}).HeaderPolicy)
	}
	require.Equal(t, "invalid", r.toDomain(&dao.Provider{HeaderPolicy: `{"mode":"auto","pass":1}`}).HeaderPolicy.Mode)
}
