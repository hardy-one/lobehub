package comfyui

import "errors"

// Config layer error reasons, mirroring apps/server/src/services/comfyui/errors/configError.ts.
const (
	ConfigReasonParseError    = "CONFIG_PARSE_ERROR"
	ConfigReasonInvalidConfig = "INVALID_CONFIG"
	ConfigReasonMissingConfig = "MISSING_CONFIG"
	ConfigReasonRegistryError = "REGISTRY_ERROR"
)

// Workflow layer error reasons, mirroring apps/server/src/services/comfyui/errors/workflowError.ts.
const (
	WorkflowReasonInvalidConfig    = "INVALID_CONFIG"
	WorkflowReasonInvalidParams    = "INVALID_PARAMS"
	WorkflowReasonMissingComponent = "MISSING_COMPONENT"
	WorkflowReasonMissingEncoder   = "MISSING_ENCODER"
	WorkflowReasonUnsupportedModel = "UNSUPPORTED_MODEL"
)

// Services layer error reasons, mirroring
// apps/server/src/services/comfyui/errors/servicesError.ts:30-56.
const (
	ServicesReasonInvalidArgs           = "INVALID_ARGS"
	ServicesReasonInvalidAuth           = "INVALID_AUTH"
	ServicesReasonConnectionFailed      = "CONNECTION_FAILED"
	ServicesReasonInvalidConfig         = "INVALID_CONFIG"
	ServicesReasonExecutionFailed       = "EXECUTION_FAILED"
	ServicesReasonUploadFailed          = "UPLOAD_FAILED"
	ServicesReasonModelNotFound         = "MODEL_NOT_FOUND"
	ServicesReasonEmptyResult           = "EMPTY_RESULT"
	ServicesReasonImageFetchFailed      = "IMAGE_FETCH_FAILED"
	ServicesReasonImageTooLarge         = "IMAGE_TOO_LARGE"
	ServicesReasonUnsupportedProtocol   = "UNSUPPORTED_PROTOCOL"
	ServicesReasonModelValidationFailed = "MODEL_VALIDATION_FAILED"
	ServicesReasonWorkflowBuildFailed   = "WORKFLOW_BUILD_FAILED"

	// Native service-layer extensions for transport hardening. The baseline
	// surfaces these as generic fetch/response failures; the Go port keeps
	// explicit reasons so callers can distinguish timeout, size and SSRF
	// refusals without parsing messages.
	ServicesReasonResponseTooLarge = "RESPONSE_TOO_LARGE"
	ServicesReasonTimeout          = "TIMEOUT"
	ServicesReasonInvalidResponse  = "INVALID_RESPONSE"
	ServicesReasonSSRFBlocked      = "SSRF_BLOCKED"
)

// Utils layer error reasons, mirroring
// apps/server/src/services/comfyui/errors/utilsError.ts:22-35.
const (
	UtilsReasonConnectionError    = "CONNECTION_ERROR"
	UtilsReasonDetectionFailed    = "DETECTION_FAILED"
	UtilsReasonInvalidAPIKey      = "INVALID_API_KEY"
	UtilsReasonInvalidDimensions  = "INVALID_DIMENSIONS"
	UtilsReasonInvalidModelFormat = "INVALID_MODEL_FORMAT"
	UtilsReasonModelNotFound      = "MODEL_NOT_FOUND"
	UtilsReasonNoBuilderFound     = "NO_BUILDER_FOUND"
	UtilsReasonPermissionDenied   = "PERMISSION_DENIED"
	UtilsReasonRoutingFailed      = "ROUTING_FAILED"
	UtilsReasonServiceUnavailable = "SERVICE_UNAVAILABLE"
)

// Model resolver error reasons, mirroring
// apps/server/src/services/comfyui/errors/modelResolverError.ts:24-34.
const (
	ModelResolverReasonComponentNotFound  = "COMPONENT_NOT_FOUND"
	ModelResolverReasonConnectionError    = "CONNECTION_ERROR"
	ModelResolverReasonInvalidAPIKey      = "INVALID_API_KEY"
	ModelResolverReasonInvalidModelFormat = "INVALID_MODEL_FORMAT"
	ModelResolverReasonModelNotFound      = "MODEL_NOT_FOUND"
	ModelResolverReasonNoModelsAvailable  = "NO_MODELS_AVAILABLE"
	ModelResolverReasonPermissionDenied   = "PERMISSION_DENIED"
	ModelResolverReasonServiceUnavailable = "SERVICE_UNAVAILABLE"
)

// ComfyUIError mirrors the baseline ComfyUIInternalError base class: a
// human-readable message, a stable reason code and structured details.
type ComfyUIError struct {
	Name    string
	Message string
	Reason  string
	Details map[string]any
	// Cause optionally retains the underlying transport or parser error.
	// Error() never echoes it; callers use errors.Is / errors.As.
	Cause error
}

func (e *ComfyUIError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap exposes Cause to errors.Is / errors.As.
func (e *ComfyUIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// ConfigError is thrown by configuration/registry helpers.
type ConfigError struct {
	*ComfyUIError
}

// NewConfigError constructs a ConfigError with the given reason and details.
func NewConfigError(message, reason string, details map[string]any) *ConfigError {
	return &ConfigError{
		ComfyUIError: &ComfyUIError{
			Name:    "ConfigError",
			Message: message,
			Reason:  reason,
			Details: details,
		},
	}
}

// WorkflowError is thrown while detecting, routing or building workflows.
type WorkflowError struct {
	*ComfyUIError
}

// NewWorkflowError constructs a WorkflowError with the given reason and details.
func NewWorkflowError(message, reason string, details map[string]any) *WorkflowError {
	return &WorkflowError{
		ComfyUIError: &ComfyUIError{
			Name:    "WorkflowError",
			Message: message,
			Reason:  reason,
			Details: details,
		},
	}
}

// ServicesError is thrown by the ComfyUI service layer (auth, client,
// connection, image service and model resolver). It mirrors ServicesError
// from apps/server/src/services/comfyui/errors/servicesError.ts.
type ServicesError struct {
	*ComfyUIError
}

// NewServicesError constructs a ServicesError with the given reason and details.
func NewServicesError(message, reason string, details map[string]any) *ServicesError {
	return NewServicesErrorWithCause(message, reason, details, nil)
}

// NewServicesErrorWithCause constructs a ServicesError that retains cause for
// errors.Is / errors.As without including it in the message.
func NewServicesErrorWithCause(
	message, reason string,
	details map[string]any,
	cause error,
) *ServicesError {
	return &ServicesError{
		ComfyUIError: &ComfyUIError{
			Name:    "ServicesError",
			Message: message,
			Reason:  reason,
			Details: details,
			Cause:   cause,
		},
	}
}

// UtilsError mirrors UtilsError from errors/utilsError.ts.
type UtilsError struct {
	*ComfyUIError
}

// NewUtilsError constructs a UtilsError with the given reason and details.
func NewUtilsError(message, reason string, details map[string]any) *UtilsError {
	return &UtilsError{
		ComfyUIError: &ComfyUIError{
			Name:    "UtilsError",
			Message: message,
			Reason:  reason,
			Details: details,
		},
	}
}

// ModelResolverError mirrors ModelResolverError from
// errors/modelResolverError.ts. The baseline constructor takes reason first;
// the Go constructor keeps that argument order.
type ModelResolverError struct {
	*ComfyUIError
}

// NewModelResolverError constructs a ModelResolverError.
func NewModelResolverError(reason, message string, details map[string]any) *ModelResolverError {
	return &ModelResolverError{
		ComfyUIError: &ComfyUIError{
			Name:    "ModelResolverError",
			Message: message,
			Reason:  reason,
			Details: details,
		},
	}
}

// AsConfigError extracts a *ConfigError from err.
func AsConfigError(err error) (*ConfigError, bool) {
	var target *ConfigError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// AsServicesError extracts a *ServicesError from err.
func AsServicesError(err error) (*ServicesError, bool) {
	var target *ServicesError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// AsUtilsError extracts a *UtilsError from err.
func AsUtilsError(err error) (*UtilsError, bool) {
	var target *UtilsError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// AsModelResolverError extracts a *ModelResolverError from err.
func AsModelResolverError(err error) (*ModelResolverError, bool) {
	var target *ModelResolverError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// AsWorkflowError extracts a *WorkflowError from err.
func AsWorkflowError(err error) (*WorkflowError, bool) {
	var target *WorkflowError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}
