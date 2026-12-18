package pagecollab

import (
	"context"
	"encoding/base64"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ProjectionTTL matches PROJECTION_TTL_SECONDS = 24h in apps/server/src/services/redis/pageCollab.ts.
const ProjectionTTL = 24 * time.Hour

// ProjectionKey builds `page_projection:v1:{documentId}` under scope lobechat.
func ProjectionKey(documentID string) string {
	return "page_projection:v1:" + documentID
}

// RoomStateKey builds `page_room_state:v1:{documentId}` under scope lobechat.
func RoomStateKey(documentID string) string {
	return "page_room_state:v1:" + documentID
}

// Store implements the pageCollab Redis domain (apps/server/src/services/redis/pageCollab.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a pageCollab Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// LastProjectedBody returns the digest of the last projected body.
// Returns ("", false) when Redis is unavailable, errors, expired, or never projected.
func (s *Store) LastProjectedBody(ctx context.Context, documentID string) (string, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return "", false
	}
	val, ok, err := client.Get(ctx, ProjectionKey(documentID))
	if err != nil || !ok {
		return "", false
	}
	return val, true
}

// RememberProjectedBody stores digest for documentID with 24h TTL (best effort).
func (s *Store) RememberProjectedBody(ctx context.Context, documentID, digest string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return
	}
	_ = client.Set(ctx, ProjectionKey(documentID), digest, ProjectionTTL)
}

// LastPersistedRoomState reads the Yjs state vector stored as base64.
//
// Return semantics match TS `Promise<Uint8Array | null | undefined>`:
//   - (nil, false, false): Redis unavailable or command failed (TS `undefined`)
//   - (nil, false, true):  Redis available, no state recorded or empty (TS `null`)
//   - (bytes, true, true): Redis available, state decoded
func (s *Store) LastPersistedRoomState(ctx context.Context, documentID string) (state []byte, exists bool, available bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return nil, false, false
	}
	val, ok, err := client.Get(ctx, RoomStateKey(documentID))
	if err != nil {
		return nil, false, false
	}
	if !ok || val == "" {
		return nil, false, true
	}
	decoded, err := base64.StdEncoding.DecodeString(val)
	if err != nil {
		return nil, false, false
	}
	return decoded, true, true
}

// RememberPersistedRoomState encodes stateVector as base64 and stores it with 24h TTL (best effort).
func (s *Store) RememberPersistedRoomState(ctx context.Context, documentID string, stateVector []byte) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return
	}
	encoded := base64.StdEncoding.EncodeToString(stateVector)
	_ = client.Set(ctx, RoomStateKey(documentID), encoded, ProjectionTTL)
}
