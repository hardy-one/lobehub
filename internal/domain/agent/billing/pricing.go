package billing

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// PricingRates are USD per one million tokens.
type PricingRates struct {
	Input      float64
	Output     float64
	Cached     float64
	CacheWrite float64
	Known      bool
}

// ParsePricing extracts USD-per-million-token rates from the model pricing
// JSON. It supports both the legacy ChatModelPricing fields and the newer
// Pricing.units array (fixed text units).
func ParsePricing(raw any) PricingRates {
	values := mapFromAny(raw)
	if len(values) == 0 {
		return PricingRates{}
	}
	rates := PricingRates{}
	if units := toMapSlice(values["units"]); len(units) > 0 {
		for _, unit := range units {
			if strings.TrimSpace(stringValue(unit["strategy"])) != "" &&
				strings.TrimSpace(stringValue(unit["strategy"])) != "fixed" {
				continue
			}
			rate, ok := numberValue(unit["rate"])
			if !ok {
				continue
			}
			switch strings.TrimSpace(stringValue(unit["name"])) {
			case "textInput":
				rates.Input = rate
				rates.Known = true
			case "textOutput":
				rates.Output = rate
				rates.Known = true
			case "textInput_cacheRead":
				rates.Cached = rate
			case "textInput_cacheWrite":
				rates.CacheWrite = rate
			}
		}
	}
	if !rates.Known {
		if rate, ok := numberValue(values["input"]); ok {
			rates.Input = rate
			rates.Known = true
		}
		if rate, ok := numberValue(values["output"]); ok {
			rates.Output = rate
			if rates.Input == 0 {
				rates.Known = true
			}
		}
		if rate, ok := numberValue(values["cachedInput"]); ok {
			rates.Cached = rate
		}
		if rate, ok := numberValue(values["writeCacheInput"]); ok {
			rates.CacheWrite = rate
		}
	}
	return rates
}

// ComputeCostUSD returns the cost in USD for usage at the given per-million
// rates. ok is false when the pricing does not include text input/output.
func ComputeCostUSD(usage model.Usage, rates PricingRates) (float64, bool) {
	if !rates.Known || rates.Input < 0 || rates.Output < 0 || rates.Cached < 0 || rates.CacheWrite < 0 {
		return 0, false
	}
	prompt := float64(usage.PromptTokens)
	cached := float64(usage.CachedTokens)
	if cached > prompt {
		cached = prompt
	}
	uncached := prompt - cached
	if uncached < 0 {
		uncached = 0
	}
	output := float64(usage.CompletionTokens)
	cost := (uncached*rates.Input + cached*rates.Cached + output*rates.Output) / 1e6
	if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
		return 0, false
	}
	return cost, true
}

func mapFromAny(raw any) map[string]any {
	switch typed := raw.(type) {
	case map[string]any:
		return typed
	case nil:
		return nil
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var decoded map[string]any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			return nil
		}
		return decoded
	}
}

func toMapSlice(raw any) []map[string]any {
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if mapped := mapFromAny(item); mapped != nil {
				out = append(out, mapped)
			}
		}
		return out
	default:
		return nil
	}
}

func stringValue(raw any) string {
	text, _ := raw.(string)
	return text
}

func numberValue(raw any) (float64, bool) {
	switch typed := raw.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	}
	return 0, false
}
