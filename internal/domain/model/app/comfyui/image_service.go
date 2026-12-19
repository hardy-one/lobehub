package comfyui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DefaultMaxReferenceImageBytes caps one fetched reference image, matching the
// native image runtime's 20 MiB per-reference limit.
const DefaultMaxReferenceImageBytes int64 = 20 << 20

// CreateImagePayload mirrors CreateImagePayload from
// packages/model-runtime/src/types/image.ts:8-11, using the workflow parameter
// shape accepted by the ComfyUI builders.
type CreateImagePayload struct {
	Model  string              `json:"model"`
	Params WorkflowBuildParams `json:"params"`
}

// ImageLayer mirrors one full-canvas layer in CreateImageResponse.
type ImageLayer struct {
	ImageURL string `json:"imageUrl"`
}

// ModelUsage mirrors the token/cost fields of the image response's modelUsage.
// ComfyUI does not report token accounting, so CreateImageResponse.ModelUsage
// stays nil (matching the baseline comfyui/index.ts response of `{imageUrl}`).
type ModelUsage struct {
	InputCharacters   *int64   `json:"inputCharacters,omitempty"`
	InputTextTokens   *int64   `json:"inputTextTokens,omitempty"`
	OutputImageTokens *int64   `json:"outputImageTokens,omitempty"`
	TotalTokens       *int64   `json:"totalTokens,omitempty"`
	Cost              *float64 `json:"cost,omitempty"`
}

// ImageUsage carries the ComfyUI execution metadata that is available in place
// of token usage.
type ImageUsage struct {
	PromptID    string `json:"promptId,omitempty"`
	OutputCount int    `json:"outputCount"`
}

// CreateImageResponse mirrors CreateImageResponse from
// packages/model-runtime/src/types/image.ts:23-47, extended with the decoded
// output image bytes/format and execution metadata.
type CreateImageResponse struct {
	ImageURL   string       `json:"imageUrl"`
	Width      int          `json:"width,omitempty"`
	Height     int          `json:"height,omitempty"`
	ModelUsage *ModelUsage  `json:"modelUsage,omitempty"`
	Layers     []ImageLayer `json:"layers,omitempty"`

	ImageData []byte      `json:"-"`
	MimeType  string      `json:"mimeType,omitempty"`
	Format    string      `json:"format,omitempty"`
	PromptID  string      `json:"promptId,omitempty"`
	Usage     *ImageUsage `json:"usage,omitempty"`
}

// ImageClient is the subset of Client consumed by ImageService.
type ImageClient interface {
	ValidateConnection(ctx context.Context) (bool, error)
	ExecuteWorkflow(
		ctx context.Context,
		workflow *PromptBuilder,
		onProgress ProgressCallback,
	) (*WorkflowResult, error)
	UploadImage(
		ctx context.Context,
		data []byte,
		fileName string,
		options *UploadImageOptions,
	) (*UploadImageResult, error)
	GetPathImage(info ImageOutput) string
	FetchImage(ctx context.Context, info ImageOutput) ([]byte, string, error)
	FetchProtected(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error)
}

// ImageModelResolver is the subset of ModelResolverService consumed by
// ImageService.
type ImageModelResolver interface {
	ValidateModel(ctx context.Context, modelID string) (*ModelValidationResult, error)
}

// ImageWorkflowBuilder is the subset of WorkflowBuilderService consumed by
// ImageService.
type ImageWorkflowBuilder interface {
	BuildWorkflow(
		modelID string,
		detectionResult WorkflowDetectionResult,
		modelFileName string,
		params *WorkflowBuildParams,
	) (*PromptBuilder, error)
}

// ImageServiceOptions configures an ImageService.
type ImageServiceOptions struct {
	ErrorHandler      *ErrorHandler
	MaxReferenceBytes int64
	MaxOutputBytes    int64
	Now               func() time.Time
	IDGenerator       func() string
	OnProgress        func(ProgressInfo)
}

// ImageService mirrors ImageService
// (apps/server/src/services/comfyui/core/imageService.ts:1-274).
//
// CreateImage runs the complete generation flow:
//
//	validate payload -> validate connection -> resolve model -> detect
//	architecture -> fetch/resize/upload reference image -> build workflow ->
//	queue + poll history -> read /view output image -> decode dimensions/format.
type ImageService struct {
	client            ImageClient
	resolver          ImageModelResolver
	builder           ImageWorkflowBuilder
	errorHandler      *ErrorHandler
	maxReferenceBytes int64
	maxOutputBytes    int64
	now               func() time.Time
	idGenerator       func() string
	onProgress        func(ProgressInfo)
}

// NewImageService constructs an ImageService with the baseline positional
// dependencies (client, model resolver, workflow builder).
func NewImageService(
	client ImageClient,
	resolver ImageModelResolver,
	builder ImageWorkflowBuilder,
	options ...ImageServiceOptions,
) *ImageService {
	var resolved ImageServiceOptions
	if len(options) > 0 {
		resolved = options[0]
	}
	handler := NewErrorHandler()
	if concrete, ok := client.(*Client); ok && concrete != nil && concrete.errorHandler != nil {
		handler = concrete.errorHandler
	}
	if resolved.ErrorHandler != nil {
		handler = resolved.ErrorHandler
	}
	service := &ImageService{
		client:            client,
		resolver:          resolver,
		builder:           builder,
		errorHandler:      handler,
		maxReferenceBytes: resolved.MaxReferenceBytes,
		maxOutputBytes:    resolved.MaxOutputBytes,
		now:               resolved.Now,
		idGenerator:       resolved.IDGenerator,
		onProgress:        resolved.OnProgress,
	}
	if service.maxReferenceBytes <= 0 {
		service.maxReferenceBytes = DefaultMaxReferenceImageBytes
	}
	if service.now == nil {
		service.now = time.Now
	}
	if service.idGenerator == nil {
		service.idGenerator = generateShortID
	}
	return service
}

func (s *ImageService) fail(err error) *RuntimeError {
	if err == nil {
		return nil
	}
	if existing, ok := AsRuntimeError(err); ok {
		return existing
	}
	return s.errorHandler.HandleError(err)
}

// CreateImage runs the end-to-end ComfyUI generation flow. All failures are
// mapped through ErrorHandler.
func (s *ImageService) CreateImage(
	ctx context.Context,
	payload CreateImagePayload,
) (*CreateImageResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s == nil || s.client == nil || s.resolver == nil || s.builder == nil {
		return nil, NewErrorHandler().HandleError(NewServicesError(
			"ComfyUI image service dependencies are not configured",
			ServicesReasonInvalidConfig,
			nil,
		))
	}

	model := strings.TrimSpace(payload.Model)
	if model == "" {
		model = strings.TrimSpace(payload.Params.Model)
	}
	if model == "" {
		return nil, s.fail(NewServicesError(
			"ComfyUI model is required",
			ServicesReasonInvalidArgs,
			nil,
		))
	}
	if strings.TrimSpace(payload.Params.Prompt) == "" {
		return nil, s.fail(NewServicesError(
			"Prompt is required",
			ServicesReasonInvalidArgs,
			map[string]any{"model": model},
		))
	}

	params := payload.Params
	if params.Model == "" {
		params.Model = model
	}
	if params.ImageURLs != nil {
		params.ImageURLs = append([]string(nil), params.ImageURLs...)
	}

	connected, err := s.client.ValidateConnection(ctx)
	if err != nil {
		return nil, s.fail(err)
	}
	if !connected {
		return nil, s.fail(NewServicesError(
			"Failed to connect to ComfyUI server",
			ServicesReasonConnectionFailed,
			nil,
		))
	}

	validation, err := s.resolver.ValidateModel(ctx, model)
	if err != nil {
		return nil, s.fail(err)
	}
	if validation == nil || !validation.Exists || validation.ActualFileName == "" {
		return nil, s.fail(NewServicesError(
			"ComfyUI model not found: "+model,
			ServicesReasonModelNotFound,
			map[string]any{"model": model},
		))
	}
	modelFileName := validation.ActualFileName

	detection := DetectModelType(modelFileName)
	if err := s.processImageFetch(ctx, &params, detection.Architecture); err != nil {
		return nil, s.fail(err)
	}

	workflow, err := s.buildWorkflow(model, modelFileName, &params)
	if err != nil {
		return nil, s.fail(err)
	}

	var progress ProgressCallback
	if s.onProgress != nil {
		progress = s.onProgress
	}
	result, err := s.client.ExecuteWorkflow(ctx, workflow, progress)
	if err != nil {
		return nil, s.fail(err)
	}
	if result == nil || len(result.Images) == 0 {
		return nil, s.fail(NewServicesError(
			"Empty result from ComfyUI workflow",
			ServicesReasonEmptyResult,
			map[string]any{"model": model, "prompt": params.Prompt},
		))
	}

	imageInfo := result.Images[0]
	imageURL := s.client.GetPathImage(imageInfo)
	imageData, _, err := s.client.FetchImage(ctx, imageInfo)
	if err != nil {
		return nil, s.fail(err)
	}
	if s.maxOutputBytes > 0 && int64(len(imageData)) > s.maxOutputBytes {
		return nil, s.fail(NewServicesError(
			fmt.Sprintf("Output image exceeds the maximum size of %d bytes", s.maxOutputBytes),
			ServicesReasonImageTooLarge,
			map[string]any{"limit": s.maxOutputBytes, "promptId": result.PromptID},
		))
	}
	decoded, err := DecodeImageInfo(imageData)
	if err != nil {
		return nil, s.fail(NewServicesErrorWithCause(
			"Unable to read output image dimensions",
			ServicesReasonInvalidResponse,
			map[string]any{"promptId": result.PromptID},
			err,
		))
	}

	return &CreateImageResponse{
		ImageURL:  imageURL,
		Width:     decoded.Width,
		Height:    decoded.Height,
		ImageData: imageData,
		MimeType:  decoded.MimeType,
		Format:    decoded.Format,
		PromptID:  result.PromptID,
		Usage: &ImageUsage{
			PromptID:    result.PromptID,
			OutputCount: len(result.Images),
		},
	}, nil
}

func (s *ImageService) processImageFetch(
	ctx context.Context,
	params *WorkflowBuildParams,
	architecture Architecture,
) error {
	imageURL := params.ImageURLValue()
	if imageURL == "" {
		return nil
	}

	var (
		data []byte
		err  error
	)
	switch {
	case strings.HasPrefix(imageURL, "data:"):
		data, err = decodeImageDataURI(imageURL)
		if err != nil {
			return NewServicesErrorWithCause(
				"Invalid image data URI",
				ServicesReasonImageFetchFailed,
				map[string]any{"url": "data:"},
				err,
			)
		}
		if s.maxReferenceBytes > 0 && int64(len(data)) > s.maxReferenceBytes {
			return NewServicesError(
				fmt.Sprintf("Image exceeds the maximum size of %d bytes", s.maxReferenceBytes),
				ServicesReasonImageTooLarge,
				map[string]any{"limit": s.maxReferenceBytes, "url": "data:"},
			)
		}
	case !strings.Contains(imageURL, "://"):
		// Already a ComfyUI filename (not a URL); nothing to fetch or upload.
		return nil
	default:
		data, _, err = s.client.FetchProtected(ctx, imageURL, s.maxReferenceBytes)
		if err != nil {
			return err
		}
	}

	if len(data) == 0 {
		return NewServicesError(
			"Invalid image data",
			ServicesReasonImageFetchFailed,
			map[string]any{"url": imageURL},
		)
	}

	decoded, err := DecodeImageInfo(data)
	if err != nil {
		return NewServicesErrorWithCause(
			"Unable to read image dimensions",
			ServicesReasonImageFetchFailed,
			map[string]any{"url": imageURL},
			err,
		)
	}

	if params.Width == nil {
		width := decoded.Width
		params.Width = &width
	}
	if params.Height == nil {
		height := decoded.Height
		params.Height = &height
	}

	if _, supported := modelResizeLimits[architecture]; supported {
		resize, resizeErr := DefaultImageResizer.CalculateTargetDimensions(
			decoded.Width,
			decoded.Height,
			architecture,
		)
		if resizeErr != nil {
			return resizeErr
		}
		if resize.NeedsResize {
			resized, resizeErr := ResizeImage(data, resize.Width, resize.Height)
			if resizeErr != nil {
				return NewServicesErrorWithCause(
					"Failed to resize image for ComfyUI",
					ServicesReasonImageFetchFailed,
					map[string]any{
						"height": resize.Height,
						"url":    imageURL,
						"width":  resize.Width,
					},
					resizeErr,
				)
			}
			data = resized
		}
	}

	fileName := fmt.Sprintf(
		"LobeChat_img2img_%d_%s.png",
		s.now().UnixMilli(),
		s.idGenerator(),
	)
	uploaded, err := s.client.UploadImage(ctx, data, fileName, nil)
	if err != nil {
		return err
	}
	if uploaded == nil || uploaded.Filename == "" {
		return NewServicesError(
			"Failed to upload image to ComfyUI server",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
		)
	}

	params.ImageURL = uploaded.Filename
	if params.ImageURLs != nil {
		urls := append([]string(nil), params.ImageURLs...)
		if len(urls) > 0 {
			urls[0] = uploaded.Filename
		}
		params.ImageURLs = urls
	}
	return nil
}

func (s *ImageService) buildWorkflow(
	model, modelFileName string,
	params *WorkflowBuildParams,
) (*PromptBuilder, error) {
	detectionResult := DetectModelType(modelFileName)
	if !detectionResult.IsSupported {
		return nil, NewServicesError(
			"Unsupported model type: "+model,
			ServicesReasonModelNotFound,
			map[string]any{"model": model, "modelFileName": modelFileName},
		)
	}
	workflow, err := s.builder.BuildWorkflow(model, detectionResult, modelFileName, params)
	if err != nil {
		return nil, err
	}
	if workflow == nil {
		return nil, NewServicesError(
			"Failed to build ComfyUI workflow",
			ServicesReasonWorkflowBuildFailed,
			map[string]any{"model": model, "modelFileName": modelFileName},
		)
	}
	return workflow, nil
}

func decodeImageDataURI(raw string) ([]byte, error) {
	const marker = ";base64,"
	index := strings.Index(raw, marker)
	if !strings.HasPrefix(raw, "data:") || index < 0 {
		return nil, errors.New("unsupported data URI format")
	}
	encoded := raw[index+len(marker):]
	if strings.TrimSpace(encoded) == "" {
		return nil, errors.New("data URI is empty")
	}
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		default:
			return r
		}
	}, encoded)
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "="))
	}
	if err != nil || len(decoded) == 0 {
		return nil, errors.New("invalid base64 image data")
	}
	return decoded, nil
}

func generateShortID() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"
	var bytes [4]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return fmt.Sprintf("%04x", time.Now().UnixNano()&0xffff)
	}
	out := make([]byte, len(bytes))
	for i, b := range bytes {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}
