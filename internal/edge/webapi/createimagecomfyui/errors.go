package createimagecomfyui

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
)

const redactedValue = "[REDACTED]"

func (h *Handler) writeServiceError(w http.ResponseWriter, r *http.Request, req ServiceRequest, err error) {
	if r.Context().Err() != nil && errors.Is(r.Context().Err(), context.Canceled) {
		h.logCanceled(r)
		return
	}

	secrets := h.secretsForRequest(req)
	timedOut := isContextTimeout(r.Context(), err)
	rt := h.toRuntimeError(err, secrets)

	if timedOut {
		rt.ErrorType = comfyui.RuntimeErrorTypeComfyUIServiceUnavailable
		if rt.ErrorInfo == nil {
			rt.ErrorInfo = &comfyui.ComfyUIErrorInfo{}
		}
		if strings.TrimSpace(rt.ErrorInfo.Message) == "" {
			rt.ErrorInfo.Message = "ComfyUI request timed out"
		}
		h.logServiceFailure(r, http.StatusBadGateway, rt.ErrorType)
		writeJSON(w, http.StatusBadGateway, rt)
		return
	}

	status := statusForRuntimeError(rt)
	h.logServiceFailure(r, status, rt.ErrorType)
	writeJSON(w, status, rt)
}

func (h *Handler) writeTimeout(w http.ResponseWriter, r *http.Request) {
	rt := &comfyui.RuntimeError{
		ErrorType: comfyui.RuntimeErrorTypeComfyUIServiceUnavailable,
		Provider:  comfyui.ComfyUIProvider,
		ErrorInfo: &comfyui.ComfyUIErrorInfo{Message: "ComfyUI request timed out"},
	}
	h.logServiceFailure(r, http.StatusBadGateway, rt.ErrorType)
	writeJSON(w, http.StatusBadGateway, rt)
}

func (h *Handler) toRuntimeError(err error, secrets []string) *comfyui.RuntimeError {
	var rt *comfyui.RuntimeError
	if existing, ok := comfyui.AsRuntimeError(err); ok {
		rt = cloneRuntimeError(existing)
	} else {
		if err == nil {
			err = errors.New("ComfyUI request failed")
		}
		rt = cloneRuntimeError(comfyui.NewErrorHandler(secrets...).HandleError(err))
	}
	rt.Provider = comfyui.ComfyUIProvider
	if rt.ErrorType == "" {
		rt.ErrorType = comfyui.RuntimeErrorTypeComfyUIBizError
	}
	if rt.ErrorInfo == nil {
		rt.ErrorInfo = &comfyui.ComfyUIErrorInfo{Message: "ComfyUI request failed"}
	} else if strings.TrimSpace(rt.ErrorInfo.Message) == "" {
		rt.ErrorInfo.Message = "ComfyUI request failed"
	}
	redactRuntimeError(rt, secrets)
	return rt
}

func isContextTimeout(ctx context.Context, err error) bool {
	if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func statusForRuntimeError(rt *comfyui.RuntimeError) int {
	if rt == nil {
		return http.StatusInternalServerError
	}
	switch rt.ErrorType {
	case comfyui.RuntimeErrorTypeInvalidProviderAPIKey, "401":
		return http.StatusUnauthorized
	case comfyui.RuntimeErrorTypePermissionDenied, "403":
		return http.StatusForbidden
	case comfyui.RuntimeErrorTypeModelNotFound, "404":
		return http.StatusNotFound
	case comfyui.RuntimeErrorTypeComfyUIServiceUnavailable, "503":
		return http.StatusServiceUnavailable
	case comfyui.RuntimeErrorTypeInvalidComfyUIArgs:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func cloneRuntimeError(src *comfyui.RuntimeError) *comfyui.RuntimeError {
	if src == nil {
		return &comfyui.RuntimeError{}
	}
	out := &comfyui.RuntimeError{
		ErrorType: src.ErrorType,
		Provider:  src.Provider,
	}
	if src.ErrorInfo == nil {
		return out
	}
	info := *src.ErrorInfo
	info.Details = cloneAnyMap(src.ErrorInfo.Details)
	info.Traceback = append([]string(nil), src.ErrorInfo.Traceback...)
	if len(src.ErrorInfo.NodeErrors) > 0 {
		info.NodeErrors = make(map[string]comfyui.NodeErrorInfo, len(src.ErrorInfo.NodeErrors))
		for key, nodeErr := range src.ErrorInfo.NodeErrors {
			copied := comfyui.NodeErrorInfo{ClassType: nodeErr.ClassType}
			if len(nodeErr.Errors) > 0 {
				copied.Errors = make([]comfyui.NodeValidationFailure, len(nodeErr.Errors))
				for i, failure := range nodeErr.Errors {
					copied.Errors[i] = comfyui.NodeValidationFailure{
						Type:      failure.Type,
						Message:   failure.Message,
						Details:   failure.Details,
						ExtraInfo: cloneAnyMap(failure.ExtraInfo),
					}
				}
			}
			info.NodeErrors[key] = copied
		}
	}
	out.ErrorInfo = &info
	return out
}

func cloneAnyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for key, value := range src {
		out[key] = cloneAny(value)
	}
	return out
}

func cloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneAnyMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneAny(item)
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}

func redactRuntimeError(rt *comfyui.RuntimeError, secrets []string) {
	if rt == nil || rt.ErrorInfo == nil || len(secrets) == 0 {
		return
	}
	info := rt.ErrorInfo
	info.Code = redactString(info.Code, secrets)
	info.Message = redactString(info.Message, secrets)
	info.MissingFileName = redactString(info.MissingFileName, secrets)
	info.MissingFileType = redactString(info.MissingFileType, secrets)
	info.Type = redactString(info.Type, secrets)
	info.UserGuidance = redactString(info.UserGuidance, secrets)
	info.NodeID = redactString(info.NodeID, secrets)
	info.NodeType = redactString(info.NodeType, secrets)
	info.ExceptionType = redactString(info.ExceptionType, secrets)
	info.ExceptionMessage = redactString(info.ExceptionMessage, secrets)
	info.OriginalErrorType = redactString(info.OriginalErrorType, secrets)
	info.OriginalReason = redactString(info.OriginalReason, secrets)
	for i := range info.Traceback {
		info.Traceback[i] = redactString(info.Traceback[i], secrets)
	}
	info.Details = redactAnyMap(info.Details, secrets)
	for key, nodeErr := range info.NodeErrors {
		nodeErr.ClassType = redactString(nodeErr.ClassType, secrets)
		for i := range nodeErr.Errors {
			nodeErr.Errors[i].Type = redactString(nodeErr.Errors[i].Type, secrets)
			nodeErr.Errors[i].Message = redactString(nodeErr.Errors[i].Message, secrets)
			nodeErr.Errors[i].Details = redactString(nodeErr.Errors[i].Details, secrets)
			nodeErr.Errors[i].ExtraInfo = redactAnyMap(nodeErr.Errors[i].ExtraInfo, secrets)
		}
		info.NodeErrors[key] = nodeErr
	}
}

func redactAnyMap(src map[string]any, secrets []string) map[string]any {
	if src == nil || len(secrets) == 0 {
		return src
	}
	for key, value := range src {
		src[key] = redactAny(value, secrets)
	}
	return src
}

func redactAny(value any, secrets []string) any {
	switch typed := value.(type) {
	case string:
		return redactString(typed, secrets)
	case map[string]any:
		return redactAnyMap(typed, secrets)
	case []any:
		for i := range typed {
			typed[i] = redactAny(typed[i], secrets)
		}
		return typed
	case []string:
		for i := range typed {
			typed[i] = redactString(typed[i], secrets)
		}
		return typed
	default:
		return value
	}
}

func redactString(value string, secrets []string) string {
	if value == "" || len(secrets) == 0 {
		return value
	}
	out := value
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		out = strings.ReplaceAll(out, secret, redactedValue)
	}
	return out
}
