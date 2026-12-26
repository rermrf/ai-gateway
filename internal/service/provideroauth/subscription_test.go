package provideroauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

func TestPrepareSubscriptionValidatesSessionBeforeExchange(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"access_token":"local-only","expires_in":7200}`)
	}))
	defer upstream.Close()
	svc, repo := newTestService(t, upstream.URL, nil)
	p := &domain.Provider{Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth}
	start, err := svc.StartSubscription(ctx, p.Type, 1)
	require.NoError(t, err)
	input := SubscriptionInput{CallbackURL: "http://localhost/callback?code=example", State: start.State}
	_, err = svc.PrepareSubscription(ctx, p, 1, input)
	require.ErrorIs(t, err, errs.ErrInvalidParameter)
	input.CallbackURL += "&state=" + start.State
	input.State = "wrong-dialog"
	_, err = svc.PrepareSubscription(ctx, p, 1, input)
	require.ErrorIs(t, err, errs.ErrInvalidParameter)
	require.Zero(t, calls.Load())
	input.State = start.State
	cred, err := svc.PrepareSubscription(ctx, p, 1, input)
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
	require.NotEmpty(t, cred.BindingID)
	require.NotEmpty(t, cred.Revision)
	require.NotEqual(t, "local-only", cred.AccessTokenEnc)
	require.Zero(t, cred.ProviderID)
	stored, err := repo.GetByProviderID(ctx, 0)
	require.NoError(t, err)
	require.Nil(t, stored)
	_, err = svc.PrepareSubscription(ctx, p, 1, input)
	require.ErrorIs(t, err, errs.ErrInvalidParameter)
	require.EqualValues(t, 1, calls.Load())
}

func TestPrepareSubscriptionMetadata(t *testing.T) {
	svc, _ := newTestService(t, "https://example.invalid", nil)
	idToken := makeTestJWT(t, map[string]any{
		"email":                       "account@example.org",
		"https://api.openai.com/auth": map[string]string{"chatgpt_account_id": "test-account", "chatgpt_plan_type": "plus"},
	})
	raw, err := json.Marshal(map[string]any{"tokens": map[string]string{"id_token": idToken, "access_token": "local-only"}})
	require.NoError(t, err)
	p := &domain.Provider{Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth}
	cred, err := svc.PrepareSubscription(t.Context(), p, 1, SubscriptionInput{AuthInput: string(raw)})
	require.NoError(t, err)
	require.Equal(t, "account@example.org", cred.Email)
	require.Equal(t, "test-account", cred.AccountID)
	require.Equal(t, "plus", cred.PlanType)
	p = &domain.Provider{Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth}
	cred, err = svc.PrepareSubscription(t.Context(), p, 1, SubscriptionInput{AuthInput: `{"claudeAiOauth":{"accessToken":"local-only","accountId":"account","organizationId":"organization","email":"c@example.org"}}`})
	require.NoError(t, err)
	require.Equal(t, "organization", cred.OrganizationID)
	require.Equal(t, "account", cred.AccountID)
	require.Equal(t, "c@example.org", cred.Email)
}
