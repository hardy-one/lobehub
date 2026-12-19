package comfyui

// BuildFluxDevWorkflow mirrors buildFluxDevWorkflow
// (apps/server/src/services/comfyui/workflows/flux-dev.ts:22-231).
func BuildFluxDevWorkflow(
	modelFileName string,
	params *WorkflowBuildParams,
	ctx *WorkflowContext,
) (*PromptBuilder, error) {
	if params == nil {
		params = &WorkflowBuildParams{}
	}
	if ctx == nil {
		ctx = &WorkflowContext{}
	}

	t5, vae, clip, err := resolveFluxComponents(ctx)
	if err != nil {
		return nil, err
	}

	promptParts := SplitPromptForDualCLIP(params.Prompt)
	cfg := params.CFGValue()
	seed := resolveSeed(params, ctx)

	modelSamplingInputs := map[string]any{
		"base_shift": WorkflowDefaults.Flux.BaseShift,
		"max_shift":  WorkflowDefaults.Sampling.MaxShift,
		"model":      link("2", 0),
	}
	putOptional(modelSamplingInputs, "height", params.Height)
	putOptional(modelSamplingInputs, "width", params.Width)

	clipEncodeInputs := map[string]any{
		"clip":   link("1", 0),
		"clip_l": promptParts.ClipLPrompt,
		"t5xxl":  promptParts.T5XXLPrompt,
	}
	putOptional(clipEncodeInputs, "guidance", cfg)

	guiderConditioningInputs := map[string]any{
		"conditioning": link("5", 0),
	}
	putOptional(guiderConditioningInputs, "guidance", cfg)

	latentInputs := map[string]any{
		"batch_size": WorkflowDefaults.Image.BatchSize,
	}
	putOptional(latentInputs, "height", params.Height)
	putOptional(latentInputs, "width", params.Width)

	samplerSelectInputs := make(map[string]any)
	putNonEmpty(samplerSelectInputs, "sampler_name", params.SamplerName)

	schedulerInputs := map[string]any{
		"denoise": WorkflowDefaults.Sampling.Denoise,
		"model":   link("4", 0),
	}
	putNonEmpty(schedulerInputs, "scheduler", params.Scheduler)
	putOptional(schedulerInputs, "steps", params.Steps)

	workflow := Graph{
		"1": dualCLIPLoaderNode(t5, clip),
		"10": newNode("Sampler Custom Advanced", "SamplerCustomAdvanced", map[string]any{
			"guider":       link("14", 0),
			"latent_image": link("7", 0),
			"noise":        link("13", 0),
			"sampler":      link("8", 0),
			"sigmas":       link("9", 0),
		}),
		"11": newNode("VAE Decode", "VAEDecode", map[string]any{
			"samples": link("10", 0),
			"vae":     link("3", 0),
		}),
		"12": newNode("Save Image", "SaveImage", map[string]any{
			"filename_prefix": GetWorkflowFilenamePrefix("buildFluxDevWorkflow", ctx.Variant),
			"images":          link("11", 0),
		}),
		"13": newNode("Random Noise", "RandomNoise", map[string]any{
			"noise_seed": seed,
		}),
		"14": newNode("Basic Guider", "BasicGuider", map[string]any{
			"conditioning": link("6", 0),
			"model":        link("4", 0),
		}),
		"2": unetLoaderNode(modelFileName),
		"3": vaeLoaderNode(vae),
		"4": newNode("Model Sampling Flux", "ModelSamplingFlux", modelSamplingInputs),
		"5": newNode("CLIP Text Encode (Flux)", "CLIPTextEncodeFlux", clipEncodeInputs),
		"6": newNode("Flux Guidance", "FluxGuidance", guiderConditioningInputs),
		"7": newNode("Empty SD3 Latent Image", "EmptySD3LatentImage", latentInputs),
		"8": newNode("K Sampler Select", "KSamplerSelect", samplerSelectInputs),
		"9": newNode("Basic Scheduler", "BasicScheduler", schedulerInputs),
	}

	builder := NewPromptBuilder(
		workflow,
		[]string{"width", "height", "steps", "cfg", "seed", "samplerName", "scheduler"},
		[]string{"images"},
	)
	builder.SetOutputNode("images", "12")
	builder.SetInputNode("seed", "13.inputs.noise_seed")
	builder.SetInputNode("width", "7.inputs.width")
	builder.SetInputNode("height", "7.inputs.height")
	builder.SetInputNode("steps", "9.inputs.steps")
	builder.SetInputNode("cfg", "6.inputs.guidance")
	builder.SetInputNode("samplerName", "8.inputs.sampler_name")
	builder.SetInputNode("scheduler", "9.inputs.scheduler")

	builder.Input("width", ptrValue(params.Width))
	builder.Input("height", ptrValue(params.Height))
	builder.Input("steps", ptrValue(params.Steps))
	builder.Input("cfg", ptrValue(cfg))
	builder.Input("seed", seed)
	if params.SamplerName != "" {
		builder.Input("samplerName", params.SamplerName)
	}
	if params.Scheduler != "" {
		builder.Input("scheduler", params.Scheduler)
	}

	if err := builder.Err(); err != nil {
		return nil, err
	}
	return builder, nil
}
