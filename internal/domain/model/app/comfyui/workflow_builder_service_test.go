package comfyui

import (
	"strings"
	"testing"
)

func universalResolver() *fakeResolver {
	return &fakeResolver{
		components: map[string]string{
			"t5|FLUX":   "t5xxl_fp16.safetensors",
			"vae|FLUX":  "ae.safetensors",
			"clip|FLUX": "clip_l.safetensors",
			"clip|SD3":  "clip_g.safetensors",
			"vae|SDXL":  "sdxl_vae.safetensors",
			"vae|SD1":   "vae-ft-mse-840000-ema-pruned.safetensors",
		},
		vaeFiles: []string{CustomSDConfig.VAEFilename},
	}
}

func standardBuildParams() *WorkflowBuildParams {
	return &WorkflowBuildParams{
		Prompt:      "a beautiful landscape",
		CFG:         ptrFloat(3.5),
		Steps:       ptrInt(20),
		Width:       ptrInt(1024),
		Height:      ptrInt(1024),
		Seed:        ptrInt64(42),
		SamplerName: "euler",
		Scheduler:   "simple",
		Strength:    ptrFloat(0.8),
	}
}

func hasClassType(graph Graph, classType string) bool {
	for _, node := range graph {
		if node != nil && node.ClassType == classType {
			return true
		}
	}
	return false
}

func TestWorkflowBuilderServiceRoutesModels(t *testing.T) {
	tests := []struct {
		name         string
		modelID      string
		modelFile    string
		prepare      func(*WorkflowBuildParams)
		expectClass  string
		expectPrefix string
		dontClass    string
	}{
		{
			name:         "flux dev",
			modelID:      "comfyui/flux-dev",
			modelFile:    "flux1-dev.safetensors",
			expectClass:  "SamplerCustomAdvanced",
			expectPrefix: "LobeChat/%year%-%month%-%day%/FLUX_Dev",
		},
		{
			name:         "flux schnell",
			modelID:      "comfyui/flux-schnell",
			modelFile:    "flux1-schnell.safetensors",
			expectClass:  "KSampler",
			expectPrefix: "LobeChat/%year%-%month%-%day%/FLUX_Schnell",
			dontClass:    "SamplerCustomAdvanced",
		},
		{
			name:         "flux kontext",
			modelID:      "comfyui/flux-kontext-dev",
			modelFile:    "flux1-kontext-dev.safetensors",
			prepare:      func(p *WorkflowBuildParams) { p.ImageURL = "input.png" },
			expectClass:  "LoadImage",
			expectPrefix: "LobeChat/%year%-%month%-%day%/FLUX_Kontext",
		},
		{
			name:         "flux krea uses dev workflow",
			modelID:      "comfyui/flux-krea-dev",
			modelFile:    "flux1-krea-dev.safetensors",
			expectClass:  "SamplerCustomAdvanced",
			expectPrefix: "LobeChat/%year%-%month%-%day%/FLUX_Krea",
		},
		{
			name:         "sd35",
			modelID:      "comfyui/stable-diffusion-35",
			modelFile:    "sd3.5_large.safetensors",
			expectClass:  "TripleCLIPLoader",
			expectPrefix: "LobeChat/%year%-%month%-%day%/SD35",
		},
		{
			name:         "sd35 inclclip uses simple SD",
			modelID:      "comfyui/stable-diffusion-35-inclclip",
			modelFile:    "sd3.5_medium_incl_clips_t5xxlfp8scaled.safetensors",
			expectClass:  "CheckpointLoaderSimple",
			expectPrefix: "LobeChat/%year%-%month%-%day%/SD35",
		},
		{
			name:         "sdxl",
			modelID:      "comfyui/stable-diffusion-xl",
			modelFile:    "sd_xl_base_1.0.safetensors",
			expectClass:  "VAELoader",
			expectPrefix: "LobeChat/%year%-%month%-%day%/SDXL",
		},
		{
			name:         "sd15",
			modelID:      "comfyui/stable-diffusion-15",
			modelFile:    "v1-5-pruned-emaonly.safetensors",
			expectClass:  "EmptyLatentImage",
			expectPrefix: "LobeChat/%year%-%month%-%day%/SD15",
		},
		{
			name:         "custom sd",
			modelID:      "comfyui/stable-diffusion-custom",
			modelFile:    CustomSDConfig.ModelFilename,
			expectClass:  "VAELoader",
			expectPrefix: "LobeChat/%year%-%month%-%day%/CustomSD",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolver := universalResolver()
			service := NewWorkflowBuilderService(WorkflowContext{
				ModelResolver: resolver,
				SeedGenerator: func() int64 { return 777 },
			})
			params := standardBuildParams()
			if test.prepare != nil {
				test.prepare(params)
			}

			detection := DetectModelType(test.modelID)
			if !detection.IsSupported {
				t.Fatalf("detection for %q unsupported: %+v", test.modelID, detection)
			}

			builder, err := service.BuildWorkflow(test.modelID, detection, test.modelFile, params)
			graph := mustGraph(t, builder, err)

			if !hasClassType(graph, test.expectClass) {
				t.Errorf("graph missing class %q (nodes: %v)", test.expectClass, graphIDs(graph))
			}
			if test.dontClass != "" && hasClassType(graph, test.dontClass) {
				t.Errorf("graph unexpectedly contains class %q", test.dontClass)
			}
			for _, nodeID := range []string{"7", "8", "12"} {
				node := graph[nodeID]
				if node == nil {
					continue
				}
				if prefix, ok := node.Inputs["filename_prefix"]; ok && prefix != test.expectPrefix {
					t.Errorf("node %s filename_prefix = %v, want %q", nodeID, prefix, test.expectPrefix)
				}
			}
		})
	}
}

func TestWorkflowBuilderServiceErrors(t *testing.T) {
	service := NewWorkflowBuilderService(WorkflowContext{
		ModelResolver: universalResolver(),
		SeedGenerator: func() int64 { return 1 },
	})

	_, err := service.BuildWorkflow(
		"unknown-model",
		WorkflowDetectionResult{Architecture: ArchitectureUnknown, IsSupported: false},
		"unknown.safetensors",
		standardBuildParams(),
	)
	workflowErr, ok := AsWorkflowError(err)
	if !ok {
		t.Fatalf("expected WorkflowError, got %v", err)
	}
	if workflowErr.Reason != WorkflowReasonUnsupportedModel {
		t.Errorf("reason = %q", workflowErr.Reason)
	}
	if workflowErr.Message != "Unsupported model architecture: unknown" {
		t.Errorf("message = %q", workflowErr.Message)
	}

	_, err = service.BuildWorkflow(
		"weird-model",
		WorkflowDetectionResult{Architecture: "CUSTOM", IsSupported: true, Variant: "weird"},
		"weird.safetensors",
		standardBuildParams(),
	)
	workflowErr, ok = AsWorkflowError(err)
	if !ok {
		t.Fatalf("expected WorkflowError, got %v", err)
	}
	if workflowErr.Reason != WorkflowReasonUnsupportedModel {
		t.Errorf("reason = %q", workflowErr.Reason)
	}
	if !strings.Contains(workflowErr.Message, "No workflow builder found for architecture: CUSTOM, variant: weird") {
		t.Errorf("message = %q", workflowErr.Message)
	}
}

func TestWorkflowBuilderServiceArchitectureFallback(t *testing.T) {
	service := NewWorkflowBuilderService(WorkflowContext{
		ModelResolver: universalResolver(),
		SeedGenerator: func() int64 { return 1 },
	})

	// Empty or unknown variant falls back to the architecture default.
	for _, variant := range []string{"", "not-a-variant"} {
		builder, err := service.BuildWorkflow(
			"flux-custom",
			WorkflowDetectionResult{Architecture: ArchitectureFLUX, IsSupported: true, Variant: variant},
			"flux1-dev.safetensors",
			standardBuildParams(),
		)
		graph := mustGraph(t, builder, err)
		if !hasClassType(graph, "SamplerCustomAdvanced") {
			t.Errorf("FLUX fallback (variant %q) did not use dev workflow", variant)
		}
	}

	if GetWorkflowBuilder(ArchitectureSDXL, "not-a-variant") == nil {
		t.Error("SDXL architecture fallback missing")
	}
	if GetWorkflowBuilder(ArchitectureSD1, "") == nil {
		t.Error("SD1 architecture fallback missing")
	}
	if GetWorkflowBuilder(ArchitectureSD3, "") == nil {
		t.Error("SD3 architecture fallback missing")
	}
	if GetWorkflowBuilder(ArchitectureUnknown, "") != nil {
		t.Error("unknown architecture should not have a builder")
	}
}

func TestVariantWorkflowMapParity(t *testing.T) {
	wantVariants := []string{
		"dev", "schnell", "kontext", "krea",
		"sd35", "sd35-inclclip",
		"sd15-t2i", "sdxl-t2i", "sdxl-i2i", "custom-sd",
	}
	if len(VariantWorkflowMap) != len(wantVariants) {
		t.Fatalf("VariantWorkflowMap size = %d, want %d", len(VariantWorkflowMap), len(wantVariants))
	}
	for _, variant := range wantVariants {
		if VariantWorkflowMap[variant] == nil {
			t.Errorf("variant %q has no builder", variant)
		}
	}
	for _, arch := range []Architecture{ArchitectureFLUX, ArchitectureSD3, ArchitectureSD1, ArchitectureSDXL} {
		if ArchitectureDefaultMap[arch] == nil {
			t.Errorf("architecture %q has no default builder", arch)
		}
	}
}
