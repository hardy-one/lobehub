package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// ContinuationControlKey is the private response key used for a state-only
// continuation confirmation. It is never sent to the MCP server.
const ContinuationControlKey = "$continuation"

// ElicitRequestMode is the elicitation mode.
type ElicitRequestMode string

const (
	ElicitModeForm ElicitRequestMode = "form"
	ElicitModeURL  ElicitRequestMode = "url"
)

// ElicitAction is the user's elicitation decision.
type ElicitAction string

const (
	ElicitActionAccept  ElicitAction = "accept"
	ElicitActionDecline ElicitAction = "decline"
	ElicitActionCancel  ElicitAction = "cancel"
)

// ElicitRequest is a normalized elicitation/create request.
type ElicitRequest struct {
	Mode            ElicitRequestMode `json:"mode"`
	Message         string            `json:"message"`
	URL             string            `json:"url,omitempty"`
	ElicitationID   string            `json:"elicitationId,omitempty"`
	RequestedSchema *FormSchema       `json:"requestedSchema,omitempty"`
}

// ElicitResult is the user's response to one elicitation request.
type ElicitResult struct {
	Action  ElicitAction   `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

// ParseElicitRequest parses and validates elicitation/create params.
//
// Legacy protocol shapes require elicitationId for URL mode; modern
// (2026-07-28) shapes omit it.
func ParseElicitRequest(raw json.RawMessage, modern bool) (ElicitRequest, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return ElicitRequest{}, errors.New("invalid MCP elicitation request")
	}
	messageRaw, ok := obj["message"]
	if !ok || IsNullRaw(messageRaw) {
		return ElicitRequest{}, errors.New("MCP elicitation message is required")
	}
	var message string
	if err := json.Unmarshal(messageRaw, &message); err != nil {
		return ElicitRequest{}, errors.New("invalid MCP elicitation message")
	}

	mode := ElicitModeForm
	if modeRaw, present := obj["mode"]; present {
		if IsNullRaw(modeRaw) {
			return ElicitRequest{}, errors.New("invalid MCP elicitation mode")
		}
		var modeText string
		if err := json.Unmarshal(modeRaw, &modeText); err != nil {
			return ElicitRequest{}, errors.New("invalid MCP elicitation mode")
		}
		switch modeText {
		case string(ElicitModeForm), string(ElicitModeURL):
			mode = ElicitRequestMode(modeText)
		default:
			return ElicitRequest{}, errors.New("unsupported MCP elicitation mode")
		}
	}

	request := ElicitRequest{
		Mode:    mode,
		Message: message,
	}
	switch mode {
	case ElicitModeForm:
		if urlRaw, present := obj["url"]; present && !IsNullRaw(urlRaw) {
			return ElicitRequest{}, errors.New("form elicitation cannot include url")
		}
		schemaRaw, present := obj["requestedSchema"]
		if !present || IsNullRaw(schemaRaw) {
			return ElicitRequest{}, errors.New("form elicitation requires requestedSchema")
		}
		schema, schemaErr := ParseFormSchema(schemaRaw)
		if schemaErr != nil {
			return ElicitRequest{}, schemaErr
		}
		request.RequestedSchema = schema
	case ElicitModeURL:
		if schemaRaw, present := obj["requestedSchema"]; present && !IsNullRaw(schemaRaw) {
			return ElicitRequest{}, errors.New("URL elicitation cannot include requestedSchema")
		}
		urlRaw, present := obj["url"]
		if !present || IsNullRaw(urlRaw) {
			return ElicitRequest{}, errors.New("URL elicitation requires url")
		}
		var target string
		if err := json.Unmarshal(urlRaw, &target); err != nil {
			return ElicitRequest{}, errors.New("invalid MCP elicitation URL")
		}
		if err := ValidateElicitationURL(target); err != nil {
			return ElicitRequest{}, err
		}
		request.URL = target

		idRaw, hasID := obj["elicitationId"]
		if hasID {
			if IsNullRaw(idRaw) {
				return ElicitRequest{}, errors.New("invalid MCP elicitationId")
			}
			var elicitationID string
			if err := json.Unmarshal(idRaw, &elicitationID); err != nil {
				return ElicitRequest{}, errors.New("invalid MCP elicitationId")
			}
			request.ElicitationID = elicitationID
		}
		if !modern && request.ElicitationID == "" {
			return ElicitRequest{}, errors.New("legacy URL elicitation requires elicitationId")
		}
	}
	if err := ValidateElicitRequest(request); err != nil {
		return ElicitRequest{}, err
	}
	return request, nil
}

// ValidateElicitRequest validates a normalized elicitation request.
func ValidateElicitRequest(request ElicitRequest) error {
	mode := request.Mode
	if mode == "" {
		mode = ElicitModeForm
	}
	switch mode {
	case ElicitModeForm:
		if request.URL != "" || request.ElicitationID != "" {
			return errors.New("form elicitation cannot include URL fields")
		}
		if request.RequestedSchema == nil {
			return errors.New("form elicitation requires requestedSchema")
		}
		return ValidateFormSchema(request.RequestedSchema)
	case ElicitModeURL:
		if request.RequestedSchema != nil {
			return errors.New("URL elicitation cannot include requestedSchema")
		}
		return ValidateElicitationURL(request.URL)
	default:
		return errors.New("unsupported MCP elicitation mode")
	}
}

// ValidateElicitResult validates one user response against its request. It
// never echoes response values in errors.
func ValidateElicitResult(request ElicitRequest, result ElicitResult) error {
	if err := ValidateElicitRequest(request); err != nil {
		return err
	}
	mode := request.Mode
	if mode == "" {
		mode = ElicitModeForm
	}
	switch result.Action {
	case ElicitActionAccept, ElicitActionDecline, ElicitActionCancel:
	default:
		return errors.New("invalid MCP elicitation action")
	}

	if result.Action != ElicitActionAccept {
		if result.Content != nil {
			return errors.New("declined or cancelled responses cannot contain form data")
		}
		return nil
	}
	if mode == ElicitModeURL {
		if result.Content != nil {
			return errors.New("URL elicitation responses cannot contain form data")
		}
		return nil
	}
	return ValidateFormContent(request.RequestedSchema, result.Content)
}

// DecodeElicitResult decodes a JSON elicitation response without coercion.
func DecodeElicitResult(raw json.RawMessage) (ElicitResult, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return ElicitResult{}, errors.New("invalid MCP elicitation result")
	}
	actionRaw, ok := obj["action"]
	if !ok || IsNullRaw(actionRaw) {
		return ElicitResult{}, errors.New("invalid MCP elicitation result: missing action")
	}
	var action string
	if err := json.Unmarshal(actionRaw, &action); err != nil {
		return ElicitResult{}, errors.New("invalid MCP elicitation result: invalid action")
	}
	result := ElicitResult{Action: ElicitAction(action)}
	if contentRaw, ok := obj["content"]; ok && !IsNullRaw(contentRaw) {
		trimmed := bytes.TrimSpace(contentRaw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return ElicitResult{}, errors.New("invalid MCP elicitation result: content must be an object")
		}
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.UseNumber()
		content := map[string]any{}
		if err := decoder.Decode(&content); err != nil {
			return ElicitResult{}, errors.New("invalid MCP elicitation result: invalid content")
		}
		result.Content = content
	}
	switch result.Action {
	case ElicitActionAccept, ElicitActionDecline, ElicitActionCancel:
		return result, nil
	default:
		return ElicitResult{}, errors.New("invalid MCP elicitation result: invalid action")
	}
}

// DecodeElicitParams decodes and validates one embedded input request params
// object from an input_required result.
func DecodeElicitParams(raw json.RawMessage, modern bool) (ElicitRequest, error) {
	return ParseElicitRequest(raw, modern)
}

// ElicitRequestsEqual compares two normalized reflection-compatible requests.
// It is used for stale round and replay detection.
func ElicitRequestsEqual(left, right map[string]ElicitRequest) bool {
	if len(left) != len(right) {
		return false
	}
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return strings.TrimSpace(string(leftJSON)) == strings.TrimSpace(string(rightJSON))
}
