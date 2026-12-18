package agentdocumentindex

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// SnapshotTTL matches SNAPSHOT_TTL_SECONDS = 24 * 60 * 60 in
// apps/server/src/services/redis/agentDocumentIndex.ts:12.
const SnapshotTTL = 24 * time.Hour

// Scope mirrors AgentDocumentIndexScope in
// apps/server/src/services/redis/agentDocumentIndex.ts:14-18.
type Scope struct {
	AgentID  string
	ThreadID string
	TopicID  string
}

// Key builds `agent_document_index:v1:{topicId}:{threadId|main}:{agentId}` under scope lobechat
// (apps/server/src/modules/Redis/keys.ts:428-429, agentDocumentIndex.ts:20-21).
func Key(scope Scope) string {
	thread := scope.ThreadID
	if thread == "" {
		thread = "main"
	}
	return "agent_document_index:v1:" + scope.TopicID + ":" + thread + ":" + scope.AgentID
}

// Store implements the agentDocumentIndex Redis domain
// (apps/server/src/services/redis/agentDocumentIndex.ts:23-46).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentDocumentIndex Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Get returns the raw JSON snapshot for scope, or (nil, false) when Redis is unavailable,
// the key is missing, the value is JSON null/malformed, or a read fails
// (apps/server/src/services/redis/agentDocumentIndex.ts:29-37).
func (s *Store) Get(ctx context.Context, scope Scope) (json.RawMessage, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return nil, false
	}
	raw, ok, err := client.Get(ctx, Key(scope))
	if err != nil || !ok {
		return nil, false
	}
	trimmed := bytes.TrimSpace([]byte(raw))
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || !json.Valid(trimmed) {
		return nil, false
	}
	return json.RawMessage(trimmed), true
}

// GetAs unmarshals the stored snapshot into T, returning (zero, false) on miss or error
// (apps/server/src/services/redis/agentDocumentIndex.ts:29-37).
func GetAs[T any](ctx context.Context, store *Store, scope Scope) (T, bool) {
	var zero T
	raw, ok := store.Get(ctx, scope)
	if !ok {
		return zero, false
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero, false
	}
	return out, true
}

// Set stores snapshot as JSON with a 24h TTL, swallowing Redis errors
// (apps/server/src/services/redis/agentDocumentIndex.ts:39-45).
func (s *Store) Set(ctx context.Context, scope Scope, snapshot any) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return
	}
	_ = client.Set(ctx, Key(scope), string(encoded), SnapshotTTL)
}
