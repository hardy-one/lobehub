package comfyui

import (
	"fmt"
	"sort"
)

// Component type constants, mirroring COMPONENT_TYPES in
// apps/server/src/services/comfyui/config/systemComponents.ts:35-41.
const (
	ComponentTypeCLIP       = "clip"
	ComponentTypeControlNet = "controlnet"
	ComponentTypeLora       = "lora"
	ComponentTypeT5         = "t5"
	ComponentTypeVAE        = "vae"
)

// ControlNet type constants, mirroring CONTROLNET_TYPES
// (systemComponents.ts:44-52).
const (
	ControlnetTypeCanny    = "canny"
	ControlnetTypeDepth    = "depth"
	ControlnetTypeHed      = "hed"
	ControlnetTypeNormal   = "normal"
	ControlnetTypePose     = "pose"
	ControlnetTypeScribble = "scribble"
	ControlnetTypeSemantic = "semantic"
)

// ComponentConfig mirrors ComponentConfig from config/systemComponents.ts:8-19.
type ComponentConfig struct {
	CompatibleVariants []string `json:"compatibleVariants,omitempty"`
	ControlnetType     string   `json:"controlnetType,omitempty"`
	ModelFamily        string   `json:"modelFamily"`
	Priority           int      `json:"priority"`
	Type               string   `json:"type"`
}

type systemComponentEntry struct {
	Name   string
	Config ComponentConfig
}

// systemComponentEntries preserves the baseline object insertion order.
var systemComponentEntries = []systemComponentEntry{
	{Name: "ae.safetensors", Config: ComponentConfig{Type: "vae", ModelFamily: "FLUX", Priority: 1}},
	{Name: "clip_l.safetensors", Config: ComponentConfig{Type: "clip", ModelFamily: "FLUX", Priority: 1}},
	{Name: "clip_g.safetensors", Config: ComponentConfig{Type: "clip", ModelFamily: "SD3", Priority: 1}},
	{Name: "t5xxl_fp16.safetensors", Config: ComponentConfig{Type: "t5", ModelFamily: "FLUX", Priority: 1}},
	{Name: "t5xxl_fp8_e4m3fn.safetensors", Config: ComponentConfig{Type: "t5", ModelFamily: "FLUX", Priority: 2}},
	{Name: "t5xxl_fp8_e4m3fn_scaled.safetensors", Config: ComponentConfig{Type: "t5", ModelFamily: "FLUX", Priority: 2}},
	{Name: "t5xxl_fp8_e5m2.safetensors", Config: ComponentConfig{Type: "t5", ModelFamily: "FLUX", Priority: 2}},
	{Name: "google_t5-v1_1-xxl_encoderonly-fp16.safetensors", Config: ComponentConfig{Type: "t5", ModelFamily: "FLUX", Priority: 3}},
	{Name: "vae-ft-mse-840000-ema-pruned.safetensors", Config: ComponentConfig{Type: "vae", ModelFamily: "SD1", Priority: 1}},
	{Name: "sd-vae-ft-ema.safetensors", Config: ComponentConfig{Type: "vae", ModelFamily: "SD1", Priority: 1}},
	{Name: "sdxl_vae.safetensors", Config: ComponentConfig{Type: "vae", ModelFamily: "SDXL", Priority: 1}},
	{Name: "sdxl.vae.safetensors", Config: ComponentConfig{Type: "vae", ModelFamily: "SDXL", Priority: 1}},
	{Name: "sd_xl_base_1.0_0.9vae.safetensors", Config: ComponentConfig{Type: "vae", ModelFamily: "SDXL", Priority: 2}},
	{Name: "realism_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "anime_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "disney_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "scenery_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "art_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "mjv6_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-realism-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-lora-collection-8-styles.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "disney-anime-art-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-kodak-grain-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-first-person-selfie-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-anime-rainbow-light-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-detailer-enhancement-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "Envy_Flux_Reanimated_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "Photon_Construct_Flux_V1_0_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-ultimate-lora-collection.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "artaug-flux-enhancement-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-canny-dev-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 2, CompatibleVariants: []string{"dev"}}},
	{Name: "watercolor_painting_schnell_lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 3, CompatibleVariants: []string{"schnell"}}},
	{Name: "juggernaut_lora_flux.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 3, CompatibleVariants: []string{"dev"}}},
	{Name: "chinese-style-flux-lora-collection.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 3, CompatibleVariants: []string{"dev"}}},
	{Name: "flux-medical-environment-lora.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 3, CompatibleVariants: []string{"kontext"}}},
	{Name: "flux-fill-object-removal.safetensors", Config: ComponentConfig{Type: "lora", ModelFamily: "FLUX", Priority: 3, CompatibleVariants: []string{"kontext"}}},
	{Name: "flux-controlnet-canny-v3.safetensors", Config: ComponentConfig{Type: "controlnet", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}, ControlnetType: "canny"}},
	{Name: "flux-controlnet-depth-v3.safetensors", Config: ComponentConfig{Type: "controlnet", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}, ControlnetType: "depth"}},
	{Name: "flux-controlnet-hed-v3.safetensors", Config: ComponentConfig{Type: "controlnet", ModelFamily: "FLUX", Priority: 1, CompatibleVariants: []string{"dev"}, ControlnetType: "hed"}},
}

// SystemComponents mirrors SYSTEM_COMPONENTS (systemComponents.ts:54-383).
var SystemComponents = buildSystemComponents()

func buildSystemComponents() map[string]ComponentConfig {
	components := make(map[string]ComponentConfig, len(systemComponentEntries))
	for _, entry := range systemComponentEntries {
		components[entry.Name] = entry.Config
	}
	return components
}

// ComponentFilter mirrors the options accepted by
// getAllComponentsWithNames. Empty strings and a zero Priority mean "no
// filter", matching JavaScript falsy checks in the baseline.
type ComponentFilter struct {
	CompatibleVariant string
	ControlnetType    string
	ModelFamily       string
	Priority          int
	Type              string
}

// ComponentWithName mirrors the baseline `{ config, name }` result item.
type ComponentWithName struct {
	Config ComponentConfig `json:"config"`
	Name   string          `json:"name"`
}

// GetAllComponentsWithNames mirrors getAllComponentsWithNames
// (systemComponents.ts:388-404). Results preserve baseline insertion order.
func GetAllComponentsWithNames(filter *ComponentFilter) []ComponentWithName {
	results := make([]ComponentWithName, 0)
	for _, entry := range systemComponentEntries {
		config := entry.Config
		if filter != nil {
			if filter.Type != "" && config.Type != filter.Type {
				continue
			}
			if filter.Priority != 0 && config.Priority != filter.Priority {
				continue
			}
			if filter.ModelFamily != "" && config.ModelFamily != filter.ModelFamily {
				continue
			}
			if filter.CompatibleVariant != "" && !containsString(config.CompatibleVariants, filter.CompatibleVariant) {
				continue
			}
			if filter.ControlnetType != "" && config.ControlnetType != filter.ControlnetType {
				continue
			}
		}
		results = append(results, ComponentWithName{Config: config, Name: entry.Name})
	}
	return results
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

// GetOptimalComponent mirrors getOptimalComponent (systemComponents.ts:409-420):
// it returns the highest-priority (lowest number) component for a type and
// model family, keeping insertion order on ties. It returns a ConfigError with
// reason MISSING_CONFIG when no component matches.
func GetOptimalComponent(componentType, modelFamily string) (string, error) {
	components := GetAllComponentsWithNames(&ComponentFilter{
		ModelFamily: modelFamily,
		Type:        componentType,
	})
	if len(components) == 0 {
		return "", NewConfigError(
			fmt.Sprintf("No %s components configured for model family %s", componentType, modelFamily),
			ConfigReasonMissingConfig,
			map[string]any{"modelFamily": modelFamily, "type": componentType},
		)
	}
	sort.SliceStable(components, func(i, j int) bool {
		return components[i].Config.Priority < components[j].Config.Priority
	})
	return components[0].Name, nil
}
