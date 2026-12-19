package comfyui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestBaselineGraphGolden compares every workflow builder's serialized graph
// with JSON produced by running the real baseline TypeScript builders through
// @saintno/comfyui-sdk's PromptBuilder (see testdata/baseline_graphs.json).
func TestBaselineGraphGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "baseline_graphs.json"))
	if err != nil {
		t.Fatalf("read baseline fixture: %v", err)
	}
	var baseline map[string]map[string]any
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatalf("decode baseline fixture: %v", err)
	}

	scenarios := map[string]func() Graph{
		"simple_sd_sdxl_t2i": func() Graph {
			builder, err := BuildSimpleSDWorkflow(
				"sd_xl_base_1.0.safetensors",
				&WorkflowBuildParams{
					Prompt: "a beautiful landscape", CFG: ptrFloat(7.5), Steps: ptrInt(20),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(42),
					SamplerName: "euler", Scheduler: "normal",
				},
				&WorkflowContext{
					ModelResolver: &fakeResolver{components: map[string]string{"vae|SDXL": "sdxl_vae.safetensors"}},
					Variant:       "sdxl-t2i",
				},
			)
			return mustGraph(t, builder, err)
		},
		"simple_sd_sdxl_i2i": func() Graph {
			builder, err := BuildSimpleSDWorkflow(
				"sd_xl_refiner_1.0.safetensors",
				&WorkflowBuildParams{
					Prompt: "make it snowy", ImageURL: "input.png", Strength: ptrFloat(0.75),
					CFG: ptrFloat(7.5), Steps: ptrInt(20), Seed: ptrInt64(5),
				},
				&WorkflowContext{
					ModelResolver: &fakeResolver{components: map[string]string{"vae|SDXL": "sdxl_vae.safetensors"}},
					Variant:       "sdxl-i2i",
				},
			)
			return mustGraph(t, builder, err)
		},
		"simple_sd_sd35_inclclip": func() Graph {
			builder, err := BuildSimpleSDWorkflow(
				"sd3.5_medium_incl_clips_t5xxlfp8scaled.safetensors",
				&WorkflowBuildParams{
					Prompt: "sd3", CFG: ptrFloat(4), Steps: ptrInt(20),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(1),
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "sd35-inclclip"},
			)
			return mustGraph(t, builder, err)
		},
		"simple_sd_custom": func() Graph {
			builder, err := BuildSimpleSDWorkflow(
				CustomSDConfig.ModelFilename,
				&WorkflowBuildParams{
					Prompt: "custom", CFG: ptrFloat(7), Steps: ptrInt(25),
					Width: ptrInt(768), Height: ptrInt(768), Seed: ptrInt64(1),
				},
				&WorkflowContext{
					ModelResolver: &fakeResolver{vaeFiles: []string{CustomSDConfig.VAEFilename}},
					Variant:       "custom-sd",
				},
			)
			return mustGraph(t, builder, err)
		},
		"sd35_triple": func() Graph {
			builder, err := BuildSD35Workflow(
				"sd3.5_large.safetensors",
				&WorkflowBuildParams{
					Prompt: "futuristic city", CFG: ptrFloat(4.5), Steps: ptrInt(28),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(55),
					SamplerName: "euler", Scheduler: "sgm_uniform",
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "sd35"},
			)
			return mustGraph(t, builder, err)
		},
		"sd35_dual": func() Graph {
			resolver := &fakeResolver{components: map[string]string{
				"clip|FLUX": "clip_l.safetensors",
				"clip|SD3":  "clip_g.safetensors",
			}}
			builder, err := BuildSD35Workflow(
				"sd3.5_large.safetensors",
				&WorkflowBuildParams{Prompt: "dual", CFG: ptrFloat(4.5), Seed: ptrInt64(1)},
				&WorkflowContext{ModelResolver: resolver, Variant: "sd35"},
			)
			return mustGraph(t, builder, err)
		},
		"flux_dev": func() Graph {
			builder, err := BuildFluxDevWorkflow(
				"flux1-dev.safetensors",
				&WorkflowBuildParams{
					Prompt: "a cat, photorealistic", CFG: ptrFloat(3.5), Steps: ptrInt(20),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(1234),
					SamplerName: "euler", Scheduler: "simple",
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "dev"},
			)
			return mustGraph(t, builder, err)
		},
		"flux_dev_fp8": func() Graph {
			builder, err := BuildFluxDevWorkflow(
				"flux1-dev-fp8-e4m3fn.safetensors",
				&WorkflowBuildParams{
					Prompt: "fp8", CFG: ptrFloat(3.5), Steps: ptrInt(20),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(1),
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "dev"},
			)
			return mustGraph(t, builder, err)
		},
		"flux_schnell": func() Graph {
			builder, err := BuildFluxSchnellWorkflow(
				"flux1-schnell.safetensors",
				&WorkflowBuildParams{
					Prompt: "a dog, high quality", CFG: ptrFloat(1), Steps: ptrInt(4),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(7),
					SamplerName: "euler", Scheduler: "simple",
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "schnell"},
			)
			return mustGraph(t, builder, err)
		},
		"flux_kontext_t2i": func() Graph {
			builder, err := BuildFluxKontextWorkflow(
				"flux1-kontext-dev.safetensors",
				&WorkflowBuildParams{
					Prompt: "a castle", CFG: ptrFloat(3.5), Steps: ptrInt(28),
					Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(9),
					Strength: ptrFloat(0.85),
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "kontext"},
			)
			return mustGraph(t, builder, err)
		},
		"flux_kontext_i2i": func() Graph {
			builder, err := BuildFluxKontextWorkflow(
				"flux1-kontext-dev.safetensors",
				&WorkflowBuildParams{
					Prompt: "transform this image", ImageURL: "input.png", CFG: ptrFloat(3.5),
					Steps: ptrInt(28), Seed: ptrInt64(9), Strength: ptrFloat(0.85),
				},
				&WorkflowContext{ModelResolver: universalResolver(), Variant: "kontext"},
			)
			return mustGraph(t, builder, err)
		},
	}

	for name, build := range scenarios {
		t.Run(name, func(t *testing.T) {
			want, ok := baseline[name]
			if !ok {
				t.Fatalf("baseline fixture missing scenario %q", name)
			}
			got := marshalToAny(t, build()).(map[string]any)
			if !reflect.DeepEqual(got, want) {
				gotJSON, _ := json.MarshalIndent(got, "", "  ")
				wantJSON, _ := json.MarshalIndent(want, "", "  ")
				t.Errorf("graph differs from baseline\n--- got ---\n%s\n--- want ---\n%s", gotJSON, wantJSON)
			}
		})
	}
}
