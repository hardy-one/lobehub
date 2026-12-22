package eval

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// StoreFactory builds the scoped eval store for one run.
type StoreFactory func(scope RunScope) Store

// NewPGStoreFactory returns a StoreFactory backed by the real PostgreSQL eval
// store. The actor-derived user/workspace scope is never read from requests.
func NewPGStoreFactory(db *sql.DB, now func() time.Time) StoreFactory {
	if now == nil {
		now = time.Now
	}
	return func(scope RunScope) Store {
		var workspaceID *string
		if trimmed := strings.TrimSpace(scope.WorkspaceID); trimmed != "" {
			workspaceID = &trimmed
		}
		return store.NewAgentEvalStore(db, store.AgentEvalStoreOptions{
			UserID:      strings.TrimSpace(scope.UserID),
			WorkspaceID: workspaceID,
			Clock:       now,
		})
	}
}

// PGTopicProvisioner creates the topic rows referenced by agent_eval_run_topics.
// Creation is idempotent by primary key so rerunning a trajectory action keeps
// the same attempt topic.
type PGTopicProvisioner struct {
	db  *sql.DB
	now func() time.Time
}

// NewPGTopicProvisioner creates the PostgreSQL topic provisioner.
func NewPGTopicProvisioner(db *sql.DB, now func() time.Time) *PGTopicProvisioner {
	if now == nil {
		now = time.Now
	}
	return &PGTopicProvisioner{db: db, now: now}
}

// EnsureEvalTopic inserts the attempt topic when missing. The user/workspace
// fields come only from the verified run scope.
func (p *PGTopicProvisioner) EnsureEvalTopic(
	ctx context.Context,
	scope RunScope,
	topicID string,
	title string,
	metadata map[string]any,
) error {
	if p == nil || p.db == nil {
		return errors.New("eval: topic provisioner database is not configured")
	}
	if strings.TrimSpace(scope.UserID) == "" {
		return errors.New("eval: topic user is required")
	}
	if strings.TrimSpace(topicID) == "" {
		return errors.New("eval: topic id is required")
	}
	now := p.now().UTC()
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(ctx, `
		INSERT INTO topics (
			id, user_id, workspace_id, agent_id, title, visibility,
			created_at, updated_at, accessed_at, metadata
		) VALUES (
			$1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''),
			'private', $6, $6, $6, $7::jsonb
		)
		ON CONFLICT (id) DO NOTHING`,
		topicID, strings.TrimSpace(scope.UserID), strings.TrimSpace(scope.WorkspaceID),
		strings.TrimSpace(scope.AgentID), title, now, string(encoded),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil
		}
		return err
	}
	return nil
}
