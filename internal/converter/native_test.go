package converter

import (
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
)

func TestNativeRequestReusesOriginalBody(t *testing.T) {
	for _, tc := range []struct{ protocol, body string }{
		{domain.ProtocolOpenAI, `{ "model":"test", "messages":[], "stop":"end", "vendor":9007199254740993 }`},
		{domain.ProtocolOpenAI, `{ "model":"test", "stream":true,"messages":[], "stream_options":{"include_usage":true,"vendor":false} }`},
		{domain.ProtocolAnthropic, `{ "model":"test", "messages":[], "max_tokens":32, "vendor":{"x":"<text>"} }`},
		{domain.ProtocolResponses, `{ "model":"test", "store":false, "input":"<text>", "vendor":1.25e+30 }`},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			body := []byte(tc.body)
			var req *domain.ChatRequest
			var err error
			if tc.protocol == domain.ProtocolResponses {
				req, err = DecodeResponsesRequest(body)
			} else {
				req, err = DecodeMessageRequest(body, tc.protocol)
			}
			require.NoError(t, err)
			req.ChannelType = tc.protocol
			require.True(t, req.IsNative())
			require.NoError(t, PrepareMessageRequest(req, tc.protocol))
			require.Nil(t, req.Messages)
			var got []byte
			if tc.protocol == domain.ProtocolResponses {
				got, err = EncodeResponsesRequest(req)
			} else {
				got, err = NativeMessageBody(req)
			}
			require.NoError(t, err)
			require.Equal(t, body, got)
			require.Same(t, &body[0], &got[0])
		})
	}
}

func TestNativeValidation(t *testing.T) {
	for _, raw := range []string{
		`{}`, `null`, `{"model":"a","model":"b"}`, `{"model":"a","stream":"true"}`,
		`{"model":"a"}{"model":"b"}`, `{"model":"a","input":"ok","stream":false,"stream":true}`,
	} {
		_, err := DecodeMessageRequest([]byte(raw), domain.ProtocolOpenAI)
		require.Error(t, err, raw)
		_, err = DecodeResponsesRequest([]byte(raw))
		require.Error(t, err, raw)
	}
}
