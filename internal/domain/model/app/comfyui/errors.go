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

// ComfyUIError mirrors the baseline ComfyUIInternalError base class: a
// human-readable message, a stable reason code and structured details.
type ComfyUIError struct {
	Name    string
	Message string
	Reason  string
	Details map[string]any
}

func (e *ComfyUIError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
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

// AsConfigError extracts a *ConfigError from err.
func AsConfigError(err error) (*ConfigError, bool) {
	var target *ConfigError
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
