package comfyui

// resolveFluxComponents resolves T5, VAE and CLIP for a FLUX workflow in the
// same order as the baseline builders. A missing resolver is a hard error;
// empty component names are allowed by the baseline and omitted from JSON.
func resolveFluxComponents(ctx *WorkflowContext) (t5, vae, clip string, err error) {
	if ctx == nil || ctx.ModelResolver == nil {
		return "", "", "", NewWorkflowError(
			"model resolver is required",
			WorkflowReasonMissingComponent,
			nil,
		)
	}
	t5, err = ctx.ModelResolver.GetOptimalComponent(ComponentTypeT5, ModelFamilyFLUX)
	if err != nil {
		return "", "", "", err
	}
	vae, err = ctx.ModelResolver.GetOptimalComponent(ComponentTypeVAE, ModelFamilyFLUX)
	if err != nil {
		return "", "", "", err
	}
	clip, err = ctx.ModelResolver.GetOptimalComponent(ComponentTypeCLIP, ModelFamilyFLUX)
	if err != nil {
		return "", "", "", err
	}
	return t5, vae, clip, nil
}

func dualCLIPLoaderNode(t5, clip string) *Node {
	inputs := map[string]any{"type": "flux"}
	putNonEmpty(inputs, "clip_name1", t5)
	putNonEmpty(inputs, "clip_name2", clip)
	return newNode("DualCLIP Loader", "DualCLIPLoader", inputs)
}

func unetLoaderNode(modelFileName string) *Node {
	return newNode("UNET Loader", "UNETLoader", map[string]any{
		"unet_name":    modelFileName,
		"weight_dtype": SelectOptimalWeightDtype(modelFileName),
	})
}

func vaeLoaderNode(vae string) *Node {
	inputs := make(map[string]any)
	putNonEmpty(inputs, "vae_name", vae)
	return newNode("VAE Loader", "VAELoader", inputs)
}
