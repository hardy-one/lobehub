package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrInputRequiredResult marks a modern MCP result whose resultType is
// input_required.
var ErrInputRequiredResult = errors.New("MCP result requires input")

// ResourceContents is an embedded text or blob resource.
type ResourceContents struct {
	URI      string  `json:"uri"`
	MimeType string  `json:"mimeType,omitempty"`
	Text     *string `json:"text,omitempty"`
	Blob     *string `json:"blob,omitempty"`
}

// ContentBlock is a normalized MCP content block. The Type field selects
// which of the other fields are populated.
type ContentBlock struct {
	Type        string            `json:"type"`
	Text        string            `json:"text,omitempty"`
	Data        string            `json:"data,omitempty"`
	MimeType    string            `json:"mimeType,omitempty"`
	Resource    *ResourceContents `json:"resource,omitempty"`
	URI         string            `json:"uri,omitempty"`
	Name        string            `json:"name,omitempty"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Size        *int64            `json:"size,omitempty"`
}

// ToolCallResult is a normalized, complete tools/call result.
type ToolCallResult struct {
	Content           []ContentBlock  `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
	ResultType        string          `json:"resultType,omitempty"`
}

// DecodeToolCallResult validates a complete tools/call result and maps every
// content block into a typed Go representation. It never copies upstream raw
// content into errors.
func DecodeToolCallResult(raw json.RawMessage) (*ToolCallResult, error) {
	resultType, err := ParseResultType(raw)
	if err != nil {
		return nil, err
	}
	if resultType == "input_required" {
		return nil, ErrInputRequiredResult
	}
	if resultType != "" && resultType != "complete" {
		return nil, errors.New("unsupported MCP resultType")
	}

	obj, err := decodeObject(raw)
	if err != nil {
		return nil, errors.New("invalid MCP tool result")
	}

	blocks := make([]ContentBlock, 0)
	if contentRaw, ok := obj["content"]; ok {
		if IsNullRaw(contentRaw) {
			return nil, errors.New("invalid MCP tool result: content must be an array")
		}
		var items []json.RawMessage
		if err := json.Unmarshal(contentRaw, &items); err != nil {
			return nil, errors.New("invalid MCP tool result: content must be an array")
		}
		for _, item := range items {
			block, decodeErr := decodeContentBlock(item)
			if decodeErr != nil {
				return nil, decodeErr
			}
			blocks = append(blocks, block)
		}
	}

	result := &ToolCallResult{
		Content:    blocks,
		ResultType: "complete",
	}
	if structuredRaw, ok := obj["structuredContent"]; ok {
		result.StructuredContent = cloneRaw(structuredRaw)
	}
	if isErrorRaw, ok := obj["isError"]; ok && !IsNullRaw(isErrorRaw) {
		if err := json.Unmarshal(isErrorRaw, &result.IsError); err != nil {
			return nil, errors.New("invalid MCP tool result: invalid isError")
		}
	}

	// SEP-2106: a non-object structuredContent without a text block gets a
	// compact JSON text fallback so text-only callers still observe it.
	if len(result.StructuredContent) > 0 {
		trimmed := bytes.TrimSpace(result.StructuredContent)
		if len(trimmed) > 0 && trimmed[0] != '{' && !hasTextBlock(result.Content) {
			var compact bytes.Buffer
			if err := json.Compact(&compact, trimmed); err == nil {
				result.Content = append(result.Content, ContentBlock{
					Type: "text",
					Text: compact.String(),
				})
			}
		}
	}
	return result, nil
}

func hasTextBlock(blocks []ContentBlock) bool {
	for _, block := range blocks {
		if block.Type == "text" {
			return true
		}
	}
	return false
}

func decodeContentBlock(raw json.RawMessage) (ContentBlock, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return ContentBlock{}, errors.New("invalid MCP content block")
	}
	typeRaw, ok := obj["type"]
	if !ok || IsNullRaw(typeRaw) {
		return ContentBlock{}, errors.New("invalid MCP content block: missing type")
	}
	var blockType string
	if err := json.Unmarshal(typeRaw, &blockType); err != nil || blockType == "" {
		return ContentBlock{}, errors.New("invalid MCP content block: invalid type")
	}

	switch blockType {
	case "text":
		text, ok, err := rawStringField(obj, "text", true)
		if err != nil || !ok {
			return ContentBlock{}, errors.New("invalid MCP text content")
		}
		return ContentBlock{Type: "text", Text: text}, nil
	case "image":
		data, ok, err := rawStringField(obj, "data", true)
		if err != nil || !ok {
			return ContentBlock{}, errors.New("invalid MCP image content")
		}
		mimeType, ok, err := rawStringField(obj, "mimeType", true)
		if err != nil || !ok || mimeType == "" {
			return ContentBlock{}, errors.New("invalid MCP image content")
		}
		return ContentBlock{Type: "image", Data: data, MimeType: mimeType}, nil
	case "audio":
		data, ok, err := rawStringField(obj, "data", true)
		if err != nil || !ok {
			return ContentBlock{}, errors.New("invalid MCP audio content")
		}
		mimeType, ok, err := rawStringField(obj, "mimeType", true)
		if err != nil || !ok || mimeType == "" {
			return ContentBlock{}, errors.New("invalid MCP audio content")
		}
		return ContentBlock{Type: "audio", Data: data, MimeType: mimeType}, nil
	case "resource":
		resourceRaw, ok := obj["resource"]
		if !ok || IsNullRaw(resourceRaw) {
			return ContentBlock{}, errors.New("invalid MCP resource content")
		}
		resourceObj, err := decodeObject(resourceRaw)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource content")
		}
		uri, ok, err := rawStringField(resourceObj, "uri", true)
		if err != nil || !ok || uri == "" {
			return ContentBlock{}, errors.New("invalid MCP resource content")
		}
		mimeType, _, err := rawStringField(resourceObj, "mimeType", false)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource content")
		}
		text, hasText, err := rawStringField(resourceObj, "text", false)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource content")
		}
		blob, hasBlob, err := rawStringField(resourceObj, "blob", false)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource content")
		}
		if hasText == hasBlob {
			return ContentBlock{}, errors.New("invalid MCP resource content: expected text or blob")
		}
		resource := &ResourceContents{URI: uri, MimeType: mimeType}
		if hasText {
			resource.Text = &text
		}
		if hasBlob {
			resource.Blob = &blob
		}
		return ContentBlock{Type: "resource", Resource: resource}, nil
	case "resource_link":
		uri, ok, err := rawStringField(obj, "uri", true)
		if err != nil || !ok || uri == "" {
			return ContentBlock{}, errors.New("invalid MCP resource_link content")
		}
		name, ok, err := rawStringField(obj, "name", true)
		if err != nil || !ok {
			return ContentBlock{}, errors.New("invalid MCP resource_link content")
		}
		title, _, err := rawStringField(obj, "title", false)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource_link content")
		}
		description, _, err := rawStringField(obj, "description", false)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource_link content")
		}
		mimeType, _, err := rawStringField(obj, "mimeType", false)
		if err != nil {
			return ContentBlock{}, errors.New("invalid MCP resource_link content")
		}
		block := ContentBlock{
			Type:        "resource_link",
			URI:         uri,
			Name:        name,
			Title:       title,
			Description: description,
			MimeType:    mimeType,
		}
		if sizeRaw, ok := obj["size"]; ok && !IsNullRaw(sizeRaw) {
			var size int64
			if err := json.Unmarshal(sizeRaw, &size); err != nil || size < 0 {
				return ContentBlock{}, errors.New("invalid MCP resource_link content: size")
			}
			block.Size = &size
		}
		return block, nil
	default:
		return ContentBlock{}, fmt.Errorf("invalid MCP content block: unsupported type")
	}
}

func rawStringField(obj map[string]json.RawMessage, key string, required bool) (string, bool, error) {
	raw, ok := obj[key]
	if !ok {
		if required {
			return "", false, fmt.Errorf("missing %s", key)
		}
		return "", false, nil
	}
	if IsNullRaw(raw) {
		return "", false, fmt.Errorf("null %s", key)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false, fmt.Errorf("invalid %s", key)
	}
	return value, true, nil
}
