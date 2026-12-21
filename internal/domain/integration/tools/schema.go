package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// SchemaError is a caller-safe JSON Schema validation failure. Path names the
// offending argument and Message is a fixed English fragment.
type SchemaError struct {
	Path    string
	Message string
}

// Error implements error.
func (e *SchemaError) Error() string {
	if e == nil {
		return ""
	}
	if e.Path == "" {
		return e.Message
	}
	return e.Path + " " + e.Message
}

// DecodeObject decodes a JSON object into a map using json.Number so integer
// and number constraints can be checked without float loss. Empty input is
// treated as an empty object.
func DecodeObject(raw json.RawMessage) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, &SchemaError{Message: "must be a JSON object"}
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, &SchemaError{Message: "must be a JSON object"}
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, &SchemaError{Message: "must be a JSON object"}
	}
	return obj, nil
}

// ValidateSchema validates value against the JSON Schema subset used by the
// builtin tool manifests: type, properties, required, additionalProperties,
// items, enum, const, minimum/maximum, minLength/maxLength, minItems/maxItems,
// oneOf and anyOf.
func ValidateSchema(schema map[string]any, value any, path string) error {
	if schema == nil {
		return nil
	}
	if rawType, ok := schema["type"]; ok {
		if !matchesType(rawType, value) {
			return schemaErr(path, "has an invalid type")
		}
	}
	if enum, ok := schema["enum"]; ok {
		values, ok := enum.([]any)
		if !ok {
			values = toAnySlice(enum)
		}
		matched := false
		for _, candidate := range values {
			if valuesEqual(candidate, value) {
				matched = true
				break
			}
		}
		if !matched {
			return schemaErr(path, "is not an allowed value")
		}
	}
	if expected, ok := schema["const"]; ok && !valuesEqual(expected, value) {
		return schemaErr(path, "does not match the required value")
	}
	if number, ok := asFloat(value); ok {
		if minimum, ok := asFloat(schema["minimum"]); ok && number < minimum {
			return schemaErr(path, "is below the minimum")
		}
		if maximum, ok := asFloat(schema["maximum"]); ok && number > maximum {
			return schemaErr(path, "is above the maximum")
		}
	}
	if str, ok := value.(string); ok {
		length := len([]rune(str))
		if minimum, ok := asInt(schema["minLength"]); ok && length < minimum {
			return schemaErr(path, "is too short")
		}
		if maximum, ok := asInt(schema["maxLength"]); ok && length > maximum {
			return schemaErr(path, "is too long")
		}
	}
	if list, ok := value.([]any); ok {
		if minimum, ok := asInt(schema["minItems"]); ok && len(list) < minimum {
			return schemaErr(path, "has too few items")
		}
		if maximum, ok := asInt(schema["maxItems"]); ok && len(list) > maximum {
			return schemaErr(path, "has too many items")
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for index, item := range list {
				if err := ValidateSchema(itemSchema, item, fmt.Sprintf("%s[%d]", path, index)); err != nil {
					return err
				}
			}
		}
	}
	if obj, ok := value.(map[string]any); ok {
		if err := validateObjectSchema(schema, obj, path); err != nil {
			return err
		}
	}
	if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) > 0 {
		matches := 0
		for _, candidate := range oneOf {
			if sub, ok := candidate.(map[string]any); ok {
				if ValidateSchema(sub, value, path) == nil {
					matches++
				}
			}
		}
		if matches != 1 {
			return schemaErr(path, "must match exactly one allowed shape")
		}
	}
	if anyOf, ok := schema["anyOf"].([]any); ok && len(anyOf) > 0 {
		matched := false
		for _, candidate := range anyOf {
			if sub, ok := candidate.(map[string]any); ok {
				if ValidateSchema(sub, value, path) == nil {
					matched = true
					break
				}
			}
		}
		if !matched {
			return schemaErr(path, "must match an allowed shape")
		}
	}
	return nil
}

func validateObjectSchema(schema, obj map[string]any, path string) error {
	if required, ok := schema["required"]; ok {
		for _, field := range toStringSlice(required) {
			if _, exists := obj[field]; !exists {
				return schemaErr(joinPath(path, field), "is required")
			}
		}
	}
	properties, _ := schema["properties"].(map[string]any)
	if additional, ok := schema["additionalProperties"].(bool); ok && !additional {
		for key := range obj {
			if _, declared := properties[key]; !declared {
				return schemaErr(joinPath(path, key), "is not allowed")
			}
		}
	} else if additionalSchema, ok := schema["additionalProperties"].(map[string]any); ok {
		for key, value := range obj {
			if _, declared := properties[key]; declared {
				continue
			}
			if err := ValidateSchema(additionalSchema, value, joinPath(path, key)); err != nil {
				return err
			}
		}
	}
	for key, rawProp := range properties {
		value, exists := obj[key]
		if !exists {
			continue
		}
		propSchema, ok := rawProp.(map[string]any)
		if !ok {
			continue
		}
		if err := ValidateSchema(propSchema, value, joinPath(path, key)); err != nil {
			return err
		}
	}
	return nil
}

func schemaErr(path, message string) *SchemaError {
	return &SchemaError{Path: path, Message: message}
}

func joinPath(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func matchesType(rawType any, value any) bool {
	switch t := rawType.(type) {
	case string:
		return valueMatchesType(t, value)
	case []any:
		for _, entry := range t {
			if name, ok := entry.(string); ok && valueMatchesType(name, value) {
				return true
			}
		}
	case []string:
		for _, name := range t {
			if valueMatchesType(name, value) {
				return true
			}
		}
	}
	return false
}

func valueMatchesType(name string, value any) bool {
	switch name {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number":
		_, ok := asFloat(value)
		return ok
	case "integer":
		number, ok := asFloat(value)
		if !ok {
			return false
		}
		return math.Trunc(number) == number
	default:
		return false
	}
}

func asFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	case uint:
		return float64(v), true
	case uint64:
		return float64(v), true
	default:
		return 0, false
	}
}

func asInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if math.Trunc(v) == v {
			return int(v), true
		}
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func valuesEqual(a, b any) bool {
	if fa, ok := asFloat(a); ok {
		if fb, ok := asFloat(b); ok {
			return fa == fb
		}
		return false
	}
	if sa, ok := a.([]string); ok {
		return reflect.DeepEqual(sa, b)
	}
	return reflect.DeepEqual(a, b)
}

func toAnySlice(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case []string:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	case []int:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	case []float64:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	}
	rv := reflect.ValueOf(value)
	if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = rv.Index(i).Interface()
		}
		return out
	}
	return nil
}

func toStringSlice(value any) []string {
	switch v := value.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

// Argument accessors used by executors after schema validation. They return
// safe defaults for omitted values and re-check types to avoid panic on
// direct Tool.Execute calls.

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func optionalStringArg(args map[string]any, key string) *string {
	value, ok := args[key]
	if !ok || value == nil {
		return nil
	}
	if str, ok := value.(string); ok {
		return &str
	}
	return nil
}

func requiredStringArg(args map[string]any, key string) (string, error) {
	value, ok := args[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", NewError(ErrorCodeInvalidArguments, key+" is required")
	}
	return value, nil
}

func boolArg(args map[string]any, key string) bool {
	value, _ := args[key].(bool)
	return value
}

func optionalBoolArg(args map[string]any, key string) *bool {
	value, ok := args[key]
	if !ok || value == nil {
		return nil
	}
	if b, ok := value.(bool); ok {
		return &b
	}
	return nil
}

func numberArg(args map[string]any, key string) (float64, bool) {
	return asFloat(args[key])
}

func optionalNumberArg(args map[string]any, key string) *float64 {
	value, ok := args[key]
	if !ok || value == nil {
		return nil
	}
	if f, ok := asFloat(value); ok {
		return &f
	}
	return nil
}

func intArg(args map[string]any, key string, fallback int) int {
	value, ok := args[key]
	if !ok || value == nil {
		return fallback
	}
	if i, ok := asInt(value); ok {
		return i
	}
	return fallback
}

func optionalIntArg(args map[string]any, key string) *int {
	value, ok := args[key]
	if !ok || value == nil {
		return nil
	}
	if i, ok := asInt(value); ok {
		return &i
	}
	return nil
}

func stringSliceArg(args map[string]any, key string) []string {
	return toStringSlice(args[key])
}

func objectMapArg(args map[string]any, key string) map[string]any {
	value, _ := args[key].(map[string]any)
	return value
}

func objectSliceArg(args map[string]any, key string) []map[string]any {
	list, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func numberListArg(args map[string]any, key string, fallback int) []int {
	list, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := make([]int, 0, len(list))
	for _, item := range list {
		if i, ok := asInt(item); ok {
			out = append(out, i)
			continue
		}
		if f, ok := asFloat(item); ok && math.Trunc(f) == f {
			out = append(out, int(f))
			continue
		}
		out = append(out, fallback)
	}
	return out
}

func intPtrOrNil(value *int) string {
	if value == nil {
		return ""
	}
	return strconv.Itoa(*value)
}
