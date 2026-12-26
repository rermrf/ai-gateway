package provider

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
)

func TestSubscriptionName(t *testing.T) {
	digest := func(s string) string { v := sha256.Sum256([]byte(s)); return fmt.Sprintf("%x", v[:4]) }
	cred := domain.ProviderOAuthCredential{ProviderType: domain.ProtocolOpenAI, AccountID: "account", Email: " Alice@Example.com ", PlanType: " Team / Pro "}
	require.Equal(t, "codex-"+digest("account")+"-Alice@Example.com-team-pro", subscriptionName(&cred))
	cred.ProviderType = domain.ProtocolAnthropic
	cred.OrganizationID = "org"
	require.Equal(t, "claude-"+digest("org")+"-Alice@Example.com", subscriptionName(&cred))
	cred.OrganizationID = ""
	require.Equal(t, "claude-"+digest("account")+"-Alice@Example.com", subscriptionName(&cred))
	cred.Email, cred.AccountID, cred.BindingID = "", "", "binding"
	require.Equal(t, "claude-"+digest("binding"), subscriptionName(&cred))
	cred.ProviderType, cred.Email, cred.PlanType = domain.ProtocolOpenAI, "alice@"+strings.Repeat("a", 26)+".com", strings.Repeat("x", 20)
	require.LessOrEqual(t, len(subscriptionName(&cred)), 64)
	require.Contains(t, subscriptionName(&cred), "alice@")
	require.True(t, strings.HasSuffix(subscriptionName(&cred), "-"+cred.PlanType))

	cred.Email, cred.PlanType = "alice+work@example.com", "Plus"
	require.Equal(t, "codex-"+digest(cred.Email)+"-alice+work@example.com-plus", subscriptionName(&cred))
	cred.Email = strings.Repeat("名", 60) + "@example.com"
	name := subscriptionName(&cred)
	require.Equal(t, 64, utf8.RuneCountInString(name))
	duplicate := fitSubscriptionName(name, "-2")
	require.True(t, utf8.ValidString(duplicate))
	require.Equal(t, 64, utf8.RuneCountInString(duplicate))
	require.True(t, strings.HasSuffix(duplicate, "-2"))
	cred.Email = "invalid address"
	require.NotContains(t, subscriptionName(&cred), cred.Email)
}
