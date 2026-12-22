package billing_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/billing"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

func TestParsePricingLegacyAndUnits(t *testing.T) {
	legacy := billing.ParsePricing(map[string]any{
		"input":       3.0,
		"output":      15.0,
		"cachedInput": 0.3,
	})
	if !legacy.Known || legacy.Input != 3 || legacy.Output != 15 || legacy.Cached != 0.3 {
		t.Fatalf("legacy pricing = %+v", legacy)
	}
	units := billing.ParsePricing(map[string]any{
		"units": []any{
			map[string]any{"name": "textInput", "strategy": "fixed", "unit": "millionTokens", "rate": 2.5},
			map[string]any{"name": "textOutput", "strategy": "fixed", "unit": "millionTokens", "rate": 10.0},
			map[string]any{"name": "textInput_cacheRead", "strategy": "fixed", "unit": "millionTokens", "rate": 0.25},
		},
	})
	if !units.Known || units.Input != 2.5 || units.Output != 10 || units.Cached != 0.25 {
		t.Fatalf("units pricing = %+v", units)
	}
	cost, ok := billing.ComputeCostUSD(model.Usage{
		PromptTokens:     1_000_000,
		CachedTokens:     250_000,
		CompletionTokens: 100_000,
	}, units)
	if !ok {
		t.Fatalf("ComputeCostUSD ok = false")
	}
	// 0.75M * 2.5 + 0.25M * 0.25 + 0.1M * 10 = 1.875 + 0.0625 + 1.0 = 2.9375
	if diff := cost - 2.9375; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("cost = %v, want 2.9375", cost)
	}
	if _, ok := billing.ComputeCostUSD(model.Usage{PromptTokens: 10}, billing.PricingRates{}); ok {
		t.Fatalf("empty pricing must not compute a cost")
	}
}
