package protocol_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

func TestUsageCacheCreationTokensJSONBackwardCompatible(t *testing.T) {
	var legacy protocol.Usage
	if err := json.Unmarshal(
		[]byte(`{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14,"cached_tokens":3}`),
		&legacy,
	); err != nil {
		t.Fatalf("decode legacy usage: %v", err)
	}
	wantLegacy := protocol.Usage{
		PromptTokens:     10,
		CompletionTokens: 4,
		TotalTokens:      14,
		CachedTokens:     3,
	}
	if !reflect.DeepEqual(legacy, wantLegacy) {
		t.Fatalf("legacy usage: got %#v, want %#v", legacy, wantLegacy)
	}

	encoded, err := json.Marshal(wantLegacy)
	if err != nil {
		t.Fatalf("encode legacy usage: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatalf("decode encoded usage: %v", err)
	}
	if _, ok := raw["cache_creation_tokens"]; ok {
		t.Fatalf("zero cache creation tokens must stay omitted: %s", encoded)
	}

	full := protocol.Usage{
		PromptTokens:        35,
		CompletionTokens:    42,
		TotalTokens:         77,
		CachedTokens:        20,
		CacheCreationTokens: 5,
		ReasoningTokens:     7,
	}
	roundTrip, err := json.Marshal(full)
	if err != nil {
		t.Fatalf("encode full usage: %v", err)
	}
	var decoded protocol.Usage
	if err := json.Unmarshal(roundTrip, &decoded); err != nil {
		t.Fatalf("decode full usage: %v", err)
	}
	if !reflect.DeepEqual(decoded, full) {
		t.Fatalf("round-trip usage: got %#v, want %#v", decoded, full)
	}
}
