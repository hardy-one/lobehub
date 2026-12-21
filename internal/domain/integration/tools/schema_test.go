package tools

import (
	"encoding/json"
	"testing"
)

func TestDecodeObject(t *testing.T) {
	obj, err := DecodeObject(json.RawMessage(`{"a":1,"nested":{"b":[true,null]}}`))
	if err != nil {
		t.Fatalf("DecodeObject: %v", err)
	}
	if _, ok := obj["a"].(json.Number); !ok {
		t.Fatalf("number not decoded as json.Number: %T", obj["a"])
	}
	empty, err := DecodeObject(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty DecodeObject = %#v, %v", empty, err)
	}
	for _, raw := range []string{`{`, `[1,2]`, `"text"`, `null`, `{"a":1} trailing`} {
		if _, err := DecodeObject(json.RawMessage(raw)); err == nil {
			t.Fatalf("DecodeObject(%s) succeeded", raw)
		}
	}
}

func TestValidateSchemaKeywords(t *testing.T) {
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"name": map[string]any{"type": "string", "minLength": 2, "maxLength": 5},
			"age":  map[string]any{"type": "integer", "minimum": 1, "maximum": 10},
			"mode": map[string]any{"type": "string", "enum": []string{"a", "b"}},
			"tags": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": 3,
				"items":    map[string]any{"type": "string"},
			},
			"maybe": map[string]any{"type": []string{"string", "null"}},
			"choice": map[string]any{
				"oneOf": []any{
					map[string]any{"type": "string"},
					map[string]any{"type": "number"},
				},
			},
			"any": map[string]any{
				"anyOf": []any{
					map[string]any{"type": "boolean"},
					map[string]any{"type": "string"},
				},
			},
			"fixed": map[string]any{"const": "activity"},
			"nested": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"id": map[string]any{"type": "string"},
				},
				"required": []string{"id"},
			},
		},
		"required": []string{"name"},
	}
	valid := map[string]any{
		"name":   "alice",
		"age":    json.Number("3"),
		"mode":   "a",
		"tags":   []any{"x"},
		"maybe":  nil,
		"choice": json.Number("1"),
		"any":    true,
		"fixed":  "activity",
		"nested": map[string]any{"id": "1"},
	}
	if err := ValidateSchema(schema, valid, ""); err != nil {
		t.Fatalf("valid rejected: %v", err)
	}
	// Integer 3.0 is accepted as an integer.
	valid["age"] = json.Number("3.0")
	if err := ValidateSchema(schema, valid, ""); err != nil {
		t.Fatalf("integer 3.0 rejected: %v", err)
	}

	invalidCases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing required", func(v map[string]any) { delete(v, "name") }},
		{"unknown property", func(v map[string]any) { v["extra"] = 1 }},
		{"wrong type", func(v map[string]any) { v["name"] = 3 }},
		{"too short", func(v map[string]any) { v["name"] = "a" }},
		{"too long", func(v map[string]any) { v["name"] = "abcdef" }},
		{"below minimum", func(v map[string]any) { v["age"] = json.Number("0") }},
		{"above maximum", func(v map[string]any) { v["age"] = json.Number("11") }},
		{"non-integer", func(v map[string]any) { v["age"] = json.Number("1.5") }},
		{"enum", func(v map[string]any) { v["mode"] = "c" }},
		{"empty array", func(v map[string]any) { v["tags"] = []any{} }},
		{"too many items", func(v map[string]any) { v["tags"] = []any{"a", "b", "c", "d"} }},
		{"wrong item type", func(v map[string]any) { v["tags"] = []any{1} }},
		{"nullable wrong type", func(v map[string]any) { v["maybe"] = 1 }},
		{"oneOf zero", func(v map[string]any) { v["choice"] = true }},
		{"oneOf two", func(v map[string]any) {
			// A schema accepting both number and integer as separate schemas
			// is not used here; ensure a boolean fails.
			v["choice"] = false
		}},
		{"anyOf none", func(v map[string]any) { v["any"] = json.Number("1") }},
		{"const mismatch", func(v map[string]any) { v["fixed"] = "other" }},
		{"nested missing", func(v map[string]any) { v["nested"] = map[string]any{} }},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			copyObj := map[string]any{}
			for k, v := range valid {
				copyObj[k] = v
			}
			tc.mutate(copyObj)
			if err := ValidateSchema(schema, copyObj, ""); err == nil {
				t.Fatalf("invalid value accepted: %#v", copyObj)
			}
		})
	}

	// Numeric enum values must compare numerically across int and json.Number.
	numericEnum := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"priority": map[string]any{"type": "number", "enum": []int{0, 1, 2}},
		},
	}
	if err := ValidateSchema(numericEnum, map[string]any{"priority": json.Number("2")}, ""); err != nil {
		t.Fatalf("numeric enum rejected json.Number: %v", err)
	}
	if err := ValidateSchema(numericEnum, map[string]any{"priority": json.Number("5")}, ""); err == nil {
		t.Fatal("numeric enum accepted invalid value")
	}
}

func TestErrorCategory(t *testing.T) {
	if ErrorCategory(nil) != nil {
		t.Fatal("nil category not nil")
	}
	cases := []struct {
		err  error
		code string
		msg  string
	}{
		{ErrPermissionDenied, ErrorCodePermissionDenied, "permission denied"},
		{ErrNotFound, ErrorCodeNotFound, "resource not found"},
		{ErrConflict, ErrorCodeConflict, "resource conflict"},
		{ErrInvalidInput, ErrorCodeInvalidArguments, "invalid input"},
		{ErrFailedPrecondition, ErrorCodeFailedPrecondition, "operation is not available in the current state"},
		{ErrUnavailable, ErrorCodeUnavailable, "tool dependency unavailable"},
	}
	for _, tc := range cases {
		classified := ErrorCategory(tc.err)
		if classified.Code != tc.code || classified.Message != tc.msg {
			t.Fatalf("ErrorCategory(%v) = %#v", tc.err, classified)
		}
	}
	classified := ErrorCategory(errString("raw sql failure"))
	if classified.Code != ErrorCodeInternal || classified.Message != "tool execution failed" {
		t.Fatalf("unknown error classified as %#v", classified)
	}
	if classified.Unwrap() == nil {
		t.Fatal("cause lost")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
