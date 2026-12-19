package comfyui

import (
	"strings"
	"testing"
)

func TestComfyUIConstants(t *testing.T) {
	if ComfyUIDefaults.BaseURL != "http://localhost:8000" {
		t.Errorf("BaseURL = %q", ComfyUIDefaults.BaseURL)
	}
	if ComfyUIDefaults.ConnectionTimeoutMs != 30_000 {
		t.Errorf("ConnectionTimeoutMs = %d", ComfyUIDefaults.ConnectionTimeoutMs)
	}
	if ComfyUIDefaults.MaxRetries != 3 {
		t.Errorf("MaxRetries = %d", ComfyUIDefaults.MaxRetries)
	}

	fluxPrefixes := FluxModelConfig.FilenamePrefixes
	for key, fragment := range map[string]string{
		"DEV":     "FLUX_Dev",
		"KONTEXT": "FLUX_Kontext",
		"KREA":    "FLUX_Krea",
		"SCHNELL": "FLUX_Schnell",
	} {
		if !strings.Contains(fluxPrefixes[key], fragment) {
			t.Errorf("FLUX prefix %s = %q does not contain %q", key, fluxPrefixes[key], fragment)
		}
	}
	for key, fragment := range map[string]string{
		"CUSTOM": "CustomSD",
		"SD15":   "SD15",
		"SD35":   "SD35",
		"SDXL":   "SDXL",
	} {
		if !strings.Contains(SDModelConfig.FilenamePrefixes[key], fragment) {
			t.Errorf("SD prefix %s = %q does not contain %q", key, SDModelConfig.FilenamePrefixes[key], fragment)
		}
	}

	if WorkflowDefaults.Image.BatchSize != 1 {
		t.Errorf("BatchSize = %d", WorkflowDefaults.Image.BatchSize)
	}
	if WorkflowDefaults.Sampling.Denoise != 1 {
		t.Errorf("Denoise = %v", WorkflowDefaults.Sampling.Denoise)
	}
	if WorkflowDefaults.Sampling.MaxShift != 1.15 {
		t.Errorf("MaxShift = %v", WorkflowDefaults.Sampling.MaxShift)
	}
	if WorkflowDefaults.Flux.BaseShift != 0.5 || WorkflowDefaults.Flux.ClipGuidance != 1 {
		t.Errorf("FLUX defaults = %+v", WorkflowDefaults.Flux)
	}
	if WorkflowDefaults.Flux.Sampler != "euler" || WorkflowDefaults.Flux.Scheduler != "simple" {
		t.Errorf("FLUX sampler/scheduler = %+v", WorkflowDefaults.Flux)
	}
	if WorkflowDefaults.SD3.Shift != 3 {
		t.Errorf("SD3 shift = %v", WorkflowDefaults.SD3.Shift)
	}

	if !strings.HasPrefix(DefaultNegativePrompt, "worst quality, normal quality, low quality") {
		t.Errorf("unexpected negative prompt prefix: %q", DefaultNegativePrompt[:40])
	}
	if !strings.HasSuffix(DefaultNegativePrompt, "written language") {
		t.Errorf("unexpected negative prompt suffix")
	}

	wantFormats := []string{".safetensors", ".ckpt", ".pt", ".pth", ".bin", ".gguf"}
	if strings.Join(SupportedModelFormats, ",") != strings.Join(wantFormats, ",") {
		t.Errorf("SupportedModelFormats = %v", SupportedModelFormats)
	}
	if CustomSDConfig.ModelFilename != "custom_sd_lobe.safetensors" ||
		CustomSDConfig.VAEFilename != "custom_sd_vae_lobe.safetensors" {
		t.Errorf("CustomSDConfig = %+v", CustomSDConfig)
	}
	if ComponentNodeMappings["clip"] != (ComponentNodeMapping{Field: "clip_name", Node: "CLIPLoader"}) {
		t.Errorf("clip mapping = %+v", ComponentNodeMappings["clip"])
	}
	if ComponentNodeMappings["t5"] != (ComponentNodeMapping{Field: "clip_name", Node: "CLIPLoader"}) {
		t.Errorf("t5 mapping = %+v", ComponentNodeMappings["t5"])
	}
	if ComponentNodeMappings["vae"] != (ComponentNodeMapping{Field: "vae_name", Node: "VAELoader"}) {
		t.Errorf("vae mapping = %+v", ComponentNodeMappings["vae"])
	}
}

func TestModelRegistryParity(t *testing.T) {
	if got := len(FluxModelRegistry); got != 130 {
		t.Fatalf("FluxModelRegistry entries = %d, want 130", got)
	}
	if got := len(SDModelRegistry); got != 92 {
		t.Fatalf("SDModelRegistry entries = %d, want 92", got)
	}
	if got := len(ModelRegistry); got != 222 {
		t.Fatalf("ModelRegistry entries = %d, want 222", got)
	}
	names := GetAllModelNames()
	if len(names) != 222 {
		t.Fatalf("GetAllModelNames = %d entries, want 222", len(names))
	}
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if _, dup := seen[name]; dup {
			t.Fatalf("duplicate model name %q", name)
		}
		seen[name] = struct{}{}
	}

	validFamilies := map[string]bool{
		ModelFamilyFLUX: true,
		ModelFamilySD1:  true,
		ModelFamilySD3:  true,
		ModelFamilySDXL: true,
	}
	validDtypes := map[RecommendedDtype]bool{
		"":              true,
		DtypeDefault:    true,
		DtypeFP8E4M3FN:  true,
		DtypeFP8E4M3FNF: true,
		DtypeFP8E5M2:    true,
	}
	for name, config := range ModelRegistry {
		if !validFamilies[config.ModelFamily] {
			t.Errorf("model %q has invalid family %q", name, config.ModelFamily)
		}
		if config.Priority < 1 || config.Priority > 3 {
			t.Errorf("model %q priority = %d", name, config.Priority)
		}
		if config.Variant == "" {
			t.Errorf("model %q has empty variant", name)
		}
		if !validDtypes[config.RecommendedDtype] {
			t.Errorf("model %q has invalid dtype %q", name, config.RecommendedDtype)
		}
	}

	spotChecks := map[string]ModelConfig{
		"flux1-dev.safetensors": {
			Variant: "dev", ModelFamily: "FLUX", Priority: 1, RecommendedDtype: DtypeDefault,
		},
		"flux_shakker_labs_union_pro-fp8_e4m3fn.safetensors": {
			Variant: "dev", ModelFamily: "FLUX", Priority: 2, RecommendedDtype: DtypeFP8E4M3FN,
		},
		"sd_xl_refiner_1.0.safetensors": {
			Variant: "sdxl-i2i", ModelFamily: "SDXL", Priority: 1,
		},
		"sd3.5_medium_incl_clips_t5xxlfp8scaled.safetensors": {
			Variant: "sd35-inclclip", ModelFamily: "SD3", Priority: 1,
		},
		"v1-5-pruned-emaonly-Q4_K_M.gguf": {
			Variant: "sd15-t2i", ModelFamily: "SD1", Priority: 2,
		},
	}
	for name, want := range spotChecks {
		if got := ModelRegistry[name]; got != want {
			t.Errorf("ModelRegistry[%q] = %+v, want %+v", name, got, want)
		}
	}

	if got := len(ModelIDVariantMap); got != 11 {
		t.Errorf("ModelIDVariantMap entries = %d, want 11", got)
	}
	for modelID, variant := range ModelIDVariantMap {
		models := GetModelsByVariant(variant)
		if len(models) == 0 {
			t.Errorf("model ID %q maps to variant %q with no models", modelID, variant)
		}
	}
}

func TestSystemComponents(t *testing.T) {
	if got := len(SystemComponents); got != 39 {
		t.Fatalf("SystemComponents entries = %d, want 39", got)
	}

	counts := map[string]int{}
	for _, config := range SystemComponents {
		counts[config.Type]++
	}
	wantCounts := map[string]int{"lora": 23, "vae": 6, "t5": 5, "controlnet": 3, "clip": 2}
	for componentType, want := range wantCounts {
		if counts[componentType] != want {
			t.Errorf("component type %q count = %d, want %d", componentType, counts[componentType], want)
		}
	}

	ae := SystemComponents["ae.safetensors"]
	if ae.Type != "vae" || ae.ModelFamily != "FLUX" || ae.Priority != 1 {
		t.Errorf("ae.safetensors = %+v", ae)
	}
	if _, ok := SystemComponents["nonexistent.safetensors"]; ok {
		t.Error("unexpected nonexistent component")
	}

	vaeComponents := GetAllComponentsWithNames(&ComponentFilter{Type: ComponentTypeVAE})
	if len(vaeComponents) != 6 {
		t.Errorf("VAE components = %d, want 6", len(vaeComponents))
	}
	for _, item := range vaeComponents {
		if item.Config.Type != ComponentTypeVAE {
			t.Errorf("filtered type = %q", item.Config.Type)
		}
	}

	fluxPriorityOneLoras := GetAllComponentsWithNames(&ComponentFilter{
		ModelFamily: ModelFamilyFLUX,
		Priority:    1,
		Type:        ComponentTypeLora,
	})
	if len(fluxPriorityOneLoras) != 9 {
		t.Errorf("FLUX priority-1 LoRAs = %d, want 9", len(fluxPriorityOneLoras))
	}

	schnellLoras := GetAllComponentsWithNames(&ComponentFilter{
		CompatibleVariant: "schnell",
		Type:              ComponentTypeLora,
	})
	if len(schnellLoras) != 1 || schnellLoras[0].Name != "watercolor_painting_schnell_lora.safetensors" {
		t.Errorf("schnell LoRAs = %+v", schnellLoras)
	}

	controlnets := GetAllComponentsWithNames(&ComponentFilter{ControlnetType: ControlnetTypeCanny})
	if len(controlnets) != 1 || controlnets[0].Name != "flux-controlnet-canny-v3.safetensors" {
		t.Errorf("canny controlnets = %+v", controlnets)
	}

	if got := GetAllComponentsWithNames(&ComponentFilter{ModelFamily: "NONEXISTENT", Type: "vae"}); len(got) != 0 {
		t.Errorf("expected empty result, got %+v", got)
	}

	if got, err := GetOptimalComponent(ComponentTypeVAE, ModelFamilyFLUX); err != nil || got != "ae.safetensors" {
		t.Errorf("GetOptimalComponent(FLUX VAE) = %q, %v", got, err)
	}
	// SD1 has two priority-1 VAEs; stable sort keeps baseline insertion order.
	if got, err := GetOptimalComponent(ComponentTypeVAE, ModelFamilySD1); err != nil ||
		got != "vae-ft-mse-840000-ema-pruned.safetensors" {
		t.Errorf("GetOptimalComponent(SD1 VAE) = %q, %v", got, err)
	}
	if got, err := GetOptimalComponent(ComponentTypeCLIP, ModelFamilyFLUX); err != nil || got != "clip_l.safetensors" {
		t.Errorf("GetOptimalComponent(FLUX CLIP) = %q, %v", got, err)
	}

	_, err := GetOptimalComponent(ComponentTypeVAE, "NONEXISTENT")
	configErr, ok := AsConfigError(err)
	if !ok {
		t.Fatalf("expected ConfigError, got %v", err)
	}
	if configErr.Reason != ConfigReasonMissingConfig {
		t.Errorf("reason = %q", configErr.Reason)
	}
	if !strings.Contains(err.Error(), "No vae components configured for model family NONEXISTENT") {
		t.Errorf("message = %q", err.Error())
	}
}

func TestPromptToolConstants(t *testing.T) {
	if len(StyleKeywords) != 8 || len(StyleKeywordCategoryOrder) != 8 {
		t.Fatalf("style categories = %d", len(StyleKeywords))
	}
	if total := len(GetAllStyleKeywords()); total != 352 {
		t.Errorf("flattened style keywords = %d, want 352", total)
	}

	for _, keyword := range []string{"by greg rutkowski", "by artgerm", "trending on artstation"} {
		if !containsString(StyleKeywords["ARTISTS"], keyword) {
			t.Errorf("ARTISTS missing %q", keyword)
		}
	}
	for _, keyword := range []string{"photorealistic", "anime", "digital art", "3d render"} {
		if !containsString(StyleKeywords["ART_STYLES"], keyword) {
			t.Errorf("ART_STYLES missing %q", keyword)
		}
	}
	for _, keyword := range []string{"dramatic lighting", "studio lighting", "soft lighting"} {
		if !containsString(StyleKeywords["LIGHTING"], keyword) {
			t.Errorf("LIGHTING missing %q", keyword)
		}
	}
	for _, keyword := range []string{"octane render", "unreal engine", "ray tracing", "cycles render"} {
		if !containsString(StyleKeywords["RENDERING"], keyword) {
			t.Errorf("RENDERING missing %q", keyword)
		}
	}

	if got := len(GetCompoundStyles()); got != 69 {
		t.Errorf("compound styles = %d, want 69", got)
	}
	if got := len(StyleSynonyms); got != 22 {
		t.Errorf("style synonyms = %d, want 22", got)
	}
	if got := NormalizeStyleTerm("photo-realistic"); got != "photorealistic" {
		t.Errorf("NormalizeStyleTerm = %q", got)
	}
	if got := NormalizeStyleTerm("not-a-style"); got != "not-a-style" {
		t.Errorf("NormalizeStyleTerm fallback = %q", got)
	}
	if !IsStyleAdjective("Detailed") || !IsStyleAdjective("vibrant") {
		t.Error("expected adjective match")
	}
	if IsStyleAdjective("cat") {
		t.Error("cat must not match an adjective pattern")
	}
	if got := ExtractStyleAdjectives([]string{"cat", "Detailed", "sit", "dramatic"}); len(got) != 2 {
		t.Errorf("ExtractStyleAdjectives = %v", got)
	}
}
