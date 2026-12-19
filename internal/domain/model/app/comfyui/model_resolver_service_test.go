package comfyui

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func nodeDefsForTest(checkpoints, loras, vaes, clips []string) map[string]any {
	defs := map[string]any{}
	if checkpoints != nil {
		defs["CheckpointLoaderSimple"] = map[string]any{
			"input": map[string]any{"required": map[string]any{
				"ckpt_name": []any{toAnySlice(checkpoints)},
			}},
		}
	}
	if loras != nil {
		defs["LoraLoader"] = map[string]any{
			"input": map[string]any{"required": map[string]any{
				"lora_name": []any{toAnySlice(loras)},
			}},
		}
	}
	if vaes != nil {
		defs["VAELoader"] = map[string]any{
			"input": map[string]any{"required": map[string]any{
				"vae_name": []any{toAnySlice(vaes)},
			}},
		}
	}
	if clips != nil {
		defs["CLIPLoader"] = map[string]any{
			"input": map[string]any{"required": map[string]any{
				"clip_name": []any{toAnySlice(clips)},
			}},
		}
	}
	return defs
}

func toAnySlice(values []string) []any {
	result := make([]any, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}

func newNodeDefsTestServer(
	t *testing.T,
	nodeDefs map[string]any,
	requests *atomic.Int64,
) string {
	t.Helper()
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if requests != nil {
			requests.Add(1)
		}
		switch {
		case request.URL.Path == "/object_info":
			writeJSON(t, writer, http.StatusOK, nodeDefs)
		case strings.HasPrefix(request.URL.Path, "/object_info/"):
			nodeName := strings.TrimPrefix(request.URL.Path, "/object_info/")
			writeJSON(t, writer, http.StatusOK, map[string]any{nodeName: nodeDefs[nodeName]})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	return server.URL
}

func TestModelResolverResolvesMappedVariantByPriority(t *testing.T) {
	nodeDefs := nodeDefsForTest(
		[]string{
			"flux1-dev.safetensors",
			"flux1-schnell.safetensors",
			"flux.1-lite-8B.safetensors",
		},
		nil, nil, nil,
	)
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	result, err := resolver.ValidateModel(context.Background(), "comfyui/flux-dev")
	if err != nil {
		t.Fatalf("ValidateModel error = %v", err)
	}
	if !result.Exists || result.ActualFileName != "flux1-dev.safetensors" {
		t.Fatalf("result = %+v", result)
	}

	resolved, err := resolver.ResolveModelFileName(context.Background(), "flux-schnell")
	if err != nil {
		t.Fatalf("ResolveModelFileName error = %v", err)
	}
	if resolved != "flux1-schnell.safetensors" {
		t.Errorf("resolved = %q", resolved)
	}

	// When the priority-1 file is absent, the next available variant model wins.
	withoutDev := nodeDefsForTest([]string{"flux.1-lite-8B.safetensors"}, nil, nil, nil)
	client = newTestClient(t, newNodeDefsTestServer(t, withoutDev, nil))
	resolver = NewModelResolverService(client)
	result, err = resolver.ValidateModel(context.Background(), "flux-dev")
	if err != nil {
		t.Fatalf("fallback ValidateModel error = %v", err)
	}
	if result.ActualFileName != "flux.1-lite-8B.safetensors" {
		t.Errorf("fallback file = %q", result.ActualFileName)
	}
}

func TestModelResolverDirectRegistryAndFilenameFallback(t *testing.T) {
	// Registered checkpoint names resolve directly without requiring /object_info.
	nodeDefs := nodeDefsForTest([]string{}, nil, nil, nil)
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	result, err := resolver.ValidateModel(context.Background(), "flux1-dev.safetensors")
	if err != nil {
		t.Fatalf("registry model ValidateModel error = %v", err)
	}
	if result.ActualFileName != "flux1-dev.safetensors" {
		t.Errorf("actual = %q", result.ActualFileName)
	}

	// A filename-formatted model that is not in the registry is checked on the server.
	_, err = resolver.ValidateModel(context.Background(), "custom_test_model.safetensors")
	if err == nil {
		t.Fatal("expected missing model error")
	}
	resolverErr, ok := AsModelResolverError(err)
	if !ok {
		t.Fatalf("error = %T, want *ModelResolverError", err)
	}
	if resolverErr.Reason != ModelResolverReasonModelNotFound {
		t.Errorf("reason = %q", resolverErr.Reason)
	}
	if resolverErr.Message != "Model not found: , please install one first." {
		t.Errorf("message = %q", resolverErr.Message)
	}

	withCustom := nodeDefsForTest([]string{"custom_test_model.safetensors"}, nil, nil, nil)
	client = newTestClient(t, newNodeDefsTestServer(t, withCustom, nil))
	resolver = NewModelResolverService(client)
	result, err = resolver.ValidateModel(context.Background(), "custom_test_model.safetensors")
	if err != nil {
		t.Fatalf("server filename ValidateModel error = %v", err)
	}
	if result.ActualFileName != "custom_test_model.safetensors" {
		t.Errorf("actual = %q", result.ActualFileName)
	}
}

func TestModelResolverCustomSD(t *testing.T) {
	nodeDefs := nodeDefsForTest(
		[]string{
			CustomSDConfig.ModelFilename,
			"sd3.5_large.safetensors",
		},
		nil, nil, nil,
	)
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	for _, modelID := range []string{"stable-diffusion-custom", "stable-diffusion-custom-refiner"} {
		resolved, err := resolver.ResolveModelFileName(context.Background(), modelID)
		if err != nil {
			t.Fatalf("ResolveModelFileName(%s) error = %v", modelID, err)
		}
		if resolved != CustomSDConfig.ModelFilename {
			t.Errorf("ResolveModelFileName(%s) = %q", modelID, resolved)
		}
	}

	missing := nodeDefsForTest([]string{"sd3.5_large.safetensors"}, nil, nil, nil)
	client = newTestClient(t, newNodeDefsTestServer(t, missing, nil))
	resolver = NewModelResolverService(client)
	resolved, err := resolver.ResolveModelFileName(context.Background(), "stable-diffusion-custom")
	if err != nil {
		t.Fatalf("missing custom SD error = %v", err)
	}
	if resolved != "" {
		t.Errorf("missing custom SD resolved = %q, want empty", resolved)
	}
}

func TestModelResolverValidateModelErrorDetails(t *testing.T) {
	nodeDefs := nodeDefsForTest([]string{}, nil, nil, nil)
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	_, err := resolver.ValidateModel(context.Background(), "comfyui/flux-schnell")
	resolverErr, ok := AsModelResolverError(err)
	if !ok {
		t.Fatalf("error = %T, want *ModelResolverError", err)
	}
	if resolverErr.Message != "Model not found: flux1-schnell.safetensors, please install one first." {
		t.Errorf("message = %q", resolverErr.Message)
	}
	if resolverErr.Details["modelId"] != "comfyui/flux-schnell" ||
		resolverErr.Details["variant"] != "schnell" {
		t.Errorf("details = %#v", resolverErr.Details)
	}
	expected, _ := resolverErr.Details["expectedFiles"].([]string)
	if len(expected) == 0 || expected[0] != "flux1-schnell.safetensors" {
		t.Errorf("expectedFiles = %#v", resolverErr.Details["expectedFiles"])
	}

	_, err = resolver.ValidateModel(context.Background(), "comfyui/unknown-model")
	resolverErr, _ = AsModelResolverError(err)
	if resolverErr == nil || resolverErr.Message != "Model not found: , please install one first." {
		t.Fatalf("unknown model error = %v", err)
	}
	if resolverErr.Details["variant"] != nil {
		t.Errorf("unknown variant = %#v, want nil", resolverErr.Details["variant"])
	}
}

func TestModelResolverCachesResolutionTTL(t *testing.T) {
	var requests atomic.Int64
	nodeDefs := nodeDefsForTest([]string{"custom_test_model.safetensors"}, nil, nil, nil)
	baseURL := newNodeDefsTestServer(t, nodeDefs, &requests)
	now := time.Unix(1_700_000_000, 0)
	client := newTestClient(t, baseURL, func(options *ClientOptions) {
		options.Now = func() time.Time { return now }
	})
	resolver := NewModelResolverService(client, ModelResolverOptions{
		CacheTTL: time.Minute,
		Now:      func() time.Time { return now },
	})

	for i := 0; i < 2; i++ {
		resolved, err := resolver.ResolveModelFileName(context.Background(), "custom_test_model.safetensors")
		if err != nil || resolved != "custom_test_model.safetensors" {
			t.Fatalf("resolve %d = %q, %v", i, resolved, err)
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("requests within TTL = %d, want 1", requests.Load())
	}

	now = now.Add(61 * time.Second)
	if _, err := resolver.ResolveModelFileName(context.Background(), "custom_test_model.safetensors"); err != nil {
		t.Fatalf("resolve after TTL error = %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests after TTL = %d, want 2", requests.Load())
	}
}

func TestModelResolverUnregisteredUnknownReturnsEmpty(t *testing.T) {
	nodeDefs := nodeDefsForTest([]string{"sd3.5_large.safetensors"}, nil, nil, nil)
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	resolved, err := resolver.ResolveModelFileName(context.Background(), "nonexistent-model")
	if err != nil {
		t.Fatalf("ResolveModelFileName error = %v", err)
	}
	if resolved != "" {
		t.Errorf("resolved = %q, want empty", resolved)
	}
}

func TestModelResolverAvailableVAEAndComponents(t *testing.T) {
	nodeDefs := map[string]any{
		"VAELoader": map[string]any{
			"input": map[string]any{"required": map[string]any{
				"vae_name": []any{[]any{"vae1.safetensors", "vae2.safetensors"}},
			}},
		},
		"CheckpointLoaderSimple": map[string]any{
			"input": map[string]any{"required": map[string]any{
				"ckpt_name": []any{[]any{"model1.safetensors", "model2.safetensors"}},
			}},
		},
	}
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	vaes, err := resolver.GetAvailableVAEFiles()
	if err != nil {
		t.Fatalf("GetAvailableVAEFiles error = %v", err)
	}
	if len(vaes) != 2 || vaes[0] != "vae1.safetensors" || vaes[1] != "vae2.safetensors" {
		t.Fatalf("vaes = %#v", vaes)
	}
	components, err := resolver.GetAvailableComponentFiles(
		context.Background(),
		"CheckpointLoaderSimple",
		"ckpt_name",
	)
	if err != nil {
		t.Fatalf("GetAvailableComponentFiles error = %v", err)
	}
	if len(components) != 2 || components[0] != "model1.safetensors" {
		t.Fatalf("components = %#v", components)
	}
}

func TestModelResolverAvailableVAEEdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		nodeDefs map[string]any
	}{
		{"missing node", map[string]any{}},
		{"missing input", map[string]any{"VAELoader": map[string]any{}}},
		{"missing required", map[string]any{"VAELoader": map[string]any{"input": map[string]any{}}}},
		{
			"missing vae_name",
			map[string]any{"VAELoader": map[string]any{"input": map[string]any{"required": map[string]any{}}}},
		},
		{
			"non-array value",
			map[string]any{"VAELoader": map[string]any{"input": map[string]any{"required": map[string]any{
				"vae_name": []any{map[string]any{}},
			}}}},
		},
		{
			"string value",
			map[string]any{"VAELoader": map[string]any{"input": map[string]any{"required": map[string]any{
				"vae_name": []any{"not-an-array"},
			}}}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, newNodeDefsTestServer(t, test.nodeDefs, nil))
			resolver := NewModelResolverService(client)
			vaes, err := resolver.GetAvailableVAEFiles()
			if err != nil {
				t.Fatalf("GetAvailableVAEFiles error = %v", err)
			}
			if len(vaes) != 0 {
				t.Fatalf("vaes = %#v, want empty", vaes)
			}
		})
	}
}

func TestModelResolverGetOptimalComponentPriority(t *testing.T) {
	nodeDefs := map[string]any{
		"CLIPLoader": map[string]any{
			"input": map[string]any{"required": map[string]any{
				"clip_name": []any{[]any{
					"clip_l.safetensors",
					"clip_g.safetensors",
					"t5xxl_fp8_e4m3fn.safetensors",
				}},
			}},
		},
		"VAELoader": map[string]any{
			"input": map[string]any{"required": map[string]any{
				"vae_name": []any{[]any{"sd_xl_base_1.0_0.9vae.safetensors"}},
			}},
		},
	}
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)

	component, err := resolver.GetOptimalComponent(ComponentTypeCLIP, ModelFamilyFLUX)
	if err != nil {
		t.Fatalf("GetOptimalComponent clip error = %v", err)
	}
	if component != "clip_l.safetensors" {
		t.Errorf("clip = %q", component)
	}
	t5, err := resolver.GetOptimalComponentContext(context.Background(), ComponentTypeT5, ModelFamilyFLUX)
	if err != nil {
		t.Fatalf("GetOptimalComponent t5 error = %v", err)
	}
	if t5 != "t5xxl_fp8_e4m3fn.safetensors" {
		t.Errorf("t5 = %q", t5)
	}
	vae, err := resolver.GetOptimalComponentContext(context.Background(), ComponentTypeVAE, ModelFamilySDXL)
	if err != nil {
		t.Fatalf("GetOptimalComponent vae error = %v", err)
	}
	if vae != "sd_xl_base_1.0_0.9vae.safetensors" {
		t.Errorf("vae = %q", vae)
	}

	missing, err := resolver.GetOptimalComponentContext(context.Background(), ComponentTypeVAE, ModelFamilyFLUX)
	if err != nil {
		t.Fatalf("GetOptimalComponent missing error = %v", err)
	}
	if missing != "" {
		t.Errorf("missing = %q, want empty", missing)
	}
	unknown, err := resolver.GetOptimalComponentContext(context.Background(), "unknown", ModelFamilyFLUX)
	if err != nil || unknown != "" {
		t.Errorf("unknown = %q, %v", unknown, err)
	}
}

func TestModelResolverWiresIntoWorkflowBuilder(t *testing.T) {
	nodeDefs := nodeDefsForTest(
		[]string{"flux1-dev.safetensors"},
		nil,
		[]string{"ae.safetensors"},
		[]string{"clip_l.safetensors", "t5xxl_fp16.safetensors"},
	)
	client := newTestClient(t, newNodeDefsTestServer(t, nodeDefs, nil))
	resolver := NewModelResolverService(client)
	builder := NewWorkflowBuilderService(WorkflowContext{
		ModelResolver: resolver,
		SeedGenerator: func() int64 { return 7 },
	})

	detection := DetectModelType("flux1-dev.safetensors")
	if !detection.IsSupported || detection.Architecture != ArchitectureFLUX {
		t.Fatalf("detection = %+v", detection)
	}
	workflow, err := builder.BuildWorkflow(
		"comfyui/flux-dev",
		detection,
		"flux1-dev.safetensors",
		&WorkflowBuildParams{
			Prompt: "integration test",
			CFG:    ptrFloat(3.5),
			Steps:  ptrInt(20),
			Width:  ptrInt(1024),
			Height: ptrInt(1024),
		},
	)
	if err != nil {
		t.Fatalf("BuildWorkflow error = %v", err)
	}
	graph := mustGraph(t, workflow, nil)
	dual, ok := graph["1"]
	if !ok {
		t.Fatalf("nodes = %v", graphIDs(graph))
	}
	if dual.Inputs["clip_name1"] != "t5xxl_fp16.safetensors" ||
		dual.Inputs["clip_name2"] != "clip_l.safetensors" {
		t.Errorf("resolved clip inputs = %#v", dual.Inputs)
	}
}
