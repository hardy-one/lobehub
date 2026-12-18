package tracing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
)

const (
	promptHashLength      = 6
	promptSchemaSeparator = "\n---\n"
)

// ComputePromptHash mirrors packages/llm-generation-tracing/src/promptHash.ts:
// the first 6 hex characters of
// sha256(systemPrompt + "\n---\n" + JSON.stringify(schema)).
//
// A nil schema maps the baseline `schema === undefined` branch to an empty
// serialization; a typed nil (or json.RawMessage("null")) serializes as JSON
// null, matching the baseline `schema === null` behavior.
//
// Go and JavaScript JSON serializers are not byte-identical: encoding/json
// sorts map keys lexicographically, preserves struct field order, and escapes
// `<`, `>`, `&` (and U+2028/U+2029) by default. JavaScript's JSON.stringify
// preserves object insertion order and emits those characters literally.
// Hashes therefore match only when the schema serialization is identical.
func ComputePromptHash(systemPrompt string, schema any) (string, error) {
	schemaPart := ""
	if schema != nil {
		encoded, err := json.Marshal(schema)
		if err != nil {
			return "", fmt.Errorf("tracing: marshal schema: %w", err)
		}
		schemaPart = string(encoded)
	}

	hasher := sha256.New()
	_, _ = hasher.Write([]byte(systemPrompt))
	_, _ = hasher.Write([]byte(promptSchemaSeparator))
	_, _ = hasher.Write([]byte(schemaPart))

	return hex.EncodeToString(hasher.Sum(nil))[:promptHashLength], nil
}

// ComputeInputHash mirrors packages/llm-generation-tracing/src/promptHash.ts:
// a full sha256 hex digest of a string input as-is, or of JSON.stringify(input)
// for non-string inputs.
//
// Go's encoding/json sorts map keys and escapes HTML-sensitive characters by
// default, so non-string digests are not claimed to be byte-equivalent to
// JavaScript's JSON.stringify (see ComputePromptHash). A nil input serializes
// as JSON null; the service only calls this helper for truthy inputs, matching
// the baseline guard `params.payload?.input ? computeInputHash(...) : null`.
func ComputeInputHash(input any) (string, error) {
	var data []byte
	if text, ok := input.(string); ok {
		data = []byte(text)
	} else {
		encoded, err := json.Marshal(input)
		if err != nil {
			return "", fmt.Errorf("tracing: marshal input: %w", err)
		}
		data = encoded
	}

	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// ResolveInputHint implements the baseline resolveInputHint: an explicit
// override wins (including an empty string), otherwise the first user message
// in input is used; the result is truncated to InputHintMaxLength characters.
//
// Truncation counts Unicode code points in Go. The baseline JavaScript uses
// String.prototype.slice(0, 200), which counts UTF-16 code units and can split
// a surrogate pair; Go always yields valid UTF-8.
func ResolveInputHint(override *string, input any) *string {
	raw := override
	if raw == nil {
		raw = ExtractInputHint(input)
	}
	if raw == nil {
		return nil
	}
	truncated := truncateRunes(*raw, InputHintMaxLength)
	return &truncated
}

// ExtractInputHint mirrors the baseline autoExtractHint:
//
//   - null/nil input -> nil
//   - a string input -> the string itself
//   - an array -> the content of the first element whose role is exactly
//     "user", provided its content is a string; if that first user element has
//     non-string or missing content, extraction stops and returns nil
//   - any other shape -> nil
//
// Map and struct message representations are both supported so JSON-decoded
// payloads and typed Go messages behave the same.
func ExtractInputHint(input any) *string {
	if input == nil {
		return nil
	}

	value, ok := unwrapValue(reflect.ValueOf(input))
	if !ok {
		return nil
	}
	if value.Kind() == reflect.String {
		text := value.String()
		return &text
	}
	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return nil
	}

	for i := 0; i < value.Len(); i++ {
		item, itemOK := unwrapValue(value.Index(i))
		if !itemOK {
			continue
		}
		if item.Kind() != reflect.Map && item.Kind() != reflect.Struct {
			continue
		}
		role, hasRole := readField(item, "role")
		if !hasRole {
			continue
		}
		roleText, roleIsString := asString(role)
		if !roleIsString || roleText != "user" {
			continue
		}

		content, hasContent := readField(item, "content")
		if !hasContent {
			return nil
		}
		contentText, contentIsString := asString(content)
		if !contentIsString {
			return nil
		}
		return &contentText
	}
	return nil
}

// isTruthy mirrors JavaScript truthiness for values that can reach Record's
// payload.input: null, false, 0, NaN, and "" are falsy; non-empty strings,
// arrays/objects (including empty ones), and all other values are truthy.
func isTruthy(value any) bool {
	if value == nil {
		return false
	}
	if raw, ok := value.(json.RawMessage); ok {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			return false
		}
		var decoded any
		if err := json.Unmarshal(trimmed, &decoded); err != nil {
			return true
		}
		return isTruthy(decoded)
	}
	if number, ok := value.(json.Number); ok {
		if number == "" {
			return false
		}
		parsed, err := number.Float64()
		if err != nil {
			return true
		}
		return parsed != 0 && !math.IsNaN(parsed)
	}

	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Bool:
		return rv.Bool()
	case reflect.String:
		return rv.Len() > 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() != 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return rv.Uint() != 0
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		return f != 0 && !math.IsNaN(f)
	case reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return !rv.IsNil()
	default:
		return true
	}
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func unwrapValue(value reflect.Value) (reflect.Value, bool) {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return reflect.Value{}, false
		}
		value = value.Elem()
	}
	return value, value.IsValid()
}

func asString(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	rv, ok := unwrapValue(reflect.ValueOf(value))
	if !ok || rv.Kind() != reflect.String {
		return "", false
	}
	return rv.String(), true
}

func readField(value reflect.Value, name string) (any, bool) {
	switch value.Kind() {
	case reflect.Map:
		keyType := value.Type().Key()
		if keyType.Kind() != reflect.String {
			return nil, false
		}
		key := reflect.ValueOf(name)
		if key.Type() != keyType {
			key = key.Convert(keyType)
		}
		found := value.MapIndex(key)
		if !found.IsValid() {
			return nil, false
		}
		return found.Interface(), true
	case reflect.Struct:
		valueType := value.Type()
		for i := 0; i < valueType.NumField(); i++ {
			field := valueType.Field(i)
			if !field.IsExported() {
				continue
			}
			tag := field.Tag.Get("json")
			if tag == "-" {
				continue
			}
			tagName, _, _ := strings.Cut(tag, ",")
			if tagName == name || strings.EqualFold(field.Name, name) {
				return value.Field(i).Interface(), true
			}
		}
	}
	return nil, false
}
