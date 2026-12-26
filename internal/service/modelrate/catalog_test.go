package modelrate

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
)

func TestParseCatalog(t *testing.T) {
	data := []byte(`{
		"b":{"name":"B","models":{"same":{"cost":{"input":0,"output":0}}}},
		"a":{"name":"A","models":{
			"same":{"name":"Model","cost":{"input":0.125,"output":2.5,"cache_read":0.01,"tiers":[{"tier":{"type":"context","size":272000},"input":0.25,"output":3}],"context_over_200k":{"input":0.25,"output":3}}},
			"missing":{"cost":{"input":1}},
			"invalid":{"cost":{"input":"unknown","output":5}},
			"negative":{"cost":{"input":-1,"output":1}},
			"image":{"cost":{"input":1,"output":1},"modalities":{"output":["image"]}}
		}}
	}`)
	read := 0.01
	prices, err := parseCatalog(data)
	require.NoError(t, err)
	require.Equal(t, []CatalogPrice{
		{ProviderID: "a", Provider: "A", ModelID: "same", Name: "Model", CacheReadPrice: &read, Input: 0.125, Output: 2.5, Tiered: true, Tiers: []domain.RateTier{{AboveTokens: 272000, PromptPrice: 0.25, CompletionPrice: 3}}},
		{ProviderID: "b", Provider: "B", ModelID: "same"},
	}, prices)
	for _, raw := range []string{`{}`, `invalid`, `{"a":{"models":{"unpriced":{}}}}`} {
		_, err := parseCatalog([]byte(raw))
		require.Error(t, err)
	}
}

func TestValidateRate(t *testing.T) {
	rate := &domain.ModelRate{ModelPattern: " model-* ", PromptPrice: 0, CompletionPrice: 0.00000001}
	require.NoError(t, validateRate(rate))
	require.Equal(t, "model-*", rate.ModelPattern)
	for _, pattern := range []string{" ", "a*b", "a**"} {
		require.Error(t, validateRate(&domain.ModelRate{ModelPattern: pattern}))
	}
	for _, value := range []float64{-1, 1e12, 0.000000001} {
		require.Error(t, validateRate(&domain.ModelRate{ModelPattern: "model", PromptPrice: value}))
	}
}

type rateRepo struct{ repository.ModelRateRepository }

func (rateRepo) GetAllEnabled(context.Context) ([]domain.ModelRate, error) {
	return []domain.ModelRate{
		{ModelPattern: "*", PromptPrice: 1},
		{ModelPattern: "gpt-*", PromptPrice: 2},
		{ModelPattern: "gpt-example-*", PromptPrice: 3},
		{ModelPattern: "gpt-example-free", PromptPrice: 0},
	}, nil
}

func TestRatePriority(t *testing.T) {
	svc := NewService(rateRepo{}, logger.NewNopLogger())
	for model, price := range map[string]float64{"other": 1, "gpt-test": 2, "gpt-example-1": 3, "gpt-example-free": 0} {
		input, _, err := svc.GetRateForModel(t.Context(), model)
		require.NoError(t, err)
		require.Equal(t, price, input)
	}
}

func TestCatalogContextTiers(t *testing.T) {
	prices, err := parseCatalog([]byte(`{"provider":{"models":{
		"legacy":{"cost":{"input":1,"output":2,"context_over_200k":{"input":2,"output":5}}},
		"multi":{"cost":{"input":1,"output":2,"tiers":[
			{"tier":{"size":256000,"type":"context"},"input":4,"output":8},
			{"tier":{"size":32000,"type":"context"},"input":2,"output":4}
		]}},
		"incomplete":{"cost":{"input":1,"output":2,"tiers":[{"tier":{"type":"context","size":30},"output":2}]}}
	}}}`))
	require.NoError(t, err)
	require.Len(t, prices, 2)
	require.Equal(t, []domain.RateTier{{AboveTokens: 200000, PromptPrice: 2, CompletionPrice: 5}}, prices[0].Tiers)
	require.Equal(t, []domain.RateTier{{AboveTokens: 32000, PromptPrice: 2, CompletionPrice: 4}, {AboveTokens: 256000, PromptPrice: 4, CompletionPrice: 8}}, prices[1].Tiers)
}

func TestValidateTiers(t *testing.T) {
	for _, tiers := range [][]domain.RateTier{
		{{AboveTokens: 0}}, {{AboveTokens: -1}}, {{AboveTokens: 42}, {AboveTokens: 42}},
		{{AboveTokens: 42, PromptPrice: -1}}, {{AboveTokens: 42, CompletionPrice: 0.000000001}},
	} {
		require.Error(t, validateRate(&domain.ModelRate{ModelPattern: "model", Tiers: tiers}))
	}
	require.NoError(t, validateRate(&domain.ModelRate{ModelPattern: "model", Tiers: []domain.RateTier{{AboveTokens: 1}}}))
}

func TestClaudeWriteCatalog(t *testing.T) {
	prices, err := parseCatalog([]byte(`{"anthropic":{"models":{"example":{"cost":{"input":3,"output":15,"cache_write":3.75,"cache_write_1h":6,"tiers":[{"tier":{"type":"context","size":10000},"input":6,"output":20,"cache_write":0}]}}}}}`))
	require.NoError(t, err)
	require.Equal(t, 3.75, *prices[0].CacheWrite5mPrice)
	require.Equal(t, 6.0, *prices[0].CacheWrite1hPrice)
	require.Zero(t, *prices[0].Tiers[0].CacheWrite5mPrice)
	invalid := -1.0
	require.Error(t, validateRate(&domain.ModelRate{ModelPattern: "x", CacheWrite5mPrice: &invalid}))
	require.Error(t, validateRate(&domain.ModelRate{ModelPattern: "x", Tiers: []domain.RateTier{{AboveTokens: 1, CacheWrite1hPrice: &invalid}}}))
}
