package comfyui

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParameterMappingDefaultsAndBoundaries(t *testing.T) {
	type modelCase struct {
		name    string
		model   string
		params  *WorkflowBuildParams
		nodeID  string
		field   string
		wantVal any
	}

	cases := []modelCase{
		{
			name:  "flux dev defaults",
			model: "flux1-dev.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "defaults", CFG: ptrFloat(3.5), Steps: ptrInt(20),
				Width: ptrInt(1024), Height: ptrInt(1024),
				SamplerName: "euler", Scheduler: "simple", Seed: ptrInt64(1),
			},
			nodeID: "9", field: "steps", wantVal: 20,
		},
		{
			name:  "flux dev min cfg",
			model: "flux1-dev.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "min", CFG: ptrFloat(1), Steps: ptrInt(10),
				Width: ptrInt(512), Height: ptrInt(512), Seed: ptrInt64(1),
			},
			nodeID: "6", field: "guidance", wantVal: 1.0,
		},
		{
			name:  "flux dev max cfg and steps",
			model: "flux1-dev.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "max", CFG: ptrFloat(30), Steps: ptrInt(50),
				Width: ptrInt(2048), Height: ptrInt(2048), Seed: ptrInt64(1),
			},
			nodeID: "9", field: "steps", wantVal: 50,
		},
		{
			name:  "flux schnell minimum steps",
			model: "flux1-schnell.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "schnell", CFG: ptrFloat(1), Steps: ptrInt(1),
				Width: ptrInt(512), Height: ptrInt(512), Seed: ptrInt64(1),
			},
			nodeID: "6", field: "steps", wantVal: 1,
		},
		{
			name:  "flux schnell maximum steps",
			model: "flux1-schnell.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "schnell", CFG: ptrFloat(1), Steps: ptrInt(4),
				Width: ptrInt(1536), Height: ptrInt(1536), Seed: ptrInt64(1),
			},
			nodeID: "6", field: "steps", wantVal: 4,
		},
		{
			name:  "flux kontext strength boundary",
			model: "flux1-kontext-dev.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "edit", ImageURL: "input.png", CFG: ptrFloat(3.5),
				Steps: ptrInt(28), Strength: ptrFloat(0.05), Seed: ptrInt64(1),
			},
			nodeID: "9", field: "denoise", wantVal: 0.05,
		},
		{
			name:  "sd35 defaults",
			model: "sd3.5_large.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "sd35", CFG: ptrFloat(4), Steps: ptrInt(20),
				Width: ptrInt(1024), Height: ptrInt(1024),
				SamplerName: "euler", Scheduler: "sgm_uniform", Seed: ptrInt64(1),
			},
			nodeID: "6", field: "scheduler", wantVal: "sgm_uniform",
		},
		{
			name:  "sd15 defaults",
			model: "v1-5-pruned-emaonly.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "sd15", CFG: ptrFloat(7), Steps: ptrInt(25),
				Width: ptrInt(512), Height: ptrInt(512),
				SamplerName: "euler", Scheduler: "normal", Seed: ptrInt64(1),
			},
			nodeID: "5", field: "cfg", wantVal: 7.0,
		},
		{
			name:  "sdxl defaults",
			model: "sd_xl_base_1.0.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "sdxl", CFG: ptrFloat(8), Steps: ptrInt(30),
				Width: ptrInt(1024), Height: ptrInt(1024),
				SamplerName: "euler", Scheduler: "normal", Seed: ptrInt64(1),
			},
			nodeID: "5", field: "steps", wantVal: 30,
		},
		{
			name:  "sdxl max cfg",
			model: "sd_xl_base_1.0.safetensors",
			params: &WorkflowBuildParams{
				Prompt: "sdxl", CFG: ptrFloat(20), Steps: ptrInt(50),
				Width: ptrInt(2048), Height: ptrInt(2048), Seed: ptrInt64(1),
			},
			nodeID: "5", field: "cfg", wantVal: 20.0,
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			service := NewWorkflowBuilderService(WorkflowContext{
				ModelResolver: universalResolver(),
				SeedGenerator: func() int64 { return 777 },
			})
			detection := DetectModelType(test.model)
			builder, err := service.BuildWorkflow(test.model, detection, test.model, test.params)
			graph := mustGraph(t, builder, err)
			assertInput(t, graph, test.nodeID, test.field, test.wantVal)
		})
	}
}

func TestCFGScaleAliasAndPrecedence(t *testing.T) {
	ctx := &WorkflowContext{ModelResolver: universalResolver(), SeedGenerator: func() int64 { return 1 }}

	builder, err := BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt: "cfgScale", CFGScale: ptrFloat(5.5), Steps: ptrInt(20), Seed: ptrInt64(1),
	}, ctx)
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "5", "guidance", 5.5)
	assertInput(t, graph, "6", "guidance", 5.5)

	builder, err = BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt: "both", CFG: ptrFloat(2.5), CFGScale: ptrFloat(9.5), Steps: ptrInt(20), Seed: ptrInt64(1),
	}, ctx)
	graph = mustGraph(t, builder, err)
	assertInput(t, graph, "6", "guidance", 2.5)

	var params WorkflowBuildParams
	if params.CFGValue() != nil {
		t.Error("nil params should have nil CFG")
	}
}

func TestAspectRatioIsNotInjectedIntoGraph(t *testing.T) {
	ctx := &WorkflowContext{ModelResolver: universalResolver(), SeedGenerator: func() int64 { return 1 }}
	builder, err := BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt:      "aspect",
		CFG:         ptrFloat(3.5),
		Steps:       ptrInt(20),
		Width:       ptrInt(1024),
		Height:      ptrInt(1024),
		AspectRatio: "16:9",
		Seed:        ptrInt64(1),
	}, ctx)
	graph := mustGraph(t, builder, err)

	data, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "aspectRatio") {
		t.Errorf("aspectRatio leaked into graph: %s", data)
	}
	assertInput(t, graph, "7", "width", 1024)
	assertInput(t, graph, "7", "height", 1024)
}

func TestNegativePromptAcceptedButBaselineUsesDefault(t *testing.T) {
	ctx := &WorkflowContext{ModelResolver: universalResolver(), SeedGenerator: func() int64 { return 1 }}
	params := &WorkflowBuildParams{
		Prompt:         "positive",
		NegativePrompt: "low quality, blurry",
		CFG:            ptrFloat(7),
		Steps:          ptrInt(20),
		Width:          ptrInt(1024),
		Height:         ptrInt(1024),
		Seed:           ptrInt64(1),
	}
	builder, err := BuildSimpleSDWorkflow("sd_xl_base_1.0.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "3", "text", DefaultNegativePrompt)

	builder, err = BuildSD35Workflow("sd3.5_large.safetensors", params, ctx)
	graph = mustGraph(t, builder, err)
	assertInput(t, graph, "4", "text", DefaultNegativePrompt)
}

func TestAllRegisteredModelsRouteAndBuild(t *testing.T) {
	resolver := universalResolver()
	service := NewWorkflowBuilderService(WorkflowContext{
		ModelResolver: resolver,
		SeedGenerator: func() int64 { return 777 },
	})

	for _, modelName := range GetAllModelNames() {
		detection := DetectModelType(modelName)
		if !detection.IsSupported {
			t.Errorf("model %q detected as unsupported", modelName)
			continue
		}
		if builder := GetWorkflowBuilder(detection.Architecture, detection.Variant); builder == nil {
			t.Errorf("model %q has no builder (arch=%s variant=%s)", modelName, detection.Architecture, detection.Variant)
			continue
		}

		params := &WorkflowBuildParams{
			Prompt:      "coverage",
			CFG:         ptrFloat(3.5),
			Steps:       ptrInt(20),
			Width:       ptrInt(1024),
			Height:      ptrInt(1024),
			Seed:        ptrInt64(42),
			SamplerName: "euler",
			Scheduler:   "simple",
			Strength:    ptrFloat(0.8),
			ImageURL:    "input.png",
		}
		builder, err := service.BuildWorkflow(modelName, detection, modelName, params)
		if err != nil {
			t.Errorf("model %q build failed: %v", modelName, err)
			continue
		}
		graph := mustGraph(t, builder, err)
		if len(graph) == 0 {
			t.Errorf("model %q produced empty graph", modelName)
		}
	}

	for modelID := range ModelIDVariantMap {
		detection := DetectModelType(modelID)
		if !detection.IsSupported {
			t.Errorf("model ID %q detected as unsupported", modelID)
			continue
		}
		if builder := GetWorkflowBuilder(detection.Architecture, detection.Variant); builder == nil {
			t.Errorf("model ID %q has no builder (arch=%s variant=%s)", modelID, detection.Architecture, detection.Variant)
		}
	}
}

func TestSeedGenerationAndInjection(t *testing.T) {
	if MaxSeed != 2147483647 {
		t.Errorf("MaxSeed = %d", MaxSeed)
	}
	if got := GenerateUniqueSeeds(0); len(got) != 0 {
		t.Errorf("GenerateUniqueSeeds(0) = %v", got)
	}
	seeds := GenerateUniqueSeeds(100)
	if len(seeds) != 100 {
		t.Fatalf("seeds length = %d", len(seeds))
	}
	seen := make(map[int64]struct{}, len(seeds))
	for _, seed := range seeds {
		if seed < 0 || seed > MaxSeed {
			t.Errorf("seed %d out of range", seed)
		}
		if _, dup := seen[seed]; dup {
			t.Errorf("duplicate seed %d", seed)
		}
		seen[seed] = struct{}{}
	}

	ctx := &WorkflowContext{
		ModelResolver: universalResolver(),
		SeedGenerator: func() int64 { return 31415 },
	}
	builder, err := BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt: "generated", Steps: ptrInt(20),
	}, ctx)
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "13", "noise_seed", int64(31415))

	builder, err = BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt: "explicit zero", Steps: ptrInt(20), Seed: ptrInt64(0),
	}, ctx)
	graph = mustGraph(t, builder, err)
	assertInput(t, graph, "13", "noise_seed", int64(0))

	// With no injected generator, a valid 31-bit seed is generated.
	builder, err = BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt: "random", Steps: ptrInt(20),
	}, &WorkflowContext{ModelResolver: universalResolver()})
	graph = mustGraph(t, builder, err)
	seed := graph["13"].Inputs["noise_seed"].(int64)
	if seed < 0 || seed > MaxSeed {
		t.Errorf("generated seed = %d", seed)
	}
}

func TestSerializedGraphShapeForFluxDev(t *testing.T) {
	ctx := &WorkflowContext{ModelResolver: universalResolver(), Variant: "dev", SeedGenerator: func() int64 { return 1 }}
	builder, err := BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{
		Prompt: "shape", CFG: ptrFloat(3.5), Steps: ptrInt(20),
		Width: ptrInt(1024), Height: ptrInt(1024), Seed: ptrInt64(42),
		SamplerName: "euler", Scheduler: "simple",
	}, ctx)
	graph := mustGraph(t, builder, err)

	serialized := marshalToAny(t, graph).(map[string]any)
	for id, rawNode := range serialized {
		node, ok := rawNode.(map[string]any)
		if !ok {
			t.Fatalf("node %q is not an object", id)
		}
		for _, key := range []string{"_meta", "class_type", "inputs"} {
			if _, exists := node[key]; !exists {
				t.Errorf("node %q missing key %q", id, key)
			}
		}
		meta := node["_meta"].(map[string]any)
		if _, exists := meta["title"]; !exists {
			t.Errorf("node %q missing _meta.title", id)
		}
	}

	node10 := serialized["10"].(map[string]any)
	inputs := node10["inputs"].(map[string]any)
	wantLinks := map[string][]any{
		"guider":       {"14", float64(0)},
		"latent_image": {"7", float64(0)},
		"noise":        {"13", float64(0)},
		"sampler":      {"8", float64(0)},
		"sigmas":       {"9", float64(0)},
	}
	for field, want := range wantLinks {
		if !reflect.DeepEqual(inputs[field], want) {
			t.Errorf("node 10 input %q = %#v, want %#v", field, inputs[field], want)
		}
	}

	// The serialized JSON can be decoded back into a Graph.
	data, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded Graph
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded) != len(graph) || decoded["12"].ClassType != "SaveImage" {
		t.Errorf("decoded graph mismatch")
	}
}
