package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	mcpcore "github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation"
)

// redisMCPElicitationStore adapts the platform Redis elicitation store to the
// MCP domain interface without leaking Redis errors into the MCP boundary.
type redisMCPElicitationStore struct {
	inner *mcpelicitation.Store
}

// NewRedisMCPElicitationStore builds a Redis-backed mcp.ElicitationStore.
// Callers inject it into an ElicitationService and the ConnectorTool handler.
func NewRedisMCPElicitationStore(
	mgr *platformredis.Manager,
	opts ...mcpelicitation.Option,
) mcp.ElicitationStore {
	return &redisMCPElicitationStore{inner: mcpelicitation.New(mgr, opts...)}
}

func mapMCPElicitationStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, mcpelicitation.ErrNotFound):
		return mcp.ErrElicitationNotFound
	case errors.Is(err, mcpelicitation.ErrConflict):
		return mcp.ErrElicitationConflict
	default:
		return err
	}
}

func (s *redisMCPElicitationStore) Create(ctx context.Context, id string, payload []byte) error {
	if s == nil || s.inner == nil {
		return mcpelicitation.ErrUnavailable
	}
	return mapMCPElicitationStoreError(s.inner.Create(ctx, id, payload))
}

func (s *redisMCPElicitationStore) Get(ctx context.Context, id string) ([]byte, uint64, error) {
	if s == nil || s.inner == nil {
		return nil, 0, mcpelicitation.ErrUnavailable
	}
	payload, version, err := s.inner.Get(ctx, id)
	return payload, version, mapMCPElicitationStoreError(err)
}

func (s *redisMCPElicitationStore) Update(
	ctx context.Context,
	id string,
	expectedVersion uint64,
	payload []byte,
) (uint64, error) {
	if s == nil || s.inner == nil {
		return 0, mcpelicitation.ErrUnavailable
	}
	version, err := s.inner.Update(ctx, id, expectedVersion, payload)
	return version, mapMCPElicitationStoreError(err)
}

func (s *redisMCPElicitationStore) Delete(ctx context.Context, id string) error {
	if s == nil || s.inner == nil {
		return mcpelicitation.ErrUnavailable
	}
	return mapMCPElicitationStoreError(s.inner.Delete(ctx, id))
}

// ConnectorToolCallResolveInput is the app payload for ResolveConnectorToolCall.
type ConnectorToolCallResolveInput struct {
	ConnectorID         string
	ElicitationID       string
	ResolutionRequestID string
	Responses           map[string]mcpcore.ElicitResult
	Call                ConnectorToolCallInput
}

// ConnectorToolCallOutcome is either a completed result or the next pending
// elicitation round.
type ConnectorToolCallOutcome struct {
	Result      *ConnectorToolCallResult
	Elicitation *mcp.PendingElicitation
	Status      string
}

func connectorToolCallArguments(arguments map[string]any) (json.RawMessage, error) {
	if arguments == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return nil, badRequest("tool arguments must be a JSON object")
	}
	return encoded, nil
}

func (s *ConnectorToolService) prepareCallableConnectorTool(
	ctx context.Context,
	actor Actor,
	input ConnectorToolCallInput,
) (Actor, *store.ConnectorRecord, *store.ConnectorToolRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return Actor{}, nil, nil, err
	}
	connector, err := s.resolveRunConnector(
		ctx, normalized, input.ConnectorID, input.AgentID, input.TopicID,
	)
	if err != nil {
		return Actor{}, nil, nil, err
	}
	if !connector.IsEnabled {
		return Actor{}, nil, nil, forbidden("connector is disabled")
	}
	toolName := strings.TrimSpace(input.ToolName)
	if toolName == "" {
		return Actor{}, nil, nil, badRequest("tool name is required")
	}
	tool, err := s.toolStoreForConnector(normalized, connector).
		FindByToolName(ctx, toolName, &connector.ID)
	if errors.Is(err, store.ErrNotFound) {
		return Actor{}, nil, nil, badRequest("connector tool is not available on this connector")
	}
	if err != nil {
		return Actor{}, nil, nil, mapStoreError("get connector tool", err)
	}
	if tool.Permission == core.ConnectorToolPermissionDisabled {
		return Actor{}, nil, nil, forbidden("connector tool is disabled")
	}
	if input.Unattended && (tool.Permission == core.ConnectorToolPermissionNeedsApproval ||
		metadataFlagTrue(tool.Metadata, core.MandatoryApprovalMetadataKey)) {
		return Actor{}, nil, nil, forbidden("connector tool requires human approval")
	}
	return normalized, connector, tool, nil
}

func connectorToolElicitationBinding(actor Actor, connectorID string) string {
	sum := sha256.Sum256([]byte(
		strings.TrimSpace(actor.UserID) + "\x00" +
			strings.TrimSpace(actor.WorkspaceID) + "\x00" +
			strings.TrimSpace(connectorID),
	))
	return hex.EncodeToString(sum[:])
}

func (s *ConnectorToolService) assertElicitationBinding(
	ctx context.Context,
	actor Actor,
	connectorID, elicitationID string,
) error {
	if s == nil || s.elicitation == nil {
		return failedPrecondition("MCP elicitation service is unavailable")
	}
	if strings.TrimSpace(elicitationID) == "" {
		return badRequest("elicitation id is required")
	}
	if _, err := loadVisibleConnector(ctx, s.db, actor, connectorID); err != nil {
		return err
	}
	stored, err := s.elicitation.Binding(ctx, elicitationID)
	if err != nil {
		return mapMCPError(err)
	}
	want := connectorToolElicitationBinding(actor, connectorID)
	if stored == "" || subtle.ConstantTimeCompare([]byte(stored), []byte(want)) != 1 {
		return notFound("elicitation not found")
	}
	return nil
}

func (s *ConnectorToolService) newRemoteClient(
	ctx context.Context,
	actor Actor,
	connector *store.ConnectorRecord,
	linkID string,
) (*mcp.Client, context.CancelFunc, error) {
	opCtx, cancel := s.mcpContext(ctx)
	target, err := s.resolveConnectorMCPTarget(opCtx, actor, connector, linkID)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	client, err := newConnectorMCPClient(target)
	if err != nil {
		cancel()
		return nil, nil, mapMCPError(err)
	}
	if err := client.Initialize(opCtx); err != nil {
		_ = client.Close()
		cancel()
		return nil, nil, mapMCPError(err)
	}
	return client, func() {
		_ = client.Close()
		cancel()
	}, nil
}

// StartConnectorToolCall issues tools/call once and returns either a complete
// result or the public pending elicitation projection stored through the
// configured ElicitationService.
func (s *ConnectorToolService) StartConnectorToolCall(
	ctx context.Context,
	actor Actor,
	input ConnectorToolCallInput,
) (*ConnectorToolCallOutcome, error) {
	normalized, connector, tool, err := s.prepareCallableConnectorTool(ctx, actor, input)
	if err != nil {
		return nil, err
	}
	arguments, err := connectorToolCallArguments(input.Arguments)
	if err != nil {
		return nil, err
	}
	client, closeClient, err := s.newRemoteClient(ctx, normalized, connector, input.LinkID)
	if err != nil {
		return nil, err
	}
	defer closeClient()

	// The per-request HTTP timeout bounds network calls; the elicitation
	// deadline is intentionally longer so a waiting user can resume later.
	opCtx, cancel := s.mcpContext(ctx)
	defer cancel()
	result, pending, callErr := client.StartToolCall(opCtx, mcpcore.CallToolParams{
		Name:      tool.ToolName,
		Arguments: arguments,
	}, mcp.CallOptions{
		Elicitation: s.elicitation,
		Deadline:    s.now().Add(s.elicitationTimeout),
		Binding:     connectorToolElicitationBinding(normalized, connector.ID),
	})
	if callErr != nil {
		return nil, mapMCPError(callErr)
	}
	if pending != nil {
		return &ConnectorToolCallOutcome{Elicitation: pending, Status: string(pending.Status)}, nil
	}
	return &ConnectorToolCallOutcome{Result: mapMCPToolCallResult(result), Status: string(mcp.ElicitationStatusResolved)}, nil
}

// GetConnectorToolElicitation returns the public projection after verifying
// the caller/connector binding and expiring overdue pending items.
func (s *ConnectorToolService) GetConnectorToolElicitation(
	ctx context.Context,
	actor Actor,
	connectorID, elicitationID string,
) (*mcp.PendingElicitation, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if _, err := loadVisibleConnector(ctx, s.db, normalized, connectorID); err != nil {
		return nil, err
	}
	if err := s.assertElicitationBinding(ctx, normalized, connectorID, elicitationID); err != nil {
		return nil, err
	}
	pending, err := s.elicitation.Get(ctx, elicitationID)
	if err != nil {
		return nil, mapMCPError(err)
	}
	return pending, nil
}

// ResolveConnectorToolCall validates and stores the first-winner response,
// then resumes the original remote tools/call using the private checkpoint.
func (s *ConnectorToolService) ResolveConnectorToolCall(
	ctx context.Context,
	actor Actor,
	input ConnectorToolCallResolveInput,
) (*ConnectorToolCallOutcome, error) {
	normalized, connector, tool, err := s.prepareCallableConnectorTool(ctx, actor, input.Call)
	if err != nil {
		return nil, err
	}
	connectorID := strings.TrimSpace(input.ConnectorID)
	if connectorID == "" {
		connectorID = strings.TrimSpace(input.Call.ConnectorID)
	}
	if connectorID != "" && connectorID != connector.ID {
		return nil, badRequest("connector id does not match the tool call")
	}
	if connectorID == "" {
		connectorID = connector.ID
	}
	if err := s.assertElicitationBinding(
		ctx, normalized, connectorID, input.ElicitationID,
	); err != nil {
		return nil, err
	}
	responses := input.Responses
	if responses == nil {
		return nil, badRequest("elicitation responses are required")
	}
	outcome, resolveErr := s.elicitation.Resolve(
		ctx, input.ElicitationID, input.ResolutionRequestID, responses,
	)
	if resolveErr != nil {
		return nil, mapMCPError(resolveErr)
	}
	if outcome == nil {
		return nil, failedPrecondition("MCP elicitation could not be resolved")
	}
	switch outcome.Status {
	case mcp.ElicitationStatusDeclined, mcp.ElicitationStatusCanceled, mcp.ElicitationStatusResolved:
		// Already terminal (declined/canceled or an idempotent replay after a
		// previous resume completed): no second remote continuation is issued.
		return &ConnectorToolCallOutcome{Status: string(outcome.Status)}, nil
	case mcp.ElicitationStatusTimedOut:
		return nil, context.DeadlineExceeded
	case mcp.ElicitationStatusResolving:
	default:
		return &ConnectorToolCallOutcome{Status: string(outcome.Status)}, nil
	}

	arguments, err := connectorToolCallArguments(input.Call.Arguments)
	if err != nil {
		return nil, err
	}
	client, closeClient, err := s.newRemoteClient(ctx, normalized, connector, input.Call.LinkID)
	if err != nil {
		return nil, err
	}
	defer closeClient()
	opCtx, cancel := s.mcpContext(ctx)
	defer cancel()
	result, nextPending, resumeErr := client.ResumeToolCall(
		opCtx,
		mcpcore.CallToolParams{Name: tool.ToolName, Arguments: arguments},
		input.ElicitationID,
		mcp.CallOptions{
			Elicitation: s.elicitation,
			Deadline:    s.now().Add(s.elicitationTimeout),
			Binding:     connectorToolElicitationBinding(normalized, connectorID),
		},
	)
	if resumeErr != nil {
		return nil, mapMCPError(resumeErr)
	}
	if nextPending != nil {
		return &ConnectorToolCallOutcome{
			Elicitation: nextPending,
			Status:      string(nextPending.Status),
		}, nil
	}
	return &ConnectorToolCallOutcome{
		Result: mapMCPToolCallResult(result),
		Status: string(mcp.ElicitationStatusResolved),
	}, nil
}

// CancelConnectorToolElicitation cancels a pending elicitation without
// resuming the remote call.
func (s *ConnectorToolService) CancelConnectorToolElicitation(
	ctx context.Context,
	actor Actor,
	connectorID, elicitationID string,
) (string, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", err
	}
	if _, err := loadVisibleConnector(ctx, s.db, normalized, connectorID); err != nil {
		return "", err
	}
	if err := s.assertElicitationBinding(ctx, normalized, connectorID, elicitationID); err != nil {
		return "", err
	}
	if err := s.elicitation.Cancel(ctx, elicitationID); err != nil {
		return "", mapMCPError(err)
	}
	pending, err := s.elicitation.Get(ctx, elicitationID)
	if err != nil {
		return "", mapMCPError(err)
	}
	return string(pending.Status), nil
}
