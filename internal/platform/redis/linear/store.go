package linear

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// OAuthStateTTL matches OAUTH_STATE_TTL_SECONDS = 600 in
// apps/server/src/services/redis/linear.ts:9.
const OAuthStateTTL = 600 * time.Second

// OAuthStateInput holds the caller-supplied fields when issuing a Linear OAuth state
// (Omit<LinearOAuthStatePayload, 'ts'> in apps/server/src/services/redis/linear.ts:26).
type OAuthStateInput struct {
	LobeUserID  string
	ReturnTo    string
	WorkspaceID *string
}

// OAuthStatePayload mirrors LinearOAuthStatePayload in
// apps/server/src/services/redis/linear.ts:10-18.
type OAuthStatePayload struct {
	LobeUserID  string  `json:"lobeUserId"`
	ReturnTo    string  `json:"returnTo,omitempty"`
	TS          int64   `json:"ts"`
	WorkspaceID *string `json:"workspaceId,omitempty"`
}

// OAuthStateKey builds `linear_oauth_state:v1:{state}` under scope integrations
// (apps/server/src/modules/Redis/keys.ts:413).
func OAuthStateKey(state string) string {
	return "linear_oauth_state:v1:" + state
}

// Store implements the linear Redis domain
// (apps/server/src/services/redis/linear.ts:20-53).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a linear Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// IssueOAuthState creates a single-use Linear OAuth state stored for 600s.
// Returns ("", false, nil) when Redis is unavailable
// (apps/server/src/services/redis/linear.ts:26-36).
func (s *Store) IssueOAuthState(ctx context.Context, input OAuthStateInput) (string, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
	if client == nil {
		return "", false, nil
	}

	state := strings.ReplaceAll(uuid.NewString(), "-", "")
	payload := OAuthStatePayload{
		LobeUserID:  input.LobeUserID,
		ReturnTo:    input.ReturnTo,
		TS:          s.mgr.Clock().Now().UnixMilli(),
		WorkspaceID: input.WorkspaceID,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", false, err
	}
	if err := client.Set(ctx, OAuthStateKey(state), string(encoded), OAuthStateTTL); err != nil {
		return "", false, err
	}
	return state, true, nil
}

// ConsumeOAuthState reads and deletes state, preserving the baseline GET-then-DEL semantics
// (apps/server/src/services/redis/linear.ts:38-52).
// Returns (nil, false, nil) when Redis is unavailable, key is missing, or JSON is malformed.
func (s *Store) ConsumeOAuthState(ctx context.Context, state string) (*OAuthStatePayload, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
	if client == nil {
		return nil, false, nil
	}

	key := OAuthStateKey(state)
	raw, ok, err := client.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if !ok || raw == "" {
		return nil, false, nil
	}
	if _, err := client.Del(ctx, key); err != nil {
		return nil, false, err
	}

	var payload OAuthStatePayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, false, nil
	}
	return &payload, true, nil
}
