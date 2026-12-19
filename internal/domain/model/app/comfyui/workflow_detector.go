package comfyui

import "strings"

// Architecture mirrors the union accepted by WorkflowDetectionResult.
type Architecture string

const (
	ArchitectureFLUX    Architecture = "FLUX"
	ArchitectureSD3     Architecture = "SD3"
	ArchitectureSD1     Architecture = "SD1"
	ArchitectureSDXL    Architecture = "SDXL"
	ArchitectureUnknown Architecture = "unknown"
)

// Variant aliases mirror FluxVariant / SD3Variant / SDVariant in
// utils/workflowDetector.ts:11-13.
type FluxVariant string

const (
	FluxVariantDev     FluxVariant = "dev"
	FluxVariantSchnell FluxVariant = "schnell"
	FluxVariantKontext FluxVariant = "kontext"
)

type SD3Variant string

const (
	SD3VariantSD35  SD3Variant = "sd35"
	SD3VariantSDT2I SD3Variant = "sd-t2i"
)

type SDVariant string

const (
	SDVariantT2I      SDVariant = "sd-t2i"
	SDVariantI2I      SDVariant = "sd-i2i"
	SDVariantCustomSD SDVariant = "custom-sd"
)

// WorkflowDetectionResult mirrors WorkflowDetectionResult
// (workflowDetector.ts:6-10).
type WorkflowDetectionResult struct {
	Architecture Architecture `json:"architecture"`
	IsSupported  bool         `json:"isSupported"`
	Variant      string       `json:"variant,omitempty"`
}

// WorkflowDetector mirrors the WorkflowDetector object
// (workflowDetector.ts:18-59).
type WorkflowDetector struct{}

// DetectModelType mirrors WorkflowDetector.detectModelType.
func (WorkflowDetector) DetectModelType(modelID string) WorkflowDetectionResult {
	return DetectModelType(modelID)
}

// DetectModelType resolves a model ID/filename to its architecture and
// variant using the static model registry (workflowDetector.ts:22-58).
func DetectModelType(modelID string) WorkflowDetectionResult {
	cleanID := strings.TrimPrefix(modelID, "comfyui/")

	if cleanID == "stable-diffusion-custom" || cleanID == "stable-diffusion-custom-refiner" {
		return WorkflowDetectionResult{
			Architecture: ArchitectureSDXL,
			IsSupported:  true,
			Variant:      "custom-sd",
		}
	}

	config := ResolveModel(cleanID)
	if config == nil {
		return WorkflowDetectionResult{
			Architecture: ArchitectureUnknown,
			IsSupported:  false,
		}
	}

	var architecture Architecture
	switch config.ModelFamily {
	case ModelFamilyFLUX:
		architecture = ArchitectureFLUX
	case ModelFamilySD3:
		architecture = ArchitectureSD3
	case ModelFamilySD1:
		architecture = ArchitectureSD1
	case ModelFamilySDXL:
		architecture = ArchitectureSDXL
	default:
		architecture = ArchitectureUnknown
	}

	return WorkflowDetectionResult{
		Architecture: architecture,
		IsSupported:  true,
		Variant:      config.Variant,
	}
}
