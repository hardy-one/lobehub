package comfyui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ModelValidationResult mirrors the baseline ModelValidationResult shape.
type ModelValidationResult struct {
	ActualFileName string `json:"actualFileName,omitempty"`
	Exists         bool   `json:"exists"`
}

// ModelResolverOptions configures a ModelResolverService.
type ModelResolverOptions struct {
	CacheTTL time.Duration
	Now      func() time.Time
}

type modelResolutionDetails struct {
	cleanID       string
	expectedFiles []string
	fileName      string
	variant       string
}

// ModelResolverService mirrors ModelResolverService
// (apps/server/src/services/comfyui/core/modelResolverService.ts:1-290).
//
// It resolves frontend model IDs to ComfyUI checkpoint filenames, combines the
// static ModelRegistry / ModelIDVariantMap with live /object_info data, and
// implements the package's ModelResolver port for workflow builders.
type ModelResolverService struct {
	client *Client
	cache  *TTLCacheManager
}

// NewModelResolverService creates a resolver backed by client. Model filename
// resolution is cached for one minute by default.
func NewModelResolverService(
	client *Client,
	options ...ModelResolverOptions,
) *ModelResolverService {
	ttl := DefaultCacheTTL
	var clock func() time.Time
	if len(options) > 0 {
		if options[0].CacheTTL > 0 {
			ttl = options[0].CacheTTL
		}
		clock = options[0].Now
	}
	cacheOptions := make([]CacheOption, 0, 1)
	if clock != nil {
		cacheOptions = append(cacheOptions, WithCacheClock(clock))
	}
	return &ModelResolverService{
		client: client,
		cache:  NewTTLCacheManager(ttl, cacheOptions...),
	}
}

var _ ModelResolver = (*ModelResolverService)(nil)

func (s *ModelResolverService) ensureClient() error {
	if s == nil || s.client == nil {
		return NewServicesError(
			"ComfyUI client is required for model resolution",
			ServicesReasonInvalidConfig,
			nil,
		)
	}
	return nil
}

func (s *ModelResolverService) resolveModelDetails(
	ctx context.Context,
	modelID string,
) (*modelResolutionDetails, error) {
	if err := s.ensureClient(); err != nil {
		return nil, err
	}
	cleanID := strings.TrimPrefix(modelID, "comfyui/")
	mappedVariant := ModelIDVariantMap[cleanID]

	expectedFiles := make([]string, 0)
	if mappedVariant != "" {
		expectedFiles = GetModelsByVariant(mappedVariant)
	}

	// Special handling for custom SD models: force the fixed filename after
	// verifying it exists on the server.
	if cleanID == "stable-diffusion-custom" || cleanID == "stable-diffusion-custom-refiner" {
		serverModels, err := s.GetAvailableModelFiles(ctx)
		if err != nil {
			return nil, err
		}
		fileName := ""
		if containsStringValue(serverModels, CustomSDConfig.ModelFilename) {
			fileName = CustomSDConfig.ModelFilename
		}
		return &modelResolutionDetails{
			cleanID:       cleanID,
			expectedFiles: expectedFiles,
			fileName:      fileName,
			variant:       mappedVariant,
		}, nil
	}

	// 1. Try the model ID -> variant mapping, preferring server availability in
	// priority order.
	if mappedVariant != "" {
		serverModels, err := s.GetAvailableModelFiles(ctx)
		if err != nil {
			return nil, err
		}
		for _, filename := range expectedFiles {
			if containsStringValue(serverModels, filename) {
				return &modelResolutionDetails{
					cleanID:       cleanID,
					expectedFiles: expectedFiles,
					fileName:      filename,
					variant:       mappedVariant,
				}, nil
			}
		}
	}

	// 2. Direct registry lookup: the registry key is already a filename.
	if _, ok := ModelRegistry[cleanID]; ok {
		return &modelResolutionDetails{
			cleanID:       cleanID,
			expectedFiles: expectedFiles,
			fileName:      cleanID,
			variant:       mappedVariant,
		}, nil
	}

	// 3. Already a model filename format: check server availability.
	if isSupportedModelFile(cleanID) {
		serverModels, err := s.GetAvailableModelFiles(ctx)
		if err != nil {
			return nil, err
		}
		if containsStringValue(serverModels, cleanID) {
			return &modelResolutionDetails{
				cleanID:       cleanID,
				expectedFiles: expectedFiles,
				fileName:      cleanID,
				variant:       mappedVariant,
			}, nil
		}
	}

	return &modelResolutionDetails{
		cleanID:       cleanID,
		expectedFiles: expectedFiles,
		fileName:      "",
		variant:       mappedVariant,
	}, nil
}

// ResolveModelFileName resolves a model ID to its filename. It returns an
// empty string (and nil error) when the model cannot be resolved, mirroring
// the baseline's `undefined` return. Results are cached for one minute.
func (s *ModelResolverService) ResolveModelFileName(
	ctx context.Context,
	modelID string,
) (string, error) {
	if err := s.ensureClient(); err != nil {
		return "", err
	}
	return CacheGetContext(
		s.cache,
		ctx,
		"model:"+modelID,
		func(ctx context.Context) (string, error) {
			details, err := s.resolveModelDetails(ctx, modelID)
			if err != nil {
				return "", err
			}
			return details.fileName, nil
		},
	)
}

// GetAvailableModelFiles returns the checkpoints reported by ComfyUI
// (via Client.GetCheckpoints, which caches for one minute).
func (s *ModelResolverService) GetAvailableModelFiles(ctx context.Context) ([]string, error) {
	if err := s.ensureClient(); err != nil {
		return nil, err
	}
	checkpoints, err := s.client.GetCheckpoints(ctx)
	if err != nil {
		return nil, err
	}
	if checkpoints == nil {
		return []string{}, nil
	}
	return checkpoints, nil
}

// GetAvailableVAEFiles implements the ModelResolver interface used by the
// workflow builders. It reads VAELoader.input.required.vae_name[0] from
// /object_info.
func (s *ModelResolverService) GetAvailableVAEFiles() ([]string, error) {
	return s.GetAvailableVAEFilesContext(context.Background())
}

// GetAvailableVAEFilesContext is the context-aware form of GetAvailableVAEFiles.
func (s *ModelResolverService) GetAvailableVAEFilesContext(
	ctx context.Context,
) ([]string, error) {
	if err := s.ensureClient(); err != nil {
		return nil, err
	}
	return s.GetAvailableComponentFiles(ctx, "VAELoader", "vae_name")
}

// GetAvailableComponentFiles returns the available files for any loader node
// and input field (for example CLIPLoader/clip_name, VAELoader/vae_name).
func (s *ModelResolverService) GetAvailableComponentFiles(
	ctx context.Context,
	loaderNode, inputKey string,
) ([]string, error) {
	if err := s.ensureClient(); err != nil {
		return nil, err
	}
	nodeDefs, err := s.client.GetNodeDefs(ctx, loaderNode)
	if err != nil {
		return nil, err
	}
	return extractNodeFileList(nodeDefs, loaderNode, inputKey), nil
}

// GetOptimalComponent implements the ModelResolver port with a background
// context. It returns an empty string (and nil error) when no configured
// component is available on the server, mirroring the baseline's undefined
// return.
func (s *ModelResolverService) GetOptimalComponent(
	componentType, modelFamily string,
) (string, error) {
	return s.GetOptimalComponentContext(context.Background(), componentType, modelFamily)
}

// GetOptimalComponentContext resolves the highest-priority configured
// component (lowest priority number, preserving baseline insertion order for
// ties) that is present on the ComfyUI server.
func (s *ModelResolverService) GetOptimalComponentContext(
	ctx context.Context,
	componentType, modelFamily string,
) (string, error) {
	if err := s.ensureClient(); err != nil {
		return "", err
	}
	type candidate struct {
		name     string
		priority int
	}
	candidates := make([]candidate, 0)
	for _, entry := range systemComponentEntries {
		if entry.Config.Type == componentType && entry.Config.ModelFamily == modelFamily {
			candidates = append(candidates, candidate{
				name:     entry.Name,
				priority: entry.Config.Priority,
			})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].priority < candidates[j].priority
	})

	nodeMapping, ok := ComponentNodeMappings[componentType]
	if !ok {
		return "", nil
	}
	serverFiles, err := s.GetAvailableComponentFiles(ctx, nodeMapping.Node, nodeMapping.Field)
	if err != nil {
		return "", err
	}
	for _, item := range candidates {
		if containsStringValue(serverFiles, item.name) {
			return item.name, nil
		}
	}
	return "", nil
}

// ValidateModel resolves a model and returns its actual filename, or a
// ModelResolverError with the expected priority files when it is not found.
func (s *ModelResolverService) ValidateModel(
	ctx context.Context,
	modelID string,
) (*ModelValidationResult, error) {
	details, err := s.resolveModelDetails(ctx, modelID)
	if err != nil {
		return nil, err
	}
	if details.fileName == "" {
		topPriority := make([]string, 0, 1)
		if len(details.expectedFiles) > 0 {
			topPriority = details.expectedFiles[:1]
		}
		message := fmt.Sprintf(
			"Model not found: %s, please install one first.",
			strings.Join(topPriority, ", "),
		)
		var variant any
		if details.variant != "" {
			variant = details.variant
		}
		return nil, NewModelResolverError(
			ModelResolverReasonModelNotFound,
			message,
			map[string]any{
				"expectedFiles": details.expectedFiles,
				"modelId":       modelID,
				"variant":       variant,
			},
		)
	}
	return &ModelValidationResult{
		ActualFileName: details.fileName,
		Exists:         true,
	}, nil
}

func isSupportedModelFile(filename string) bool {
	for _, extension := range SupportedModelFormats {
		if strings.HasSuffix(filename, extension) {
			return true
		}
	}
	return false
}

func containsStringValue(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
