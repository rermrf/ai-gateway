package converter

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeSessionID(t *testing.T) {
	for raw, want := range map[string]string{
		`{"user_id":"{\"session_id\":\"modern\"}"}`:              "modern",
		`{"user_id":"user_example_account_test_session_legacy"}`: "legacy",
		`{"user_id":"ordinary-user"}`:                            "",
		`{"user_id":"{\"session_id\":\"two words\"}"}`:           "",
		`{"user_id":"user_example_account_test"}`:                "",
		`{"user_id":42}`: "",
	} {
		require.Equal(t, want, ClaudeSessionID(json.RawMessage(raw)))
	}
}
