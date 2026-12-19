package comfyui

// BuildFluxKontextWorkflow mirrors buildFluxKontextWorkflow
// (apps/server/src/services/comfyui/workflows/flux-kontext.ts:22-306).
func BuildFluxKontextWorkflow(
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

	imageURL := params.ImageURLValue()
	hasInputImage := imageURL != ""

	promptParts := SplitPromptForDualCLIP(params.Prompt)
	cfg := params.CFGValue()
	seed := resolveSeed(params, ctx)

	clipEncodeInputs := map[string]any{
		"clip":     link("1", 0),
		"clip_l":   promptParts.ClipLPrompt,
		"guidance": WorkflowDefaults.Flux.ClipGuidance,
		"t5xxl":    promptParts.T5XXLPrompt,
	}

	guiderConditioningInputs := map[string]any{
		"conditioning": link("5", 0),
	}
	putOptional(guiderConditioningInputs, "guidance", cfg)

	schedulerInputs := map[string]any{
		"model":     link("4", 0),
		"scheduler": WorkflowDefaults.Flux.Scheduler,
	}
	putOptional(schedulerInputs, "denoise", params.Strength)
	putOptional(schedulerInputs, "steps", params.Steps)

	latentImageLink := link("7", 0)
	if hasInputImage {
		latentImageLink = link("img_encode", 0)
	}

	workflow := Graph{
		"1": dualCLIPLoaderNode(t5, clip),
		"2": unetLoaderNode(modelFileName),
		"3": vaeLoaderNode(vae),
		"4": newNode("Model Sampling Flux", "ModelSamplingFlux", map[string]any{
			"base_shift": WorkflowDefaults.Flux.BaseShift,
			"max_shift":  WorkflowDefaults.Sampling.MaxShift,
			"model":      link("2", 0),
		}),
		"5": newNode("CLIP Text Encode (Flux)", "CLIPTextEncodeFlux", clipEncodeInputs),
		"6": newNode("Flux Guidance", "FluxGuidance", guiderConditioningInputs),
		"8": newNode("K Sampler Select", "KSamplerSelect", map[string]any{
			"sampler_name": WorkflowDefaults.Flux.Sampler,
		}),
		"9": newNode("Basic Scheduler", "BasicScheduler", schedulerInputs),
		"10": newNode("Sampler Custom Advanced", "SamplerCustomAdvanced", map[string]any{
			"guider":       link("14", 0),
			"latent_image": latentImageLink,
			"noise":        link("13", 0),
			"sampler":      link("8", 0),
			"sigmas":       link("9", 0),
		}),
		"11": newNode("VAE Decode", "VAEDecode", map[string]any{
			"samples": link("10", 0),
			"vae":     link("3", 0),
		}),
		"12": newNode("Save Image", "SaveImage", map[string]any{
			"filename_prefix": GetWorkflowFilenamePrefix("buildFluxKontextWorkflow", ctx.Variant),
			"images":          link("11", 0),
		}),
		"13": newNode("Random Noise", "RandomNoise", map[string]any{
			"noise_seed": seed,
		}),
		"14": newNode("Basic Guider", "BasicGuider", map[string]any{
			"conditioning": link("6", 0),
			"model":        link("4", 0),
		}),
	}

	if hasInputImage {
		workflow["img_load"] = newNode("Load Image", "LoadImage", map[string]any{
			"image": imageURL,
		})
		workflow["img_size"] = newNode("Get Image Size", "GetImageSize", map[string]any{
			"image": link("img_load", 0),
		})
		workflow["img_encode"] = newNode("VAE Encode", "VAEEncode", map[string]any{
			"pixels": link("img_load", 0),
			"vae":    link("3", 0),
		})
		workflow["4"].Inputs["width"] = link("img_size", 0)
		workflow["4"].Inputs["height"] = link("img_size", 1)
	} else {
		latentInputs := map[string]any{
			"batch_size": WorkflowDefaults.Image.BatchSize,
		}
		putOptional(latentInputs, "height", params.Height)
		putOptional(latentInputs, "width", params.Width)
		workflow["7"] = newNode("Empty SD3 Latent Image", "EmptySD3LatentImage", latentInputs)
		putOptional(workflow["4"].Inputs, "width", params.Width)
		putOptional(workflow["4"].Inputs, "height", params.Height)
	}

	var inputParams []string
	if hasInputImage {
		inputParams = []string{"steps", "cfg", "seed", "imageUrl", "denoise"}
	} else {
		inputParams = []string{"width", "height", "steps", "cfg", "seed"}
	}

	builder := NewPromptBuilder(workflow, inputParams, []string{"images"})
	builder.SetOutputNode("images", "12")
	builder.SetInputNode("seed", "13.inputs.noise_seed")
	builder.SetInputNode("steps", "9.inputs.steps")
	builder.SetInputNode("cfg", "6.inputs.guidance")

	if !hasInputImage {
		builder.SetInputNode("width", "7.inputs.width")
		builder.SetInputNode("height", "7.inputs.height")
	}
	builder.SetInputNode("denoise", "9.inputs.denoise")
	if hasInputImage {
		builder.SetInputNode("imageUrl", "img_load.inputs.image")
	}

	builder.Input("steps", ptrValue(params.Steps))
	builder.Input("cfg", ptrValue(cfg))
	builder.Input("seed", seed)

	if !hasInputImage {
		builder.Input("width", ptrValue(params.Width))
		builder.Input("height", ptrValue(params.Height))
		builder.Input("denoise", WorkflowDefaults.Sampling.Denoise)
	} else {
		builder.Input("imageUrl", imageURL)
		builder.Input("denoise", ptrValue(params.Strength))
	}

	if err := builder.Err(); err != nil {
		return nil, err
	}
	return builder, nil
}
