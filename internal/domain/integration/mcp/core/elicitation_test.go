package core_test

import (
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

func validFormRequest() core.ElicitRequest {
	return core.ElicitRequest{
		Mode:    core.ElicitModeForm,
		Message: "Settings",
		RequestedSchema: &core.FormSchema{
			Type: "object",
			Properties: map[string]core.FormField{
				"name":  {Type: "string", MinLength: intPtr(2), MaxLength: intPtr(8), Default: json.RawMessage(`"demo"`)},
				"count": {Type: "integer", Minimum: floatPtr(1), Maximum: floatPtr(5)},
				"ratio": {Type: "number", Minimum: floatPtr(0), Maximum: floatPtr(1)},
				"flag":  {Type: "boolean"},
				"email": {Type: "string", Format: "email"},
				"day":   {Type: "string", Format: "date"},
				"when":  {Type: "string", Format: "date-time"},
				"link":  {Type: "string", Format: "uri"},
				"mode": {
					Type:  "string",
					OneOf: []core.FormOption{{Const: "a", Title: "Alpha"}, {Const: "b", Title: "Beta"}},
				},
				"tags": {
					Type:     "array",
					MinItems: intPtr(1),
					MaxItems: intPtr(2),
					Items:    &core.FormItems{Type: "string", Enum: []string{"red", "blue"}},
				},
			},
			Required: []string{"name", "count", "flag", "tags"},
		},
	}
}

func intPtr(value int) *int           { return &value }
func floatPtr(value float64) *float64 { return &value }

func TestParseElicitRequestOldAndNewShapes(t *testing.T) {
	t.Parallel()
	legacyURL := `{"mode":"url","message":"Open","url":"https://example.com/complete","elicitationId":"elicit-1"}`
	modernURL := `{"mode":"url","message":"Open","url":"https://example.com/complete"}`
	legacy, err := core.ParseElicitRequest(json.RawMessage(legacyURL), false)
	if err != nil {
		t.Fatalf("legacy URL: %v", err)
	}
	if legacy.ElicitationID != "elicit-1" {
		t.Fatalf("legacy id = %q", legacy.ElicitationID)
	}
	if _, err := core.ParseElicitRequest(json.RawMessage(modernURL), false); err == nil {
		t.Fatal("legacy URL shape must require elicitationId")
	}
	modern, err := core.ParseElicitRequest(json.RawMessage(modernURL), true)
	if err != nil {
		t.Fatalf("modern URL: %v", err)
	}
	if modern.ElicitationID != "" || modern.URL != "https://example.com/complete" {
		t.Fatalf("modern URL = %+v", modern)
	}
	if _, err := core.ParseElicitRequest(json.RawMessage(legacyURL), true); err != nil {
		t.Fatalf("modern parser should accept legacy elicitationId too: %v", err)
	}

	formRaw := `{"message":"Form","requestedSchema":{"type":"object","properties":{"label":{"type":"string","minLength":2}},"required":["label"]}}`
	form, err := core.ParseElicitRequest(json.RawMessage(formRaw), true)
	if err != nil {
		t.Fatalf("form omitted mode: %v", err)
	}
	if form.Mode != core.ElicitModeForm || form.RequestedSchema == nil {
		t.Fatalf("form = %+v", form)
	}

	invalid := []string{
		`{}`,
		`{"message":"x","mode":"form"}`,
		`{"message":"x","mode":"url"}`,
		`{"message":"x","mode":"url","url":"http://example.com"}`,
		`{"message":"x","mode":"url","url":"http://127.0.0.2:4000/ok"}`,
		`{"message":"x","mode":"url","url":"https://user:pass@example.com/x"}`,
		`{"message":"x","mode":"url","url":"javascript:alert(1)"}`,
		`{"message":"x","mode":"form","url":"https://example.com","requestedSchema":{"type":"object","properties":{}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"array","properties":{}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"passwd":{"type":"string"}}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"api_key":{"type":"string"}}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"label":{"type":"string","title":"client secret"}}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"n":{"type":"string","format":"binary"}}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"n":{"type":"integer","default":1.5}}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"opts":{"type":"array","items":{"type":"string"}}}}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{},"required":["missing"]}}`,
		`{"message":"x","mode":"form","requestedSchema":{"type":"object","properties":{"x":{"type":"null"}}}}`,
	}
	for _, raw := range invalid {
		if _, err := core.ParseElicitRequest(json.RawMessage(raw), true); err == nil {
			t.Fatalf("expected invalid elicitation request %s", raw)
		}
	}
}

func TestValidateElicitResultFormAndURL(t *testing.T) {
	t.Parallel()
	request := validFormRequest()
	validContent := map[string]any{
		"name":  "demo",
		"count": 2,
		"ratio": 0.5,
		"flag":  false,
		"email": "test@example.com",
		"day":   "2026-12-21",
		"when":  "2026-12-21T12:00:00Z",
		"link":  "https://example.com/path",
		"mode":  "a",
		"tags":  []string{"red"},
	}
	if err := core.ValidateElicitResult(request, core.ElicitResult{Action: core.ElicitActionAccept, Content: validContent}); err != nil {
		t.Fatalf("valid form response rejected: %v", err)
	}
	for action := range map[core.ElicitAction]struct{}{
		core.ElicitActionDecline: {},
		core.ElicitActionCancel:  {},
	} {
		if err := core.ValidateElicitResult(request, core.ElicitResult{Action: action}); err != nil {
			t.Fatalf("%s without content rejected: %v", action, err)
		}
		if err := core.ValidateElicitResult(request, core.ElicitResult{Action: action, Content: map[string]any{}}); err == nil {
			t.Fatalf("%s with content must be rejected", action)
		}
	}

	mutations := []func(map[string]any){
		func(m map[string]any) { delete(m, "name") },
		func(m map[string]any) { m["name"] = "a" },
		func(m map[string]any) { m["name"] = "123456789" },
		func(m map[string]any) { m["count"] = 0 },
		func(m map[string]any) { m["count"] = 6 },
		func(m map[string]any) { m["count"] = 1.5 },
		func(m map[string]any) { m["count"] = "2" },
		func(m map[string]any) { m["flag"] = "false" },
		func(m map[string]any) { m["email"] = "wrong" },
		func(m map[string]any) { m["day"] = "2026-99-99" },
		func(m map[string]any) { m["when"] = "tomorrow" },
		func(m map[string]any) { m["link"] = "not a uri" },
		func(m map[string]any) { m["ratio"] = -1 },
		func(m map[string]any) { m["mode"] = "c" },
		func(m map[string]any) { m["tags"] = []string{"green"} },
		func(m map[string]any) { m["tags"] = []string{"red", "blue", "red"} },
		func(m map[string]any) { m["extra"] = "not requested" },
	}
	for index, mutate := range mutations {
		content := make(map[string]any, len(validContent))
		for key, value := range validContent {
			content[key] = value
		}
		mutate(content)
		if err := core.ValidateElicitResult(request, core.ElicitResult{Action: core.ElicitActionAccept, Content: content}); err == nil {
			t.Fatalf("mutation %d was accepted: %#v", index, content)
		}
	}
	if err := core.ValidateElicitResult(request, core.ElicitResult{Action: "maybe"}); err == nil {
		t.Fatal("invalid action accepted")
	}

	urlRequest := core.ElicitRequest{Mode: core.ElicitModeURL, Message: "Open", URL: "https://example.com", ElicitationID: "e1"}
	if err := core.ValidateElicitResult(urlRequest, core.ElicitResult{Action: core.ElicitActionAccept}); err != nil {
		t.Fatalf("URL accept: %v", err)
	}
	if err := core.ValidateElicitResult(urlRequest, core.ElicitResult{Action: core.ElicitActionAccept, Content: map[string]any{}}); err == nil {
		t.Fatal("URL content must be rejected")
	}
}

func TestDecodeElicitResultPreservesAbsentVersusEmptyContent(t *testing.T) {
	t.Parallel()
	declined, err := core.DecodeElicitResult(json.RawMessage(`{"action":"decline"}`))
	if err != nil || declined.Content != nil {
		t.Fatalf("declined = %+v, %v", declined, err)
	}
	accept, err := core.DecodeElicitResult(json.RawMessage(`{"action":"accept","content":{}}`))
	if err != nil || accept.Content == nil {
		t.Fatalf("accept = %+v, %v", accept, err)
	}
	if _, err := core.DecodeElicitResult(json.RawMessage(`{"action":"accept","content":[]}`)); err == nil {
		t.Fatal("array content must be rejected")
	}
	if _, err := core.DecodeElicitResult(json.RawMessage(`{"action":"other"}`)); err == nil {
		t.Fatal("invalid action must be rejected")
	}
}

func TestParseFormSchemaLimitsAndSecrets(t *testing.T) {
	t.Parallel()
	properties := map[string]any{}
	for i := 0; i < 101; i++ {
		properties["field"+string(rune('a'+i%26))+string(rune('0'+i%10))+string(rune('a'+i/10))] = map[string]any{"type": "string"}
	}
	raw, err := json.Marshal(map[string]any{"type": "object", "properties": properties})
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	if _, err := core.ParseFormSchema(raw); err == nil {
		t.Fatal("more than 100 properties must be rejected")
	}
}
