package comfyui

// WorkflowBuildParams carries the parameters consumed by the workflow graph
// builders. Optional numeric parameters are pointers so an unset field is
// omitted from the serialized graph, matching JavaScript `undefined` values
// in the baseline.
//
// The baseline exposes both `WorkflowBuildParams.cfgScale` (the public image
// parameter type) and `params.cfg` (the key read by the workflow builders).
// CFGScale is used when CFG is nil.
type WorkflowBuildParams struct {
	// Prompt is the positive prompt.
	Prompt string `json:"prompt"`
	// NegativePrompt is accepted for API compatibility. The baseline SD
	// workflows always encode DefaultNegativePrompt; see README.
	NegativePrompt string `json:"negativePrompt,omitempty"`
	// Model is the frontend model ID (for example "comfyui/flux-dev").
	Model string `json:"model,omitempty"`
	// CFG is the guidance scale read by the baseline workflow builders.
	CFG *float64 `json:"cfg,omitempty"`
	// CFGScale mirrors baseline WorkflowBuildParams.cfgScale. It is used
	// when CFG is nil.
	CFGScale *float64 `json:"cfgScale,omitempty"`
	// Steps is the number of denoising steps.
	Steps *int `json:"steps,omitempty"`
	// Width is the output width for text-to-image workflows.
	Width *int `json:"width,omitempty"`
	// Height is the output height for text-to-image workflows.
	Height *int `json:"height,omitempty"`
	// Seed is the generation seed. A random 31-bit seed is generated when nil.
	Seed *int64 `json:"seed,omitempty"`
	// ImageURL is the input image for image-to-image workflows.
	ImageURL string `json:"imageUrl,omitempty"`
	// ImageURLs is the alternative array form; the first entry is used.
	ImageURLs []string `json:"imageUrls,omitempty"`
	// InputImage is the legacy parameter name. The baseline builders only
	// detect image-to-image mode from ImageURL/ImageURLs; this field is
	// retained for decode compatibility.
	InputImage string `json:"inputImage,omitempty"`
	// Strength maps to the KSampler/BasicScheduler denoise value for
	// image-to-image workflows.
	Strength *float64 `json:"strength,omitempty"`
	// Denoise is accepted for compatibility with SimpleSDParams; the baseline
	// SimpleSD i2i path reads Strength, not Denoise.
	Denoise *float64 `json:"denoise,omitempty"`
	// SamplerName selects the ComfyUI sampler for builders that honour it.
	SamplerName string `json:"samplerName,omitempty"`
	// Scheduler selects the ComfyUI scheduler for builders that honour it.
	Scheduler string `json:"scheduler,omitempty"`
	// AspectRatio is accepted for payload compatibility. The baseline
	// workflow builders do not transform it; width/height are used as-is.
	AspectRatio string `json:"aspectRatio,omitempty"`
}

// CFGValue returns the effective guidance scale: CFG wins, then CFGScale.
func (p *WorkflowBuildParams) CFGValue() *float64 {
	if p == nil {
		return nil
	}
	if p.CFG != nil {
		return p.CFG
	}
	return p.CFGScale
}

// ImageURLValue returns the first input image URL using the baseline
// precedence: imageUrl, then imageUrls[0].
func (p *WorkflowBuildParams) ImageURLValue() string {
	if p == nil {
		return ""
	}
	if p.ImageURL != "" {
		return p.ImageURL
	}
	if len(p.ImageURLs) > 0 {
		return p.ImageURLs[0]
	}
	return ""
}

// ModelResolver is the port consumed by workflow builders. It mirrors the
// subset of ModelResolverService used while constructing graphs.
type ModelResolver interface {
	GetOptimalComponent(componentType, modelFamily string) (string, error)
	GetAvailableVAEFiles() ([]string, error)
}

// WorkflowContext carries the dependencies and per-request variant for a
// workflow build. ClientService is intentionally absent: graph construction
// never touches ComfyUI HTTP endpoints. Queueing, polling and output retrieval
// are handled by Client/ImageService.
type WorkflowContext struct {
	ModelResolver ModelResolver
	Variant       string
	// SeedGenerator overrides random seed generation (used by tests).
	SeedGenerator func() int64
}

// ComponentInfo mirrors the baseline componentInfo.ts return shape.
type ComponentInfo struct {
	DisplayName string `json:"displayName"`
	FolderPath  string `json:"folderPath"`
	NodeType    string `json:"nodeType"`
	Type        string `json:"type"`
}
