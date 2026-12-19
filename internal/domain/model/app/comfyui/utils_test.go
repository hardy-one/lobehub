package comfyui

import (
	"errors"
	"strings"
	"testing"
)

func TestSplitPromptForDualCLIP(t *testing.T) {
	if got := SplitPromptForDualCLIP(""); got != (DualCLIPPrompt{}) {
		t.Errorf("empty prompt = %+v", got)
	}

	tests := []struct {
		name      string
		prompt    string
		clipHas   []string
		clipLacks []string
	}{
		{
			name:    "style keywords",
			prompt:  "a beautiful landscape, photorealistic, high quality, cinematic lighting",
			clipHas: []string{"photorealistic", "high quality", "cinematic"},
		},
		{
			name:      "single word style keywords",
			prompt:    "a cat sitting, realistic, detailed, masterpiece",
			clipHas:   []string{"realistic", "detailed", "masterpiece"},
			clipLacks: []string{"cat", "sitting"},
		},
		{
			name:    "multi word style keywords",
			prompt:  "beautiful girl portrait, digital art, depth of field, trending on artstation",
			clipHas: []string{"digital art", "depth of field", "trending on artstation"},
		},
		{
			name:    "lighting keywords",
			prompt:  "sunset over ocean, dramatic lighting, golden hour, soft lighting",
			clipHas: []string{"dramatic lighting", "golden hour", "soft lighting"},
		},
		{
			name:    "quality keywords",
			prompt:  "mountain view, 4k, ultra detailed, best quality, highly detailed",
			clipHas: []string{"4k", "ultra detailed", "best quality", "highly detailed"},
		},
		{
			name:    "photography terms",
			prompt:  "city street, bokeh, motion blur, wide angle, macro shot",
			clipHas: []string{"bokeh", "motion blur", "wide angle", "macro"},
		},
		{
			name:    "artist and platform keywords",
			prompt:  "fantasy landscape, by greg rutkowski, concept art, octane render",
			clipHas: []string{"by greg rutkowski", "concept art", "octane render"},
		},
		{
			name:    "preserve original case",
			prompt:  "Portrait of girl, Photorealistic, High Quality, Digital Art",
			clipHas: []string{"Photorealistic", "High Quality", "Digital Art"},
		},
		{
			name:    "comma separated",
			prompt:  "forest path, cinematic, dramatic lighting, 8k, masterpiece",
			clipHas: []string{"cinematic", "dramatic lighting", "8k", "masterpiece"},
		},
		{
			name:    "synonym normalization",
			prompt:  "realistic portrait, photo-realistic style, realism art",
			clipHas: []string{"photo-realistic"},
		},
		{
			name:    "overlapping multi word keywords",
			prompt:  "art gallery, digital art work, concept art design",
			clipHas: []string{"digital art", "concept art"},
		},
		{
			name:    "long prompt",
			prompt:  "An incredibly detailed and photorealistic portrait of a young woman with flowing hair, sitting in a beautiful garden during golden hour, with soft lighting and dramatic shadows, rendered in 8k ultra high quality with perfect focus and depth of field, trending on artstation, masterpiece",
			clipHas: []string{"photorealistic", "golden hour", "soft lighting", "8k", "depth of field", "trending on artstation", "masterpiece"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := SplitPromptForDualCLIP(test.prompt)
			if result.T5XXLPrompt != test.prompt {
				t.Errorf("T5XXLPrompt = %q, want original prompt", result.T5XXLPrompt)
			}
			for _, fragment := range test.clipHas {
				if !strings.Contains(result.ClipLPrompt, fragment) {
					t.Errorf("ClipLPrompt = %q, missing %q", result.ClipLPrompt, fragment)
				}
			}
			for _, fragment := range test.clipLacks {
				if strings.Contains(result.ClipLPrompt, fragment) {
					t.Errorf("ClipLPrompt = %q, unexpectedly contains %q", result.ClipLPrompt, fragment)
				}
			}
		})
	}

	adjectives := SplitPromptForDualCLIP("a beautiful sunny day with colorful flowers blooming magnificently")
	if adjectives.T5XXLPrompt != "a beautiful sunny day with colorful flowers blooming magnificently" {
		t.Errorf("T5XXLPrompt = %q", adjectives.T5XXLPrompt)
	}
	if !strings.Contains(adjectives.ClipLPrompt, "beautiful") {
		t.Errorf("ClipLPrompt = %q, expected adjective extraction", adjectives.ClipLPrompt)
	}

	fallback := SplitPromptForDualCLIP("cat dog house tree")
	if fallback.ClipLPrompt != "cat dog house tree" || fallback.T5XXLPrompt != "cat dog house tree" {
		t.Errorf("fallback = %+v", fallback)
	}

	dedup := SplitPromptForDualCLIP("photorealistic, photorealistic, cat")
	if dedup.ClipLPrompt != "photorealistic" {
		t.Errorf("dedup ClipLPrompt = %q", dedup.ClipLPrompt)
	}
}

func TestWorkflowDetector(t *testing.T) {
	tests := []struct {
		modelID string
		want    WorkflowDetectionResult
	}{
		{"comfyui/flux-dev", WorkflowDetectionResult{ArchitectureFLUX, true, "dev"}},
		{"flux1-dev.safetensors", WorkflowDetectionResult{ArchitectureFLUX, true, "dev"}},
		{"FLUX1-DEV.SAFETENSORS", WorkflowDetectionResult{ArchitectureFLUX, true, "dev"}},
		{"flux-schnell", WorkflowDetectionResult{ArchitectureFLUX, true, "schnell"}},
		{"flux-kontext-dev", WorkflowDetectionResult{ArchitectureFLUX, true, "kontext"}},
		{"flux-krea-dev", WorkflowDetectionResult{ArchitectureFLUX, true, "krea"}},
		{"comfyui/stable-diffusion-custom", WorkflowDetectionResult{ArchitectureSDXL, true, "custom-sd"}},
		{"stable-diffusion-custom-refiner", WorkflowDetectionResult{ArchitectureSDXL, true, "custom-sd"}},
		{"sd3.5_large.safetensors", WorkflowDetectionResult{ArchitectureSD3, true, "sd35"}},
		{"sd3.5_medium_incl_clips_t5xxlfp8scaled.safetensors", WorkflowDetectionResult{ArchitectureSD3, true, "sd35-inclclip"}},
		{"sd_xl_base_1.0.safetensors", WorkflowDetectionResult{ArchitectureSDXL, true, "sdxl-t2i"}},
		{"sd_xl_refiner_1.0.safetensors", WorkflowDetectionResult{ArchitectureSDXL, true, "sdxl-i2i"}},
		{"v1-5-pruned-emaonly.safetensors", WorkflowDetectionResult{ArchitectureSD1, true, "sd15-t2i"}},
		{"stable-diffusion-35", WorkflowDetectionResult{ArchitectureSD3, true, "sd35"}},
		{"stable-diffusion-15", WorkflowDetectionResult{ArchitectureSD1, true, "sd15-t2i"}},
		{"stable-diffusion-xl", WorkflowDetectionResult{ArchitectureSDXL, true, "sdxl-t2i"}},
		{"unknown-model", WorkflowDetectionResult{ArchitectureUnknown, false, ""}},
		{"", WorkflowDetectionResult{ArchitectureUnknown, false, ""}},
		{"   ", WorkflowDetectionResult{ArchitectureUnknown, false, ""}},
		{"comfyui/", WorkflowDetectionResult{ArchitectureUnknown, false, ""}},
		// Both the comfyui/ prefix strip and the model ID map are case-sensitive.
		{"COMFYUI/FLUX-DEV", WorkflowDetectionResult{ArchitectureUnknown, false, ""}},
	}
	for _, test := range tests {
		got := WorkflowDetector{}.DetectModelType(test.modelID)
		if got != test.want {
			t.Errorf("DetectModelType(%q) = %+v, want %+v", test.modelID, got, test.want)
		}
	}

	// Every registry entry must be supported and route to a builder.
	for _, name := range GetAllModelNames() {
		got := DetectModelType(name)
		if !got.IsSupported {
			t.Errorf("registered model %q reported unsupported", name)
			continue
		}
		if GetWorkflowBuilder(got.Architecture, got.Variant) == nil {
			t.Errorf("registered model %q has no workflow builder (arch=%s variant=%s)", name, got.Architecture, got.Variant)
		}
	}
}

func TestComponentInfo(t *testing.T) {
	if got := GetComponentDisplayName(ComponentTypeT5); got != "T5 text encoder" {
		t.Errorf("t5 display name = %q", got)
	}
	if got := GetComponentDisplayName(ComponentTypeCLIP); got != "CLIP text encoder" {
		t.Errorf("clip display name = %q", got)
	}
	if got := GetComponentDisplayName(ComponentTypeVAE); got != "VAE model" {
		t.Errorf("vae display name = %q", got)
	}
	if got := GetComponentDisplayName("lora"); got != "LORA component" {
		t.Errorf("lora display name = %q", got)
	}
	if got := GetComponentDisplayName(""); got != " component" {
		t.Errorf("empty display name = %q", got)
	}

	if got := GetComponentFolderPath(ComponentTypeCLIP); got != "models/clip" {
		t.Errorf("clip path = %q", got)
	}
	if got := GetComponentFolderPath(ComponentTypeT5); got != "models/clip" {
		t.Errorf("t5 path = %q", got)
	}
	if got := GetComponentFolderPath(ComponentTypeVAE); got != "models/vae" {
		t.Errorf("vae path = %q", got)
	}
	if got := GetComponentFolderPath("lora"); got != "models/lora" {
		t.Errorf("lora path = %q", got)
	}

	clipInfo := GetComponentInfo("clip_l.safetensors")
	if clipInfo == nil {
		t.Fatal("expected clip component info")
	}
	wantClip := ComponentInfo{
		DisplayName: "CLIP text encoder",
		FolderPath:  "models/clip",
		NodeType:    "CLIPLoader",
		Type:        "clip",
	}
	if *clipInfo != wantClip {
		t.Errorf("clip info = %+v, want %+v", *clipInfo, wantClip)
	}

	vaeInfo := GetComponentInfo("ae.safetensors")
	if vaeInfo == nil || vaeInfo.NodeType != "VAELoader" || vaeInfo.DisplayName != "VAE model" {
		t.Errorf("vae info = %+v", vaeInfo)
	}
	// LoRA is a system component but has no node mapping.
	if info := GetComponentInfo("realism_lora.safetensors"); info != nil {
		t.Errorf("lora info = %+v, want nil", info)
	}
	if GetComponentInfo("nonexistent.safetensors") != nil {
		t.Error("expected nil for unknown component")
	}
	if !IsSystemComponent("clip_l.safetensors") {
		t.Error("clip_l should be a system component")
	}
	if IsSystemComponent("CLIP-L.SAFETENSORS") || IsSystemComponent("") {
		t.Error("system component lookup must be case sensitive and reject empty")
	}
}

func TestStaticModelLookup(t *testing.T) {
	config := GetModelConfig("sd3.5_large.safetensors", nil)
	if config == nil || config.ModelFamily != ModelFamilySD3 || config.Priority != 1 {
		t.Fatalf("GetModelConfig = %+v", config)
	}
	if GetModelConfig("nonexistent.safetensors", nil) != nil {
		t.Error("expected nil for unknown model")
	}
	if GetModelConfig("SD3.5_LARGE.SAFETENSORS", nil) != nil {
		t.Error("expected nil without caseInsensitive")
	}
	if got := GetModelConfig("SD3.5_LARGE.SAFETENSORS", &ModelLookupOptions{CaseInsensitive: true}); got == nil || got.ModelFamily != ModelFamilySD3 {
		t.Errorf("case-insensitive lookup = %+v", got)
	}
	if got := GetModelConfig("sd3.5_large.safetensors", &ModelLookupOptions{ModelFamily: ModelFamilySD3}); got == nil {
		t.Error("family filter should match")
	}
	if got := GetModelConfig("sd3.5_large.safetensors", &ModelLookupOptions{ModelFamily: ModelFamilyFLUX}); got != nil {
		t.Error("family filter should reject")
	}
	if got := GetModelConfig("sd3.5_large.safetensors", &ModelLookupOptions{Variant: "sd35"}); got == nil {
		t.Error("variant filter should match")
	}
	if got := GetModelConfig("sd3.5_large.safetensors", &ModelLookupOptions{Variant: "schnell"}); got != nil {
		t.Error("variant filter should reject")
	}
	if got := GetModelConfig("sd3.5_large.safetensors", &ModelLookupOptions{Priority: 1}); got == nil {
		t.Error("priority filter should match")
	}
	if got := GetModelConfig("flux_shakker_labs_union_pro-fp8_e4m3fn.safetensors", &ModelLookupOptions{RecommendedDtype: DtypeFP8E4M3FN}); got == nil {
		t.Error("dtype filter should match")
	}
	if got := GetModelConfig("flux_shakker_labs_union_pro-fp8_e4m3fn.safetensors", &ModelLookupOptions{RecommendedDtype: DtypeDefault}); got != nil {
		t.Error("dtype filter should reject")
	}

	devModels := GetModelsByVariant("dev")
	if len(devModels) != 67 {
		t.Errorf("dev variant models = %d, want 67", len(devModels))
	}
	for i := 0; i < len(devModels)-1; i++ {
		if ModelRegistry[devModels[i]].Priority > ModelRegistry[devModels[i+1]].Priority {
			t.Fatalf("dev models are not sorted by priority at index %d", i)
		}
	}
	if got := GetModelsByVariant("nonexistent"); len(got) != 0 {
		t.Errorf("unknown variant = %v", got)
	}

	resolveCases := map[string]string{
		"comfyui/flux-dev":                "dev",
		"flux-dev":                        "dev",
		"flux-schnell":                    "schnell",
		"flux-kontext-dev":                "kontext",
		"flux-krea-dev":                   "krea",
		"stable-diffusion-35":             "sd35",
		"stable-diffusion-15":             "sd15-t2i",
		"stable-diffusion-xl":             "sdxl-t2i",
		"stable-diffusion-refiner":        "sdxl-i2i",
		"comfyui/sd3.5_large.safetensors": "sd35",
		"FLUX1-DEV.SAFETENSORS":           "dev",
	}
	for name, wantVariant := range resolveCases {
		got := ResolveModel(name)
		if got == nil || got.Variant != wantVariant {
			t.Errorf("ResolveModel(%q) = %+v, want variant %q", name, got, wantVariant)
		}
	}
	if ResolveModel("not-a-model") != nil {
		t.Error("expected nil for unresolved model")
	}
	if got := ResolveModel("flux-dev"); got == nil || got.ModelFamily != ModelFamilyFLUX {
		t.Errorf("ResolveModel(flux-dev) = %+v", got)
	}

	// Legacy suffix fallback: cleanName ends with variant.
	if got := ResolveModel("my-custom-sd35"); got == nil || got.Variant != "sd35" {
		t.Errorf("suffix fallback = %+v", got)
	}
}

func TestSelectOptimalWeightDtype(t *testing.T) {
	tests := map[string]string{
		"flux1-dev.safetensors":                                "default",
		"flux1-schnell.safetensors":                            "default",
		"flux1-kontext-dev.safetensors":                        "default",
		"flux1-dev-fp8-e4m3fn.safetensors":                     "fp8_e4m3fn",
		"FLUX1-DEV-FP8-E4M3FN.SAFETENSORS":                     "fp8_e4m3fn",
		"flux1-dev-fp8-e5m2.safetensors":                       "fp8_e5m2",
		"flux_shakker_labs_union_pro-fp8_e4m3fn.safetensors":   "fp8_e4m3fn",
		"vision_realistic_flux_dev_fp8_no_clip_v2.safetensors": "fp8_e4m3fn",
		"flux1-dev-Q4_K_S.gguf":                                "default",
		"unknown_model.safetensors":                            "default",
		"flux.1-lite-8B.safetensors":                           "default",
		"sd_xl_base_1.0.safetensors":                           "default",
	}
	for name, want := range tests {
		if got := SelectOptimalWeightDtype(name); got != want {
			t.Errorf("SelectOptimalWeightDtype(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestGetWorkflowFilenamePrefix(t *testing.T) {
	tests := []struct {
		workflow string
		variant  string
		want     string
	}{
		{"buildFluxDevWorkflow", "", "LobeChat/%year%-%month%-%day%/FLUX_Dev"},
		{"buildFluxDevWorkflow", "krea", "LobeChat/%year%-%month%-%day%/FLUX_Krea"},
		{"buildFluxDevWorkflow", "FLUX", "LobeChat/%year%-%month%-%day%/FLUX_Dev"},
		{"buildFluxSchnellWorkflow", "", "LobeChat/%year%-%month%-%day%/FLUX_Schnell"},
		{"buildFluxKontextWorkflow", "kontext", "LobeChat/%year%-%month%-%day%/FLUX_Kontext"},
		{"buildSD35Workflow", "sd35", "LobeChat/%year%-%month%-%day%/SD35"},
		{"buildSD35Workflow", "sd35-inclclip", "LobeChat/%year%-%month%-%day%/SD35"},
		{"buildSimpleSDWorkflow", "sdxl-t2i", "LobeChat/%year%-%month%-%day%/SDXL"},
		{"buildSimpleSDWorkflow", "sdxl-i2i", "LobeChat/%year%-%month%-%day%/SDXL"},
		{"buildSimpleSDWorkflow", "custom-sd", "LobeChat/%year%-%month%-%day%/CustomSD"},
		{"buildSimpleSDWorkflow", "sd15-t2i", "LobeChat/%year%-%month%-%day%/SD15"},
		{"buildSimpleSDWorkflow", "SD1", "LobeChat/%year%-%month%-%day%/SD15"},
		{"buildSimpleSDWorkflow", "", "LobeChat/%year%-%month%-%day%/SD15"},
		{"unknownWorkflow", "", "LobeChat/%year%-%month%-%day%/Unknown"},
		{"unknownWorkflow", "unknown", "LobeChat/%year%-%month%-%day%/Unknown"},
	}
	for _, test := range tests {
		if got := GetWorkflowFilenamePrefix(test.workflow, test.variant); got != test.want {
			t.Errorf("GetWorkflowFilenamePrefix(%q, %q) = %q, want %q", test.workflow, test.variant, got, test.want)
		}
	}
}

func TestErrorHelpers(t *testing.T) {
	base := errors.New("boom")
	resolver := &fakeResolver{componentErr: base}
	ctx := &WorkflowContext{ModelResolver: resolver}
	_, err := BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{Prompt: "x"}, ctx)
	if !errors.Is(err, base) {
		t.Fatalf("expected wrapped resolver error, got %v", err)
	}
}

func TestResolveModelReturnsCopy(t *testing.T) {
	first := ResolveModel("flux1-dev.safetensors")
	if first == nil {
		t.Fatal("expected config")
	}
	original := *first
	first.Priority = 99
	second := ResolveModel("flux1-dev.safetensors")
	if second.Priority != original.Priority {
		t.Error("ResolveModel must not expose mutable registry state")
	}
}
