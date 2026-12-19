package comfyui

import (
	"fmt"
	"math"
)

// ImageResizeLimits mirrors the per-architecture MODEL_LIMITS table from
// apps/server/src/services/comfyui/utils/imageResizer.ts:8-39.
type ImageResizeLimits struct {
	Max      int
	Min      int
	Optimal  int
	Step     int
	RatioMin float64
	RatioMax float64
	HasRatio bool
}

var modelResizeLimits = map[Architecture]ImageResizeLimits{
	ArchitectureFLUX: {
		Max:      1440,
		Min:      256,
		Step:     32,
		RatioMin: 9.0 / 21.0,
		RatioMax: 21.0 / 9.0,
		HasRatio: true,
	},
	ArchitectureSD1: {
		Max:     768,
		Min:     256,
		Optimal: 512,
	},
	ArchitectureSD3: {
		Max:     2048,
		Min:     512,
		Optimal: 1024,
	},
	ArchitectureSDXL: {
		Max:     2048,
		Min:     512,
		Optimal: 1024,
	},
}

// ResizeResult mirrors the baseline calculateTargetDimensions return shape.
type ResizeResult struct {
	Width       int
	Height      int
	NeedsResize bool
}

// ImageResizer mirrors ImageResizer
// (apps/server/src/services/comfyui/utils/imageResizer.ts:42-173).
type ImageResizer struct{}

// NewImageResizer creates an ImageResizer.
func NewImageResizer() *ImageResizer {
	return &ImageResizer{}
}

// DefaultImageResizer mirrors the baseline exported `imageResizer` singleton.
var DefaultImageResizer = NewImageResizer()

// GetModelLimits returns the resize limits for architecture.
func (r *ImageResizer) GetModelLimits(architecture Architecture) (ImageResizeLimits, bool) {
	limits, ok := modelResizeLimits[architecture]
	return limits, ok
}

// CalculateTargetDimensions mirrors calculateTargetDimensions
// (imageResizer.ts:74-166): dimensions inside the model limits are returned
// unchanged (no step rounding); out-of-range dimensions are proportionally
// scaled, clamped to [min, max] and, for FLUX, rounded to the 32px step.
//
// The baseline throws a TypeError for an unknown architecture and produces
// NaN/Infinity for non-positive dimensions. The Go port returns an explicit
// error instead of panicking or emitting invalid dimensions.
func (r *ImageResizer) CalculateTargetDimensions(
	width, height int,
	architecture Architecture,
) (ResizeResult, error) {
	limits, ok := modelResizeLimits[architecture]
	if !ok {
		return ResizeResult{}, NewUtilsError(
			fmt.Sprintf("Unsupported architecture for image resizing: %s", architecture),
			UtilsReasonInvalidModelFormat,
			map[string]any{"architecture": string(architecture)},
		)
	}
	if width <= 0 || height <= 0 {
		return ResizeResult{}, NewUtilsError(
			"Image dimensions must be positive",
			UtilsReasonInvalidDimensions,
			map[string]any{"height": height, "width": width},
		)
	}

	maxDimension := max(width, height)
	minDimension := min(width, height)

	if maxDimension <= limits.Max && minDimension >= limits.Min {
		return ResizeResult{
			Height:      height,
			NeedsResize: false,
			Width:       width,
		}, nil
	}

	scaleFactor := 1.0
	if maxDimension > limits.Max {
		scaleFactor = float64(limits.Max) / float64(maxDimension)
	}
	if minDimension < limits.Min {
		minScaleFactor := float64(limits.Min) / float64(minDimension)
		scaleFactor = math.Max(scaleFactor, minScaleFactor)
	}

	newWidth := clampInt(int(math.Round(float64(width)*scaleFactor)), limits.Min, limits.Max)
	newHeight := clampInt(int(math.Round(float64(height)*scaleFactor)), limits.Min, limits.Max)

	if limits.Step > 0 {
		newWidth = roundToStep(newWidth, limits.Step)
		newHeight = roundToStep(newHeight, limits.Step)
		newWidth = clampInt(newWidth, limits.Min, limits.Max)
		newHeight = clampInt(newHeight, limits.Min, limits.Max)
	}

	return ResizeResult{
		Height:      newHeight,
		NeedsResize: true,
		Width:       newWidth,
	}, nil
}

// CalculateTargetDimensions calls DefaultImageResizer.
func CalculateTargetDimensions(
	width, height int,
	architecture Architecture,
) (ResizeResult, error) {
	return DefaultImageResizer.CalculateTargetDimensions(width, height, architecture)
}

func roundToStep(value, step int) int {
	return int(math.Round(float64(value)/float64(step))) * step
}

func clampInt(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}
