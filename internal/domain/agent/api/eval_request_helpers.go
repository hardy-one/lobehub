package api

import (
	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"google.golang.org/protobuf/types/known/structpb"
)

func evalRunStatusRequired(value agentv1.AgentEvalRunStatus) (string, error) {
	status, err := evalRunStatusFromProto(value)
	if err != nil {
		return "", err
	}
	if status == "" {
		return "", invalidArgument("run status is required")
	}
	return status, nil
}

func evalRunStatusOptional(value *agentv1.AgentEvalRunStatus) (*string, error) {
	if value == nil {
		return nil, nil
	}
	status, err := evalRunStatusRequired(*value)
	if err != nil {
		return nil, err
	}
	return &status, nil
}

func evalRunTopicStatusRequired(value agentv1.AgentEvalRunTopicStatus) (string, error) {
	status, err := evalRunTopicStatusFromProto(value)
	if err != nil {
		return "", err
	}
	if status == "" {
		return "", invalidArgument("run topic status is required")
	}
	return status, nil
}

func evalRunTopicStatusOptional(value *agentv1.AgentEvalRunTopicStatus) (*string, error) {
	if value == nil {
		return nil, nil
	}
	status, err := evalRunTopicStatusRequired(*value)
	if err != nil {
		return nil, err
	}
	return &status, nil
}

func evalMemoryLayerRequired(value agentv1.AgentEvalMemoryLayer) (string, error) {
	layer, err := evalMemoryLayerFromProto(value)
	if err != nil {
		return "", err
	}
	if layer == "" {
		return "", invalidArgument("memory layer is required")
	}
	return layer, nil
}

func evalMemoryLayerOptional(value *agentv1.AgentEvalMemoryLayer) (*string, error) {
	if value == nil {
		return nil, nil
	}
	layer, err := evalMemoryLayerRequired(*value)
	if err != nil {
		return nil, err
	}
	return &layer, nil
}

func evalMemorySourceRequired(value agentv1.AgentEvalMemorySource) (string, error) {
	source, err := evalMemorySourceFromProto(value)
	if err != nil {
		return "", err
	}
	if source == "" {
		return "", invalidArgument("memory source is required")
	}
	return source, nil
}

func evalMemorySourceOptional(value *agentv1.AgentEvalMemorySource) (*string, error) {
	if value == nil {
		return nil, nil
	}
	source, err := evalMemorySourceRequired(*value)
	if err != nil {
		return nil, err
	}
	return &source, nil
}

func evalJSONObjectFromValue(
	value *structpb.Value,
	field string,
) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	converted, ok := value.AsInterface().(map[string]any)
	if !ok {
		return nil, invalidArgument(field + " must be a JSON object")
	}
	return converted, nil
}

func evalNullableObjectFromProto(
	value *agentv1.EvalNullableValue,
	field string,
) (store.Optional[map[string]any], error) {
	if value == nil {
		return store.Optional[map[string]any]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any](), nil
	}
	converted, ok := value.Value.AsInterface().(map[string]any)
	if !ok {
		return store.Optional[map[string]any]{}, invalidArgument(field + " must be a JSON object")
	}
	return store.SetOptional(converted), nil
}

func evalStringListFromValue(value *structpb.Value, field string) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	if _, ok := value.Kind.(*structpb.Value_NullValue); ok {
		return nil, nil
	}
	raw, ok := value.AsInterface().([]any)
	if !ok {
		return nil, invalidArgument(field + " must be a JSON array of strings")
	}
	items := make([]string, len(raw))
	for index, item := range raw {
		text, ok := item.(string)
		if !ok {
			return nil, invalidArgument(field + " must be a JSON array of strings")
		}
		items[index] = text
	}
	return items, nil
}

func evalNullableStringListValueFromProto(
	value *agentv1.EvalNullableValue,
	field string,
) (store.Optional[[]string], error) {
	if value == nil {
		return store.Optional[[]string]{}, nil
	}
	if value.Value == nil {
		return store.SetOptional[[]string](nil), nil
	}
	items, err := evalStringListFromValue(value.Value, field)
	if err != nil {
		return store.Optional[[]string]{}, err
	}
	return store.SetOptional(items), nil
}

func evalBoolOr(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}
