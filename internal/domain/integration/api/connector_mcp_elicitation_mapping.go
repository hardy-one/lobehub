package api

import (
	"encoding/json"
	"fmt"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	mcpcore "github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

func toProtoConnectorToolElicitation(
	pending *mcp.PendingElicitation,
) (*integrationv1.ConnectorToolElicitation, error) {
	if pending == nil {
		return nil, fmt.Errorf("nil pending elicitation")
	}
	requests := map[string]any{}
	if len(pending.Requests) > 0 {
		raw, err := json.Marshal(pending.Requests)
		if err != nil {
			return nil, fmt.Errorf("encode elicitation requests: %w", err)
		}
		if err := json.Unmarshal(raw, &requests); err != nil {
			return nil, fmt.Errorf("decode elicitation requests: %w", err)
		}
	}
	encodedRequests, err := toProtoStruct(requests)
	if err != nil {
		return nil, err
	}
	deadline, err := toProtoTimestamp(pending.Deadline)
	if err != nil {
		return nil, err
	}
	return &integrationv1.ConnectorToolElicitation{
		Id:               pending.ID,
		Kind:             string(pending.Kind),
		Round:            int32(pending.Round),
		Status:           string(pending.Status),
		ContinuationOnly: pending.ContinuationOnly,
		Deadline:         deadline,
		Requests:         encodedRequests,
	}, nil
}

func connectorToolCallOutcomeToStartProto(
	outcome *app.ConnectorToolCallOutcome,
) (*integrationv1.StartConnectorToolCallResponse, error) {
	if outcome == nil {
		return nil, fmt.Errorf("nil connector tool call outcome")
	}
	response := &integrationv1.StartConnectorToolCallResponse{}
	if outcome.Elicitation != nil {
		projection, err := toProtoConnectorToolElicitation(outcome.Elicitation)
		if err != nil {
			return nil, err
		}
		response.Elicitation = projection
		response.InputRequired = true
		return response, nil
	}
	if outcome.Result == nil {
		return nil, fmt.Errorf("missing connector tool call result")
	}
	result, err := toProtoConnectorToolCallResult(outcome.Result)
	if err != nil {
		return nil, err
	}
	response.Result = result
	return response, nil
}

func connectorToolCallOutcomeToResolveProto(
	outcome *app.ConnectorToolCallOutcome,
) (*integrationv1.ResolveConnectorToolCallResponse, error) {
	if outcome == nil {
		return nil, fmt.Errorf("nil connector tool call outcome")
	}
	response := &integrationv1.ResolveConnectorToolCallResponse{Status: outcome.Status}
	if outcome.Elicitation != nil {
		projection, err := toProtoConnectorToolElicitation(outcome.Elicitation)
		if err != nil {
			return nil, err
		}
		response.Elicitation = projection
		response.InputRequired = true
		return response, nil
	}
	if outcome.Result != nil {
		result, err := toProtoConnectorToolCallResult(outcome.Result)
		if err != nil {
			return nil, err
		}
		response.Result = result
	}
	return response, nil
}

func connectorToolElicitResponsesFromProto(
	values map[string]*integrationv1.ConnectorToolElicitResult,
) (map[string]mcpcore.ElicitResult, error) {
	if values == nil {
		return nil, nil
	}
	out := make(map[string]mcpcore.ElicitResult, len(values))
	for key, value := range values {
		if value == nil {
			return nil, invalidArgument("elicitation response entry is required")
		}
		response := mcpcore.ElicitResult{
			Action: mcpcore.ElicitAction(value.GetAction()),
		}
		if value.Content != nil {
			response.Content = value.Content.AsMap()
		}
		out[key] = response
	}
	return out, nil
}
