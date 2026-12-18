package tracing_test

import (
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

func TestTracingPayloadJSONShape(t *testing.T) {
	t.Parallel()

	falseValue := false
	empty := ""
	payload := tracing.TracingPayload{
		CreatedAt:        1779448953444,
		Error:            &tracing.ErrorPayload{},
		ModelMetadata:    &tracing.ModelMetadata{},
		PromptHash:       "abcdef",
		PromptVersion:    "v1.0",
		RawOutput:        &empty,
		Scenario:         "home_brief",
		SystemPrompt:     &empty,
		TracingID:        "00000000-0000-0000-0000-000000000001",
		ValidationFailed: &falseValue,
		Version:          tracing.PayloadVersion,
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}

	for _, key := range []string{
		"created_at",
		"error",
		"model_metadata",
		"prompt_hash",
		"prompt_version",
		"raw_output",
		"scenario",
		"system_prompt",
		"tracing_id",
		"validation_failed",
		"version",
	} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("encoded payload missing key %q: %s", key, encoded)
		}
	}
	for _, key := range []string{"input", "output", "schema"} {
		if _, ok := decoded[key]; ok {
			t.Fatalf("encoded payload unexpectedly included %q: %s", key, encoded)
		}
	}
	if decoded["validation_failed"] != false {
		t.Fatalf("validation_failed = %#v, want false", decoded["validation_failed"])
	}
	if decoded["system_prompt"] != "" || decoded["raw_output"] != "" {
		t.Fatalf("empty explicit strings were omitted: %s", encoded)
	}
	if errorObject, ok := decoded["error"].(map[string]any); !ok || len(errorObject) != 0 {
		t.Fatalf("error = %#v, want empty object", decoded["error"])
	}
	if metadataObject, ok := decoded["model_metadata"].(map[string]any); !ok || len(metadataObject) != 0 {
		t.Fatalf("model_metadata = %#v, want empty object", decoded["model_metadata"])
	}
}

func TestTracingPayloadOptionalFieldsOmitted(t *testing.T) {
	t.Parallel()

	payload := tracing.TracingPayload{
		PromptHash:    "abcdef",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		TracingID:     "00000000-0000-0000-0000-000000000001",
		Version:       tracing.PayloadVersion,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	for _, key := range []string{
		"error",
		"input",
		"model_metadata",
		"output",
		"raw_output",
		"schema",
		"system_prompt",
		"validation_failed",
	} {
		if _, ok := decoded[key]; ok {
			t.Fatalf("nil optional field %q was not omitted: %s", key, encoded)
		}
	}
	if _, ok := decoded["created_at"]; !ok {
		t.Fatal("created_at must not be omitted even when zero")
	}
}

func TestTracingPayloadErrorAndMetadataJSON(t *testing.T) {
	t.Parallel()

	code := "model_error"
	message := "upstream 500"
	model := "gpt-4o"
	provider := "openai"
	payload := tracing.TracingPayload{
		Error: &tracing.ErrorPayload{Code: &code, Message: &message},
		ModelMetadata: &tracing.ModelMetadata{
			Model:    &model,
			Provider: &provider,
		},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded struct {
		Error *tracing.ErrorPayload  `json:"error"`
		Model *tracing.ModelMetadata `json:"model_metadata"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if decoded.Error == nil || decoded.Error.Code == nil || *decoded.Error.Code != code {
		t.Fatalf("error code not preserved: %s", encoded)
	}
	if decoded.Error.Message == nil || *decoded.Error.Message != message {
		t.Fatalf("error message not preserved: %s", encoded)
	}
	if decoded.Model == nil || decoded.Model.Model == nil || *decoded.Model.Model != model {
		t.Fatalf("model not preserved: %s", encoded)
	}
	if decoded.Model.Provider == nil || *decoded.Model.Provider != provider {
		t.Fatalf("provider not preserved: %s", encoded)
	}
}

func TestTracingSummaryJSONShape(t *testing.T) {
	t.Parallel()

	latency := int32(420)
	model := "gpt-4o"
	validationFailed := true
	summary := tracing.TracingSummary{
		CreatedAt:        1779448953444,
		LatencyMs:        &latency,
		Model:            &model,
		PromptVersion:    "v1.0",
		Scenario:         "home_brief",
		Success:          true,
		TracingID:        "00000000-0000-0000-0000-000000000001",
		ValidationFailed: &validationFailed,
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	for _, key := range []string{
		"created_at",
		"latency_ms",
		"model",
		"prompt_version",
		"scenario",
		"success",
		"tracing_id",
		"validation_failed",
	} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("summary missing key %q: %s", key, encoded)
		}
	}
}

func TestFeedbackSignalValidity(t *testing.T) {
	t.Parallel()

	for _, signal := range []tracing.FeedbackSignal{
		tracing.FeedbackSignalPositive,
		tracing.FeedbackSignalNegative,
		tracing.FeedbackSignalNeutral,
	} {
		if !signal.IsValid() {
			t.Fatalf("signal %q should be valid", signal)
		}
	}
	if tracing.FeedbackSignal("meh").IsValid() {
		t.Fatal("unknown signal should be invalid")
	}
}
