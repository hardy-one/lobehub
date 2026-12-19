package comfyui

// ComfyUIDefaultsConfig mirrors COMFYUI_DEFAULTS from
// apps/server/src/services/comfyui/config/constants.ts:10-14.
type ComfyUIDefaultsConfig struct {
	BaseURL             string
	ConnectionTimeoutMs int
	MaxRetries          int
}

// ComfyUIDefaults holds the baseline ComfyUI framework defaults.
var ComfyUIDefaults = ComfyUIDefaultsConfig{
	BaseURL:             "http://localhost:8000",
	ConnectionTimeoutMs: 30_000,
	MaxRetries:          3,
}

// ModelFilenameConfig mirrors FLUX_MODEL_CONFIG / SD_MODEL_CONFIG filename
// prefix tables. Placeholders such as %year% are resolved by ComfyUI.
type ModelFilenameConfig struct {
	FilenamePrefixes map[string]string
}

// FluxModelConfig mirrors FLUX_MODEL_CONFIG (constants.ts:21-28).
var FluxModelConfig = ModelFilenameConfig{
	FilenamePrefixes: map[string]string{
		"DEV":     "LobeChat/%year%-%month%-%day%/FLUX_Dev",
		"KONTEXT": "LobeChat/%year%-%month%-%day%/FLUX_Kontext",
		"KREA":    "LobeChat/%year%-%month%-%day%/FLUX_Krea",
		"SCHNELL": "LobeChat/%year%-%month%-%day%/FLUX_Schnell",
	},
}

// SDModelConfig mirrors SD_MODEL_CONFIG (constants.ts:35-42).
var SDModelConfig = ModelFilenameConfig{
	FilenamePrefixes: map[string]string{
		"CUSTOM": "LobeChat/%year%-%month%-%day%/CustomSD",
		"SD15":   "LobeChat/%year%-%month%-%day%/SD15",
		"SD35":   "LobeChat/%year%-%month%-%day%/SD35",
		"SDXL":   "LobeChat/%year%-%month%-%day%/SDXL",
	},
}

// FluxWorkflowDefaults mirrors WORKFLOW_DEFAULTS.FLUX.
type FluxWorkflowDefaults struct {
	BaseShift    float64
	ClipGuidance float64
	Sampler      string
	Scheduler    string
}

// ImageWorkflowDefaults mirrors WORKFLOW_DEFAULTS.IMAGE.
type ImageWorkflowDefaults struct {
	BatchSize int
}

// SamplingWorkflowDefaults mirrors WORKFLOW_DEFAULTS.SAMPLING.
type SamplingWorkflowDefaults struct {
	Denoise  float64
	MaxShift float64
}

// SD3WorkflowDefaults mirrors WORKFLOW_DEFAULTS.SD3.
type SD3WorkflowDefaults struct {
	Shift float64
}

// WorkflowDefaultsConfig mirrors WORKFLOW_DEFAULTS (constants.ts:49-75).
type WorkflowDefaultsConfig struct {
	Flux     FluxWorkflowDefaults
	Image    ImageWorkflowDefaults
	Sampling SamplingWorkflowDefaults
	SD3      SD3WorkflowDefaults
}

// WorkflowDefaults holds the hardcoded internal workflow values.
var WorkflowDefaults = WorkflowDefaultsConfig{
	Flux: FluxWorkflowDefaults{
		BaseShift:    0.5,
		ClipGuidance: 1,
		Sampler:      "euler",
		Scheduler:    "simple",
	},
	Image: ImageWorkflowDefaults{
		BatchSize: 1,
	},
	Sampling: SamplingWorkflowDefaults{
		Denoise:  1,
		MaxShift: 1.15,
	},
	SD3: SD3WorkflowDefaults{
		Shift: 3,
	},
}

// DefaultNegativePrompt mirrors DEFAULT_NEGATIVE_PROMPT (constants.ts:80).
const DefaultNegativePrompt = `worst quality, normal quality, low quality, low res, blurry, distortion, text, watermark, logo, banner, extra digits, cropped, jpeg artifacts, signature, username, error, sketch, duplicate, ugly, monochrome, horror, geometry, mutation, disgusting, bad anatomy, bad proportions, bad quality, deformed, disconnected limbs, out of frame, out of focus, dehydrated, disfigured, extra arms, extra limbs, extra hands, fused fingers, gross proportions, long neck, jpeg, malformed limbs, mutated, mutated hands, mutated limbs, missing arms, missing fingers, picture frame, poorly drawn hands, poorly drawn face, collage, pixel, pixelated, grainy, color aberration, amputee, autograph, bad illustration, beyond the borders, blank background, body out of frame, boring background, branding, cut off, dismembered, disproportioned, distorted, draft, duplicated features, extra fingers, extra legs, fault, flaw, grains, hazy, identifying mark, improper scale, incorrect physiology, incorrect ratio, indistinct, kitsch, low resolution, macabre, malformed, mark, misshapen, missing hands, missing legs, mistake, morbid, mutilated, off-screen, outside the picture, poorly drawn feet, printed words, render, repellent, replicate, reproduce, revolting dimensions, script, shortened, sign, split image, squint, storyboard, tiling, trimmed, unfocused, unattractive, unnatural pose, unreal engine, unsightly, written language`

// SupportedModelFormats mirrors SUPPORTED_MODEL_FORMATS (constants.ts:90-97).
var SupportedModelFormats = []string{
	".safetensors",
	".ckpt",
	".pt",
	".pth",
	".bin",
	".gguf",
}

// CustomSDModelConfig mirrors CUSTOM_SD_CONFIG (constants.ts:103-106).
type CustomSDModelConfig struct {
	ModelFilename string
	VAEFilename   string
}

// CustomSDConfig holds the fixed filenames for user-uploaded custom SD models.
var CustomSDConfig = CustomSDModelConfig{
	ModelFilename: "custom_sd_lobe.safetensors",
	VAEFilename:   "custom_sd_vae_lobe.safetensors",
}

// ComponentNodeMapping mirrors COMPONENT_NODE_MAPPINGS values.
type ComponentNodeMapping struct {
	Field string
	Node  string
}

// ComponentNodeMappings maps component types to ComfyUI loader nodes/fields
// (constants.ts:112-119).
var ComponentNodeMappings = map[string]ComponentNodeMapping{
	"clip": {Field: "clip_name", Node: "CLIPLoader"},
	"t5":   {Field: "clip_name", Node: "CLIPLoader"},
	"vae":  {Field: "vae_name", Node: "VAELoader"},
}
