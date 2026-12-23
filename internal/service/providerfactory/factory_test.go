package providerfactory

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/provideroauth"
)

type oauthStub struct {
	provideroauth.Service
	token *provideroauth.AccessToken
}

func (s *oauthStub) GetAccessToken(context.Context, int64) (*provideroauth.AccessToken, error) {
	return s.token, nil
}

func (s *oauthStub) ForceRefresh(context.Context, int64, string) (*provideroauth.AccessToken, error) {
	return s.token, nil
}

func TestAnthropicTokenSourceRejectsStaleOrganization(t *testing.T) {
	ctx := t.Context()
	status := &domain.ProviderOAuthStatus{
		Connected: true, AccountID: "account", BindingID: "binding", OrganizationID: "original",
	}
	oauth := &oauthStub{token: &provideroauth.AccessToken{
		AccountID: status.AccountID, BindingID: status.BindingID, OrganizationID: status.OrganizationID,
	}}
	source := anthropicTokenSource{
		providerID: 1, accountID: status.AccountID, bindingID: status.BindingID,
		organizationID: status.OrganizationID, oauth: oauth,
	}

	_, err := source.Token(ctx)
	require.NoError(t, err)
	oauth.token.OrganizationID = "changed"
	_, err = source.Token(ctx)
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	_, err = source.Refresh(ctx, "")
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
}
