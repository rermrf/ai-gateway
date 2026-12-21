package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

func TestFetchModels(t *testing.T) {
	svc := NewService(nil, nil, logger.NewNopLogger())
	for _, protocol := range []string{"openai", "anthropic"} {
		t.Run(protocol, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "/v1/models", r.URL.Path)
				if protocol == "openai" {
					assert.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
					fmt.Fprint(w, `{"data":[{"id":"z"},{"id":" a "},{"id":"z"},{"id":""}]}`)
					return
				}
				assert.Equal(t, "test-key", r.Header.Get("x-api-key"))
				assert.Equal(t, "2023-06-01", r.Header.Get("anthropic-version"))
				if r.URL.Query().Get("after_id") == "z+1" {
					fmt.Fprint(w, `{"data":[{"id":"a"}],"has_more":false}`)
					return
				}
				fmt.Fprint(w, `{"data":[{"id":"z"}],"has_more":true,"last_id":"z+1"}`)
			}))
			defer upstream.Close()
			models, err := svc.FetchModels(t.Context(), protocol, upstream.URL+"/v1/", "test-key", domain.HeaderPolicy{}, "", "")
			require.NoError(t, err)
			require.Equal(t, []string{"a", "z"}, models)
		})
	}
}

func TestFetchModelsErrors(t *testing.T) {
	svc := NewService(nil, nil, logger.NewNopLogger())
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/denied/models":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, "private upstream response")
		case "/redirect/models":
			http.Redirect(w, r, "/other", http.StatusFound)
		case "/invalid/models":
			fmt.Fprint(w, `{"error":"private upstream response"}`)
		case "/loop/models":
			fmt.Fprint(w, `{"data":[{"id":"x"}],"has_more":true,"last_id":"x"}`)
		default:
			t.Error("unexpected upstream request")
		}
	}))
	defer upstream.Close()
	for _, path := range []string{"denied", "redirect", "invalid", "loop"} {
		models, err := svc.FetchModels(t.Context(), "openai", upstream.URL+"/"+path, "test-key", domain.HeaderPolicy{}, "", "")
		require.ErrorIs(t, err, errs.ErrProviderError)
		require.NotContains(t, err.Error(), "private upstream response")
		require.Empty(t, models)
	}
	_, err := svc.FetchModels(t.Context(), "openai", "file:///models", "test-key", domain.HeaderPolicy{}, "", "")
	require.ErrorIs(t, err, errs.ErrInvalidParameter)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = svc.FetchModels(ctx, "openai", upstream.URL, "test-key", domain.HeaderPolicy{}, "", "")
	require.ErrorIs(t, err, errs.ErrProviderTimeout)
}
