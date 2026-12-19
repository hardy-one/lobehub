package createimagecomfyui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
)

const statusAborted = -1

var errInvalidValue = errors.New("invalid value")

type parsedRequest struct {
	model  string
	params comfyui.WorkflowBuildParams
	auth   comfyui.AuthOptions
}

func invalidRequest(format string, args ...any) error {
	return fmt.Errorf("invalid request: "+format, args...)
}

func parseRequestBody(body []byte) (*parsedRequest, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, invalidRequest("request body must be a JSON object")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &top); err != nil || top == nil {
		return nil, invalidRequest("invalid JSON body")
	}

	rawModel, ok := top["model"]
	if !ok {
		return nil, invalidRequest("model is required")
	}
	model, err := decodeJSONString(rawModel)
	if err != nil {
		return nil, invalidRequest("model must be a string")
	}
	if strings.TrimSpace(model) == "" {
		return nil, invalidRequest("model is required")
	}

	rawParams, ok := top["params"]
	if !ok {
		return nil, invalidRequest("params is required")
	}
	paramMap, err := decodeJSONObject(rawParams)
	if err != nil {
		return nil, invalidRequest("params must be an object")
	}
	params, err := parseWorkflowParams(paramMap)
	if err != nil {
		return nil, err
	}

	auth, err := parseAuthOptions(top["options"])
	if err != nil {
		return nil, err
	}

	return &parsedRequest{model: model, params: params, auth: auth}, nil
}

func parseWorkflowParams(paramMap map[string]json.RawMessage) (comfyui.WorkflowBuildParams, error) {
	var params comfyui.WorkflowBuildParams

	rawPrompt, ok := paramMap["prompt"]
	if !ok {
		return params, invalidRequest("params.prompt is required")
	}
	prompt, err := decodeJSONString(rawPrompt)
	if err != nil {
		return params, invalidRequest("params.prompt must be a string")
	}
	params.Prompt = prompt

	stringFields := []struct {
		key string
		dst *string
	}{
		{"negativePrompt", &params.NegativePrompt},
		{"model", &params.Model},
		{"imageUrl", &params.ImageURL},
		{"inputImage", &params.InputImage},
		{"samplerName", &params.SamplerName},
		{"scheduler", &params.Scheduler},
		{"aspectRatio", &params.AspectRatio},
	}
	for _, field := range stringFields {
		value, present, err := readString(paramMap, field.key)
		if err != nil {
			return params, invalidRequest("params.%s must be a string", field.key)
		}
		if present {
			*field.dst = value
		}
	}

	floatFields := []struct {
		key string
		dst **float64
	}{
		{"cfg", &params.CFG},
		{"cfgScale", &params.CFGScale},
		{"strength", &params.Strength},
		{"denoise", &params.Denoise},
	}
	for _, field := range floatFields {
		value, err := readFloat(paramMap, field.key)
		if err != nil {
			return params, invalidRequest("params.%s must be a number", field.key)
		}
		*field.dst = value
	}

	intFields := []struct {
		key string
		dst **int
	}{
		{"steps", &params.Steps},
		{"width", &params.Width},
		{"height", &params.Height},
	}
	for _, field := range intFields {
		value, err := readInt(paramMap, field.key)
		if err != nil {
			return params, invalidRequest("params.%s must be an integer", field.key)
		}
		*field.dst = value
	}

	seed, err := readInt64(paramMap, "seed")
	if err != nil {
		return params, invalidRequest("params.seed must be an integer")
	}
	params.Seed = seed

	imageURLs, present, err := readStringSlice(paramMap, "imageUrls")
	if err != nil {
		return params, invalidRequest("params.imageUrls must be an array of strings")
	}
	if present {
		params.ImageURLs = imageURLs
	}

	return params, nil
}

func parseAuthOptions(raw json.RawMessage) (comfyui.AuthOptions, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || isJSONNull(trimmed) {
		return comfyui.AuthOptions{}, nil
	}
	options, err := decodeJSONObject(trimmed)
	if err != nil {
		return comfyui.AuthOptions{}, invalidRequest("options must be an object")
	}

	var auth comfyui.AuthOptions
	value, present, err := readString(options, "apiKey")
	if err != nil {
		return auth, invalidRequest("options.apiKey must be a string")
	}
	if present {
		auth.APIKey = value
	}

	value, present, err = readString(options, "authType")
	if err != nil {
		return auth, invalidRequest("options.authType must be a string")
	}
	if present {
		auth.AuthType = comfyui.AuthType(value)
	}

	value, present, err = readString(options, "baseURL")
	if err != nil {
		return auth, invalidRequest("options.baseURL must be a string")
	}
	if present {
		auth.BaseURL = value
	}

	value, present, err = readString(options, "username")
	if err != nil {
		return auth, invalidRequest("options.username must be a string")
	}
	if present {
		auth.Username = value
	}

	value, present, err = readString(options, "password")
	if err != nil {
		return auth, invalidRequest("options.password must be a string")
	}
	if present {
		auth.Password = value
	}

	if rawHeaders, ok := options["customHeaders"]; ok && !isJSONNull(rawHeaders) {
		headers, err := decodeStringMap(rawHeaders)
		if err != nil {
			return auth, invalidRequest("options.customHeaders must be an object of strings")
		}
		auth.CustomHeaders = headers
	}

	return auth, nil
}

func readLimitedBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, int, string) {
	if r.Body == nil {
		return nil, http.StatusBadRequest, "invalid request body"
	}
	reader := http.MaxBytesReader(w, r.Body, limit)
	defer reader.Close()

	body, err := io.ReadAll(reader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, http.StatusRequestEntityTooLarge, "request body too large"
		}
		if r.Context().Err() != nil {
			return nil, statusAborted, ""
		}
		return nil, http.StatusBadRequest, "invalid request body"
	}
	return body, 0, ""
}

func isJSONContentType(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(mediaType, "application/json")
}

func readString(m map[string]json.RawMessage, key string) (string, bool, error) {
	raw, ok := m[key]
	if !ok || isJSONNull(raw) {
		return "", false, nil
	}
	value, err := decodeJSONString(raw)
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func readFloat(m map[string]json.RawMessage, key string) (*float64, error) {
	raw, ok := m[key]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	value, ok := decodeFloat(raw)
	if !ok {
		return nil, errInvalidValue
	}
	return &value, nil
}

func readInt(m map[string]json.RawMessage, key string) (*int, error) {
	raw, ok := m[key]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	value, ok := decodeInteger(raw)
	if !ok {
		return nil, errInvalidValue
	}
	if int64(int(value)) != value {
		return nil, errInvalidValue
	}
	converted := int(value)
	return &converted, nil
}

func readInt64(m map[string]json.RawMessage, key string) (*int64, error) {
	raw, ok := m[key]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	value, ok := decodeInteger(raw)
	if !ok {
		return nil, errInvalidValue
	}
	return &value, nil
}

func readStringSlice(m map[string]json.RawMessage, key string) ([]string, bool, error) {
	raw, ok := m[key]
	if !ok || isJSONNull(raw) {
		return nil, false, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false, errInvalidValue
	}
	var values []string
	if err := json.Unmarshal(trimmed, &values); err != nil {
		return nil, false, errInvalidValue
	}
	return values, true, nil
}

func decodeJSONObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errInvalidValue
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &out); err != nil || out == nil {
		return nil, errInvalidValue
	}
	return out, nil
}

func decodeJSONString(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", errInvalidValue
	}
	var out string
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return "", errInvalidValue
	}
	return out, nil
}

func decodeStringMap(raw json.RawMessage) (map[string]string, error) {
	object, err := decodeJSONObject(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(object))
	for key, rawValue := range object {
		value, err := decodeJSONString(rawValue)
		if err != nil {
			return nil, errInvalidValue
		}
		out[key] = value
	}
	return out, nil
}

func decodeFloat(raw json.RawMessage) (float64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '"' || trimmed[0] == '{' || trimmed[0] == '[' ||
		trimmed[0] == 't' || trimmed[0] == 'f' || trimmed[0] == 'n' {
		return 0, false
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, false
	}
	value, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func decodeInteger(raw json.RawMessage) (int64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '"' || trimmed[0] == '{' || trimmed[0] == '[' ||
		trimmed[0] == 't' || trimmed[0] == 'f' || trimmed[0] == 'n' {
		return 0, false
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, false
	}
	if value, err := strconv.ParseInt(number.String(), 10, 64); err == nil {
		return value, true
	}
	value, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value {
		return 0, false
	}
	if value < -9223372036854775808 || value >= 9223372036854775808 {
		return 0, false
	}
	return int64(value), true
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func cloneHeader(header http.Header) http.Header {
	if len(header) == 0 {
		return nil
	}
	out := make(http.Header, len(header))
	for key, values := range header {
		out[key] = append([]string(nil), values...)
	}
	return out
}

func cloneQuery(query url.Values) url.Values {
	if len(query) == 0 {
		return nil
	}
	out := make(url.Values, len(query))
	for key, values := range query {
		out[key] = append([]string(nil), values...)
	}
	return out
}
