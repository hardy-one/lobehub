package comfyui

// shouldAttachVAE mirrors shouldAttachVAE in
// apps/server/src/services/comfyui/workflows/simple-sd.ts:56-70.
func shouldAttachVAE(modelConfig *ModelConfig) bool {
	if modelConfig == nil {
		return false
	}
	if modelConfig.ModelFamily == ModelFamilySD3 {
		return false
	}
	return modelConfig.ModelFamily == ModelFamilySD1 || modelConfig.ModelFamily == ModelFamilySDXL
}

// BuildSimpleSDWorkflow mirrors buildSimpleSDWorkflow
// (apps/server/src/services/comfyui/workflows/simple-sd.ts:86-271).
// It supports t2i and i2i modes through CheckpointLoaderSimple models.
func BuildSimpleSDWorkflow(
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

	imageURL := params.ImageURLValue()
	isI2IMode := imageURL != ""

	modelConfig := GetModelConfig(modelFileName, nil)
	isCustomSD := modelFileName == CustomSDConfig.ModelFilename

	var selectedVAE string
	if isCustomSD {
		if ctx.ModelResolver != nil {
			vaeFiles, err := ctx.ModelResolver.GetAvailableVAEFiles()
			if err != nil {
				return nil, err
			}
			for _, file := range vaeFiles {
				if file == CustomSDConfig.VAEFilename {
					selectedVAE = file
					break
				}
			}
		}
	} else if shouldAttachVAE(modelConfig) && ctx.ModelResolver != nil {
		vae, err := ctx.ModelResolver.GetOptimalComponent(ComponentTypeVAE, modelConfig.ModelFamily)
		if err != nil {
			return nil, err
		}
		selectedVAE = vae
	}

	cfg := params.CFGValue()
	seed := resolveSeed(params, ctx)
	vaeLink := link("1", 2)
	if selectedVAE != "" {
		vaeLink = link("VAE_LOADER", 0)
	}

	ksamplerInputs := map[string]any{
		"latent_image": link("4", 0),
		"model":        link("1", 0),
		"negative":     link("3", 0),
		"positive":     link("2", 0),
		"seed":         seed,
	}
	if isI2IMode {
		ksamplerInputs["latent_image"] = link("9", 0)
		putOptional(ksamplerInputs, "denoise", params.Strength)
	} else {
		ksamplerInputs["denoise"] = WorkflowDefaults.Sampling.Denoise
	}
	putOptional(ksamplerInputs, "cfg", cfg)
	putOptional(ksamplerInputs, "steps", params.Steps)
	putNonEmpty(ksamplerInputs, "sampler_name", params.SamplerName)
	putNonEmpty(ksamplerInputs, "scheduler", params.Scheduler)

	workflow := Graph{
		"1": newNode("Load Checkpoint", "CheckpointLoaderSimple", map[string]any{
			"ckpt_name": modelFileName,
		}),
		"2": newNode("Positive Prompt", "CLIPTextEncode", map[string]any{
			"clip": link("1", 1),
			"text": params.Prompt,
		}),
		"3": newNode("Negative Prompt", "CLIPTextEncode", map[string]any{
			"clip": link("1", 1),
			"text": DefaultNegativePrompt,
		}),
		"5": newNode("KSampler", "KSampler", ksamplerInputs),
		"6": newNode("VAE Decode", "VAEDecode", map[string]any{
			"samples": link("5", 0),
			"vae":     vaeLink,
		}),
		"7": newNode("Save Image", "SaveImage", map[string]any{
			"filename_prefix": GetWorkflowFilenamePrefix("buildSimpleSDWorkflow", ctx.Variant),
			"images":          link("6", 0),
		}),
	}

	if selectedVAE != "" {
		workflow["VAE_LOADER"] = newNode("VAE Loader", "VAELoader", map[string]any{
			"vae_name": selectedVAE,
		})
	}

	if isI2IMode {
		workflow["8"] = newNode("Load Input Image", "LoadImage", map[string]any{
			"image": imageURL,
		})
		workflow["9"] = newNode("VAE Encode Input", "VAEEncode", map[string]any{
			"pixels": link("8", 0),
			"vae":    vaeLink,
		})
	} else {
		latentInputs := map[string]any{
			"batch_size": WorkflowDefaults.Image.BatchSize,
		}
		putOptional(latentInputs, "height", params.Height)
		putOptional(latentInputs, "width", params.Width)
		workflow["4"] = newNode("Empty Latent", "EmptyLatentImage", latentInputs)
	}

	var inputParams []string
	if isI2IMode {
		inputParams = []string{"prompt", "steps", "seed", "cfg", "samplerName", "scheduler", "inputImage", "denoise"}
	} else {
		inputParams = []string{"prompt", "width", "height", "steps", "seed", "cfg", "samplerName", "scheduler"}
	}

	builder := NewPromptBuilder(workflow, inputParams, []string{"images"})
	builder.SetOutputNode("images", "7")
	builder.SetInputNode("prompt", "2.inputs.text")
	builder.SetInputNode("steps", "5.inputs.steps")
	builder.SetInputNode("seed", "5.inputs.seed")
	builder.SetInputNode("cfg", "5.inputs.cfg")
	builder.SetInputNode("samplerName", "5.inputs.sampler_name")
	builder.SetInputNode("scheduler", "5.inputs.scheduler")

	if isI2IMode {
		builder.SetInputNode("inputImage", "8.inputs.image")
		builder.SetInputNode("denoise", "5.inputs.denoise")
	} else {
		builder.SetInputNode("width", "4.inputs.width")
		builder.SetInputNode("height", "4.inputs.height")
	}

	builder.Input("prompt", params.Prompt)
	builder.Input("steps", ptrValue(params.Steps))
	builder.Input("seed", seed)
	builder.Input("cfg", ptrValue(cfg))
	if params.SamplerName != "" {
		builder.Input("samplerName", params.SamplerName)
	}
	if params.Scheduler != "" {
		builder.Input("scheduler", params.Scheduler)
	}

	if isI2IMode {
		builder.Input("inputImage", imageURL)
		builder.Input("denoise", ptrValue(params.Strength))
	} else {
		builder.Input("width", ptrValue(params.Width))
		builder.Input("height", ptrValue(params.Height))
	}

	if err := builder.Err(); err != nil {
		return nil, err
	}
	return builder, nil
}
