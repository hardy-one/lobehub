package api_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type operationAPIServer struct {
	operations    agentv1connect.OperationServiceClient
	interventions agentv1connect.InterventionServiceClient
}

func startOperationAPIServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...api.HandlerOption,
) operationAPIServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewOperationHandler(db, opts...).Mount(mux)
	api.NewInterventionHandler(db, opts...).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTestH2CClient(t)
	return operationAPIServer{
		operations:    agentv1connect.NewOperationServiceClient(httpClient, server.URL),
		interventions: agentv1connect.NewInterventionServiceClient(httpClient, server.URL),
	}
}

func apiOperationHash(seed int) string {
	return fmt.Sprintf("%064x", seed)
}

func apiInterventionItems(
	t *testing.T,
	seed int,
) []*agentv1.CreateInterventionItemRequest {
	t.Helper()
	return []*agentv1.CreateInterventionItemRequest{
		{
			ToolCallId:          "call-1",
			ToolMessageId:       strPtr("msg-tool-1"),
			AllowedActions:      []string{"approve", "reject_continue", "stop"},
			CanonicalToolKey:    strPtr("tool:search"),
			InteractionKind:     agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_TOOL_APPROVAL,
			RequestRevisionHash: apiOperationHash(seed),
			ReviewTokenHash:     apiOperationHash(seed + 1),
			ReviewContext:       mustStruct(t, map[string]any{"title": "Review tool"}),
			SanitizedRequest: mustStruct(t, map[string]any{
				"apiName":        "search",
				"parameterNames": []any{"query"},
			}),
			Surface: agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_BINARY,
		},
		{
			ToolCallId:          "call-2",
			AllowedActions:      []string{"submit_answers", "skip_interaction", "cancel_interaction"},
			InteractionKind:     agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_QUESTION,
			RequestRevisionHash: apiOperationHash(seed + 2),
			ReviewTokenHash:     apiOperationHash(seed + 3),
			ReviewContext:       mustStruct(t, map[string]any{"title": "Answer question"}),
			SanitizedRequest: mustStruct(t, map[string]any{
				"apiName": "ask",
				"questions": []any{
					map[string]any{
						"id":                "q1",
						"question":          "Proceed?",
						"options":           []any{},
						"allowCustomAnswer": false,
					},
				},
			}),
			Surface: agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_FORM,
		},
	}
}
