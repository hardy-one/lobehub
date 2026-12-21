package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// OAuthHandoffTTL mirrors the baseline five-minute handoff expiry.
	OAuthHandoffTTL = 5 * time.Minute
	// OAuthHandoffClientMaxLength mirrors oauth_handoffs.client varchar(50).
	OAuthHandoffClientMaxLength = 50
)

// OAuthHandoffStoreOptions configures an OAuthHandoffStore.
type OAuthHandoffStoreOptions struct {
	Clock func() time.Time
}

// OAuthHandoffRecord mirrors one public.oauth_handoffs row. Payload is only
// returned by FetchAndConsume.
type OAuthHandoffRecord struct {
	ID        string
	Client    string
	Payload   map[string]any
	CreatedAt time.Time
}

// OAuthHandoffCreateResult reports whether a create inserted a row or matched
// an existing (id, client) record.
type OAuthHandoffCreateResult struct {
	Record  *OAuthHandoffRecord
	Created bool
}

// OAuthHandoffStore is the PostgreSQL store for public.oauth_handoffs. The
// table has no user/workspace scope: isolation relies on the unguessable
// (id, client) pair and the five-minute TTL.
type OAuthHandoffStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewOAuthHandoffStore creates a handoff store over db.
func NewOAuthHandoffStore(db *sql.DB, opts OAuthHandoffStoreOptions) *OAuthHandoffStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &OAuthHandoffStore{db: db, now: now}
}

func (s *OAuthHandoffStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func (s *OAuthHandoffStore) utcNow() time.Time {
	return s.now().UTC()
}

func scanOAuthHandoff(scanner rowScanner) (*OAuthHandoffRecord, error) {
	var (
		rec        OAuthHandoffRecord
		payloadRaw []byte
	)
	if err := scanner.Scan(&rec.ID, &rec.Client, &payloadRaw, &rec.CreatedAt); err != nil {
		return nil, err
	}
	rec.Payload = decodeJSONObject(payloadRaw)
	rec.CreatedAt = rec.CreatedAt.UTC()
	return &rec, nil
}

// Create inserts one handoff. Re-creating the same (id, client) pair is
// idempotent and returns the existing metadata; reusing an id with another
// client returns ErrOAuthHandoffIDTaken.
func (s *OAuthHandoffStore) Create(
	ctx context.Context,
	id, client string,
	payload map[string]any,
) (*OAuthHandoffCreateResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create oauth handoff", ctx); err != nil {
		return nil, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return nil, err
	}
	client, err = requireStoreDataText(client, "client")
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, fmt.Errorf("%w: payload is required", ErrDataInvalidArgument)
	}
	payloadArg, err := encodeJSONArg(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: encode oauth handoff payload: %v", ErrDataInvalidArgument, err)
	}
	now := s.utcNow()

	rec, err := scanOAuthHandoff(s.db.QueryRowContext(ctx, `INSERT INTO oauth_handoffs
		(id, client, payload, accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3::jsonb, $4, $4, $4)
		ON CONFLICT (id) DO NOTHING
		RETURNING id, client, payload, created_at`, id, client, payloadArg, now))
	if err == nil {
		return &OAuthHandoffCreateResult{Record: rec, Created: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapStoreDataError("create oauth handoff", ctx, err)
	}

	existing, err := scanOAuthHandoff(s.db.QueryRowContext(ctx, `SELECT id, client, payload, created_at
		FROM oauth_handoffs WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: create oauth handoff: %w", ErrOAuthHandoffIDTaken)
		}
		return nil, mapStoreDataError("read existing oauth handoff", ctx, err)
	}
	if existing.Client != client {
		return nil, fmt.Errorf("identity/store: create oauth handoff: %w", ErrOAuthHandoffIDTaken)
	}
	return &OAuthHandoffCreateResult{Record: existing, Created: false}, nil
}

// FetchAndConsume atomically deletes and returns one unexpired (id, client)
// handoff. Missing, expired and already-consumed records return (nil, nil).
func (s *OAuthHandoffStore) FetchAndConsume(
	ctx context.Context,
	id, client string,
) (*OAuthHandoffRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("consume oauth handoff", ctx); err != nil {
		return nil, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return nil, err
	}
	client, err = requireStoreDataText(client, "client")
	if err != nil {
		return nil, err
	}
	cutoff := s.utcNow().Add(-OAuthHandoffTTL)
	rec, err := scanOAuthHandoff(s.db.QueryRowContext(ctx, `DELETE FROM oauth_handoffs
		WHERE id = $1 AND client = $2 AND created_at > $3
		RETURNING id, client, payload, created_at`, id, client, cutoff))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapStoreDataError("consume oauth handoff", ctx, err)
	}
	return rec, nil
}

// Exists reports whether an unexpired (id, client) handoff exists without
// consuming it.
func (s *OAuthHandoffStore) Exists(ctx context.Context, id, client string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("check oauth handoff", ctx); err != nil {
		return false, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return false, err
	}
	client, err = requireStoreDataText(client, "client")
	if err != nil {
		return false, err
	}
	cutoff := s.utcNow().Add(-OAuthHandoffTTL)
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM oauth_handoffs
		WHERE id = $1 AND client = $2 AND created_at > $3
	)`, id, client, cutoff).Scan(&exists); err != nil {
		return false, mapStoreDataError("check oauth handoff", ctx, err)
	}
	return exists, nil
}

// CleanupExpired deletes handoffs created strictly before the five-minute TTL
// cutoff and returns the deleted row count.
func (s *OAuthHandoffStore) CleanupExpired(ctx context.Context) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("cleanup expired oauth handoffs", ctx); err != nil {
		return 0, err
	}
	cutoff := s.utcNow().Add(-OAuthHandoffTTL)
	result, err := s.db.ExecContext(ctx, `DELETE FROM oauth_handoffs WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, mapStoreDataError("cleanup expired oauth handoffs", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapStoreDataError("cleanup expired oauth handoffs", ctx, err)
	}
	return affected, nil
}
