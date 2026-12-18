package agenttoolresults

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	transportPrefix  = "mcp-invocation:"
	transportVersion = "v2:"
)

var (
	// ErrUnavailable is returned when the AgentRuntime Redis client is unavailable.
	ErrUnavailable = errors.New("redis is unavailable for MCP tool completion")
	// ErrInvocationMismatch is returned when result.ToolCallID != scope.ToolCallID.
	ErrInvocationMismatch = errors.New("MCP result invocation mismatch")
	// ErrIncompleteIdentity is returned when required McpInvocationIdentity fields are missing.
	ErrIncompleteIdentity = errors.New("incomplete MCP invocation identity")
)

// InvocationIdentity mirrors McpInvocationIdentity in packages/mcp-elicitation/src/transport.ts.
type InvocationIdentity struct {
	AssistantMessageID string
	OperationID        string
	ToolCallID         string
	UserID             string
	// WorkspaceID is nil outside a workspace. If non-nil, it must be non-empty.
	WorkspaceID *string
}

// ToolResultError mirrors ToolResultPayload.error.
type ToolResultError struct {
	Message string `json:"message"`
	Type    string `json:"type,omitempty"`
}

// ToolResultPayload mirrors ToolResultPayload in apps/server/src/modules/AgentRuntime/ToolResultWaiter.ts.
type ToolResultPayload struct {
	Content          *string         `json:"content"`
	Error            *ToolResultError `json:"error,omitempty"`
	ExecutionTimeMs  *int64          `json:"executionTimeMs,omitempty"`
	State            map[string]any  `json:"state,omitempty"`
	Success          bool            `json:"success"`
	ToolCallID       string          `json:"toolCallId"`
	WorkRegistration json.RawMessage `json:"workRegistration,omitempty"`
}

var publishScript = platformredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then return 0 end
redis.call('LPUSH', KEYS[2], ARGV[1])
redis.call('EXPIRE', KEYS[2], 300)
redis.call('SET', KEYS[1], '1', 'EX', 300)
return 1
`)

// InvocationKey encodes identity identically to mcpInvocationKey() in
// packages/mcp-elicitation/src/transport.ts.
func InvocationKey(identity InvocationIdentity) (string, error) {
	if identity.UserID == "" || identity.OperationID == "" || identity.AssistantMessageID == "" || identity.ToolCallID == "" {
		return "", ErrIncompleteIdentity
	}
	var ws any
	if identity.WorkspaceID != nil {
		if *identity.WorkspaceID == "" {
			return "", fmt.Errorf("%w: empty workspaceId", ErrIncompleteIdentity)
		}
		ws = *identity.WorkspaceID
	}
	tuple := []any{
		identity.UserID,
		ws,
		identity.OperationID,
		identity.AssistantMessageID,
		identity.ToolCallID,
	}
	b, err := json.Marshal(tuple)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// TransportCallID encodes identity identically to mcpTransportCallId() in
// packages/mcp-elicitation/src/transport.ts.
func TransportCallID(identity InvocationIdentity) (string, error) {
	key, err := InvocationKey(identity)
	if err != nil {
		return "", err
	}
	return transportPrefix + transportVersion + encodeURIComponent(key), nil
}

// DeliveredKey returns `tool_result:mcp-delivered:{mcpInvocationKey(scope)}`.
func DeliveredKey(scope InvocationIdentity) (string, error) {
	key, err := InvocationKey(scope)
	if err != nil {
		return "", err
	}
	return "tool_result:mcp-delivered:" + key, nil
}

// QueueKey returns `tool_result:{mcpTransportCallId(scope)}`.
func QueueKey(scope InvocationIdentity) (string, error) {
	callID, err := TransportCallID(scope)
	if err != nil {
		return "", err
	}
	return "tool_result:" + callID, nil
}

// Store implements the agentToolResults Redis domain (apps/server/src/services/redis/agentToolResults.ts).
// Uses Manager.AgentRuntimeClient (unprefixed in production, matching baseline).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentToolResults Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// PublishMCPResult atomically deduplicates first delivery and LPUSHes result with 300s TTL.
// Returns (true, nil) if delivered, (false, nil) if already delivered, or an error when
// Redis is unavailable or toolCallId mismatches.
func (s *Store) PublishMCPResult(ctx context.Context, scope InvocationIdentity, result ToolResultPayload) (bool, error) {
	client := s.mgr.AgentRuntimeClient(ctx)
	if client == nil {
		return false, ErrUnavailable
	}
	if result.ToolCallID != scope.ToolCallID {
		return false, ErrInvocationMismatch
	}

	deliveredKey, err := DeliveredKey(scope)
	if err != nil {
		return false, err
	}
	queueKey, err := QueueKey(scope)
	if err != nil {
		return false, err
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return false, err
	}

	raw, err := client.EvalScript(ctx, publishScript, []string{deliveredKey, queueKey}, string(payload))
	if err != nil {
		return false, err
	}
	if n, ok := raw.(int64); ok {
		return n == 1, nil
	}
	return false, nil
}

// encodeURIComponent matches ECMA-262 encodeURIComponent byte-for-byte.
func encodeURIComponent(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s) * 3 / 2)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isURIUnescaped(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		}
	}
	return b.String()
}

func isURIUnescaped(c byte) bool {
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	default:
		return false
	}
}
