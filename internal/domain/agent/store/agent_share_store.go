package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// AgentShareStoreOptions configures a per-request AgentShareStore.
type AgentShareStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// AgentShareRecord mirrors one public.agent_shares row with normalized share
// config.
type AgentShareRecord struct {
	ID            string
	AgentID       string
	Visibility    string
	ShareConfig   map[string]any
	UserViewCount int
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// AgentShareGrantRecord mirrors one public.agent_share_grants row.
type AgentShareGrantRecord struct {
	ID        string
	ShareID   string
	UserID    string
	Source    map[string]any
	RevokedAt *time.Time
	CreatedAt time.Time
}

// AgentShareAccessRecord bundles a share with the owning agent identity used
// by access decisions.
type AgentShareAccessRecord struct {
	Share            *AgentShareRecord
	AgentUserID      string
	AgentWorkspaceID *string
	Trashed          bool
}

// AgentShareStore is the PostgreSQL store for public.agent_shares and
// public.agent_share_grants.
type AgentShareStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentShareStore creates a per-request share store.
func NewAgentShareStore(db *sql.DB, opts AgentShareStoreOptions) *AgentShareStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentShareStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

const agentShareColumns = `sh.id::text, sh.agent_id, sh.visibility, sh.share_config,
	sh.user_view_count, sh.accessed_at, sh.created_at, sh.updated_at`

const agentShareGrantColumns = `g.id::text, g.share_id::text, g.user_id, g.source,
	g.revoked_at, g.created_at`

func (s *AgentShareStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *AgentShareStore) agentScope(b *queryBuilder) string {
	return agentScopeCondition(b, s.userID, s.workspaceID, "ag")
}

func scanAgentShare(row rowScanner) (*AgentShareRecord, error) {
	var (
		rec         AgentShareRecord
		shareConfig []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.AgentID, &rec.Visibility, &shareConfig,
		&rec.UserViewCount, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	config, err := decodeJSONObject(shareConfig)
	if err != nil {
		return nil, err
	}
	rec.ShareConfig = core.NormalizeAgentShareConfig(config)
	return &rec, nil
}

func scanAgentShareGrant(row rowScanner) (*AgentShareGrantRecord, error) {
	var (
		rec       AgentShareGrantRecord
		sourceRaw []byte
		revokedAt sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.ShareID, &rec.UserID, &sourceRaw, &revokedAt, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	source, err := decodeJSONObject(sourceRaw)
	if err != nil {
		return nil, err
	}
	rec.Source = source
	rec.RevokedAt = nullableTime(revokedAt)
	return &rec, nil
}

func (s *AgentShareStore) loadShareScoped(
	ctx context.Context,
	db dbTX,
	op, where string,
	args ...any,
) (*AgentShareRecord, error) {
	query := fmt.Sprintf(`
		SELECT %s FROM agent_shares sh
		JOIN agents ag ON ag.id = sh.agent_id
		WHERE %s
		LIMIT 1`, agentShareColumns, where)
	rec, err := scanAgentShare(db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateShare creates one share row per agent idempotently and seeds a custom
// slug from the agent's own slug when valid and free.
func (s *AgentShareStore) CreateShare(
	ctx context.Context,
	agentID, visibility string,
) (*AgentShareRecord, bool, error) {
	const op = "create agent share"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, false, invalidInputError(op, "agent id is required")
	}
	if visibility == "" {
		visibility = core.AgentShareVisibilityPrivate
	}
	if err := core.ValidateAgentShareVisibility(visibility); err != nil {
		return nil, false, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)

	lb := &queryBuilder{}
	lockConditions := []string{"ag.id = " + lb.add(agentID), s.agentScope(lb)}
	var agentSlug sql.NullString
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT ag.slug FROM agents ag
		WHERE %s
		FOR UPDATE`, joinAnd(lockConditions)), lb.args...).Scan(&agentSlug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}

	now := s.now()
	config := core.DefaultAgentShareConfig()
	config["seedDefaultGrants"] = true
	configArg, encodeErr := encodeJSONObjectArg(config)
	if encodeErr != nil {
		return nil, false, invalidInputError(op, encodeErr.Error())
	}

	b := &queryBuilder{}
	insertQuery := fmt.Sprintf(`
		INSERT INTO agent_shares AS sh (
			agent_id, visibility, share_config, user_view_count,
			accessed_at, created_at, updated_at
		) VALUES (%s, %s, %s::jsonb, 0, %s, %s, %s)
		ON CONFLICT (agent_id) DO NOTHING
		RETURNING %s`,
		b.add(agentID), b.add(visibility), b.add(configArg),
		b.add(now), b.add(now), b.add(now), agentShareColumns)
	share, insertErr := scanAgentShare(tx.QueryRowContext(ctx, insertQuery, b.args...))
	created := true
	if errors.Is(insertErr, sql.ErrNoRows) {
		created = false
		eb := &queryBuilder{}
		existingConditions := []string{"sh.agent_id = " + eb.add(agentID)}
		existingConditions = append(existingConditions, s.agentScope(eb))
		existing, loadErr := s.loadShareScoped(ctx, tx, op,
			joinAnd(existingConditions), eb.args...)
		if loadErr != nil {
			return nil, false, loadErr
		}
		share = existing
	} else if insertErr != nil {
		return nil, false, mapDBError(op, ctx, insertErr)
	}

	if created && agentSlug.Valid {
		candidate := strings.ToLower(strings.TrimSpace(agentSlug.String))
		if core.ValidateAgentShareSlug(candidate) == nil {
			key := "agent_share_slug:" + candidate
			var locked int
			if err := tx.QueryRowContext(ctx,
				"SELECT 1 FROM (SELECT pg_advisory_xact_lock(hashtext($1))) locked", key,
			).Scan(&locked); err != nil {
				return nil, false, mapDBError(op, ctx, err)
			}
			taken, checkErr := shareSlugTaken(ctx, tx, op, candidate, share.AgentID)
			if checkErr != nil {
				return nil, false, checkErr
			}
			if !taken {
				ub := &queryBuilder{}
				updateQuery := fmt.Sprintf(`
					UPDATE agent_shares sh
					SET share_config = COALESCE(sh.share_config, '{}'::jsonb) || jsonb_build_object('slug', %s::text)
					WHERE sh.id = %s::uuid
					RETURNING %s`, ub.add(candidate), ub.add(share.ID), agentShareColumns)
				updated, updateErr := scanAgentShare(tx.QueryRowContext(ctx, updateQuery, ub.args...))
				if updateErr != nil {
					return nil, false, mapDBError(op, ctx, updateErr)
				}
				share = updated
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return share, created, nil
}

func shareSlugTaken(ctx context.Context, db dbTX, op, slug, exceptAgentID string) (bool, error) {
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		SELECT 1 FROM agent_shares sh
		WHERE sh.share_config ->> 'slug' = %s AND sh.agent_id <> %s
		LIMIT 1`, b.add(slug), b.add(exceptAgentID))
	return rowExists(ctx, db, op, query, b.args...)
}

func (s *AgentShareStore) lockScopedShareAgent(
	ctx context.Context,
	tx dbTX,
	op, shareID string,
) (string, error) {
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return "", err
	}
	b := &queryBuilder{}
	conditions := []string{"sh.id = " + b.add(normalized) + "::uuid", s.agentScope(b)}
	var agentID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT ag.id FROM agent_shares sh
		JOIN agents ag ON ag.id = sh.agent_id
		WHERE %s
		FOR UPDATE OF ag`, joinAnd(conditions)), b.args...).Scan(&agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", mapDBError(op, ctx, err)
	}
	return agentID, nil
}

// GetShareByAgentID returns the caller-scoped share for an agent.
func (s *AgentShareStore) GetShareByAgentID(ctx context.Context, agentID string) (*AgentShareRecord, error) {
	const op = "get agent share"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{"sh.agent_id = " + b.add(strings.TrimSpace(agentID)), s.agentScope(b)}
	return s.loadShareScoped(ctx, s.db, op, joinAnd(conditions), b.args...)
}

// GetShareByID returns one caller-scoped share by uuid.
func (s *AgentShareStore) GetShareByID(ctx context.Context, shareID string) (*AgentShareRecord, error) {
	const op = "get agent share"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{"sh.id = " + b.add(normalized) + "::uuid", s.agentScope(b)}
	return s.loadShareScoped(ctx, s.db, op, joinAnd(conditions), b.args...)
}

// SetShareVisibility updates one scoped share's visibility.
func (s *AgentShareStore) SetShareVisibility(
	ctx context.Context,
	shareID, visibility string,
) (*AgentShareRecord, error) {
	const op = "update agent share visibility"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if err := core.ValidateAgentShareVisibility(visibility); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.lockScopedShareAgent(ctx, tx, op, normalized); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		UPDATE agent_shares sh
		SET visibility = %s, updated_at = %s
		WHERE sh.id = %s::uuid
		RETURNING %s`,
		b.add(visibility), b.add(s.now()), b.add(normalized), agentShareColumns)
	rec, err := scanAgentShare(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// UpdateShareConfig merges a top-level patch into share_config. The slug key
// is stripped and only editable via SetShareSlug.
func (s *AgentShareStore) UpdateShareConfig(
	ctx context.Context,
	shareID string,
	patch map[string]any,
) (*AgentShareRecord, error) {
	const op = "update agent share config"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, err
	}
	cleanPatch := make(map[string]any, len(patch))
	for key, value := range patch {
		if key == "slug" {
			continue
		}
		cleanPatch[key] = value
	}
	patchArg, encodeErr := encodeJSONObjectArg(cleanPatch)
	if encodeErr != nil {
		return nil, invalidInputError(op, encodeErr.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.lockScopedShareAgent(ctx, tx, op, normalized); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		UPDATE agent_shares sh
		SET share_config = COALESCE(sh.share_config, '{}'::jsonb) || %s::jsonb,
			updated_at = %s
		WHERE sh.id = %s::uuid
		RETURNING %s`,
		b.add(patchArg), b.add(s.now()), b.add(normalized), agentShareColumns)
	rec, err := scanAgentShare(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// SetShareSlug sets or clears (nil) the custom share slug with cross-share
// uniqueness serialized by an advisory lock.
func (s *AgentShareStore) SetShareSlug(
	ctx context.Context,
	shareID string,
	slug *string,
) (*AgentShareRecord, error) {
	const op = "update agent share slug"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, err
	}
	if slug != nil {
		if validateErr := core.ValidateAgentShareSlug(*slug); validateErr != nil {
			return nil, invalidInputError(op, validateErr.Error())
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	agentID, err := s.lockScopedShareAgent(ctx, tx, op, normalized)
	if err != nil {
		return nil, err
	}
	now := s.now()
	b := &queryBuilder{}
	var query string
	var args []any
	if slug == nil {
		query = fmt.Sprintf(`
			UPDATE agent_shares sh
			SET share_config = COALESCE(sh.share_config, '{}'::jsonb) - 'slug',
				updated_at = %s
			WHERE sh.id = %s::uuid
			RETURNING %s`, b.add(now), b.add(normalized), agentShareColumns)
		args = b.args
	} else {
		key := "agent_share_slug:" + *slug
		var locked int
		if err := tx.QueryRowContext(ctx,
			"SELECT 1 FROM (SELECT pg_advisory_xact_lock(hashtext($1))) locked", key,
		).Scan(&locked); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		taken, checkErr := shareSlugTaken(ctx, tx, op, *slug, agentID)
		if checkErr != nil {
			return nil, checkErr
		}
		if taken {
			return nil, ErrShareSlugConflict
		}
		query = fmt.Sprintf(`
			UPDATE agent_shares sh
			SET share_config = COALESCE(sh.share_config, '{}'::jsonb) || jsonb_build_object('slug', %s::text),
				updated_at = %s
			WHERE sh.id = %s::uuid
			RETURNING %s`, b.add(*slug), b.add(now), b.add(normalized), agentShareColumns)
		args = b.args
	}
	rec, err := scanAgentShare(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteShare hard-deletes one scoped share row; grants cascade through the
// share_id foreign key.
func (s *AgentShareStore) DeleteShare(ctx context.Context, shareID string) (bool, error) {
	const op = "delete agent share"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return false, err
	}
	b := &queryBuilder{}
	conditions := []string{"sh.id = " + b.add(normalized) + "::uuid", s.agentScope(b)}
	var deletedID string
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_shares sh
		USING agents ag
		WHERE sh.agent_id = ag.id AND %s
		RETURNING sh.id::text`, joinAnd(conditions)), b.args...).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return true, nil
}

func normalizeUserIDList(op string, userIDs []string) ([]string, error) {
	if len(userIDs) == 0 {
		return nil, invalidInputError(op, "at least one user id is required")
	}
	seen := make(map[string]struct{}, len(userIDs))
	unique := make([]string, 0, len(userIDs))
	for _, raw := range userIDs {
		userID := strings.TrimSpace(raw)
		if userID == "" {
			return nil, invalidInputError(op, "user ids must not contain a blank value")
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		unique = append(unique, userID)
	}
	return unique, nil
}

// GrantDirect inserts direct grants or restores revoked ones under the agent
// row lock. It returns only the user ids this call admitted.
func (s *AgentShareStore) GrantDirect(
	ctx context.Context,
	shareID string,
	userIDs []string,
	grantedBy string,
) ([]string, error) {
	const op = "grant agent share"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, err
	}
	ids, err := normalizeUserIDList(op, userIDs)
	if err != nil {
		return nil, err
	}
	sourceArg, encodeErr := encodeJSONObjectArg(map[string]any{
		"type":      "direct",
		"grantedBy": grantedBy,
	})
	if encodeErr != nil {
		return nil, invalidInputError(op, encodeErr.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.lockScopedShareAgent(ctx, tx, op, normalized); err != nil {
		return nil, err
	}
	now := s.now()
	b := &queryBuilder{}
	values := make([]string, 0, len(ids))
	for _, userID := range ids {
		values = append(values, fmt.Sprintf("(%s::uuid, %s, %s::jsonb)",
			b.add(normalized), b.add(userID), b.add(sourceArg)))
	}
	query := fmt.Sprintf(`
		INSERT INTO agent_share_grants AS g (share_id, user_id, source)
		VALUES %s
		ON CONFLICT (share_id, user_id) DO UPDATE
		SET created_at = %s, revoked_at = NULL, source = EXCLUDED.source
		WHERE g.revoked_at IS NOT NULL
		RETURNING g.user_id`, strings.Join(values, ", "), b.add(now))
	rows, err := tx.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	admitted := make([]string, 0, len(ids))
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			rows.Close()
			return nil, mapDBError(op, ctx, err)
		}
		admitted = append(admitted, userID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapDBError(op, ctx, err)
	}
	rows.Close()
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return admitted, nil
}

// verifyScopedShare ensures shareID resolves in caller scope without locking.
func (s *AgentShareStore) verifyScopedShare(
	ctx context.Context,
	db dbTX,
	op, shareID string,
) error {
	b := &queryBuilder{}
	conditions := []string{"sh.id = " + b.add(shareID) + "::uuid", s.agentScope(b)}
	exists, err := rowExists(ctx, db, op, fmt.Sprintf(`
		SELECT 1 FROM agent_shares sh
		JOIN agents ag ON ag.id = sh.agent_id
		WHERE %s`, joinAnd(conditions)), b.args...)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

// ListGrants returns grants of one scoped share newest first with total.
func (s *AgentShareStore) ListGrants(
	ctx context.Context,
	shareID string,
	includeRevoked bool,
	limit, offset int,
) ([]*AgentShareGrantRecord, int, error) {
	const op = "list agent share grants"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, 0, err
	}
	if err := s.verifyScopedShare(ctx, s.db, op, normalized); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{"g.share_id = " + b.add(normalized) + "::uuid"}
	if !includeRevoked {
		conditions = append(conditions, "g.revoked_at IS NULL")
	}
	where := joinAnd(conditions)
	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM agent_share_grants g WHERE "+where, b.args...).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := "SELECT " + agentShareGrantColumns + " FROM agent_share_grants g WHERE " + where +
		" ORDER BY g.created_at DESC, g.id ASC"
	if limit > 0 {
		query += " LIMIT " + b.add(limit)
	}
	if offset > 0 {
		query += " OFFSET " + b.add(offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentShareGrantRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentShareGrant(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

// RevokeGrant stamps revoked_at on one live grant of a scoped share.
func (s *AgentShareStore) RevokeGrant(ctx context.Context, shareID, userID string) (bool, error) {
	const op = "revoke agent share grant"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return false, err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, invalidInputError(op, "user id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.lockScopedShareAgent(ctx, tx, op, normalized); err != nil {
		return false, err
	}
	b := &queryBuilder{}
	var grantID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_share_grants g
		SET revoked_at = %s
		WHERE g.share_id = %s::uuid AND g.user_id = %s AND g.revoked_at IS NULL
		RETURNING g.id::text`, b.add(s.now()), b.add(normalized), b.add(userID)), b.args...).Scan(&grantID)
	if errors.Is(err, sql.ErrNoRows) {
		if commitErr := tx.Commit(); commitErr != nil {
			return false, mapDBError(op, ctx, commitErr)
		}
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return true, nil
}

func scanAgentShareAccess(row rowScanner) (*AgentShareAccessRecord, error) {
	var (
		rec              AgentShareAccessRecord
		share            AgentShareRecord
		shareConfig      []byte
		agentWorkspaceID sql.NullString
		trashed          sql.NullBool
	)
	if err := row.Scan(
		&share.ID, &share.AgentID, &share.Visibility, &shareConfig,
		&share.UserViewCount, &share.AccessedAt, &share.CreatedAt, &share.UpdatedAt,
		&rec.AgentUserID, &agentWorkspaceID, &trashed,
	); err != nil {
		return nil, err
	}
	config, err := decodeJSONObject(shareConfig)
	if err != nil {
		return nil, err
	}
	share.ShareConfig = core.NormalizeAgentShareConfig(config)
	rec.Share = &share
	rec.AgentWorkspaceID = nullableString(agentWorkspaceID)
	rec.Trashed = trashed.Bool
	return &rec, nil
}

const agentShareAccessColumns = `sh.id::text, sh.agent_id, sh.visibility, sh.share_config,
	sh.user_view_count, sh.accessed_at, sh.created_at, sh.updated_at,
	ag.user_id, ag.workspace_id, COALESCE(ag.is_deleted, false)`

func (s *AgentShareStore) loadShareForAccess(
	ctx context.Context,
	query string,
	args ...any,
) (*AgentShareAccessRecord, error) {
	const op = "resolve agent share access"
	rec, err := scanAgentShareAccess(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if rec.Trashed {
		return nil, ErrNotFound
	}
	return rec, nil
}

// GetShareForAccessByID resolves any share by id regardless of caller scope
// for public access decisions; shares whose agent is trashed are hidden.
func (s *AgentShareStore) GetShareForAccessByID(
	ctx context.Context,
	shareID string,
) (*AgentShareAccessRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return nil, err
	}
	return s.loadShareForAccess(ctx, `
		SELECT `+agentShareAccessColumns+` FROM agent_shares sh
		JOIN agents ag ON ag.id = sh.agent_id
		WHERE sh.id = $1::uuid
		LIMIT 1`, normalized)
}

// GetShareForAccessBySlugOrID mirrors findBySlugOrId: UUID-shaped input
// resolves as share id, otherwise as lowercase custom slug.
func (s *AgentShareStore) GetShareForAccessBySlugOrID(
	ctx context.Context,
	slugOrID string,
) (*AgentShareAccessRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	trimmed := strings.TrimSpace(slugOrID)
	if trimmed == "" {
		return nil, ErrNotFound
	}
	if normalized, err := normalizeUUID(trimmed); err == nil {
		return s.loadShareForAccess(ctx, `
			SELECT `+agentShareAccessColumns+` FROM agent_shares sh
			JOIN agents ag ON ag.id = sh.agent_id
			WHERE sh.id = $1::uuid
			LIMIT 1`, normalized)
	}
	slug := strings.ToLower(trimmed)
	return s.loadShareForAccess(ctx, `
		SELECT `+agentShareAccessColumns+` FROM agent_shares sh
		JOIN agents ag ON ag.id = sh.agent_id
		WHERE sh.share_config ->> 'slug' = $1
		LIMIT 1`, slug)
}

// HasLiveGrant reports whether userID holds a non-revoked grant on shareID.
func (s *AgentShareStore) HasLiveGrant(ctx context.Context, shareID, userID string) (bool, error) {
	const op = "check agent share grant"
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeUUID(shareID)
	if err != nil {
		return false, err
	}
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		SELECT 1 FROM agent_share_grants g
		WHERE g.share_id = %s::uuid AND g.user_id = %s AND g.revoked_at IS NULL
		LIMIT 1`, b.add(normalized), b.add(strings.TrimSpace(userID)))
	return rowExists(ctx, s.db, op, query, b.args...)
}
