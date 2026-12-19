package comfyui

// BuildFluxSchnellWorkflow mirrors buildFluxSchnellWorkflow
// (apps/server/src/services/comfyui/workflows/flux-schnell.ts:22-167).
func BuildFluxSchnellWorkflow(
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

	clipEncodeInputs := map[string]any{
		"clip":   link("1", 0),
		"clip_l": promptParts.ClipLPrompt,
		"t5xxl":  promptParts.T5XXLPrompt,
	}
	putOptional(clipEncodeInputs, "guidance", cfg)

	latentInputs := map[string]any{
		"batch_size": WorkflowDefaults.Image.BatchSize,
	}
	putOptional(latentInputs, "height", params.Height)
	putOptional(latentInputs, "width", params.Width)

	ksamplerInputs := map[string]any{
		"denoise":      WorkflowDefaults.Sampling.Denoise,
		"latent_image": link("5", 0),
		"model":        link("2", 0),
		"negative":     link("4", 0),
		"positive":     link("4", 0),
		"seed":         seed,
	}
	putOptional(ksamplerInputs, "cfg", cfg)
	putOptional(ksamplerInputs, "steps", params.Steps)
	putNonEmpty(ksamplerInputs, "sampler_name", params.SamplerName)
	putNonEmpty(ksamplerInputs, "scheduler", params.Scheduler)

	workflow := Graph{
		"1": dualCLIPLoaderNode(t5, clip),
		"2": unetLoaderNode(modelFileName),
		"3": vaeLoaderNode(vae),
		"4": newNode("CLIP Text Encode (Flux)", "CLIPTextEncodeFlux", clipEncodeInputs),
		"5": newNode("Empty SD3 Latent Image", "EmptySD3LatentImage", latentInputs),
		"6": newNode("K Sampler", "KSampler", ksamplerInputs),
		"7": newNode("VAE Decode", "VAEDecode", map[string]any{
			"samples": link("6", 0),
			"vae":     link("3", 0),
		}),
		"8": newNode("Save Image", "SaveImage", map[string]any{
			"filename_prefix": GetWorkflowFilenamePrefix("buildFluxSchnellWorkflow", ctx.Variant),
			"images":          link("7", 0),
		}),
	}

	builder := NewPromptBuilder(
		workflow,
		[]string{"width", "height", "steps", "cfg", "seed", "scheduler", "sampler_name"},
		[]string{"images"},
	)
	builder.SetOutputNode("images", "8")
	builder.SetInputNode("seed", "6.inputs.seed")
	builder.SetInputNode("width", "5.inputs.width")
	builder.SetInputNode("height", "5.inputs.height")
	builder.SetInputNode("steps", "6.inputs.steps")
	builder.SetInputNode("cfg", "6.inputs.cfg")

	builder.Input("width", ptrValue(params.Width))
	builder.Input("height", ptrValue(params.Height))
	builder.Input("steps", ptrValue(params.Steps))
	builder.Input("cfg", ptrValue(cfg))
	builder.Input("seed", seed)

	if err := builder.Err(); err != nil {
		return nil, err
	}
	return builder, nil
}
