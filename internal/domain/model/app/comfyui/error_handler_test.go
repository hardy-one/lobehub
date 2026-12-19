package comfyui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestErrorHandlerInternalErrorMappings(t *testing.T) {
	handler := NewErrorHandler()

	t.Run("config errors", func(t *testing.T) {
		for _, reason := range []string{
			ConfigReasonInvalidConfig,
			ConfigReasonMissingConfig,
			ConfigReasonParseError,
			ConfigReasonRegistryError,
			"UNKNOWN_REASON",
		} {
			runtimeErr := handler.HandleError(NewConfigError("Config is invalid", reason, map[string]any{"config": "test"}))
			if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIBizError {
				t.Errorf("reason %q type = %q", reason, runtimeErr.ErrorType)
			}
			if runtimeErr.ErrorInfo.Message != "Config is invalid" ||
				runtimeErr.ErrorInfo.Details["config"] != "test" ||
				runtimeErr.ErrorInfo.OriginalReason != reason ||
				runtimeErr.ErrorInfo.OriginalErrorType != "ConfigError" {
				t.Errorf("reason %q info = %+v", reason, runtimeErr.ErrorInfo)
			}
			if runtimeErr.Provider != ComfyUIProvider {
				t.Errorf("provider = %q", runtimeErr.Provider)
			}
		}
	})

	t.Run("workflow errors", func(t *testing.T) {
		tests := map[string]RuntimeErrorType{
			WorkflowReasonInvalidConfig:    RuntimeErrorTypeComfyUIWorkflowError,
			WorkflowReasonInvalidParams:    RuntimeErrorTypeComfyUIWorkflowError,
			WorkflowReasonMissingComponent: RuntimeErrorTypeComfyUIModelError,
			WorkflowReasonMissingEncoder:   RuntimeErrorTypeComfyUIModelError,
			WorkflowReasonUnsupportedModel: RuntimeErrorTypeModelNotFound,
			"UNKNOWN":                      RuntimeErrorTypeComfyUIWorkflowError,
		}
		for reason, want := range tests {
			runtimeErr := handler.HandleError(NewWorkflowError("Workflow failed", reason, nil))
			if runtimeErr.ErrorType != want {
				t.Errorf("reason %q type = %q, want %q", reason, runtimeErr.ErrorType, want)
			}
		}
	})

	t.Run("services errors including details override", func(t *testing.T) {
		tests := map[string]RuntimeErrorType{
			ServicesReasonInvalidArgs:           RuntimeErrorTypeInvalidComfyUIArgs,
			ServicesReasonInvalidAuth:           RuntimeErrorTypeInvalidProviderAPIKey,
			ServicesReasonConnectionFailed:      RuntimeErrorTypeInvalidProviderAPIKey,
			ServicesReasonInvalidConfig:         RuntimeErrorTypeInvalidComfyUIArgs,
			ServicesReasonUploadFailed:          RuntimeErrorTypeComfyUIBizError,
			ServicesReasonExecutionFailed:       RuntimeErrorTypeComfyUIWorkflowError,
			ServicesReasonModelNotFound:         RuntimeErrorTypeModelNotFound,
			ServicesReasonEmptyResult:           RuntimeErrorTypeComfyUIBizError,
			ServicesReasonImageFetchFailed:      RuntimeErrorTypeComfyUIBizError,
			ServicesReasonImageTooLarge:         RuntimeErrorTypeComfyUIBizError,
			ServicesReasonUnsupportedProtocol:   RuntimeErrorTypeComfyUIBizError,
			ServicesReasonModelValidationFailed: RuntimeErrorTypeModelNotFound,
			ServicesReasonWorkflowBuildFailed:   RuntimeErrorTypeComfyUIWorkflowError,
			ServicesReasonResponseTooLarge:      RuntimeErrorTypeComfyUIBizError,
			ServicesReasonInvalidResponse:       RuntimeErrorTypeComfyUIBizError,
			ServicesReasonSSRFBlocked:           RuntimeErrorTypeComfyUIBizError,
			ServicesReasonTimeout:               RuntimeErrorTypeComfyUIServiceUnavailable,
			"UNMAPPED":                          RuntimeErrorTypeComfyUIBizError,
		}
		for reason, want := range tests {
			runtimeErr := handler.HandleError(NewServicesError("Service error", reason, map[string]any{"model": "test"}))
			if runtimeErr.ErrorType != want {
				t.Errorf("reason %q type = %q, want %q", reason, runtimeErr.ErrorType, want)
			}
		}
		override := handler.HandleError(NewServicesError(
			"override",
			ServicesReasonInvalidArgs,
			map[string]any{"errorType": string(RuntimeErrorTypePermissionDenied)},
		))
		if override.ErrorType != RuntimeErrorTypePermissionDenied {
			t.Errorf("override type = %q", override.ErrorType)
		}
	})

	t.Run("utils and model resolver errors", func(t *testing.T) {
		tests := map[string]RuntimeErrorType{
			UtilsReasonConnectionError:    RuntimeErrorTypeComfyUIServiceUnavailable,
			UtilsReasonDetectionFailed:    RuntimeErrorTypeComfyUIBizError,
			UtilsReasonInvalidAPIKey:      RuntimeErrorTypeInvalidProviderAPIKey,
			UtilsReasonInvalidModelFormat: RuntimeErrorTypeComfyUIBizError,
			UtilsReasonModelNotFound:      RuntimeErrorTypeModelNotFound,
			UtilsReasonNoBuilderFound:     RuntimeErrorTypeComfyUIWorkflowError,
			UtilsReasonPermissionDenied:   RuntimeErrorTypePermissionDenied,
			UtilsReasonRoutingFailed:      RuntimeErrorTypeComfyUIWorkflowError,
			UtilsReasonServiceUnavailable: RuntimeErrorTypeComfyUIServiceUnavailable,
		}
		for reason, want := range tests {
			runtimeErr := handler.HandleError(NewUtilsError("Util error", reason, nil))
			if runtimeErr.ErrorType != want {
				t.Errorf("UtilsError reason %q type = %q, want %q", reason, runtimeErr.ErrorType, want)
			}
			resolverErr := handler.HandleError(NewModelResolverError(reason, "Resolver error", nil))
			if resolverErr.ErrorType != want {
				t.Errorf("ModelResolverError reason %q type = %q, want %q", reason, resolverErr.ErrorType, want)
			}
		}
	})
}

func TestErrorHandlerPreservesCauseChain(t *testing.T) {
	handler := NewErrorHandler()
	canceled := handler.HandleError(NewServicesErrorWithCause(
		"canceled",
		ServicesReasonExecutionFailed,
		nil,
		context.Canceled,
	))
	if !errors.Is(canceled, context.Canceled) {
		t.Fatal("RuntimeError lost context.Canceled cause")
	}
	timeout := handler.HandleError(NewServicesErrorWithCause(
		"timeout",
		ServicesReasonTimeout,
		nil,
		context.DeadlineExceeded,
	))
	if !errors.Is(timeout, context.DeadlineExceeded) {
		t.Fatal("RuntimeError lost context.DeadlineExceeded cause")
	}
}

func TestErrorHandlerPreformattedAndNilPayloads(t *testing.T) {
	handler := NewErrorHandler()

	existing := &RuntimeError{
		ErrorType: RuntimeErrorTypeComfyUIWorkflowError,
		Provider:  ComfyUIProvider,
		ErrorInfo: &ComfyUIErrorInfo{Message: "Already formatted"},
	}
	if got := handler.HandleError(existing); got != existing {
		t.Fatalf("existing RuntimeError was not passed through")
	}

	fromMap := handler.ParsePayload(map[string]any{
		"errorType": string(RuntimeErrorTypeComfyUIWorkflowError),
		"provider":  "comfyui",
		"error":     map[string]any{"message": "Already formatted"},
	})
	if fromMap.ErrorType != RuntimeErrorTypeComfyUIWorkflowError ||
		fromMap.ErrorInfo.Message != "Already formatted" {
		t.Fatalf("preformatted map = %+v / %+v", fromMap, fromMap.ErrorInfo)
	}

	nilErr := handler.HandleError(nil)
	if nilErr.ErrorType != RuntimeErrorTypeComfyUIBizError ||
		nilErr.ErrorInfo.Message != "Unknown error occurred" {
		t.Fatalf("nil error = %+v", nilErr.ErrorInfo)
	}

	stringErr := handler.ParsePayload("Some error message")
	if stringErr.ErrorInfo.Message != "Some error message" {
		t.Fatalf("string payload = %+v", stringErr.ErrorInfo)
	}
}

func TestErrorHandlerStatusMapping(t *testing.T) {
	handler := NewErrorHandler()
	tests := []struct {
		status int
		want   RuntimeErrorType
	}{
		{400, RuntimeErrorTypeInvalidProviderAPIKey},
		{401, RuntimeErrorTypeInvalidProviderAPIKey},
		{403, RuntimeErrorTypePermissionDenied},
		{404, RuntimeErrorTypeInvalidProviderAPIKey},
		{500, RuntimeErrorTypeComfyUIServiceUnavailable},
		{503, RuntimeErrorTypeComfyUIServiceUnavailable},
	}
	for _, test := range tests {
		runtimeErr := handler.ParsePayload(map[string]any{
			"status":  test.status,
			"message": "status error",
		})
		if runtimeErr.ErrorType != test.want {
			t.Errorf("status %d type = %q, want %q", test.status, runtimeErr.ErrorType, test.want)
		}
		if runtimeErr.ErrorInfo.Status != test.status {
			t.Errorf("status %d info.Status = %d", test.status, runtimeErr.ErrorInfo.Status)
		}
	}
}

func TestErrorHandlerMessageExtractionPriority(t *testing.T) {
	handler := NewErrorHandler()
	tests := []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{
			name: "exception_message beats everything",
			payload: map[string]any{
				"exception_message": "top exception",
				"message":           "plain message",
				"error": map[string]any{
					"exception_message": "nested exception",
					"message":           "nested message",
				},
			},
			want: "top exception",
		},
		{
			name: "nested error exception",
			payload: map[string]any{
				"error":   map[string]any{"exception_message": "nested exception"},
				"message": "plain message",
			},
			want: "nested exception",
		},
		{
			name: "nested error string",
			payload: map[string]any{
				"error": map[string]any{"error": "deep error"},
			},
			want: "deep error",
		},
		{
			name: "plain message",
			payload: map[string]any{
				"message": "plain",
				"error":   map[string]any{"message": "nested"},
			},
			want: "plain",
		},
		{
			name: "nested error message",
			payload: map[string]any{
				"error": map[string]any{"message": "nested"},
				"data":  map[string]any{"message": "data"},
			},
			want: "nested",
		},
		{
			name: "data message",
			payload: map[string]any{
				"data": map[string]any{"message": "data"},
				"body": map[string]any{"message": "body"},
			},
			want: "data",
		},
		{
			name: "body message",
			payload: map[string]any{
				"body": map[string]any{"message": "body"},
				"response": map[string]any{
					"data": map[string]any{"message": "response data"},
				},
			},
			want: "body",
		},
		{
			name: "response data message",
			payload: map[string]any{
				"response": map[string]any{
					"data": map[string]any{
						"message": "response data",
						"error":   map[string]any{"message": "response error"},
					},
				},
			},
			want: "response data",
		},
		{
			name: "response error message",
			payload: map[string]any{
				"response": map[string]any{
					"data": map[string]any{
						"error": map[string]any{"message": "response error"},
					},
				},
			},
			want: "response error",
		},
		{
			name: "status text fallback",
			payload: map[string]any{
				"statusText": "Bad Gateway",
			},
			want: "Bad Gateway",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtimeErr := handler.ParsePayload(test.payload)
			if runtimeErr.ErrorInfo.Message != test.want {
				t.Errorf("message = %q, want %q", runtimeErr.ErrorInfo.Message, test.want)
			}
		})
	}
}

func TestErrorHandlerParsesPromptNodeErrors(t *testing.T) {
	handler := NewErrorHandler()
	body := []byte(`{
		"error": {
			"type": "prompt_outputs_failed_validation",
			"message": "Prompt outputs failed validation",
			"details": "Error validating prompt",
			"extra_info": {"input_name": "model"}
		},
		"node_errors": {
			"3": {
				"class_type": "KSampler",
				"errors": [
					{
						"type": "value_not_in_list",
						"message": "Value not in list",
						"details": "ckpt_name: 'missing-model.safetensors' not in []",
						"extra_info": {"input_name": "ckpt_name"}
					}
				]
			}
		}
	}`)
	runtimeErr := handler.ParsePromptError(400, body)
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Fatalf("ErrorType = %q", runtimeErr.ErrorType)
	}
	if runtimeErr.ErrorInfo.Message != "Prompt outputs failed validation" {
		t.Errorf("message = %q", runtimeErr.ErrorInfo.Message)
	}
	if runtimeErr.ErrorInfo.Status != 400 {
		t.Errorf("status = %d", runtimeErr.ErrorInfo.Status)
	}
	node := runtimeErr.ErrorInfo.NodeErrors["3"]
	if node.ClassType != "KSampler" || len(node.Errors) != 1 {
		t.Fatalf("node errors = %+v", runtimeErr.ErrorInfo.NodeErrors)
	}
	failure := node.Errors[0]
	if failure.Type != "value_not_in_list" || failure.Message != "Value not in list" ||
		failure.Details != "ckpt_name: 'missing-model.safetensors' not in []" {
		t.Errorf("node failure = %+v", failure)
	}
	if failure.ExtraInfo["input_name"] != "ckpt_name" {
		t.Errorf("extra_info = %+v", failure.ExtraInfo)
	}
	if runtimeErr.ErrorInfo.Type != "prompt_outputs_failed_validation" {
		t.Errorf("type = %q", runtimeErr.ErrorInfo.Type)
	}
	if runtimeErr.ErrorInfo.Details["errorDetails"] != "Error validating prompt" {
		t.Errorf("errorDetails = %#v", runtimeErr.ErrorInfo.Details["errorDetails"])
	}
}

func TestErrorHandlerNodeErrorsModelAndComponentGuidance(t *testing.T) {
	handler := NewErrorHandler()

	modelBody := []byte(`{
		"error": {"type": "prompt_outputs_failed_validation", "message": "Value not in list: missing-model.safetensors"},
		"node_errors": {"1": {"class_type": "CheckpointLoaderSimple", "errors": [{"message": "missing-model.safetensors"}]}}
	}`)
	modelErr := handler.ParsePromptError(400, modelBody)
	if modelErr.ErrorType != RuntimeErrorTypeModelNotFound {
		t.Errorf("model type = %q, want ModelNotFound", modelErr.ErrorType)
	}
	if modelErr.ErrorInfo.MissingFileName != "missing-model.safetensors" ||
		modelErr.ErrorInfo.MissingFileType != "model" {
		t.Errorf("missing file = %q/%q", modelErr.ErrorInfo.MissingFileName, modelErr.ErrorInfo.MissingFileType)
	}
	if !strings.Contains(modelErr.ErrorInfo.UserGuidance, "models/checkpoints") {
		t.Errorf("guidance = %q", modelErr.ErrorInfo.UserGuidance)
	}

	componentBody := []byte(`{
		"node_errors": {"5": {"class_type": "CLIPLoader", "errors": [{"message": "clip_g.safetensors not found"}]}}
	}`)
	componentErr := handler.ParsePromptError(400, componentBody)
	if componentErr.ErrorType != RuntimeErrorTypeModelNotFound {
		t.Errorf("component type = %q, want ModelNotFound", componentErr.ErrorType)
	}
	if componentErr.ErrorInfo.MissingFileName != "clip_g.safetensors" ||
		componentErr.ErrorInfo.MissingFileType != "component" {
		t.Errorf("missing component = %q/%q", componentErr.ErrorInfo.MissingFileName, componentErr.ErrorInfo.MissingFileType)
	}
	if !strings.Contains(componentErr.ErrorInfo.UserGuidance, "CLIP text encoder") ||
		!strings.Contains(componentErr.ErrorInfo.UserGuidance, "models/clip") {
		t.Errorf("component guidance = %q", componentErr.ErrorInfo.UserGuidance)
	}
}

func TestErrorHandlerNodeErrorFallbackMessage(t *testing.T) {
	handler := NewErrorHandler()
	body := []byte(`{
		"node_errors": {"9": {"class_type": "SaveImage", "errors": [{"message": "invalid output node"}]}}
	}`)
	runtimeErr := handler.ParsePromptError(400, body)
	if runtimeErr.ErrorInfo.Message != "invalid output node" {
		t.Errorf("fallback message = %q", runtimeErr.ErrorInfo.Message)
	}
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Errorf("type = %q", runtimeErr.ErrorType)
	}
	if runtimeErr.ErrorInfo.NodeID != "9" || runtimeErr.ErrorInfo.NodeType != "SaveImage" {
		t.Errorf("node = %q/%q", runtimeErr.ErrorInfo.NodeID, runtimeErr.ErrorInfo.NodeType)
	}
}

func TestErrorHandlerHistoryExecutionErrors(t *testing.T) {
	handler := NewErrorHandler()
	errorEntry := map[string]any{
		"status": map[string]any{
			"status_str": "error",
			"completed":  false,
			"messages": []any{
				[]any{"execution_start", map[string]any{"prompt_id": "p1"}},
				[]any{"execution_error", map[string]any{
					"prompt_id":         "p1",
					"node_id":           "3",
					"node_type":         "KSampler",
					"exception_message": "CUDA out of memory",
					"exception_type":    "OutOfMemoryError",
					"traceback":         []any{"line one", "line two"},
				}},
			},
		},
	}
	runtimeErr := handler.ParseHistoryEntry(errorEntry)
	if runtimeErr == nil {
		t.Fatal("expected history execution error")
	}
	if runtimeErr.ErrorInfo.Message != "CUDA out of memory" {
		t.Errorf("message = %q", runtimeErr.ErrorInfo.Message)
	}
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Errorf("type = %q", runtimeErr.ErrorType)
	}
	if runtimeErr.ErrorInfo.NodeID != "3" || runtimeErr.ErrorInfo.NodeType != "KSampler" ||
		runtimeErr.ErrorInfo.ExceptionType != "OutOfMemoryError" {
		t.Errorf("info = %+v", runtimeErr.ErrorInfo)
	}
	if len(runtimeErr.ErrorInfo.Traceback) != 2 {
		t.Errorf("traceback = %v", runtimeErr.ErrorInfo.Traceback)
	}

	// The same history payload parsed as a raw 200 response body.
	encoded, err := json.Marshal(errorEntry)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	fromResponse := handler.ParseResponse(200, "OK", encoded)
	if fromResponse.ErrorInfo.Message != "CUDA out of memory" {
		t.Errorf("response message = %q", fromResponse.ErrorInfo.Message)
	}

	interrupted := map[string]any{
		"status": map[string]any{
			"status_str": "error",
			"completed":  false,
			"messages": []any{
				[]any{"execution_interrupted", map[string]any{
					"prompt_id": "p1",
					"node_id":   "4",
					"node_type": "VAEDecode",
				}},
			},
		},
	}
	interruptedErr := handler.ParseHistoryEntry(interrupted)
	if interruptedErr == nil || interruptedErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Fatalf("interrupted = %v", interruptedErr)
	}
	if !strings.Contains(interruptedErr.ErrorInfo.Message, "interrupted") {
		t.Errorf("interrupted message = %q", interruptedErr.ErrorInfo.Message)
	}

	success := map[string]any{
		"status": map[string]any{"status_str": "success", "completed": true},
	}
	if got := handler.ParseHistoryEntry(success); got != nil {
		t.Fatalf("success history returned error: %v", got)
	}
}

func TestErrorHandlerSyntaxAndNonJSONErrors(t *testing.T) {
	handler := NewErrorHandler()
	okNonJSON := handler.ParseResponse(200, "OK", []byte("<html>hello</html>"))
	if okNonJSON.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey {
		t.Errorf("200 non-JSON type = %q", okNonJSON.ErrorType)
	}
	if okNonJSON.ErrorInfo.Message != "Service is not ComfyUI - received non-JSON response" {
		t.Errorf("message = %q", okNonJSON.ErrorInfo.Message)
	}
	if !strings.Contains(okNonJSON.ErrorInfo.UserGuidance, "not a ComfyUI server") {
		t.Errorf("guidance = %q", okNonJSON.ErrorInfo.UserGuidance)
	}
	if okNonJSON.ErrorInfo.Type != "SyntaxError" {
		t.Errorf("type = %q", okNonJSON.ErrorInfo.Type)
	}

	badGateway := handler.ParseResponse(502, "Bad Gateway", []byte("upstream down"))
	if badGateway.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
		t.Errorf("502 type = %q", badGateway.ErrorType)
	}
	if badGateway.ErrorInfo.Message != "upstream down" {
		t.Errorf("502 message = %q", badGateway.ErrorInfo.Message)
	}
	if badGateway.ErrorInfo.Status != 502 {
		t.Errorf("502 status = %d", badGateway.ErrorInfo.Status)
	}
}

func TestErrorHandlerHeuristics(t *testing.T) {
	handler := NewErrorHandler()
	tests := []struct {
		name    string
		payload any
		want    RuntimeErrorType
	}{
		{"fetch failed", errors.New("fetch failed"), RuntimeErrorTypeComfyUIServiceUnavailable},
		{"connection refused", errors.New("dial tcp: connection refused"), RuntimeErrorTypeComfyUIServiceUnavailable},
		{"timeout", errors.New("i/o timeout"), RuntimeErrorTypeComfyUIServiceUnavailable},
		{"url error", &url.Error{Op: "Get", URL: "http://x", Err: errors.New("boom")}, RuntimeErrorTypeComfyUIServiceUnavailable},
		{"deadline", context.DeadlineExceeded, RuntimeErrorTypeComfyUIServiceUnavailable},
		{"workflow node", "node execution failed at node 3", RuntimeErrorTypeComfyUIWorkflowError},
		{"workflow prompt", "invalid prompt payload", RuntimeErrorTypeComfyUIWorkflowError},
		{"model error", "checkpoint not found: flux1-dev.safetensors", RuntimeErrorTypeModelNotFound},
		{"sdk error wins", "sdk error: node execution failed", RuntimeErrorTypeComfyUIBizError},
		{"generic", "something odd happened", RuntimeErrorTypeComfyUIBizError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var runtimeErr *RuntimeError
			switch value := test.payload.(type) {
			case error:
				runtimeErr = handler.HandleError(value)
			default:
				runtimeErr = handler.ParsePayload(value)
			}
			if runtimeErr.ErrorType != test.want {
				t.Errorf("type = %q, want %q", runtimeErr.ErrorType, test.want)
			}
		})
	}

	codeErr := handler.ParsePayload(map[string]any{
		"message": "no models available",
		"code":    "MODEL_NOT_FOUND",
	})
	if codeErr.ErrorType != RuntimeErrorTypeModelNotFound {
		t.Errorf("MODEL_NOT_FOUND code type = %q", codeErr.ErrorType)
	}

	networkCode := handler.ParsePayload(map[string]any{
		"message": "request failed",
		"code":    "ECONNREFUSED",
	})
	if networkCode.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
		t.Errorf("ECONNREFUSED type = %q", networkCode.ErrorType)
	}
}

func TestErrorHandlerContentPolicyMapping(t *testing.T) {
	handler := NewErrorHandler()
	runtimeErr := handler.ParsePayload(map[string]any{
		"message": "Your prompt was blocked by content policy",
		"status":  500,
	})
	if runtimeErr.ErrorType != RuntimeErrorTypeProviderContentPolicyViolation {
		t.Fatalf("type = %q", runtimeErr.ErrorType)
	}
	if !runtimeErr.ErrorInfo.ContentPolicy {
		t.Fatal("ContentPolicy flag is false")
	}

	unauthorized := handler.ParsePayload(map[string]any{
		"message": "content policy blocked",
		"status":  401,
	})
	if unauthorized.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey {
		t.Errorf("401 content policy type = %q", unauthorized.ErrorType)
	}

	forbidden := handler.ParsePayload(map[string]any{
		"message": "content policy blocked",
		"status":  403,
	})
	if forbidden.ErrorType != RuntimeErrorTypePermissionDenied {
		t.Errorf("403 content policy type = %q", forbidden.ErrorType)
	}
}

func TestErrorHandlerMissingFileExtractionAndGuidance(t *testing.T) {
	file, fileType, ok := ExtractMissingFileInfo(
		"Expected one of: flux1-dev.safetensors, flux1-schnell.safetensors",
	)
	if !ok || file != "flux1-dev.safetensors" || fileType != "model" {
		t.Fatalf("expected file = %q/%q/%v", file, fileType, ok)
	}
	file, fileType, ok = ExtractMissingFileInfo("Unable to load clip_l.safetensors")
	if !ok || file != "clip_l.safetensors" || fileType != "component" {
		t.Fatalf("component file = %q/%q/%v", file, fileType, ok)
	}
	if _, _, ok := ExtractMissingFileInfo("no file here"); ok {
		t.Fatal("unexpected missing file match")
	}
	if _, _, ok := ExtractMissingFileInfo(""); ok {
		t.Fatal("empty message matched a file")
	}
	guidance := GenerateUserGuidance("unknown.safetensors", "component")
	if !strings.Contains(guidance, "appropriate ComfyUI models folder") {
		t.Errorf("fallback guidance = %q", guidance)
	}
}

func TestErrorHandlerRedactsSecretsAndDetailedStrings(t *testing.T) {
	handler := NewErrorHandler("sk-secret-123").WithSecrets("custom-secret")
	body := []byte(`{
		"message": "upstream said secret sk-secret-123 and custom-secret",
		"details": {
			"header": "Authorization: Bearer abcdef",
			"apiKey": "custom-secret",
			"plain": "token=custom-secret"
		},
		"node_errors": {
			"1": {"class_type": "X", "errors": [{"message": "token=custom-secret"}]}
		}
	}`)
	runtimeErr := handler.ParseResponse(500, "", body)
	rendered := fmt.Sprintf("%+v", runtimeErr.ErrorInfo)
	for _, secret := range []string{"sk-secret-123", "custom-secret", "abcdef"} {
		if strings.Contains(rendered, secret) {
			t.Errorf("secret %q leaked in %s", secret, rendered)
		}
	}
	if !strings.Contains(runtimeErr.ErrorInfo.Message, "[REDACTED]") {
		t.Errorf("message = %q, want redaction marker", runtimeErr.ErrorInfo.Message)
	}
	if strings.Contains(runtimeErr.ErrorInfo.Details["header"].(string), "abcdef") {
		t.Errorf("details header leaked: %#v", runtimeErr.ErrorInfo.Details["header"])
	}
}

func TestCleanErrorMessage(t *testing.T) {
	input := "* first line\n* second line\n\nthird   "
	want := "first line second line third"
	if got := CleanErrorMessage(input); got != want {
		t.Errorf("CleanErrorMessage = %q, want %q", got, want)
	}
	escaped := "* first\\n* second"
	if got := CleanErrorMessage(escaped); got != "first * second" {
		t.Errorf("CleanErrorMessage escaped = %q", got)
	}
}

func TestErrorHandlerParseImageError(t *testing.T) {
	handler := NewErrorHandler()
	runtimeErr := handler.ParseImageError(500, []byte(`{"message":"cannot decode image"}`))
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
		t.Errorf("type = %q", runtimeErr.ErrorType)
	}
	if runtimeErr.ErrorInfo.Message != "cannot decode image" {
		t.Errorf("message = %q", runtimeErr.ErrorInfo.Message)
	}
}
