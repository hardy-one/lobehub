package comfyui

const missingEncoderMessage = "SD3.5 models require external CLIP/T5 encoder files. Available configurations: 1) Triple (CLIP L+G+T5), 2) Dual CLIP (L+G), or 3) T5 only. No encoder files found."

type sd35EncoderConfig struct {
	clipG string
	clipL string
	kind  string
	t5    string
}

// detectAvailableEncoder mirrors detectAvailableEncoder in
// apps/server/src/services/comfyui/workflows/sd35.ts:18-49.
func detectAvailableEncoder(ctx *WorkflowContext) (*sd35EncoderConfig, error) {
	if ctx == nil || ctx.ModelResolver == nil {
		return nil, nil
	}

	clipL, err := ctx.ModelResolver.GetOptimalComponent(ComponentTypeCLIP, ModelFamilyFLUX)
	if err != nil {
		return nil, err
	}
	clipG, err := ctx.ModelResolver.GetOptimalComponent(ComponentTypeCLIP, ModelFamilySD3)
	if err != nil {
		return nil, err
	}
	t5, err := ctx.ModelResolver.GetOptimalComponent(ComponentTypeT5, ModelFamilyFLUX)
	if err != nil {
		return nil, err
	}

	if clipL != "" && clipG != "" && t5 != "" {
		return &sd35EncoderConfig{clipG: clipG, clipL: clipL, t5: t5, kind: "triple"}, nil
	}
	if clipL != "" && clipG != "" {
		return &sd35EncoderConfig{clipG: clipG, clipL: clipL, kind: "dual_clip"}, nil
	}
	if t5 != "" {
		return &sd35EncoderConfig{t5: t5, kind: "t5"}, nil
	}
	return nil, nil
}

// BuildSD35Workflow mirrors buildSD35Workflow
// (apps/server/src/services/comfyui/workflows/sd35.ts:54-225).
func BuildSD35Workflow(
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

	encoderConfig, err := detectAvailableEncoder(ctx)
	if err != nil {
		return nil, err
	}
	if encoderConfig == nil {
		return nil, NewWorkflowError(
			missingEncoderMessage,
			WorkflowReasonMissingEncoder,
			map[string]any{"model": modelFileName},
		)
	}

	clipNode := link("2", 0)
	positiveConditioningNode := link("3", 0)
	negativeConditioningNode := link("4", 0)

	var clipLoader *Node
	switch encoderConfig.kind {
	case "triple":
		clipLoader = newNode("Triple CLIP Loader", "TripleCLIPLoader", map[string]any{
			"clip_name1": encoderConfig.clipL,
			"clip_name2": encoderConfig.clipG,
			"clip_name3": encoderConfig.t5,
		})
	case "dual_clip":
		clipLoader = newNode("Dual CLIP Loader", "DualCLIPLoader", map[string]any{
			"clip_name1": encoderConfig.clipL,
			"clip_name2": encoderConfig.clipG,
		})
	default:
		clipLoader = newNode("Load T5", "CLIPLoader", map[string]any{
			"clip_name": encoderConfig.t5,
			"type":      "t5",
		})
	}

	cfg := params.CFGValue()
	seed := resolveSeed(params, ctx)

	ksamplerInputs := map[string]any{
		"denoise":      WorkflowDefaults.Sampling.Denoise,
		"latent_image": link("5", 0),
		"model":        link("12", 0),
		"negative":     negativeConditioningNode,
		"positive":     positiveConditioningNode,
		"seed":         seed,
	}
	putOptional(ksamplerInputs, "cfg", cfg)
	putOptional(ksamplerInputs, "steps", params.Steps)
	putNonEmpty(ksamplerInputs, "sampler_name", params.SamplerName)
	putNonEmpty(ksamplerInputs, "scheduler", params.Scheduler)

	latentInputs := map[string]any{
		"batch_size": WorkflowDefaults.Image.BatchSize,
	}
	putOptional(latentInputs, "height", params.Height)
	putOptional(latentInputs, "width", params.Width)

	workflow := Graph{
		"1": newNode("Load Checkpoint", "CheckpointLoaderSimple", map[string]any{
			"ckpt_name": modelFileName,
		}),
		"2": clipLoader,
		"3": newNode("Positive Prompt", "CLIPTextEncode", map[string]any{
			"clip": clipNode,
			"text": params.Prompt,
		}),
		"4": newNode("Negative Prompt", "CLIPTextEncode", map[string]any{
			"clip": clipNode,
			"text": DefaultNegativePrompt,
		}),
		"5": newNode("Empty SD3 Latent Image", "EmptySD3LatentImage", latentInputs),
		"6": newNode("KSampler", "KSampler", ksamplerInputs),
		"7": newNode("VAE Decode", "VAEDecode", map[string]any{
			"samples": link("6", 0),
			"vae":     link("1", 2),
		}),
		"8": newNode("Save Image", "SaveImage", map[string]any{
			"filename_prefix": GetWorkflowFilenamePrefix("buildSD35Workflow", ctx.Variant),
			"images":          link("7", 0),
		}),
		"12": newNode("ModelSamplingSD3", "ModelSamplingSD3", map[string]any{
			"model": link("1", 0),
			"shift": WorkflowDefaults.SD3.Shift,
		}),
	}

	builder := NewPromptBuilder(
		workflow,
		[]string{"prompt", "width", "height", "steps", "seed", "cfg", "samplerName", "scheduler"},
		[]string{"images"},
	)
	builder.SetOutputNode("images", "8")
	builder.SetInputNode("prompt", "3.inputs.text")
	builder.SetInputNode("width", "5.inputs.width")
	builder.SetInputNode("height", "5.inputs.height")
	builder.SetInputNode("steps", "6.inputs.steps")
	builder.SetInputNode("seed", "6.inputs.seed")
	builder.SetInputNode("cfg", "6.inputs.cfg")
	builder.SetInputNode("samplerName", "6.inputs.sampler_name")
	builder.SetInputNode("scheduler", "6.inputs.scheduler")

	builder.Input("prompt", params.Prompt)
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
