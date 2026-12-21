package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func batchObject(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"properties": properties,
		"type":       "object",
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func batchClosedObject(properties map[string]any, required ...string) map[string]any {
	schema := batchObject(properties, required...)
	schema["additionalProperties"] = false
	return schema
}

func batchArray(items map[string]any, minimum, maximum int) map[string]any {
	schema := map[string]any{
		"items": items,
		"type":  "array",
	}
	if minimum > 0 {
		schema["minItems"] = minimum
	}
	if maximum > 0 {
		schema["maxItems"] = maximum
	}
	return schema
}

func batchEnum(values ...string) map[string]any {
	return map[string]any{"enum": values, "type": "string"}
}

func batchNullableString() map[string]any {
	return map[string]any{"type": []string{"string", "null"}}
}

func batchStringMap(description string) map[string]any {
	return map[string]any{"description": description, "type": "object"}
}

func batchAction(action, description string, permissions []string, policy InterventionPolicy, parameters map[string]any) ActionManifest {
	return ActionManifest{
		Name:         action,
		Description:  description,
		Parameters:   parameters,
		Permissions:  permissions,
		Intervention: policy.Normalized(),
	}
}

func batchOutput(state map[string]any, content string) ToolOutput {
	if content == "" {
		raw, err := json.Marshal(state)
		if err == nil {
			content = string(raw)
		}
	}
	return ToolOutput{Content: content, Output: state}
}

func batchPortOutput(result map[string]any, content string) ToolOutput {
	if result == nil {
		result = map[string]any{}
	}
	state := make(map[string]any, len(result)+1)
	for key, value := range result {
		state[key] = value
	}
	state["success"] = true
	return batchOutput(state, content)
}

func batchRequireString(action string, args map[string]any, key string) (string, error) {
	value, ok := args[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", actionError(action, key, "is required")
	}
	return value, nil
}

func batchRequireScopeValue(action string, value, field, message string) error {
	if strings.TrimSpace(value) != "" {
		return nil
	}
	return NewError(ErrorCodeFailedPrecondition, message)
}

func batchOptionalInt(action string, args map[string]any, key string) (*int, error) {
	value, exists := args[key]
	if !exists || value == nil {
		return nil, nil
	}
	parsed, ok := asInt(value)
	if !ok {
		return nil, actionError(action, key, "must be an integer")
	}
	return &parsed, nil
}

func batchScopeContext(ctx context.Context) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ctx, err
	}
	return ctx, nil
}

func batchUnknownAction(tool, action string) error {
	return NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown %s action %q", tool, action))
}
