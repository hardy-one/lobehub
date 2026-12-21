package core

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	// ModelSourceBuiltin marks a model row backed by a bundled model card.
	ModelSourceBuiltin = "builtin"
	// ModelSourceCustom marks a user-created custom model.
	ModelSourceCustom = "custom"
	// ModelSourceRemote marks a model synced from a provider's remote list.
	ModelSourceRemote = "remote"

	// ProviderSourceBuiltin marks a provider backed by a bundled provider card.
	ProviderSourceBuiltin = "builtin"
	// ProviderSourceCustom marks a user-created provider.
	ProviderSourceCustom = "custom"

	// BrandingProvider mirrors BRANDING_PROVIDER in
	// packages/business/const/src/branding.ts.
	BrandingProvider = "lobehub"
	// BusinessFeaturesEnabled mirrors ENABLE_BUSINESS_FEATURES = false in
	// packages/business/const/src/index.ts.
	BusinessFeaturesEnabled = false

	// MaxProviderIDLength mirrors ai_providers.id varchar(64).
	MaxProviderIDLength = 64
	// MaxModelIDLength mirrors ai_models.id varchar(150).
	MaxModelIDLength = 150

	imageModelSuffix    = ":image"
	decisionModelSuffix = ":decision"
)

// imageGenerationModelWhitelist mirrors IMAGE_GENERATION_MODEL_WHITELIST in
// packages/model-bank/src/standard-parameters/index.ts.
var imageGenerationModelWhitelist = []string{
	"gemini-2.5-flash-image-preview",
	"gemini-2.5-flash-image-preview:free",
	"gemini-3-pro-image-preview",
	"gemini-3-pro-image-preview:free",
	"gemini-3.1-flash-image",
	"gemini-3.1-flash-image:free",
	"gemini-3.1-flash-image-preview",
	"gemini-3.1-flash-image-preview:free",
}

// decisionModelWhitelist mirrors DECISION_MODEL_WHITELIST in
// packages/model-bank/src/standard-parameters/index.ts.
var decisionModelWhitelist = []string{"gpt-6-luna"}

var validModelTypes = map[string]struct{}{
	"chat":       {},
	"embedding":  {},
	"tts":        {},
	"asr":        {},
	"image":      {},
	"video":      {},
	"text2music": {},
	"realtime":   {},
	"decision":   {},
}

var validModelSources = map[string]struct{}{
	ModelSourceBuiltin: {},
	ModelSourceCustom:  {},
	ModelSourceRemote:  {},
}

// NormalizeModelType mirrors normalizeAiModelType: the legacy `stt` spelling
// heals to `asr` at the read/write boundary.
func NormalizeModelType(modelType string) string {
	if modelType == "stt" {
		return "asr"
	}
	return modelType
}

// IsValidModelType reports whether modelType is one of the baseline
// AiModelTypeSchema values after normalization.
func IsValidModelType(modelType string) bool {
	_, ok := validModelTypes[NormalizeModelType(modelType)]
	return ok
}

// IsValidModelSource reports whether source is one of builtin/custom/remote.
func IsValidModelSource(source string) bool {
	_, ok := validModelSources[source]
	return ok
}

// NormalizeReleasedAt mirrors AiModelModel.normalizeReleasedAt: the column is
// varchar(10), so ISO timestamps are truncated to their date prefix.
func NormalizeReleasedAt(releasedAt string) string {
	if len(releasedAt) > 10 {
		return releasedAt[:10]
	}
	return releasedAt
}

// IsOfficialProvider mirrors isOfficialProvider in
// packages/business/const/src/index.ts: with business features disabled in the
// open-source distribution no provider is official.
func IsOfficialProvider(providerID string) bool {
	return BusinessFeaturesEnabled && providerID == BrandingProvider
}

// ProviderSourceFor returns the provider source used by baseline upserts.
func ProviderSourceFor(providerID string, isBuiltin bool) string {
	if isBuiltin {
		return ProviderSourceBuiltin
	}
	return ProviderSourceCustom
}

// PreferenceOnlyFields are the nullable identity columns used by
// AiModelModel.isPreferenceOnlyRow.
type PreferenceOnlyFields struct {
	Source              *string
	Enabled             *bool
	DisplayName         *string
	ContextWindowTokens *int32
	ReleasedAt          *string
}

// IsPreferenceOnlyModel reports whether a row exists only to persist the
// personal reasoning preference (`config.chatConfig`). Such shells carry no
// user-visible identity and must not be treated as real duplicates.
func IsPreferenceOnlyModel(fields PreferenceOnlyFields) bool {
	return fields.Source == nil &&
		fields.Enabled == nil &&
		fields.DisplayName == nil &&
		fields.ContextWindowTokens == nil &&
		fields.ReleasedAt == nil
}

// ValidateProviderID checks the baseline provider id contract and the frozen
// varchar(64) column bound.
func ValidateProviderID(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("provider id is required")
	}
	if utf8.RuneCountInString(id) > MaxProviderIDLength {
		return fmt.Errorf("provider id must be at most %d characters", MaxProviderIDLength)
	}
	return nil
}

// ValidateModelID checks the baseline model id contract and the frozen
// varchar(150) column bound.
func ValidateModelID(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("model id is required")
	}
	if utf8.RuneCountInString(id) > MaxModelIDLength {
		return fmt.Errorf("model id must be at most %d characters", MaxModelIDLength)
	}
	return nil
}

// OmitNullKeyVaultValues mirrors omitNullKeyVaultValues: a null value means
// the field was cleared, so the key is dropped rather than stored as null.
func OmitNullKeyVaultValues(keyVaults map[string]any) map[string]any {
	if keyVaults == nil {
		return nil
	}
	out := make(map[string]any, len(keyVaults))
	for key, value := range keyVaults {
		if value == nil {
			continue
		}
		out[key] = value
	}
	return out
}

// ValidateKeyVaults mirrors AiProviderKeyVaultsSchema: scalar secrets and
// string-valued custom header maps are accepted, and baseURL must be an
// absolute http(s) URL.
func ValidateKeyVaults(keyVaults map[string]any) error {
	for key, value := range keyVaults {
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			if key == "baseURL" && typed != "" {
				if err := validateHTTPURL(typed); err != nil {
					return fmt.Errorf("keyVaults.baseURL: %w", err)
				}
			}
		case map[string]any:
			for headerName, headerValue := range typed {
				if _, ok := headerValue.(string); !ok {
					return fmt.Errorf("keyVaults.%s.%s must be a string", key, headerName)
				}
			}
		case map[string]string:
			// Already string-valued.
		default:
			return fmt.Errorf("keyVaults.%s must be a string, string map, or null", key)
		}
	}
	return nil
}

func validateHTTPURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("must be a valid URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("must use http or https")
	}
	if parsed.Host == "" {
		return errors.New("must include a host")
	}
	return nil
}

// GetAutoGeneratedModelSourceID mirrors getAutoGeneratedModelSourceId: a
// generated `<source>:image` / `<source>:decision` card resolves back to its
// source model id.
func GetAutoGeneratedModelSourceID(modelID string) (string, bool) {
	if base, ok := strings.CutSuffix(modelID, imageModelSuffix); ok {
		for _, pattern := range imageGenerationModelWhitelist {
			if strings.HasSuffix(base, pattern) {
				return base, true
			}
		}
	}
	if base, ok := strings.CutSuffix(modelID, decisionModelSuffix); ok {
		for _, allowed := range decisionModelWhitelist {
			if base == allowed {
				return base, true
			}
		}
	}
	return "", false
}
