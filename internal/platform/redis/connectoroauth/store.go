package connectoroauth

import (
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// CompletionTTL matches COMPLETION_TTL_SECONDS = 600 in apps/server/src/services/redis/connectorOAuth.ts.
const CompletionTTL = 600 * time.Second

// Outcome mirrors ConnectorOAuthCompletion.outcome.
type Outcome string

const (
	OutcomeCreated         Outcome = "created"
	OutcomeReauthorized    Outcome = "reauthorized"
	OutcomeMatchedExisting Outcome = "matchedExisting"
)

// Completion mirrors ConnectorOAuthCompletion in connectorOAuth.ts.
type Completion struct {
	ConnectorID string  `json:"connectorId"`
	LinkID      string  `json:"linkId"`
	LobeUserID  string  `json:"lobeUserId"`
	Outcome     Outcome `json:"outcome"`
	WorkspaceID string  `json:"workspaceId,omitempty"`
}

// Key builds `connector_oauth_completion:v1:{flowId}` under scope integrations.
func Key(flowID string) string {
	return "connector_oauth_completion:v1:" + flowID
}

// Store implements the connectorOAuth Redis domain (apps/server/src/services/redis/connectorOAuth.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a connectorOAuth Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// SaveCompletion stores flow completion for 600s.
// Returns (false, nil) without Redis; returns (false, err) if Redis SET fails.
func (s *Store) SaveCompletion(ctx context.Context, flowID string, completion Completion) (bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
	if client == nil {
		return false, nil
	}
	encoded, err := json.Marshal(completion)
	if err != nil {
		return false, err
	}
	if err := client.Set(ctx, Key(flowID), string(encoded), CompletionTTL); err != nil {
		return false, err
	}
	return true, nil
}

// ReadCompletion reads a recorded OAuth completion.
// Returns (nil, nil) without Redis, when missing/expired, or when JSON is malformed.
func (s *Store) ReadCompletion(ctx context.Context, flowID string) (*Completion, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
	if client == nil {
		return nil, nil
	}
	raw, ok, err := client.Get(ctx, Key(flowID))
	if err != nil {
		return nil, err
	}
	if !ok || raw == "" {
		return nil, nil
	}
	var completion Completion
	if err := json.Unmarshal([]byte(raw), &completion); err != nil {
		return nil, nil
	}
	return &completion, nil
}
