package comfyui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// RuntimeErrorType mirrors the ComfyUI-relevant values of
// AgentRuntimeErrorType from packages/types/src/agentRuntime.ts:448-457.
type RuntimeErrorType string

const (
	RuntimeErrorTypeComfyUIBizError                RuntimeErrorType = "ComfyUIBizError"
	RuntimeErrorTypeComfyUIServiceUnavailable      RuntimeErrorType = "ComfyUIServiceUnavailable"
	RuntimeErrorTypeComfyUIEmptyResult             RuntimeErrorType = "ComfyUIEmptyResult"
	RuntimeErrorTypeComfyUIUploadFailed            RuntimeErrorType = "ComfyUIUploadFailed"
	RuntimeErrorTypeComfyUIWorkflowError           RuntimeErrorType = "ComfyUIWorkflowError"
	RuntimeErrorTypeComfyUIModelError              RuntimeErrorType = "ComfyUIModelError"
	RuntimeErrorTypeInvalidComfyUIArgs             RuntimeErrorType = "InvalidComfyUIArgs"
	RuntimeErrorTypeInvalidProviderAPIKey          RuntimeErrorType = "InvalidProviderAPIKey"
	RuntimeErrorTypePermissionDenied               RuntimeErrorType = "PermissionDenied"
	RuntimeErrorTypeModelNotFound                  RuntimeErrorType = "ModelNotFound"
	RuntimeErrorTypeProviderContentPolicyViolation RuntimeErrorType = "ProviderContentPolicyViolation"
)

// ComfyUIProvider is the provider identifier attached to every runtime error.
const ComfyUIProvider = "comfyui"

// NodeValidationFailure mirrors one entry of ComfyUI's node_errors[].errors[].
type NodeValidationFailure struct {
	Type      string         `json:"type,omitempty"`
	Message   string         `json:"message,omitempty"`
	Details   string         `json:"details,omitempty"`
	ExtraInfo map[string]any `json:"extraInfo,omitempty"`
}

// NodeErrorInfo mirrors one node entry of ComfyUI's node_errors object.
type NodeErrorInfo struct {
	ClassType string                  `json:"classType,omitempty"`
	Errors    []NodeValidationFailure `json:"errors,omitempty"`
}

// ComfyUIErrorInfo mirrors the server-side error payload passed to
// AgentRuntimeError.createImage, extended with the structured ComfyUI fields
// (node_errors, exception_type/message, traceback, content policy).
type ComfyUIErrorInfo struct {
	Code              string                   `json:"code,omitempty"`
	Details           map[string]any           `json:"details,omitempty"`
	Message           string                   `json:"message"`
	MissingFileName   string                   `json:"missingFileName,omitempty"`
	MissingFileType   string                   `json:"missingFileType,omitempty"`
	Status            int                      `json:"status,omitempty"`
	Type              string                   `json:"type,omitempty"`
	UserGuidance      string                   `json:"userGuidance,omitempty"`
	ContentPolicy     bool                     `json:"contentPolicy,omitempty"`
	NodeErrors        map[string]NodeErrorInfo `json:"nodeErrors,omitempty"`
	NodeID            string                   `json:"nodeId,omitempty"`
	NodeType          string                   `json:"nodeType,omitempty"`
	ExceptionType     string                   `json:"exceptionType,omitempty"`
	ExceptionMessage  string                   `json:"exceptionMessage,omitempty"`
	Traceback         []string                 `json:"traceback,omitempty"`
	OriginalErrorType string                   `json:"originalErrorType,omitempty"`
	OriginalReason    string                   `json:"originalReason,omitempty"`
	Timestamp         string                   `json:"timestamp,omitempty"`
}

// ParsedError is the callback-style result returned by the baseline parser.
type ParsedError struct {
	Error     ComfyUIErrorInfo
	ErrorType RuntimeErrorType
}

// RuntimeError mirrors the TRPCError cause built by
// AgentRuntimeError.createImage({ provider: 'comfyui', ... }).
type RuntimeError struct {
	ErrorType RuntimeErrorType  `json:"errorType"`
	Provider  string            `json:"provider"`
	ErrorInfo *ComfyUIErrorInfo `json:"error"`
	Cause     error             `json:"-"`
}

// Error implements error.
func (e *RuntimeError) Error() string {
	if e == nil {
		return "<nil>"
	}
	message := "ComfyUI service error"
	if e.ErrorInfo != nil && e.ErrorInfo.Message != "" {
		message = e.ErrorInfo.Message
	}
	if e.ErrorType == "" {
		return fmt.Sprintf("comfyui: %s", message)
	}
	return fmt.Sprintf("comfyui %s: %s", e.ErrorType, message)
}

// Unwrap exposes the sanitized underlying cause.
func (e *RuntimeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// AsRuntimeError extracts a *RuntimeError from err.
func AsRuntimeError(err error) (*RuntimeError, bool) {
	var target *RuntimeError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// ErrorHandler mirrors ErrorHandlerService
// (apps/server/src/services/comfyui/core/errorHandlerService.ts:1-536).
//
// HandleError converts ComfyUI internal errors, HTTP/ComfyUI response bodies,
// and generic transport errors into a provider-scoped RuntimeError. It preserves
// the baseline status/reason mappings, extracts node_errors and execution_error
// details, detects content-policy rejections, and redacts configured secrets.
type ErrorHandler struct {
	secrets []string
}

// NewErrorHandler creates an ErrorHandler. Secrets are redacted from parsed
// messages and details.
func NewErrorHandler(secrets ...string) *ErrorHandler {
	return &ErrorHandler{secrets: append([]string(nil), secrets...)}
}

// WithSecrets returns a copy of the handler with additional secrets to redact.
func (h *ErrorHandler) WithSecrets(secrets ...string) *ErrorHandler {
	combined := make([]string, 0, len(secrets))
	if h != nil {
		combined = append(combined, h.secrets...)
	}
	combined = append(combined, secrets...)
	return &ErrorHandler{secrets: combined}
}

// HandleError transforms any error into a *RuntimeError. It mirrors
// ErrorHandlerService.handleError, returning the typed error instead of
// throwing.
func (h *ErrorHandler) HandleError(err error) *RuntimeError {
	if err == nil {
		return h.ParsePayload(nil)
	}
	if existing, ok := AsRuntimeError(err); ok {
		return existing
	}
	if mapped, ok := h.mapInternalError(err); ok {
		return mapped
	}

	if syntaxErr, ok := isJSONSyntaxError(err); ok {
		return h.syntaxFailure(syntaxErr.Error())
	}

	parsed := h.parseErrorValue(err)
	return h.buildRuntimeError(parsed, err)
}

// ParseResponse parses a ComfyUI HTTP response body. A 2xx body that is not
// valid JSON is classified as "not a ComfyUI server" (InvalidProviderAPIKey),
// matching the baseline SyntaxError path. Non-2xx bodies retain their status
// mapping.
func (h *ErrorHandler) ParseResponse(
	status int,
	statusText string,
	body []byte,
	secrets ...string,
) *RuntimeError {
	handler := h.WithSecrets(secrets...)
	data := body
	if len(data) == 0 {
		message := strings.TrimSpace(statusText)
		if message == "" && status != 0 {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Unknown error occurred"
		}
		payload := &extractedError{message: message, status: status}
		return handler.buildRuntimeError(payload, nil)
	}

	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		if status == 0 || (status >= 200 && status < 300) {
			return handler.syntaxFailure(err.Error())
		}
		message := strings.TrimSpace(string(data))
		if message == "" {
			message = strings.TrimSpace(statusText)
		}
		if message == "" {
			message = "Unknown error occurred"
		}
		payload := &extractedError{message: message, status: status}
		return handler.buildRuntimeError(payload, nil)
	}

	payload := handler.extractErrorValue(decoded)
	if payload.status == 0 {
		payload.status = status
	}
	if payload.message == "" {
		payload.message = strings.TrimSpace(statusText)
	}
	return handler.buildRuntimeError(payload, nil)
}

// ParsePromptError parses a POST /prompt validation/queue error body.
func (h *ErrorHandler) ParsePromptError(
	status int,
	body []byte,
	secrets ...string,
) *RuntimeError {
	return h.ParseResponse(status, "", body, secrets...)
}

// ParseImageError parses a non-2xx /view or image download error body.
func (h *ErrorHandler) ParseImageError(
	status int,
	body []byte,
	secrets ...string,
) *RuntimeError {
	return h.ParseResponse(status, "", body, secrets...)
}

// ParsePayload parses a string, error, []byte, map, or numeric status object,
// mirroring the baseline parser's any-typed input.
func (h *ErrorHandler) ParsePayload(payload any, secrets ...string) *RuntimeError {
	handler := h.WithSecrets(secrets...)
	if payload == nil {
		return handler.buildRuntimeError(&extractedError{}, nil)
	}
	switch typed := payload.(type) {
	case *RuntimeError:
		return typed
	case []byte:
		return handler.ParseResponse(0, "", typed)
	case error:
		return handler.HandleError(typed)
	case string:
		return handler.buildRuntimeError(
			&extractedError{message: typed, isString: true},
			nil,
		)
	case map[string]any:
		if preformatted, ok := handler.preformattedRuntimeError(typed); ok {
			return preformatted
		}
	}
	extracted := handler.extractErrorValue(payload)
	return handler.buildRuntimeError(extracted, nil)
}

func (h *ErrorHandler) preformattedRuntimeError(payload map[string]any) (*RuntimeError, bool) {
	errorTypeValue, hasErrorType := asString(payload["errorType"])
	if !hasErrorType || errorTypeValue == "" {
		return nil, false
	}
	runtimeErr := &RuntimeError{
		ErrorType: RuntimeErrorType(errorTypeValue),
		Provider:  ComfyUIProvider,
	}
	if provider, ok := asString(payload["provider"]); ok && provider != "" {
		runtimeErr.Provider = provider
	}
	if errorMap, ok := asMap(payload["error"]); ok {
		extracted := h.extractObject(errorMap)
		if extracted.message == "" {
			extracted.message = asStringOrEmpty(payload["message"])
		}
		built := h.buildRuntimeError(extracted, nil)
		runtimeErr.ErrorInfo = built.ErrorInfo
		runtimeErr.ErrorType = RuntimeErrorType(errorTypeValue)
		return runtimeErr, true
	}
	message := asStringOrEmpty(payload["message"])
	if message == "" {
		message = "ComfyUI service error"
	}
	runtimeErr.ErrorInfo = &ComfyUIErrorInfo{
		Message: h.sanitizeText(message),
	}
	return runtimeErr, true
}

// ParseHistoryEntry extracts a ComfyUI execution_error or interruption from a
// /history/{prompt_id} entry. It returns nil when the entry has not failed.
func (h *ErrorHandler) ParseHistoryEntry(entry map[string]any) *RuntimeError {
	if len(entry) == 0 {
		return nil
	}
	statusMap, _ := asMap(entry["status"])
	if statusMap != nil {
		statusStr := strings.ToLower(asStringOrEmpty(statusMap["status_str"]))
		if detail, ok := findHistoryMessageDetail(statusMap, "execution_error"); ok {
			return h.payloadError(detail)
		}
		if detail, ok := findHistoryMessageDetail(statusMap, "execution_interrupted"); ok {
			return h.interruptedError(detail)
		}
		if statusStr == "error" {
			return h.buildRuntimeError(
				&extractedError{
					message:     "ComfyUI workflow execution failed",
					workflowBug: true,
				},
				nil,
			)
		}
		if statusStr == "interrupted" {
			return h.interruptedError(nil)
		}
	}
	if detail, ok := findHistoryMessageDetail(entry, "execution_error"); ok {
		return h.payloadErrorAsRuntime(detail)
	}
	return nil
}

// CleanErrorMessage mirrors cleanComfyUIErrorMessage
// (packages/model-runtime/src/utils/comfyuiErrorParser.ts:25-32).
func CleanErrorMessage(message string) string {
	cleaned := leadingStarPattern.ReplaceAllString(message, "")
	cleaned = strings.ReplaceAll(cleaned, `\n`, "\n")
	cleaned = repeatedNewlinesPattern.ReplaceAllString(cleaned, " ")
	return strings.TrimSpace(cleaned)
}

// ExtractMissingFileInfo mirrors extractMissingFileInfo
// (errorHandlerService.ts:82-136). It returns the first referenced model or
// component filename and its classification.
func ExtractMissingFileInfo(message string) (fileName, fileType string, ok bool) {
	if message == "" {
		return "", "", false
	}

	if match := expectedFilePattern.FindStringSubmatch(message); len(match) > 1 {
		first := strings.TrimSpace(strings.Split(match[1], ",")[0])
		if first != "" {
			return first, "model", true
		}
	}

	if matches := modelFilePattern.FindAllString(message, -1); len(matches) > 0 {
		first := matches[0]
		if _, isComponent := SystemComponents[first]; isComponent {
			return first, "component", true
		}
		return first, "model", true
	}
	return "", "", false
}

// GenerateUserGuidance mirrors generateUserGuidance
// (errorHandlerService.ts:41-70).
func GenerateUserGuidance(fileName, fileType string) string {
	if fileType == "component" {
		if info := GetComponentInfo(fileName); info != nil {
			return fmt.Sprintf(
				"Missing %s: %s. Please download and place it in the %s folder.",
				info.DisplayName,
				fileName,
				info.FolderPath,
			)
		}
		return fmt.Sprintf(
			"Missing component file: %s. Please download and place it in the appropriate ComfyUI models folder.",
			fileName,
		)
	}
	return fmt.Sprintf(
		"Missing model file: %s. Please download and place it in the models/checkpoints folder.",
		fileName,
	)
}

var (
	expectedFilePattern = regexp.MustCompile(
		`(?i)expected one of:\s*([^.]+\.(?:safetensors|ckpt|pt|pth))`,
	)
	modelFilePattern = regexp.MustCompile(
		`(?i)([\w.-]+\.(?:safetensors|ckpt|pt|pth))\b`,
	)
	authorizationPattern = regexp.MustCompile(
		`(?i)(authorization\s*[:=]\s*)[^\r\n,;]+`,
	)
	headerSecretPattern = regexp.MustCompile(
		`(?i)(["']?(?:x-api-key|api[_-]?key|password|secret|token)["']?\s*[:=]\s*)` +
			`(?:"[^"]*"|'[^']*'|[^\s,;}\]]+)`,
	)
	leadingStarPattern      = regexp.MustCompile(`(?m)^\*\s*`)
	repeatedNewlinesPattern = regexp.MustCompile(`\n+`)
)

type extractedError struct {
	message           string
	status            int
	code              string
	typ               string
	name              string
	details           map[string]any
	nodeErrors        map[string]NodeErrorInfo
	nodeID            string
	nodeType          string
	exceptionType     string
	exceptionMessage  string
	traceback         []string
	contentPolicy     bool
	isString          bool
	isSyntax          bool
	sdkError          bool
	workflowBug       bool
	missingFileName   string
	missingFileType   string
	userGuidance      string
	originalErrorType string
	originalReason    string
	networkErr        bool
	transportErr      error
	alreadySanitized  bool
}

func (h *ErrorHandler) syntaxFailure(detail string) *RuntimeError {
	payload := &extractedError{
		message:      "Service is not ComfyUI - received non-JSON response",
		typ:          "SyntaxError",
		isSyntax:     true,
		userGuidance: "The service at this URL is not a ComfyUI server. Please check your baseURL configuration.",
		details: map[string]any{
			"reason": "invalid_json",
		},
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		payload.details["syntaxError"] = h.sanitizeText(detail)
	}
	return h.buildRuntimeError(payload, nil)
}

func (h *ErrorHandler) interruptedError(detail map[string]any) *RuntimeError {
	info := &extractedError{
		message:     "ComfyUI workflow execution was interrupted",
		workflowBug: true,
	}
	if detail != nil {
		info.nodeID = asStringOrEmpty(detail["node_id"])
		info.nodeType = asStringOrEmpty(detail["node_type"])
	}
	return h.buildRuntimeError(info, nil)
}

func (h *ErrorHandler) payloadError(detail map[string]any) *RuntimeError {
	return h.buildRuntimeError(h.extractObject(detail), nil)
}

func (h *ErrorHandler) payloadErrorAsRuntime(detail map[string]any) *RuntimeError {
	return h.payloadError(detail)
}

func (h *ErrorHandler) parseErrorValue(err error) *extractedError {
	info := &extractedError{
		message:           err.Error(),
		originalErrorType: reflect.TypeOf(err).String(),
		transportErr:      err,
	}
	if errors.Is(err, context.DeadlineExceeded) {
		info.status = 0
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		info.isSyntax = true
		info.message = "Service is not ComfyUI - received non-JSON response"
		info.typ = "SyntaxError"
		info.userGuidance = "The service at this URL is not a ComfyUI server. Please check your baseURL configuration."
		return info
	}
	if errors.Is(err, ssrf.ErrBlocked) {
		info.details = map[string]any{"ssrfBlocked": true}
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		info.networkErr = true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		info.networkErr = true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		info.networkErr = true
	}
	return info
}

func (h *ErrorHandler) extractErrorValue(value any) *extractedError {
	switch typed := value.(type) {
	case map[string]any:
		return h.extractObject(typed)
	case string:
		return &extractedError{message: typed, isString: true}
	case float64:
		return &extractedError{message: fmt.Sprintf("code %v", typed)}
	default:
		return h.extractObjectReflect(value)
	}
}

func (h *ErrorHandler) extractObjectReflect(value any) *extractedError {
	if value == nil {
		return &extractedError{}
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return &extractedError{}
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct && rv.Kind() != reflect.Map {
		return &extractedError{message: fmt.Sprint(value)}
	}
	converted := make(map[string]any)
	if rv.Kind() == reflect.Map {
		for _, key := range rv.MapKeys() {
			if key.Kind() == reflect.String {
				converted[key.String()] = rv.MapIndex(key).Interface()
			}
		}
		return h.extractObject(converted)
	}
	rt := rv.Type()
	for i := 0; i < rv.NumField(); i++ {
		field := rt.Field(i)
		if !field.IsExported() {
			continue
		}
		key := field.Tag.Get("json")
		if idx := strings.IndexByte(key, ','); idx >= 0 {
			key = key[:idx]
		}
		if key == "" {
			key = field.Name
		}
		if key == "-" {
			continue
		}
		converted[key] = rv.Field(i).Interface()
	}
	return h.extractObject(converted)
}

func (h *ErrorHandler) extractObject(object map[string]any) *extractedError {
	info := &extractedError{}
	if len(object) == 0 {
		return info
	}

	info.status = extractStatus(object)
	info.code = extractCode(object)
	info.typ = firstNonEmptyString(
		asStringOrEmpty(object["type"]),
		asStringOrEmpty(nestedValue(object, "error", "type")),
	)
	info.name = asStringOrEmpty(object["name"])

	info.exceptionMessage = firstNonEmptyString(
		asStringOrEmpty(object["exception_message"]),
		asStringOrEmpty(nestedValue(object, "error", "exception_message")),
	)
	info.exceptionType = firstNonEmptyString(
		asStringOrEmpty(object["exception_type"]),
		asStringOrEmpty(nestedValue(object, "error", "exception_type")),
	)
	info.nodeID = firstNonEmptyString(
		asStringOrEmpty(object["node_id"]),
		asStringOrEmpty(object["nodeId"]),
		asStringOrEmpty(nestedValue(object, "error", "node_id")),
	)
	info.nodeType = firstNonEmptyString(
		asStringOrEmpty(object["node_type"]),
		asStringOrEmpty(object["nodeType"]),
		asStringOrEmpty(nestedValue(object, "error", "node_type")),
	)
	info.traceback = toStringSlice(object["traceback"])

	historyDetail, historyEvent := findExecutionMessageDetail(object)
	if historyDetail != nil {
		info.exceptionMessage = firstNonEmptyString(
			info.exceptionMessage,
			asStringOrEmpty(historyDetail["exception_message"]),
		)
		info.exceptionType = firstNonEmptyString(
			info.exceptionType,
			asStringOrEmpty(historyDetail["exception_type"]),
		)
		info.nodeID = firstNonEmptyString(
			info.nodeID,
			asStringOrEmpty(historyDetail["node_id"]),
			asStringOrEmpty(historyDetail["nodeId"]),
		)
		info.nodeType = firstNonEmptyString(
			info.nodeType,
			asStringOrEmpty(historyDetail["node_type"]),
			asStringOrEmpty(historyDetail["nodeType"]),
		)
		info.traceback = append(info.traceback, toStringSlice(historyDetail["traceback"])...)
	}

	nodeErrors, orderedNodes, nodeMessage, nodeID, nodeType := extractNodeErrors(object["node_errors"])
	if nodeErrors == nil {
		if errorMap, ok := asMap(object["error"]); ok {
			if nestedErrors, ordered, message, id, classType := extractNodeErrors(
				errorMap["node_errors"],
			); nestedErrors != nil {
				nodeErrors, orderedNodes, nodeMessage, nodeID, nodeType =
					nestedErrors, ordered, message, id, classType
			}
		}
	}
	if nodeErrors != nil {
		info.nodeErrors = nodeErrors
		info.nodeID = firstNonEmptyString(info.nodeID, nodeID)
		info.nodeType = firstNonEmptyString(info.nodeType, nodeType)
	}

	info.message = extractMessage(
		object,
		info.exceptionMessage,
		historyDetail,
		nodeMessage,
		orderedNodes,
	)
	if info.message == "" && historyDetail != nil && historyEvent == "execution_interrupted" {
		info.message = "ComfyUI workflow execution was interrupted"
	}

	info.details = extractStructuredDetails(object, historyDetail, historyEvent)

	if len(info.nodeErrors) > 0 {
		info.details["nodeErrors"] = info.nodeErrors
	}

	info.sdkError = isSDKErrorObject(object, info.name, info.typ, info.message)
	info.contentPolicy = hasContentPolicySignal(map[string]any{
		"message": info.message,
		"type":    info.typ,
		"code":    info.code,
		"details": info.details,
	})
	return info
}

func extractMessage(
	object map[string]any,
	exceptionMessage string,
	historyDetail map[string]any,
	nodeMessage string,
	orderedNodes []string,
) string {
	candidates := []string{
		asStringOrEmpty(object["exception_message"]),
	}
	if historyDetail != nil {
		candidates = append(candidates, asStringOrEmpty(historyDetail["exception_message"]))
	}
	candidates = append(candidates,
		asStringOrEmpty(nestedValue(object, "error", "exception_message")),
		asStringOrEmpty(nestedValue(object, "error", "error")),
		asStringOrEmpty(object["message"]),
		asStringOrEmpty(nestedValue(object, "error", "message")),
		asStringOrEmpty(nestedValue(object, "data", "message")),
		asStringOrEmpty(nestedValue(object, "body", "message")),
		asStringOrEmpty(nestedValue(object, "body", "error", "message")),
		asStringOrEmpty(nestedValue(object, "response", "data", "message")),
		asStringOrEmpty(nestedValue(object, "response", "data", "error", "message")),
		asStringOrEmpty(nestedValue(object, "response", "text")),
		asStringOrEmpty(nestedValue(object, "response", "body")),
		asStringOrEmpty(object["statusText"]),
	)
	if exceptionMessage != "" {
		candidates = append([]string{exceptionMessage}, candidates...)
	}
	if historyDetail != nil {
		candidates = append(candidates,
			asStringOrEmpty(historyDetail["message"]),
		)
	}
	candidates = append(candidates, nodeMessage)
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) != "" {
			return candidate
		}
	}
	if len(orderedNodes) > 0 {
		return "ComfyUI node validation failed"
	}
	return ""
}

func extractStatus(object map[string]any) int {
	values := []any{
		object["status"],
		object["statusCode"],
		nestedValue(object, "details", "status"),
		nestedValue(object, "response", "status"),
		nestedValue(object, "response", "statusCode"),
		nestedValue(object, "error", "status"),
		nestedValue(object, "error", "statusCode"),
	}
	for _, value := range values {
		if status, ok := asInt(value); ok && status > 0 {
			return status
		}
	}
	return 0
}

func extractCode(object map[string]any) string {
	values := []any{
		object["code"],
		nestedValue(object, "error", "code"),
		nestedValue(object, "response", "data", "code"),
	}
	for _, value := range values {
		if code := asStringAny(value); code != "" {
			return code
		}
	}
	return ""
}

func extractNodeErrors(value any) (
	map[string]NodeErrorInfo,
	[]string,
	string,
	string,
	string,
) {
	nodes, ok := asMap(value)
	if !ok || len(nodes) == 0 {
		return nil, nil, "", "", ""
	}
	result := make(map[string]NodeErrorInfo, len(nodes))
	ordered := make([]string, 0, len(nodes))
	firstMessage := ""
	firstNodeID := ""
	firstNodeType := ""

	for _, nodeID := range sortedAnyMapKeys(nodes) {
		nodeMap, _ := asMap(nodes[nodeID])
		if nodeMap == nil {
			continue
		}
		classType := asStringOrEmpty(nodeMap["class_type"])
		if classType == "" {
			classType = asStringOrEmpty(nodeMap["classType"])
		}
		failures := make([]NodeValidationFailure, 0)
		if rawErrors, ok := asSlice(nodeMap["errors"]); ok {
			for _, rawError := range rawErrors {
				errorMap, _ := asMap(rawError)
				if errorMap == nil {
					continue
				}
				failure := NodeValidationFailure{
					Type:    asStringOrEmpty(errorMap["type"]),
					Message: asStringOrEmpty(errorMap["message"]),
					Details: asStringOrEmpty(errorMap["details"]),
				}
				if extra, ok := asMap(errorMap["extra_info"]); ok {
					failure.ExtraInfo = extra
				} else if extra, ok := asMap(errorMap["extraInfo"]); ok {
					failure.ExtraInfo = extra
				}
				failures = append(failures, failure)
				if firstMessage == "" {
					firstMessage = firstNonEmptyString(
						failure.Message,
						failure.Details,
						failure.Type,
					)
				}
			}
		}
		result[nodeID] = NodeErrorInfo{ClassType: classType, Errors: failures}
		ordered = append(ordered, nodeID)
		if firstNodeID == "" && (len(failures) > 0 || classType != "") {
			firstNodeID = nodeID
			firstNodeType = classType
		}
	}
	if len(result) == 0 {
		return nil, nil, "", "", ""
	}
	return result, ordered, firstMessage, firstNodeID, firstNodeType
}

func extractStructuredDetails(
	object map[string]any,
	historyDetail map[string]any,
	historyEvent string,
) map[string]any {
	details := make(map[string]any)
	if base, ok := asMap(object["details"]); ok {
		for key, value := range base {
			details[key] = value
		}
	}
	if errorMap, ok := asMap(object["error"]); ok {
		if errorType := asStringOrEmpty(errorMap["type"]); errorType != "" {
			details["errorType"] = errorType
		}
		if errorDetails := errorMap["details"]; errorDetails != nil {
			details["errorDetails"] = errorDetails
		}
		if extra, ok := asMap(errorMap["extra_info"]); ok {
			details["extraInfo"] = extra
		}
		if nodeErrors, ok := asMap(errorMap["node_errors"]); ok {
			details["nodeErrors"] = nodeErrors
		}
	}
	if historyDetail != nil {
		execution := map[string]any{}
		for _, key := range []string{
			"prompt_id",
			"node_id",
			"node_type",
			"exception_type",
			"exception_message",
			"traceback",
			"current_inputs",
			"current_outputs",
		} {
			if value, ok := historyDetail[key]; ok {
				execution[key] = value
			}
		}
		if historyEvent == "execution_interrupted" {
			details["interrupted"] = true
		}
		if len(execution) > 0 {
			details["execution"] = execution
		}
	}
	if statusMap, ok := asMap(object["status"]); ok {
		if statusStr := asStringOrEmpty(statusMap["status_str"]); statusStr != "" {
			details["statusStr"] = statusStr
		}
	}
	if info, ok := asMap(object["extra_info"]); ok {
		details["extraInfo"] = info
	}
	return details
}

func (h *ErrorHandler) buildRuntimeError(
	payload *extractedError,
	cause error,
) *RuntimeError {
	if payload == nil {
		payload = &extractedError{}
	}
	message := payload.message
	if message == "" {
		if payload.workflowBug {
			message = "ComfyUI workflow error"
		} else {
			message = "Unknown error occurred"
		}
	}
	message = h.sanitizeText(message)

	missingFileName, missingFileType, hasMissingFile := ExtractMissingFileInfo(message)
	if hasMissingFile {
		payload.missingFileName = missingFileName
		payload.missingFileType = missingFileType
		payload.userGuidance = GenerateUserGuidance(missingFileName, missingFileType)
	}

	errorType := h.classify(payload, message)
	if errorType == RuntimeErrorTypeProviderContentPolicyViolation && messagesBlank(message) {
		message = "The request was blocked by the provider's content policy."
	}

	info := &ComfyUIErrorInfo{
		Code:              h.sanitizeText(payload.code),
		Details:           h.sanitizeDetails(payload.details),
		Message:           message,
		MissingFileName:   payload.missingFileName,
		MissingFileType:   payload.missingFileType,
		Status:            payload.status,
		Type:              h.sanitizeText(firstNonEmptyString(payload.typ, payload.name)),
		UserGuidance:      payload.userGuidance,
		ContentPolicy:     payload.contentPolicy || errorType == RuntimeErrorTypeProviderContentPolicyViolation,
		NodeErrors:        h.sanitizeNodeErrors(payload.nodeErrors),
		NodeID:            payload.nodeID,
		NodeType:          payload.nodeType,
		ExceptionType:     payload.exceptionType,
		ExceptionMessage:  h.sanitizeText(payload.exceptionMessage),
		Traceback:         sanitizeStrings(payload.traceback, h.sanitizeText),
		OriginalErrorType: payload.originalErrorType,
		OriginalReason:    payload.originalReason,
		Timestamp:         time.Now().UTC().Format(time.RFC3339Nano),
	}
	if cause != nil {
		cause = &sanitizedCauseError{
			message: h.sanitizeText(cause.Error()),
			cause:   cause,
		}
	} else if payload.transportErr != nil {
		cause = &sanitizedCauseError{
			message: h.sanitizeText(payload.transportErr.Error()),
			cause:   payload.transportErr,
		}
	}
	return &RuntimeError{
		ErrorType: errorType,
		Provider:  ComfyUIProvider,
		ErrorInfo: info,
		Cause:     cause,
	}
}

func (h *ErrorHandler) classify(payload *extractedError, message string) RuntimeErrorType {
	if payload.isSyntax || isNonComfyJSONError(payload.typ, payload.details) {
		return RuntimeErrorTypeInvalidProviderAPIKey
	}

	status := payload.status
	if payload.contentPolicy && status != 401 && status != 403 {
		return RuntimeErrorTypeProviderContentPolicyViolation
	}
	if len(payload.nodeErrors) > 0 ||
		strings.EqualFold(payload.typ, "prompt_outputs_failed_validation") {
		if isModelError(strings.ToLower(message), payload.code, message) {
			return RuntimeErrorTypeModelNotFound
		}
		return RuntimeErrorTypeComfyUIWorkflowError
	}

	if status != 0 {
		switch status {
		case 400, 401, 404:
			return RuntimeErrorTypeInvalidProviderAPIKey
		case 403:
			return RuntimeErrorTypePermissionDenied
		default:
			if status >= 500 {
				return RuntimeErrorTypeComfyUIServiceUnavailable
			}
		}
	}

	lowerMessage := strings.ToLower(message)
	if payload.sdkError || isSDKErrorObject(nil, payload.name, payload.typ, message) {
		return RuntimeErrorTypeComfyUIBizError
	}
	if payload.networkErr || isNetworkError(lowerMessage, payload.code, payload.transportErr) {
		return RuntimeErrorTypeComfyUIServiceUnavailable
	}
	if payload.workflowBug || hasWorkflowSignal(payload, lowerMessage) {
		return RuntimeErrorTypeComfyUIWorkflowError
	}
	if isModelError(lowerMessage, payload.code, message) {
		return RuntimeErrorTypeModelNotFound
	}
	return RuntimeErrorTypeComfyUIBizError
}

func (h *ErrorHandler) mapInternalError(err error) (*RuntimeError, bool) {
	if workflowErr, ok := AsWorkflowError(err); ok {
		return h.mapInternal(
			workflowErr.Message,
			workflowErr.Reason,
			workflowErr.Details,
			"WorkflowError",
			workflowReasonMapping(workflowErr.Reason),
			err,
		), true
	}
	if configErr, ok := AsConfigError(err); ok {
		return h.mapInternal(
			configErr.Message,
			configErr.Reason,
			configErr.Details,
			"ConfigError",
			RuntimeErrorTypeComfyUIBizError,
			err,
		), true
	}
	if servicesErr, ok := AsServicesError(err); ok {
		mapped := servicesReasonMapping(servicesErr.Reason)
		if override := detailsErrorType(servicesErr.Details); override != "" {
			mapped = override
		}
		return h.mapInternal(
			servicesErr.Message,
			servicesErr.Reason,
			servicesErr.Details,
			"ServicesError",
			mapped,
			err,
		), true
	}
	if utilsErr, ok := AsUtilsError(err); ok {
		return h.mapInternal(
			utilsErr.Message,
			utilsErr.Reason,
			utilsErr.Details,
			"UtilsError",
			utilReasonMapping(utilsErr.Reason),
			err,
		), true
	}
	if resolverErr, ok := AsModelResolverError(err); ok {
		return h.mapInternal(
			resolverErr.Message,
			resolverErr.Reason,
			resolverErr.Details,
			"ModelResolverError",
			utilReasonMapping(resolverErr.Reason),
			err,
		), true
	}
	return nil, false
}

func (h *ErrorHandler) mapInternal(
	message, reason string,
	details map[string]any,
	originalType string,
	errorType RuntimeErrorType,
	cause error,
) *RuntimeError {
	info := &ComfyUIErrorInfo{
		Details:           h.sanitizeDetails(details),
		Message:           h.sanitizeText(message),
		OriginalErrorType: originalType,
		OriginalReason:    reason,
		Timestamp:         time.Now().UTC().Format(time.RFC3339Nano),
	}
	if status, ok := asInt(details["status"]); ok {
		info.Status = status
	}
	if code := asStringAny(details["code"]); code != "" {
		info.Code = h.sanitizeText(code)
	}
	sanitized := &sanitizedCauseError{message: h.sanitizeText(cause.Error()), cause: cause}
	return &RuntimeError{
		ErrorType: errorType,
		Provider:  ComfyUIProvider,
		ErrorInfo: info,
		Cause:     sanitized,
	}
}

func workflowReasonMapping(reason string) RuntimeErrorType {
	switch reason {
	case WorkflowReasonInvalidConfig, WorkflowReasonInvalidParams:
		return RuntimeErrorTypeComfyUIWorkflowError
	case WorkflowReasonMissingComponent, WorkflowReasonMissingEncoder:
		return RuntimeErrorTypeComfyUIModelError
	case WorkflowReasonUnsupportedModel:
		return RuntimeErrorTypeModelNotFound
	default:
		return RuntimeErrorTypeComfyUIWorkflowError
	}
}

func servicesReasonMapping(reason string) RuntimeErrorType {
	switch reason {
	case ServicesReasonInvalidArgs, ServicesReasonInvalidConfig:
		return RuntimeErrorTypeInvalidComfyUIArgs
	case ServicesReasonInvalidAuth, ServicesReasonConnectionFailed:
		return RuntimeErrorTypeInvalidProviderAPIKey
	case ServicesReasonUploadFailed,
		ServicesReasonEmptyResult,
		ServicesReasonImageFetchFailed,
		ServicesReasonImageTooLarge,
		ServicesReasonUnsupportedProtocol,
		ServicesReasonResponseTooLarge,
		ServicesReasonInvalidResponse,
		ServicesReasonSSRFBlocked:
		return RuntimeErrorTypeComfyUIBizError
	case ServicesReasonExecutionFailed:
		return RuntimeErrorTypeComfyUIWorkflowError
	case ServicesReasonModelNotFound, ServicesReasonModelValidationFailed:
		return RuntimeErrorTypeModelNotFound
	case ServicesReasonWorkflowBuildFailed:
		return RuntimeErrorTypeComfyUIWorkflowError
	case ServicesReasonTimeout:
		return RuntimeErrorTypeComfyUIServiceUnavailable
	default:
		return RuntimeErrorTypeComfyUIBizError
	}
}

func utilReasonMapping(reason string) RuntimeErrorType {
	switch reason {
	case "CONNECTION_ERROR", "SERVICE_UNAVAILABLE":
		return RuntimeErrorTypeComfyUIServiceUnavailable
	case "INVALID_API_KEY":
		return RuntimeErrorTypeInvalidProviderAPIKey
	case "MODEL_NOT_FOUND":
		return RuntimeErrorTypeModelNotFound
	case "NO_BUILDER_FOUND", "ROUTING_FAILED":
		return RuntimeErrorTypeComfyUIWorkflowError
	case "PERMISSION_DENIED":
		return RuntimeErrorTypePermissionDenied
	default:
		return RuntimeErrorTypeComfyUIBizError
	}
}

func detailsErrorType(details map[string]any) RuntimeErrorType {
	if details == nil {
		return ""
	}
	if value, ok := details["errorType"].(string); ok {
		return RuntimeErrorType(value)
	}
	return ""
}
