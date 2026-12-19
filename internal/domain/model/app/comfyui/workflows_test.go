package comfyui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestBuildSimpleSDWorkflowTextToImageSDXL(t *testing.T) {
	resolver := &fakeResolver{
		components: map[string]string{"vae|SDXL": "sdxl_vae.safetensors"},
	}
	ctx := &WorkflowContext{
		ModelResolver: resolver,
		Variant:       "sdxl-t2i",
		SeedGenerator: func() int64 { return 777 },
	}
	params := &WorkflowBuildParams{
		Prompt:      "a beautiful landscape",
		CFG:         ptrFloat(7.5),
		Steps:       ptrInt(20),
		Width:       ptrInt(1024),
		Height:      ptrInt(1024),
		Seed:        ptrInt64(42),
		SamplerName: "euler",
		Scheduler:   "normal",
	}

	builder, err := BuildSimpleSDWorkflow("sd_xl_base_1.0.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)

	assertNodeCount(t, graph, 8)
	assertNode(t, graph, "1", "Load Checkpoint", "CheckpointLoaderSimple")
	assertInput(t, graph, "1", "ckpt_name", "sd_xl_base_1.0.safetensors")
	assertNode(t, graph, "2", "Positive Prompt", "CLIPTextEncode")
	assertLink(t, graph, "2", "clip", "1", 1)
	assertInput(t, graph, "2", "text", "a beautiful landscape")
	assertNode(t, graph, "3", "Negative Prompt", "CLIPTextEncode")
	assertInput(t, graph, "3", "text", DefaultNegativePrompt)
	assertNode(t, graph, "4", "Empty Latent", "EmptyLatentImage")
	assertInput(t, graph, "4", "batch_size", 1)
	assertInput(t, graph, "4", "width", 1024)
	assertInput(t, graph, "4", "height", 1024)
	assertNode(t, graph, "5", "KSampler", "KSampler")
	assertInput(t, graph, "5", "cfg", 7.5)
	assertInput(t, graph, "5", "denoise", float64(1))
	assertLink(t, graph, "5", "latent_image", "4", 0)
	assertLink(t, graph, "5", "model", "1", 0)
	assertLink(t, graph, "5", "negative", "3", 0)
	assertLink(t, graph, "5", "positive", "2", 0)
	assertInput(t, graph, "5", "sampler_name", "euler")
	assertInput(t, graph, "5", "scheduler", "normal")
	assertInput(t, graph, "5", "seed", int64(42))
	assertInput(t, graph, "5", "steps", 20)
	assertNode(t, graph, "6", "VAE Decode", "VAEDecode")
	assertLink(t, graph, "6", "samples", "5", 0)
	assertLink(t, graph, "6", "vae", "VAE_LOADER", 0)
	assertNode(t, graph, "7", "Save Image", "SaveImage")
	assertInput(t, graph, "7", "filename_prefix", "LobeChat/%year%-%month%-%day%/SDXL")
	assertLink(t, graph, "7", "images", "6", 0)
	assertNode(t, graph, "VAE_LOADER", "VAE Loader", "VAELoader")
	assertInput(t, graph, "VAE_LOADER", "vae_name", "sdxl_vae.safetensors")

	if len(resolver.calls) != 1 || resolver.calls[0] != "vae:SDXL" {
		t.Errorf("resolver calls = %v", resolver.calls)
	}
}

func TestBuildSimpleSDWorkflowImageToImage(t *testing.T) {
	resolver := &fakeResolver{
		components: map[string]string{"vae|SDXL": "sdxl_vae.safetensors"},
	}
	ctx := &WorkflowContext{
		ModelResolver: resolver,
		Variant:       "sdxl-i2i",
		SeedGenerator: func() int64 { return 777 },
	}
	params := &WorkflowBuildParams{
		Prompt:   "make it snowy",
		ImageURL: "input.png",
		Strength: ptrFloat(0.75),
		CFG:      ptrFloat(7.5),
		Steps:    ptrInt(20),
		Seed:     ptrInt64(5),
	}

	builder, err := BuildSimpleSDWorkflow("sd_xl_refiner_1.0.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)

	assertNodeCount(t, graph, 9)
	if _, ok := graph["4"]; ok {
		t.Error("i2i mode must not contain EmptyLatentImage node 4")
	}
	assertLink(t, graph, "5", "latent_image", "9", 0)
	assertInput(t, graph, "5", "denoise", 0.75)
	assertNode(t, graph, "8", "Load Input Image", "LoadImage")
	assertInput(t, graph, "8", "image", "input.png")
	assertNode(t, graph, "9", "VAE Encode Input", "VAEEncode")
	assertLink(t, graph, "9", "pixels", "8", 0)
	assertLink(t, graph, "9", "vae", "VAE_LOADER", 0)
	assertLink(t, graph, "6", "vae", "VAE_LOADER", 0)
	assertInput(t, graph, "7", "filename_prefix", "LobeChat/%year%-%month%-%day%/SDXL")
}

func TestBuildSimpleSDWorkflowImageURLsArrayAndLegacyInputImage(t *testing.T) {
	resolver := &fakeResolver{components: map[string]string{"vae|SDXL": "sdxl_vae.safetensors"}}
	ctx := &WorkflowContext{ModelResolver: resolver}

	// imageUrls[0] selects i2i mode.
	builder, err := BuildSimpleSDWorkflow("sd_xl_base_1.0.safetensors", &WorkflowBuildParams{
		Prompt:    "edit",
		ImageURLs: []string{"first.png", "second.png"},
		Strength:  ptrFloat(0.6),
		Seed:      ptrInt64(1),
	}, ctx)
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "8", "image", "first.png")
	assertInput(t, graph, "5", "denoise", 0.6)

	// Legacy inputImage alone does not switch modes in the baseline.
	builder, err = BuildSimpleSDWorkflow("sd_xl_base_1.0.safetensors", &WorkflowBuildParams{
		Prompt:     "legacy",
		InputImage: "legacy.png",
		Seed:       ptrInt64(1),
		Width:      ptrInt(512),
		Height:     ptrInt(512),
	}, ctx)
	graph = mustGraph(t, builder, err)
	assertNode(t, graph, "4", "Empty Latent", "EmptyLatentImage")
	if _, ok := graph["8"]; ok {
		t.Error("legacy inputImage must not create LoadImage node")
	}
}

func TestBuildSimpleSDWorkflowVAESelection(t *testing.T) {
	t.Run("SD3 uses built-in VAE", func(t *testing.T) {
		resolver := &fakeResolver{componentErr: errors.New("should not be called")}
		builder, err := BuildSimpleSDWorkflow("sd3.5_medium.safetensors", &WorkflowBuildParams{
			Prompt: "sd3", Seed: ptrInt64(1), Width: ptrInt(1024), Height: ptrInt(1024),
		}, &WorkflowContext{ModelResolver: resolver})
		graph := mustGraph(t, builder, err)
		if len(resolver.calls) != 0 {
			t.Errorf("SD3 should not request external VAE, calls = %v", resolver.calls)
		}
		if _, ok := graph["VAE_LOADER"]; ok {
			t.Error("SD3 must not attach VAELoader")
		}
		assertLink(t, graph, "6", "vae", "1", 2)
	})

	t.Run("custom SD prefers custom VAE", func(t *testing.T) {
		resolver := &fakeResolver{vaeFiles: []string{"other.safetensors", CustomSDConfig.VAEFilename}}
		builder, err := BuildSimpleSDWorkflow(CustomSDConfig.ModelFilename, &WorkflowBuildParams{
			Prompt: "custom", Seed: ptrInt64(1), Width: ptrInt(768), Height: ptrInt(768),
		}, &WorkflowContext{ModelResolver: resolver})
		graph := mustGraph(t, builder, err)
		assertInput(t, graph, "VAE_LOADER", "vae_name", CustomSDConfig.VAEFilename)
		assertLink(t, graph, "6", "vae", "VAE_LOADER", 0)
		if len(resolver.calls) != 1 || resolver.calls[0] != "available_vae" {
			t.Errorf("calls = %v", resolver.calls)
		}
	})

	t.Run("custom SD falls back to built-in VAE", func(t *testing.T) {
		resolver := &fakeResolver{vaeFiles: []string{"other.safetensors"}}
		builder, err := BuildSimpleSDWorkflow(CustomSDConfig.ModelFilename, &WorkflowBuildParams{
			Prompt: "custom", Seed: ptrInt64(1),
		}, &WorkflowContext{ModelResolver: resolver})
		graph := mustGraph(t, builder, err)
		if _, ok := graph["VAE_LOADER"]; ok {
			t.Error("expected built-in VAE fallback")
		}
		assertLink(t, graph, "6", "vae", "1", 2)
	})

	t.Run("unknown model builds with built-in VAE", func(t *testing.T) {
		resolver := &fakeResolver{componentErr: errors.New("should not be called")}
		builder, err := BuildSimpleSDWorkflow("unknown-model.safetensors", &WorkflowBuildParams{
			Prompt: "unknown", Seed: ptrInt64(1),
		}, &WorkflowContext{ModelResolver: resolver})
		graph := mustGraph(t, builder, err)
		if len(resolver.calls) != 0 {
			t.Errorf("calls = %v", resolver.calls)
		}
		if _, ok := graph["VAE_LOADER"]; ok {
			t.Error("unknown model should not attach VAELoader")
		}
		assertLink(t, graph, "6", "vae", "1", 2)
	})

	t.Run("nil resolver builds with built-in VAE", func(t *testing.T) {
		builder, err := BuildSimpleSDWorkflow("sd_xl_base_1.0.safetensors", &WorkflowBuildParams{
			Prompt: "nil resolver", Seed: ptrInt64(1),
		}, nil)
		graph := mustGraph(t, builder, err)
		if _, ok := graph["VAE_LOADER"]; ok {
			t.Error("expected no VAELoader")
		}
		assertLink(t, graph, "6", "vae", "1", 2)
	})

	t.Run("resolver error propagates", func(t *testing.T) {
		boom := errors.New("VAE not found")
		resolver := &fakeResolver{componentErr: boom}
		_, err := BuildSimpleSDWorkflow("sd_xl_base_1.0.safetensors", &WorkflowBuildParams{
			Prompt: "error", Seed: ptrInt64(1),
		}, &WorkflowContext{ModelResolver: resolver})
		if !errors.Is(err, boom) {
			t.Fatalf("expected resolver error, got %v", err)
		}
	})
}

func TestBuildSimpleSDWorkflowOptionalParamsAndSeedGeneration(t *testing.T) {
	ctx := &WorkflowContext{
		ModelResolver: &fakeResolver{},
		SeedGenerator: func() int64 { return 4242 },
	}
	builder, err := BuildSimpleSDWorkflow("unknown.safetensors", &WorkflowBuildParams{
		Prompt: "minimal",
	}, ctx)
	graph := mustGraph(t, builder, err)

	assertInput(t, graph, "5", "seed", int64(4242))
	assertInput(t, graph, "5", "denoise", float64(1))
	assertNoInput(t, graph, "5", "cfg")
	assertNoInput(t, graph, "5", "steps")
	assertNoInput(t, graph, "5", "sampler_name")
	assertNoInput(t, graph, "5", "scheduler")
	assertNoInput(t, graph, "4", "width")
	assertNoInput(t, graph, "4", "height")

	// Undefined (nil) fields are omitted from JSON just like JSON.stringify.
	data, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), `"width"`) || strings.Contains(string(data), `"cfg"`) {
		t.Errorf("unset fields should be omitted: %s", data)
	}
}

func TestBuildSD35WorkflowEncoders(t *testing.T) {
	baseParams := &WorkflowBuildParams{
		Prompt:      "futuristic city",
		CFG:         ptrFloat(4.5),
		Steps:       ptrInt(28),
		Width:       ptrInt(1024),
		Height:      ptrInt(1024),
		Seed:        ptrInt64(55),
		SamplerName: "euler",
		Scheduler:   "sgm_uniform",
	}

	t.Run("triple CLIP", func(t *testing.T) {
		resolver := &fakeResolver{components: map[string]string{
			"clip|FLUX": "clip_l.safetensors",
			"clip|SD3":  "clip_g.safetensors",
			"t5|FLUX":   "t5xxl_fp16.safetensors",
		}}
		ctx := &WorkflowContext{ModelResolver: resolver, Variant: "sd35"}
		builder, err := BuildSD35Workflow("sd3.5_large.safetensors", baseParams, ctx)
		graph := mustGraph(t, builder, err)

		if strings.Join(resolver.calls, ",") != "clip:FLUX,clip:SD3,t5:FLUX" {
			t.Errorf("resolver call order = %v", resolver.calls)
		}
		assertNodeCount(t, graph, 9)
		assertNode(t, graph, "1", "Load Checkpoint", "CheckpointLoaderSimple")
		assertNode(t, graph, "2", "Triple CLIP Loader", "TripleCLIPLoader")
		assertInput(t, graph, "2", "clip_name1", "clip_l.safetensors")
		assertInput(t, graph, "2", "clip_name2", "clip_g.safetensors")
		assertInput(t, graph, "2", "clip_name3", "t5xxl_fp16.safetensors")
		assertLink(t, graph, "3", "clip", "2", 0)
		assertLink(t, graph, "4", "clip", "2", 0)
		assertInput(t, graph, "3", "text", "futuristic city")
		assertInput(t, graph, "4", "text", DefaultNegativePrompt)
		assertNode(t, graph, "5", "Empty SD3 Latent Image", "EmptySD3LatentImage")
		assertInput(t, graph, "5", "batch_size", 1)
		assertInput(t, graph, "5", "width", 1024)
		assertInput(t, graph, "5", "height", 1024)
		assertNode(t, graph, "6", "KSampler", "KSampler")
		assertInput(t, graph, "6", "cfg", 4.5)
		assertInput(t, graph, "6", "denoise", float64(1))
		assertLink(t, graph, "6", "latent_image", "5", 0)
		assertLink(t, graph, "6", "model", "12", 0)
		assertLink(t, graph, "6", "positive", "3", 0)
		assertLink(t, graph, "6", "negative", "4", 0)
		assertInput(t, graph, "6", "sampler_name", "euler")
		assertInput(t, graph, "6", "scheduler", "sgm_uniform")
		assertInput(t, graph, "6", "seed", int64(55))
		assertInput(t, graph, "6", "steps", 28)
		assertNode(t, graph, "7", "VAE Decode", "VAEDecode")
		assertLink(t, graph, "7", "samples", "6", 0)
		assertLink(t, graph, "7", "vae", "1", 2)
		assertNode(t, graph, "8", "Save Image", "SaveImage")
		assertInput(t, graph, "8", "filename_prefix", "LobeChat/%year%-%month%-%day%/SD35")
		assertLink(t, graph, "8", "images", "7", 0)
		assertNode(t, graph, "12", "ModelSamplingSD3", "ModelSamplingSD3")
		assertLink(t, graph, "12", "model", "1", 0)
		assertInput(t, graph, "12", "shift", 3.0)
	})

	t.Run("dual CLIP", func(t *testing.T) {
		resolver := &fakeResolver{components: map[string]string{
			"clip|FLUX": "clip_l.safetensors",
			"clip|SD3":  "clip_g.safetensors",
		}}
		builder, err := BuildSD35Workflow("sd3.5_large.safetensors", baseParams, &WorkflowContext{
			ModelResolver: resolver, Variant: "sd35",
		})
		graph := mustGraph(t, builder, err)
		assertNode(t, graph, "2", "Dual CLIP Loader", "DualCLIPLoader")
		assertInput(t, graph, "2", "clip_name1", "clip_l.safetensors")
		assertInput(t, graph, "2", "clip_name2", "clip_g.safetensors")
	})

	t.Run("T5 only", func(t *testing.T) {
		resolver := &fakeResolver{components: map[string]string{
			"t5|FLUX": "t5xxl_fp8_e4m3fn.safetensors",
		}}
		builder, err := BuildSD35Workflow("sd3.5_large.safetensors", baseParams, &WorkflowContext{
			ModelResolver: resolver, Variant: "sd35",
		})
		graph := mustGraph(t, builder, err)
		assertNode(t, graph, "2", "Load T5", "CLIPLoader")
		assertInput(t, graph, "2", "clip_name", "t5xxl_fp8_e4m3fn.safetensors")
		assertInput(t, graph, "2", "type", "t5")
	})

	t.Run("missing encoders", func(t *testing.T) {
		_, err := BuildSD35Workflow("sd3.5_large.safetensors", baseParams, &WorkflowContext{
			ModelResolver: &fakeResolver{},
		})
		workflowErr, ok := AsWorkflowError(err)
		if !ok {
			t.Fatalf("expected WorkflowError, got %v", err)
		}
		if workflowErr.Reason != WorkflowReasonMissingEncoder {
			t.Errorf("reason = %q", workflowErr.Reason)
		}
		if workflowErr.Message != missingEncoderMessage {
			t.Errorf("message = %q", workflowErr.Message)
		}
		if workflowErr.Details["model"] != "sd3.5_large.safetensors" {
			t.Errorf("details = %v", workflowErr.Details)
		}
	})

	t.Run("nil resolver reports missing encoders", func(t *testing.T) {
		_, err := BuildSD35Workflow("sd3.5_large.safetensors", baseParams, nil)
		workflowErr, ok := AsWorkflowError(err)
		if !ok || workflowErr.Reason != WorkflowReasonMissingEncoder {
			t.Fatalf("expected MISSING_ENCODER, got %v", err)
		}
	})

	t.Run("resolver error propagates", func(t *testing.T) {
		boom := errors.New("resolver failed")
		_, err := BuildSD35Workflow("sd3.5_large.safetensors", baseParams, &WorkflowContext{
			ModelResolver: &fakeResolver{componentErr: boom},
		})
		if !errors.Is(err, boom) {
			t.Fatalf("expected resolver error, got %v", err)
		}
	})
}

func TestBuildFluxDevWorkflow(t *testing.T) {
	resolver := fluxResolver()
	ctx := fixedSeedContext(resolver, 999)
	ctx.Variant = "dev"
	params := &WorkflowBuildParams{
		Prompt:      "a cat, photorealistic",
		CFG:         ptrFloat(3.5),
		Steps:       ptrInt(20),
		Width:       ptrInt(1024),
		Height:      ptrInt(1024),
		Seed:        ptrInt64(1234),
		SamplerName: "euler",
		Scheduler:   "simple",
	}

	builder, err := BuildFluxDevWorkflow("flux1-dev.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)

	if strings.Join(resolver.calls, ",") != "t5:FLUX,vae:FLUX,clip:FLUX" {
		t.Errorf("resolver call order = %v", resolver.calls)
	}
	assertNodeCount(t, graph, 14)
	assertNode(t, graph, "1", "DualCLIP Loader", "DualCLIPLoader")
	assertInput(t, graph, "1", "clip_name1", "t5xxl_fp16.safetensors")
	assertInput(t, graph, "1", "clip_name2", "clip_l.safetensors")
	assertInput(t, graph, "1", "type", "flux")
	assertNode(t, graph, "2", "UNET Loader", "UNETLoader")
	assertInput(t, graph, "2", "unet_name", "flux1-dev.safetensors")
	assertInput(t, graph, "2", "weight_dtype", "default")
	assertNode(t, graph, "3", "VAE Loader", "VAELoader")
	assertInput(t, graph, "3", "vae_name", "ae.safetensors")
	assertNode(t, graph, "4", "Model Sampling Flux", "ModelSamplingFlux")
	assertInput(t, graph, "4", "base_shift", 0.5)
	assertInput(t, graph, "4", "max_shift", 1.15)
	assertInput(t, graph, "4", "width", 1024)
	assertInput(t, graph, "4", "height", 1024)
	assertLink(t, graph, "4", "model", "2", 0)
	assertNode(t, graph, "5", "CLIP Text Encode (Flux)", "CLIPTextEncodeFlux")
	assertLink(t, graph, "5", "clip", "1", 0)
	assertInput(t, graph, "5", "clip_l", "photorealistic")
	assertInput(t, graph, "5", "t5xxl", "a cat, photorealistic")
	assertInput(t, graph, "5", "guidance", 3.5)
	assertNode(t, graph, "6", "Flux Guidance", "FluxGuidance")
	assertLink(t, graph, "6", "conditioning", "5", 0)
	assertInput(t, graph, "6", "guidance", 3.5)
	assertNode(t, graph, "7", "Empty SD3 Latent Image", "EmptySD3LatentImage")
	assertInput(t, graph, "7", "batch_size", 1)
	assertInput(t, graph, "7", "width", 1024)
	assertInput(t, graph, "7", "height", 1024)
	assertNode(t, graph, "8", "K Sampler Select", "KSamplerSelect")
	assertInput(t, graph, "8", "sampler_name", "euler")
	assertNode(t, graph, "9", "Basic Scheduler", "BasicScheduler")
	assertInput(t, graph, "9", "denoise", float64(1))
	assertInput(t, graph, "9", "steps", 20)
	assertInput(t, graph, "9", "scheduler", "simple")
	assertLink(t, graph, "9", "model", "4", 0)
	assertNode(t, graph, "10", "Sampler Custom Advanced", "SamplerCustomAdvanced")
	assertLink(t, graph, "10", "guider", "14", 0)
	assertLink(t, graph, "10", "latent_image", "7", 0)
	assertLink(t, graph, "10", "noise", "13", 0)
	assertLink(t, graph, "10", "sampler", "8", 0)
	assertLink(t, graph, "10", "sigmas", "9", 0)
	assertNode(t, graph, "11", "VAE Decode", "VAEDecode")
	assertLink(t, graph, "11", "samples", "10", 0)
	assertLink(t, graph, "11", "vae", "3", 0)
	assertNode(t, graph, "12", "Save Image", "SaveImage")
	assertInput(t, graph, "12", "filename_prefix", "LobeChat/%year%-%month%-%day%/FLUX_Dev")
	assertLink(t, graph, "12", "images", "11", 0)
	assertNode(t, graph, "13", "Random Noise", "RandomNoise")
	assertInput(t, graph, "13", "noise_seed", int64(1234))
	assertNode(t, graph, "14", "Basic Guider", "BasicGuider")
	assertLink(t, graph, "14", "conditioning", "6", 0)
	assertLink(t, graph, "14", "model", "4", 0)
}

func TestBuildFluxDevWorkflowWeightDtypeAndErrors(t *testing.T) {
	resolver := fluxResolver()
	builder, err := BuildFluxDevWorkflow("flux1-dev-fp8-e4m3fn.safetensors", &WorkflowBuildParams{
		Prompt: "fp8", Seed: ptrInt64(1),
	}, &WorkflowContext{ModelResolver: resolver, SeedGenerator: func() int64 { return 1 }})
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "2", "weight_dtype", "fp8_e4m3fn")

	boom := errors.New("component lookup failed")
	_, err = BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{Prompt: "x"}, &WorkflowContext{
		ModelResolver: &fakeResolver{componentErr: boom},
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected resolver error, got %v", err)
	}

	_, err = BuildFluxDevWorkflow("flux1-dev.safetensors", &WorkflowBuildParams{Prompt: "x"}, nil)
	workflowErr, ok := AsWorkflowError(err)
	if !ok || workflowErr.Reason != WorkflowReasonMissingComponent {
		t.Fatalf("nil resolver error = %v", err)
	}
}

func TestBuildFluxSchnellWorkflow(t *testing.T) {
	resolver := fluxResolver()
	ctx := &WorkflowContext{
		ModelResolver: resolver,
		Variant:       "schnell",
		SeedGenerator: func() int64 { return 777 },
	}
	params := &WorkflowBuildParams{
		Prompt:      "a dog, high quality",
		CFG:         ptrFloat(1),
		Steps:       ptrInt(4),
		Width:       ptrInt(1024),
		Height:      ptrInt(1024),
		Seed:        ptrInt64(7),
		SamplerName: "euler",
		Scheduler:   "simple",
	}

	builder, err := BuildFluxSchnellWorkflow("flux1-schnell.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)

	assertNodeCount(t, graph, 8)
	assertNode(t, graph, "1", "DualCLIP Loader", "DualCLIPLoader")
	assertNode(t, graph, "2", "UNET Loader", "UNETLoader")
	assertInput(t, graph, "2", "weight_dtype", "default")
	assertNode(t, graph, "3", "VAE Loader", "VAELoader")
	assertNode(t, graph, "4", "CLIP Text Encode (Flux)", "CLIPTextEncodeFlux")
	assertLink(t, graph, "4", "clip", "1", 0)
	assertInput(t, graph, "4", "clip_l", "high quality")
	assertInput(t, graph, "4", "t5xxl", "a dog, high quality")
	assertInput(t, graph, "4", "guidance", 1.0)
	assertNode(t, graph, "5", "Empty SD3 Latent Image", "EmptySD3LatentImage")
	assertInput(t, graph, "5", "batch_size", 1)
	assertInput(t, graph, "5", "width", 1024)
	assertInput(t, graph, "5", "height", 1024)
	assertNode(t, graph, "6", "K Sampler", "KSampler")
	assertInput(t, graph, "6", "cfg", 1.0)
	assertInput(t, graph, "6", "denoise", float64(1))
	assertLink(t, graph, "6", "latent_image", "5", 0)
	assertLink(t, graph, "6", "model", "2", 0)
	assertLink(t, graph, "6", "negative", "4", 0)
	assertLink(t, graph, "6", "positive", "4", 0)
	assertInput(t, graph, "6", "sampler_name", "euler")
	assertInput(t, graph, "6", "scheduler", "simple")
	assertInput(t, graph, "6", "seed", int64(7))
	assertInput(t, graph, "6", "steps", 4)
	assertNode(t, graph, "7", "VAE Decode", "VAEDecode")
	assertLink(t, graph, "7", "samples", "6", 0)
	assertLink(t, graph, "7", "vae", "3", 0)
	assertNode(t, graph, "8", "Save Image", "SaveImage")
	assertInput(t, graph, "8", "filename_prefix", "LobeChat/%year%-%month%-%day%/FLUX_Schnell")
	assertLink(t, graph, "8", "images", "7", 0)
}

func TestBuildFluxSchnellWorkflowHonoursSuppliedCFG(t *testing.T) {
	// The baseline overwrites the initial CFG 1 on nodes 4 and 6 with params.cfg.
	builder, err := BuildFluxSchnellWorkflow("flux1-schnell.safetensors", &WorkflowBuildParams{
		Prompt: "cfg", CFG: ptrFloat(7), Seed: ptrInt64(1),
	}, &WorkflowContext{ModelResolver: fluxResolver(), SeedGenerator: func() int64 { return 1 }})
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "4", "guidance", 7.0)
	assertInput(t, graph, "6", "cfg", 7.0)
}

func TestBuildFluxKontextWorkflowTextToImage(t *testing.T) {
	resolver := fluxResolver()
	ctx := &WorkflowContext{
		ModelResolver: resolver,
		Variant:       "kontext",
		SeedGenerator: func() int64 { return 777 },
	}
	params := &WorkflowBuildParams{
		Prompt:   "a castle",
		CFG:      ptrFloat(3.5),
		Steps:    ptrInt(28),
		Width:    ptrInt(1024),
		Height:   ptrInt(1024),
		Seed:     ptrInt64(9),
		Strength: ptrFloat(0.85),
	}

	builder, err := BuildFluxKontextWorkflow("flux1-kontext-dev.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)

	assertNodeCount(t, graph, 14)
	assertNode(t, graph, "1", "DualCLIP Loader", "DualCLIPLoader")
	assertNode(t, graph, "2", "UNET Loader", "UNETLoader")
	assertNode(t, graph, "3", "VAE Loader", "VAELoader")
	assertNode(t, graph, "4", "Model Sampling Flux", "ModelSamplingFlux")
	assertInput(t, graph, "4", "width", 1024)
	assertInput(t, graph, "4", "height", 1024)
	assertNode(t, graph, "5", "CLIP Text Encode (Flux)", "CLIPTextEncodeFlux")
	assertInput(t, graph, "5", "guidance", 1.0)
	assertNode(t, graph, "6", "Flux Guidance", "FluxGuidance")
	assertInput(t, graph, "6", "guidance", 3.5)
	assertNode(t, graph, "7", "Empty SD3 Latent Image", "EmptySD3LatentImage")
	assertInput(t, graph, "7", "batch_size", 1)
	assertInput(t, graph, "7", "width", 1024)
	assertInput(t, graph, "7", "height", 1024)
	assertNode(t, graph, "8", "K Sampler Select", "KSamplerSelect")
	assertInput(t, graph, "8", "sampler_name", "euler")
	assertNode(t, graph, "9", "Basic Scheduler", "BasicScheduler")
	// t2i forces denoise to 1.0 even when strength is supplied.
	assertInput(t, graph, "9", "denoise", float64(1))
	assertInput(t, graph, "9", "scheduler", "simple")
	assertInput(t, graph, "9", "steps", 28)
	assertLink(t, graph, "9", "model", "4", 0)
	assertNode(t, graph, "10", "Sampler Custom Advanced", "SamplerCustomAdvanced")
	assertLink(t, graph, "10", "latent_image", "7", 0)
	assertNode(t, graph, "11", "VAE Decode", "VAEDecode")
	assertNode(t, graph, "12", "Save Image", "SaveImage")
	assertInput(t, graph, "12", "filename_prefix", "LobeChat/%year%-%month%-%day%/FLUX_Kontext")
	assertNode(t, graph, "13", "Random Noise", "RandomNoise")
	assertInput(t, graph, "13", "noise_seed", int64(9))
	assertNode(t, graph, "14", "Basic Guider", "BasicGuider")
	if _, ok := graph["img_load"]; ok {
		t.Error("t2i mode must not contain img_load")
	}
}

func TestBuildFluxKontextWorkflowImageToImage(t *testing.T) {
	ctx := &WorkflowContext{
		ModelResolver: fluxResolver(),
		Variant:       "kontext",
		SeedGenerator: func() int64 { return 777 },
	}
	params := &WorkflowBuildParams{
		Prompt:   "transform this image",
		ImageURL: "input.png",
		CFG:      ptrFloat(3.5),
		Steps:    ptrInt(28),
		Seed:     ptrInt64(9),
		Strength: ptrFloat(0.85),
	}

	builder, err := BuildFluxKontextWorkflow("flux1-kontext-dev.safetensors", params, ctx)
	graph := mustGraph(t, builder, err)

	assertNodeCount(t, graph, 16)
	if _, ok := graph["7"]; ok {
		t.Error("i2i mode must not contain EmptySD3LatentImage node 7")
	}
	assertLink(t, graph, "4", "width", "img_size", 0)
	assertLink(t, graph, "4", "height", "img_size", 1)
	assertLink(t, graph, "10", "latent_image", "img_encode", 0)
	assertInput(t, graph, "9", "denoise", 0.85)
	assertNode(t, graph, "img_load", "Load Image", "LoadImage")
	assertInput(t, graph, "img_load", "image", "input.png")
	assertNode(t, graph, "img_size", "Get Image Size", "GetImageSize")
	assertLink(t, graph, "img_size", "image", "img_load", 0)
	assertNode(t, graph, "img_encode", "VAE Encode", "VAEEncode")
	assertLink(t, graph, "img_encode", "pixels", "img_load", 0)
	assertLink(t, graph, "img_encode", "vae", "3", 0)
}

func TestBuildFluxKontextWorkflowImageURLsAndErrors(t *testing.T) {
	ctx := &WorkflowContext{ModelResolver: fluxResolver()}
	builder, err := BuildFluxKontextWorkflow("flux1-kontext-dev.safetensors", &WorkflowBuildParams{
		Prompt:    "edit",
		ImageURLs: []string{"first.png", "second.png"},
		Seed:      ptrInt64(1),
	}, ctx)
	graph := mustGraph(t, builder, err)
	assertInput(t, graph, "img_load", "image", "first.png")
	assertNoInput(t, graph, "9", "denoise")

	boom := errors.New("component missing")
	_, err = BuildFluxKontextWorkflow("flux1-kontext-dev.safetensors", &WorkflowBuildParams{
		Prompt: "x",
	}, &WorkflowContext{ModelResolver: &fakeResolver{componentErr: boom}})
	if !errors.Is(err, boom) {
		t.Fatalf("expected resolver error, got %v", err)
	}
}
