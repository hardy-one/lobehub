package app

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// dispatchImageOverride routes the fifteen providers whose baseline
// createImage is a dedicated createImage.ts override instead of the generic
// OpenAI-compatible Images/chat path, plus ComfyUI's dedicated workflow
// adapter.
func (g *ImageGenerator) dispatchImageOverride(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, bool, *Error) {
	switch manifest.ID {
	case "azure":
		result, err := g.createAzureImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "bfl":
		result, err := g.createBFLImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "comfyui":
		result, err := g.createComfyUIImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "fal":
		result, err := g.createFalImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "google":
		result, err := g.createGoogleImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "hunyuan":
		result, err := g.createHunyuanImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "minimax":
		result, err := g.createMiniMaxImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "qwen":
		result, err := g.createQwenImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "replicate":
		result, err := g.createReplicateImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "siliconcloud":
		result, err := g.createSiliconCloudImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "stepfun":
		result, err := g.createStepfunImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "vertexai":
		result, err := g.createVertexAIImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "volcengine":
		result, err := g.createVolcengineImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "wenxin":
		result, err := g.createWenxinImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "xai":
		result, err := g.createXAIImage(ctx, req, manifest, span, secrets)
		return result, true, err
	case "zhipu":
		result, err := g.createZhipuImage(ctx, req, manifest, span, secrets)
		return result, true, err
	default:
		return nil, false, nil
	}
}

func newImageOverrideInfo(
	manifest providers.Provider,
	req CreateImageRequest,
	secrets *[]string,
) runtimeErrorInfo {
	info := runtimeErrorInfo{
		provider:   manifest.ID,
		model:      req.Model,
		protocol:   manifest.Protocol,
		authScheme: manifest.AuthScheme,
	}
	if secrets != nil {
		info.secrets = append([]string(nil), (*secrets)...)
	}
	return info
}
