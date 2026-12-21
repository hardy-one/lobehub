package model

import "github.com/hardy-one/lobehub-native/internal/domain/model/core"

// TranslateLegacyReasoningConfig exposes the pure baseline
// translateLegacyReasoningConfig rule through the model domain's cross-domain
// surface. Conversation uses it when a client still pins a legacy per-model
// effort key on a topic.
func TranslateLegacyReasoningConfig(
	input map[string]any,
	modelID string,
	providerID string,
) map[string]any {
	return core.TranslateLegacyReasoningConfig(input, modelID, providerID)
}
