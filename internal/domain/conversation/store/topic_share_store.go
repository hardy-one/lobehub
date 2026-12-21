package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// TopicShareStore is the PostgreSQL store for public.topic_shares. It is
// immutable after construction and safe for concurrent use; construct one per
// request so UserID, WorkspaceID and IncludeShareVisitor never leak.
type TopicShareStore struct {
	db                  *sql.DB
	userID              string
	workspaceID         string
	includeShareVisitor bool
	now                 func() time.Time
}

// NewTopicShareStore creates a per-request topic-share store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTopicShareStore(db *sql.DB, opts TopicShareStoreOptions) *TopicShareStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TopicShareStore{
		db:                  db,
		userID:              opts.UserID,
		workspaceID:         normalizeWorkspaceID(opts.WorkspaceID),
		includeShareVisitor: opts.IncludeShareVisitor,
		now:                 now,
	}
}

// generateShareToken mirrors generateShareToken in
// packages/database/src/utils/idGenerator.ts:
// base64url(16 random bytes) without padding (22 characters).
func generateShareToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// shareScopeSQL mirrors buildWorkspaceWhere for topic_shares. topic_shares has
// no workspace visibility column (its visibility is share semantics
// 'private'|'link'), so only user/workspace columns are scoped.
func (s *TopicShareStore) shareScopeSQL(b *queryBuilder) string {
	return b.workspaceScopeQualified("topic_shares", s.userID, s.workspaceID, false, false, false)
}

// shareWithTopicScopeSQL is shareScopeSQL plus a creator-facing fence requiring
// the parent topic to be live and visible in caller scope. This matches the
// baseline router guards (assertCanViewTopicTargets / assertCanManageTopicShare
// findOwnTopicById) that protect topic-share management.
func (s *TopicShareStore) shareWithTopicScopeSQL(b *queryBuilder) string {
	scope := s.shareScopeSQL(b)
	topicScope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	fence := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM topics WHERE topics.id = topic_shares.topic_id AND %s)",
		topicScope,
	)
	return "(" + scope + " AND " + fence + ")"
}

func validateShareVisibility(op string, value *string) error {
	if value == nil || !core.IsValidTopicShareVisibility(*value) {
		return invalidInputError(op, "topic share visibility must be private or link")
	}
	return nil
}

// Enable creates or returns the existing share for a visible live topic in
// caller scope, mirroring TopicShareModel.create:
//
//   - visibility defaults to private when nil/blank;
//   - the share owner is the topic creator (topic_shares.user_id = topic.user_id)
//     even when a workspace admin enables sharing;
//   - an existing share for the topic is returned unchanged (ON CONFLICT DO
//     NOTHING on topic_shares_topic_id_unique);
//   - a missing, trashed, invisible or share-visitor topic returns
//     ErrTopicNotFound.
func (s *TopicShareStore) Enable(
	ctx context.Context,
	topicID string,
	visibility *string,
) (*TopicShareRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("enable topic share", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("enable topic share", "user id is required")
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return nil, invalidInputError("enable topic share", "topic id is required")
	}
	resolvedVisibility, ok := core.ResolveTopicShareVisibility(visibility)
	if !ok {
		return nil, invalidInputError("enable topic share", "topic share visibility must be private or link")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin enable topic share transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Verify the topic belongs to caller scope (live, visible, non-visitor).
	topicBuilder := &queryBuilder{}
	topicIDExpr := topicBuilder.add(topicID)
	topicScope := topicBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	var topicUserID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT topics.user_id FROM topics WHERE topics.id = %s AND %s LIMIT 1`,
		topicIDExpr, topicScope,
	), topicBuilder.args...).Scan(&topicUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, topicNotFoundStoreError("enable topic share")
	}
	if err != nil {
		return nil, mapDBError("enable topic share lookup topic", ctx, err)
	}

	shareID, err := generateShareToken()
	if err != nil {
		return nil, fmt.Errorf("conversation/store: enable topic share: generate share id: %w", err)
	}
	now := s.now()
	workspaceID := any(nil)
	if s.workspaceID != "" {
		workspaceID = s.workspaceID
	}
	insertBuilder := &queryBuilder{}
	idExpr := insertBuilder.add(shareID)
	topicExpr := insertBuilder.add(topicID)
	ownerExpr := insertBuilder.add(topicUserID)
	visibilityExpr := insertBuilder.add(resolvedVisibility)
	nowExpr := insertBuilder.add(now)
	workspaceExpr := insertBuilder.add(workspaceID)
	insertQuery := fmt.Sprintf(`
		INSERT INTO topic_shares (
			id, topic_id, user_id, visibility, page_view_count,
			accessed_at, created_at, updated_at, workspace_id
		) VALUES (%s, %s, %s, %s, 0, %s, %s, %s, %s)
		ON CONFLICT (topic_id) DO NOTHING
		RETURNING %s`,
		idExpr, topicExpr, ownerExpr, visibilityExpr, nowExpr, nowExpr, nowExpr, workspaceExpr,
		topicShareColumns,
	)
	rec, err := scanTopicShare(tx.QueryRowContext(ctx, insertQuery, insertBuilder.args...))
	if err == nil {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit enable topic share", ctx, err)
		}
		return rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("enable topic share insert", ctx, err)
	}

	// Conflict: return the existing share when it is in caller scope.
	selectBuilder := &queryBuilder{}
	existingTopicExpr := selectBuilder.add(topicID)
	existingScope := s.shareScopeSQL(selectBuilder)
	rec, err = scanTopicShare(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topic_shares WHERE topic_shares.topic_id = %s AND %s LIMIT 1`,
		topicShareColumns, existingTopicExpr, existingScope,
	), selectBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("enable topic share lookup existing", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit enable topic share", ctx, err)
	}
	return rec, nil
}

// GetByTopicID returns the share for a topic visible in caller scope, or
// (nil, nil) when no share exists or the topic is out of scope.
func (s *TopicShareStore) GetByTopicID(ctx context.Context, topicID string) (*TopicShareRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get topic share", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	scope := s.shareWithTopicScopeSQL(b)
	rec, err := scanTopicShare(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topic_shares WHERE topic_shares.topic_id = %s AND %s LIMIT 1`,
		topicShareColumns, topicExpr, scope,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get topic share", ctx, err)
	}
	return rec, nil
}

// UpdateVisibility changes the share visibility for a topic visible in caller
// scope and advances updated_at, mirroring TopicShareModel.updateVisibility.
// Returns (nil, nil) when no visible share exists.
func (s *TopicShareStore) UpdateVisibility(
	ctx context.Context,
	topicID string,
	visibility *string,
) (*TopicShareRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update topic share visibility", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, nil
	}
	if err := validateShareVisibility("update topic share visibility", visibility); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	visibilityExpr := b.add(*visibility)
	nowExpr := b.add(s.now())
	topicExpr := b.add(topicID)
	scope := s.shareWithTopicScopeSQL(b)
	rec, err := scanTopicShare(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE topic_shares SET visibility = %s, updated_at = %s
		 WHERE topic_shares.topic_id = %s AND %s RETURNING %s`,
		visibilityExpr, nowExpr, topicExpr, scope, topicShareColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update topic share visibility", ctx, err)
	}
	return rec, nil
}

// DeleteByTopicID removes the share for a topic visible in caller scope and
// returns the affected row count, mirroring TopicShareModel.deleteByTopicId.
// A missing, trashed or invisible topic returns ErrTopicNotFound; a visible
// topic with no share row returns 0.
func (s *TopicShareStore) DeleteByTopicID(ctx context.Context, topicID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete topic share", ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(topicID) == "" {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete topic share transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Verify the topic belongs to caller scope (live, visible, non-visitor),
	// matching the baseline assertCanManageTopicShare guard that runs before
	// deleteByTopicId.
	topicBuilder := &queryBuilder{}
	topicIDExpr := topicBuilder.add(topicID)
	topicScope := topicBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	var found string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT topics.id FROM topics WHERE topics.id = %s AND %s LIMIT 1`,
		topicIDExpr, topicScope,
	), topicBuilder.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, topicNotFoundStoreError("delete topic share")
	}
	if err != nil {
		return 0, mapDBError("delete topic share lookup topic", ctx, err)
	}

	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	scope := s.shareScopeSQL(b)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM topic_shares WHERE topic_shares.topic_id = %s AND %s`,
		topicExpr, scope,
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete topic share", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete topic share rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete topic share", ctx, err)
	}
	return deleted, nil
}

// FindByShareID resolves a share id against its live, non-trashed topic with
// no user scope (public-link semantics, mirroring TopicShareModel.findByShareId).
// It returns (nil, nil) when the share is missing or the topic is trashed. The
// caller applies the visibility access check (core.CanAccessTopicShare).
func (s *TopicShareStore) FindByShareID(
	ctx context.Context,
	shareID string,
) (*TopicShareAccessRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find topic share by share id", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(shareID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	shareExpr := b.add(shareID)
	rec, err := scanTopicShareAccess(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_shares.id, topic_shares.topic_id, topic_shares.user_id,
		       topic_shares.visibility, topic_shares.page_view_count,
		       topic_shares.workspace_id, topics.title, topics.agent_id,
		       topics.group_id
		FROM topic_shares
		INNER JOIN topics
		  ON topics.id = topic_shares.topic_id
		 AND topics.is_deleted IS NOT TRUE
		WHERE topic_shares.id = %s
		LIMIT 1`, shareExpr), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find topic share by share id", ctx, err)
	}
	return rec, nil
}

// IncrementPageView increments page_view_count for a share id and returns the
// updated row, mirroring TopicShareModel.incrementPageViewCount. It is
// unscoped by design; callers check share access before incrementing.
func (s *TopicShareStore) IncrementPageView(
	ctx context.Context,
	shareID string,
) (*TopicShareRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("increment topic share page view", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(shareID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	shareExpr := b.add(shareID)
	rec, err := scanTopicShare(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE topic_shares SET page_view_count = page_view_count + 1
		 WHERE topic_shares.id = %s RETURNING %s`,
		shareExpr, topicShareColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("increment topic share page view", ctx, err)
	}
	return rec, nil
}
