package comfyui

// Model family constants, mirroring MODEL_FAMILIES in
// apps/server/src/services/comfyui/config/systemComponents.ts:27-32.
const (
	ModelFamilyFLUX = "FLUX"
	ModelFamilySD1  = "SD1"
	ModelFamilySD3  = "SD3"
	ModelFamilySDXL = "SDXL"
)

// RecommendedDtype mirrors ModelConfig['recommendedDtype'] from
// apps/server/src/services/comfyui/config/modelRegistry.ts:8.
type RecommendedDtype string

const (
	DtypeDefault    RecommendedDtype = "default"
	DtypeFP8E4M3FN  RecommendedDtype = "fp8_e4m3fn"
	DtypeFP8E4M3FNF RecommendedDtype = "fp8_e4m3fn_fast"
	DtypeFP8E5M2    RecommendedDtype = "fp8_e5m2"
)

// ModelConfig mirrors ModelConfig from config/modelRegistry.ts:9-14.
type ModelConfig struct {
	Variant          string           `json:"variant"`
	ModelFamily      string           `json:"modelFamily"`
	Priority         int              `json:"priority"`
	RecommendedDtype RecommendedDtype `json:"recommendedDtype,omitempty"`
}

// EffectiveDtype returns RecommendedDtype or "default" when unset
// (baseline selectOptimalWeightDtype fallback).
func (c ModelConfig) EffectiveDtype() RecommendedDtype {
	if c.RecommendedDtype == "" {
		return DtypeDefault
	}
	return c.RecommendedDtype
}

type modelRegistryEntry struct {
	Name   string
	Config ModelConfig
}

func buildModelRegistry(entries []modelRegistryEntry) map[string]ModelConfig {
	registry := make(map[string]ModelConfig, len(entries))
	for _, entry := range entries {
		registry[entry.Name] = entry.Config
	}
	return registry
}

func modelRegistryNames(entries []modelRegistryEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

// FluxModelRegistry mirrors FLUX_MODEL_REGISTRY (config/fluxModelRegistry.ts).
var FluxModelRegistry = buildModelRegistry(fluxModelRegistryEntries)

// SDModelRegistry mirrors SD_MODEL_REGISTRY (config/sdModelRegistry.ts).
var SDModelRegistry = buildModelRegistry(sdModelRegistryEntries)

// ModelRegistry mirrors MODEL_REGISTRY = {...FLUX_MODEL_REGISTRY, ...SD_MODEL_REGISTRY}
// (config/modelRegistry.ts:20-23). modelRegistryOrder preserves JavaScript
// object insertion order so lookups that depend on iteration order stay
// deterministic.
var (
	ModelRegistry      = buildCombinedModelRegistry()
	modelRegistryOrder = buildCombinedModelRegistryOrder()
)

func buildCombinedModelRegistry() map[string]ModelConfig {
	combined := make(map[string]ModelConfig, len(fluxModelRegistryEntries)+len(sdModelRegistryEntries))
	for _, entry := range fluxModelRegistryEntries {
		combined[entry.Name] = entry.Config
	}
	for _, entry := range sdModelRegistryEntries {
		combined[entry.Name] = entry.Config
	}
	return combined
}

func buildCombinedModelRegistryOrder() []string {
	order := make([]string, 0, len(fluxModelRegistryEntries)+len(sdModelRegistryEntries))
	seen := make(map[string]struct{}, cap(order))
	for _, entry := range fluxModelRegistryEntries {
		order = append(order, entry.Name)
		seen[entry.Name] = struct{}{}
	}
	for _, entry := range sdModelRegistryEntries {
		if _, ok := seen[entry.Name]; ok {
			continue
		}
		order = append(order, entry.Name)
	}
	return order
}

// ModelIDVariantMap mirrors MODEL_ID_VARIANT_MAP from
// config/modelRegistry.ts:30-45, mapping frontend model IDs to variants.
var ModelIDVariantMap = map[string]string{
	// FLUX models
	"flux-schnell":     "schnell",
	"flux-dev":         "dev",
	"flux-krea-dev":    "krea",
	"flux-kontext-dev": "kontext",

	// SD3 models
	"stable-diffusion-35":          "sd35",
	"stable-diffusion-35-inclclip": "sd35-inclclip",

	// SD1/SDXL models
	"stable-diffusion-15":             "sd15-t2i",
	"stable-diffusion-xl":             "sdxl-t2i",
	"stable-diffusion-refiner":        "sdxl-i2i",
	"stable-diffusion-custom":         "custom-sd",
	"stable-diffusion-custom-refiner": "custom-sd",
}
