package agentruncontext

import (
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ContextTTL matches CONTEXT_TTL_MS = 7d in apps/server/src/services/redis/agentRunContext.ts.
const ContextTTL = 7 * 24 * time.Hour

// Section mirrors RuntimeAdditionalContextSection.
type Section struct {
	Format string `json:"format"`
	Tag    string `json:"tag"`
	Value  any    `json:"value"`
}

// Content mirrors the discriminated union in RuntimeAdditionalContextFragment.content.
type Content struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	Sections []Section `json:"sections,omitempty"`
}

// Wrapper mirrors RuntimeAdditionalContextFragment.wrapper.
type Wrapper struct {
	Attributes map[string]string `json:"attributes,omitempty"`
	Tag        string            `json:"tag"`
}

// Fragment mirrors RuntimeAdditionalContextFragment in packages/types/src/agent/runtimeAdditionalContext.ts.
type Fragment struct {
	Content      Content `json:"content"`
	Placement    string  `json:"placement"`
	Presentation string  `json:"presentation,omitempty"`
	Wrapper      Wrapper `json:"wrapper"`
}

// Key builds the relative Redis key `run_context:v1:{operationId}` under scope agentRun.
func Key(operationID string) string {
	return "run_context:v1:" + operationID
}

// Store implements the agentRunContext Redis domain (apps/server/src/services/redis/agentRunContext.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentRunContext Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Get reads the latest additionalContexts fragments for operationID.
// Returns (nil, false) when missing, invalid JSON, non-array JSON, or Redis is unavailable.
func (s *Store) Get(ctx context.Context, operationID string) ([]Fragment, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return nil, false
	}

	raw, ok, err := client.Get(ctx, Key(operationID))
	if err != nil || !ok {
		return nil, false
	}

	// Match TS `Array.isArray(parsed)` check: reject JSON null or non-arrays.
	trimmed := trimLeadingSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false
	}

	var fragments []Fragment
	if err := json.Unmarshal([]byte(raw), &fragments); err != nil {
		return nil, false
	}
	if fragments == nil {
		fragments = []Fragment{}
	}
	return fragments, true
}

// Set stores additionalContexts fragments for operationID with 7d TTL (PX).
// Returns false when Redis is unavailable or write fails.
func (s *Store) Set(ctx context.Context, operationID string, fragments []Fragment) bool {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return false
	}
	if fragments == nil {
		fragments = []Fragment{}
	}
	encoded, err := json.Marshal(fragments)
	if err != nil {
		return false
	}
	if err := client.Set(ctx, Key(operationID), string(encoded), ContextTTL); err != nil {
		return false
	}
	return true
}

func trimLeadingSpace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	return s[i:]
}
