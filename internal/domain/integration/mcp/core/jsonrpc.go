package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// JSON-RPC 2.0 error codes used by MCP.
const (
	CodeParseError             = -32700
	CodeInvalidRequest         = -32600
	CodeMethodNotFound         = -32601
	CodeInvalidParams          = -32602
	CodeInternalError          = -32603
	CodeURLElicitationRequired = -32042
)

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// RPCRequest is a JSON-RPC 2.0 request envelope.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCNotification is a JSON-RPC 2.0 notification envelope.
type RPCNotification struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCResponse is a JSON-RPC 2.0 response envelope.
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// MessageKind identifies a decoded JSON-RPC message.
type MessageKind string

const (
	MessageKindRequest      MessageKind = "request"
	MessageKindNotification MessageKind = "notification"
	MessageKindResponse     MessageKind = "response"
)

// Message is one decoded JSON-RPC 2.0 message.
type Message struct {
	Kind    MessageKind
	JSONRPC string
	ID      json.RawMessage
	Method  string
	Params  json.RawMessage
	Result  json.RawMessage
	Error   *RPCError
}

// DecodeMessages decodes a single JSON-RPC message or a batch array.
func DecodeMessages(data []byte) ([]Message, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty JSON-RPC message")
	}
	if trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, errors.New("invalid JSON-RPC batch")
		}
		if len(items) == 0 {
			return nil, errors.New("empty JSON-RPC batch")
		}
		out := make([]Message, 0, len(items))
		for _, item := range items {
			msg, err := decodeMessage(item)
			if err != nil {
				return nil, err
			}
			out = append(out, msg)
		}
		return out, nil
	}
	msg, err := decodeMessage(trimmed)
	if err != nil {
		return nil, err
	}
	return []Message{msg}, nil
}

func decodeMessage(raw []byte) (Message, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return Message{}, errors.New("invalid JSON-RPC message")
	}
	versionRaw, ok := obj["jsonrpc"]
	if !ok {
		return Message{}, errors.New("missing JSON-RPC version")
	}
	var version string
	if err := json.Unmarshal(versionRaw, &version); err != nil || version != "2.0" {
		return Message{}, errors.New("unsupported JSON-RPC version")
	}

	idRaw, hasID := obj["id"]
	idPresent := hasID && !isNullRaw(idRaw)
	methodRaw, hasMethod := obj["method"]

	if hasMethod {
		var method string
		if err := json.Unmarshal(methodRaw, &method); err != nil || method == "" {
			return Message{}, errors.New("invalid JSON-RPC method")
		}
		if idPresent {
			if err := validateMessageID(idRaw); err != nil {
				return Message{}, err
			}
			return Message{
				Kind:    MessageKindRequest,
				JSONRPC: version,
				ID:      cloneRaw(idRaw),
				Method:  method,
				Params:  cloneRaw(obj["params"]),
			}, nil
		}
		return Message{
			Kind:    MessageKindNotification,
			JSONRPC: version,
			Method:  method,
			Params:  cloneRaw(obj["params"]),
		}, nil
	}

	resultRaw, hasResult := obj["result"]
	errorRaw, hasError := obj["error"]
	if hasResult == hasError {
		return Message{}, errors.New("JSON-RPC response must carry exactly one of result or error")
	}
	if hasError {
		var rpcErr RPCError
		if err := json.Unmarshal(errorRaw, &rpcErr); err != nil {
			return Message{}, errors.New("invalid JSON-RPC error object")
		}
		return Message{
			Kind:    MessageKindResponse,
			JSONRPC: version,
			ID:      cloneRaw(idRaw),
			Error:   &rpcErr,
		}, nil
	}
	if !hasID {
		return Message{}, errors.New("JSON-RPC result response is missing id")
	}
	return Message{
		Kind:    MessageKindResponse,
		JSONRPC: version,
		ID:      cloneRaw(idRaw),
		Result:  cloneRaw(resultRaw),
	}, nil
}

func validateMessageID(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || isNullRaw(trimmed) {
		return errors.New("invalid JSON-RPC id")
	}
	switch trimmed[0] {
	case '"', '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		var value any
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return errors.New("invalid JSON-RPC id")
		}
		return nil
	default:
		return errors.New("invalid JSON-RPC id")
	}
}

// IDKey returns the map key used to correlate a JSON-RPC id.
func IDKey(raw json.RawMessage) string {
	return strings.TrimSpace(string(raw))
}

// IsNullRaw reports whether raw encodes JSON null.
func IsNullRaw(raw json.RawMessage) bool {
	return isNullRaw(raw)
}

func isNullRaw(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func cloneRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	out := make(json.RawMessage, len(raw))
	copy(out, raw)
	return out
}

func decodeObject(raw []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("expected JSON object")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		obj = map[string]json.RawMessage{}
	}
	return obj, nil
}

// DecodeObject decodes raw as a JSON object with raw field values.
func DecodeObject(raw []byte) (map[string]json.RawMessage, error) {
	return decodeObject(raw)
}

// ParseResultType reads the optional MCP resultType field.
func ParseResultType(raw json.RawMessage) (string, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return "", fmt.Errorf("invalid MCP result: %w", err)
	}
	resultTypeRaw, ok := obj["resultType"]
	if !ok || isNullRaw(resultTypeRaw) {
		return "", nil
	}
	var resultType string
	if err := json.Unmarshal(resultTypeRaw, &resultType); err != nil {
		return "", errors.New("invalid MCP resultType")
	}
	return resultType, nil
}
