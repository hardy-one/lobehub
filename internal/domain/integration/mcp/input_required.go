package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

const maxInputRequests = 100

type inputRequiredCheckpoint struct {
	Requests   map[string]core.ElicitRequest
	Checkpoint elicitationCheckpoint
}

func parseInputRequiredResult(raw json.RawMessage, round int) (*inputRequiredCheckpoint, error) {
	obj, err := core.DecodeObject(raw)
	if err != nil {
		return nil, protocolError("tools/call", "invalid MCP input_required result")
	}
	requests := map[string]core.ElicitRequest{}
	if requestsRaw, ok := obj["inputRequests"]; ok {
		if core.IsNullRaw(requestsRaw) {
			return nil, protocolError("tools/call", "invalid MCP input_required requests")
		}
		entries, decodeErr := core.DecodeObject(requestsRaw)
		if decodeErr != nil {
			return nil, protocolError("tools/call", "invalid MCP input_required requests")
		}
		if len(entries) > maxInputRequests {
			return nil, protocolError("tools/call", "too many MCP input requests")
		}
		for key, entryRaw := range entries {
			if key == "" {
				return nil, protocolError("tools/call", "invalid MCP input request key")
			}
			entry, entryErr := core.DecodeObject(entryRaw)
			if entryErr != nil {
				return nil, protocolError("tools/call", "invalid MCP input request")
			}
			methodRaw, hasMethod := entry["method"]
			if !hasMethod || core.IsNullRaw(methodRaw) {
				return nil, protocolError("tools/call", "invalid MCP input request method")
			}
			var method string
			if err := json.Unmarshal(methodRaw, &method); err != nil || method != "elicitation/create" {
				return nil, &Error{
					Kind:    ErrorKindUnsupported,
					Op:      "tools/call",
					Message: "unsupported MCP input request",
				}
			}
			paramsRaw, hasParams := entry["params"]
			if !hasParams || core.IsNullRaw(paramsRaw) {
				return nil, protocolError("tools/call", "invalid MCP elicitation request")
			}
			request, parseErr := core.ParseElicitRequest(paramsRaw, true)
			if parseErr != nil {
				return nil, protocolError("tools/call", "invalid MCP elicitation request")
			}
			requests[key] = request
		}
	}

	checkpoint := elicitationCheckpoint{Round: round}
	if stateRaw, ok := obj["requestState"]; ok {
		if core.IsNullRaw(stateRaw) {
			return nil, protocolError("tools/call", "invalid MCP requestState")
		}
		var state string
		if err := json.Unmarshal(stateRaw, &state); err != nil {
			return nil, protocolError("tools/call", "invalid MCP requestState")
		}
		checkpoint.HasState = true
		checkpoint.State = requestState(state)
	}
	if len(requests) == 0 && !checkpoint.HasState {
		return nil, protocolError("tools/call", "MCP input_required result has no input requests or requestState")
	}
	return &inputRequiredCheckpoint{Requests: requests, Checkpoint: checkpoint}, nil
}

func parseURLElicitationRequired(data json.RawMessage, round int) (*inputRequiredCheckpoint, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, protocolError("tools/call", "invalid MCP URL elicitation error")
	}
	obj, err := core.DecodeObject(data)
	if err != nil {
		return nil, protocolError("tools/call", "invalid MCP URL elicitation error")
	}
	rawList, ok := obj["elicitations"]
	if !ok || core.IsNullRaw(rawList) {
		return nil, protocolError("tools/call", "invalid MCP URL elicitation error")
	}
	var list []json.RawMessage
	if err := json.Unmarshal(rawList, &list); err != nil || len(list) == 0 || len(list) > maxInputRequests {
		return nil, protocolError("tools/call", "invalid MCP URL elicitation error")
	}
	requests := make(map[string]core.ElicitRequest, len(list))
	for index, raw := range list {
		request, parseErr := core.ParseElicitRequest(raw, false)
		if parseErr != nil || request.Mode != core.ElicitModeURL {
			return nil, protocolError("tools/call", "invalid MCP URL elicitation request")
		}
		requests[fmt.Sprintf("url_%d", index)] = request
	}
	return &inputRequiredCheckpoint{
		Requests: requests,
		Checkpoint: elicitationCheckpoint{
			Round:     round,
			LegacyURL: true,
		},
	}, nil
}

func validateCallParams(params core.CallToolParams) *Error {
	if err := core.ValidateCallToolParams(params); err != nil {
		return invalidArgumentError("tools/call", "invalid MCP tool call parameters")
	}
	return nil
}

func fingerprintCall(params core.CallToolParams) string {
	var arguments any
	if len(bytes.TrimSpace(params.Arguments)) > 0 && !core.IsNullRaw(params.Arguments) {
		decoder := json.NewDecoder(bytes.NewReader(params.Arguments))
		decoder.UseNumber()
		if err := decoder.Decode(&arguments); err != nil {
			arguments = string(params.Arguments)
		}
	}
	canonical, err := json.Marshal(struct {
		Name      string `json:"name"`
		Arguments any    `json:"arguments"`
	}{
		Name:      params.Name,
		Arguments: arguments,
	})
	if err != nil {
		canonical = []byte(params.Name + "\x00" + string(params.Arguments))
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}
