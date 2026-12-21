package core

import (
	"strings"
	"testing"
)

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }
func int32Ptr(value int32) *int32 { return &value }

func TestNormalizeModelType(t *testing.T) {
	cases := map[string]string{
		"stt":     "asr",
		"asr":     "asr",
		"chat":    "chat",
		"":        "",
		"unknown": "unknown",
	}
	for input, want := range cases {
		if got := NormalizeModelType(input); got != want {
			t.Fatalf("NormalizeModelType(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsValidModelTypeAndSource(t *testing.T) {
	for _, valid := range []string{"chat", "embedding", "tts", "asr", "stt", "image", "video", "text2music", "realtime", "decision"} {
		if !IsValidModelType(valid) {
			t.Fatalf("expected %q to be a valid model type", valid)
		}
	}
	for _, invalid := range []string{"", "audio", "CHAT"} {
		if IsValidModelType(invalid) {
			t.Fatalf("expected %q to be invalid", invalid)
		}
	}
	for _, valid := range []string{ModelSourceBuiltin, ModelSourceCustom, ModelSourceRemote} {
		if !IsValidModelSource(valid) {
			t.Fatalf("expected %q to be a valid model source", valid)
		}
	}
	if IsValidModelSource("sync") {
		t.Fatal("expected unknown source to be invalid")
	}
}

func TestNormalizeReleasedAt(t *testing.T) {
	cases := map[string]string{
		"2025-01-01T00:00:00.000Z": "2025-01-01",
		"2025-01-01":               "2025-01-01",
		"":                         "",
	}
	for input, want := range cases {
		if got := NormalizeReleasedAt(input); got != want {
			t.Fatalf("NormalizeReleasedAt(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestOfficialProviderRule(t *testing.T) {
	if IsOfficialProvider("lobehub") {
		t.Fatal("open-source build has business features disabled; lobehub is not official")
	}
	if IsOfficialProvider("openai") {
		t.Fatal("openai must not be official")
	}
	if ProviderSourceFor("openai", true) != ProviderSourceBuiltin {
		t.Fatal("builtin manifest should produce builtin source")
	}
	if ProviderSourceFor("custom-x", false) != ProviderSourceCustom {
		t.Fatal("unknown provider should produce custom source")
	}
}

func TestIsPreferenceOnlyModel(t *testing.T) {
	if !IsPreferenceOnlyModel(PreferenceOnlyFields{}) {
		t.Fatal("empty identity fields should be preference-only")
	}
	if IsPreferenceOnlyModel(PreferenceOnlyFields{Source: strPtr(ModelSourceRemote)}) {
		t.Fatal("a source makes the row a real model")
	}
	if IsPreferenceOnlyModel(PreferenceOnlyFields{Enabled: boolPtr(true)}) {
		t.Fatal("enabled makes the row a real model")
	}
	if IsPreferenceOnlyModel(PreferenceOnlyFields{DisplayName: strPtr("GPT")}) {
		t.Fatal("display name makes the row a real model")
	}
	if IsPreferenceOnlyModel(PreferenceOnlyFields{ContextWindowTokens: int32Ptr(128000)}) {
		t.Fatal("context window makes the row a real model")
	}
	if IsPreferenceOnlyModel(PreferenceOnlyFields{ReleasedAt: strPtr("2025-01-01")}) {
		t.Fatal("released at makes the row a real model")
	}
}

func TestValidateIDs(t *testing.T) {
	if err := ValidateProviderID("openai"); err != nil {
		t.Fatalf("valid provider id rejected: %v", err)
	}
	if err := ValidateProviderID("  "); err == nil {
		t.Fatal("blank provider id must be rejected")
	}
	if err := ValidateProviderID(strings.Repeat("a", MaxProviderIDLength+1)); err == nil {
		t.Fatal("over-long provider id must be rejected")
	}
	if err := ValidateModelID("gpt-5"); err != nil {
		t.Fatalf("valid model id rejected: %v", err)
	}
	if err := ValidateModelID(""); err == nil {
		t.Fatal("empty model id must be rejected")
	}
	if err := ValidateModelID(strings.Repeat("a", MaxModelIDLength+1)); err == nil {
		t.Fatal("over-long model id must be rejected")
	}
}

func TestOmitNullKeyVaultValues(t *testing.T) {
	got := OmitNullKeyVaultValues(map[string]any{
		"apiKey":  "sk-1",
		"baseURL": nil,
		"headers": map[string]any{"X-Test": "1"},
	})
	if len(got) != 2 {
		t.Fatalf("got %d keys, want 2: %v", len(got), got)
	}
	if _, exists := got["baseURL"]; exists {
		t.Fatal("null key should be dropped")
	}
	if got["apiKey"] != "sk-1" {
		t.Fatalf("apiKey = %v, want sk-1", got["apiKey"])
	}
	if OmitNullKeyVaultValues(nil) != nil {
		t.Fatal("nil key vaults should stay nil")
	}
}

func TestValidateKeyVaults(t *testing.T) {
	if err := ValidateKeyVaults(map[string]any{
		"apiKey":  "sk-1",
		"baseURL": "https://api.example.com/v1",
		"headers": map[string]any{"X-Test": "1"},
	}); err != nil {
		t.Fatalf("valid key vaults rejected: %v", err)
	}
	if err := ValidateKeyVaults(map[string]any{"baseURL": "ftp://example.com"}); err == nil {
		t.Fatal("non-http baseURL must be rejected")
	}
	if err := ValidateKeyVaults(map[string]any{"baseURL": "https://"}); err == nil {
		t.Fatal("hostless baseURL must be rejected")
	}
	if err := ValidateKeyVaults(map[string]any{"headers": map[string]any{"X-Test": 1}}); err == nil {
		t.Fatal("non-string header value must be rejected")
	}
	if err := ValidateKeyVaults(map[string]any{"count": 1}); err == nil {
		t.Fatal("non-string scalar must be rejected")
	}
}

func TestGetAutoGeneratedModelSourceID(t *testing.T) {
	if base, ok := GetAutoGeneratedModelSourceID("gemini-3-pro-image-preview:image"); !ok || base != "gemini-3-pro-image-preview" {
		t.Fatalf("image source = (%q, %v)", base, ok)
	}
	if base, ok := GetAutoGeneratedModelSourceID("gpt-6-luna:decision"); !ok || base != "gpt-6-luna" {
		t.Fatalf("decision source = (%q, %v)", base, ok)
	}
	if _, ok := GetAutoGeneratedModelSourceID("gpt-6-luna:image"); ok {
		t.Fatal("non-whitelisted image source must not resolve")
	}
	if _, ok := GetAutoGeneratedModelSourceID("other:decision"); ok {
		t.Fatal("non-whitelisted decision source must not resolve")
	}
}
