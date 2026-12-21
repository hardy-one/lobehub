package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// EmojiPackStoreOptions configures a per-request EmojiPackStore. UserID is
// the authenticated caller; WorkspaceID selects the active workspace scope used
// to decide whether a workspace pack is accessible.
type EmojiPackStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// EmojiPackStore is the PostgreSQL store for public.user_emoji_packs plus
// read-only metadata from public.emoji_packs and public.custom_emojis. It never
// stores emoji image files.
type EmojiPackStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewEmojiPackStore creates a per-request emoji pack store.
func NewEmojiPackStore(db *sql.DB, opts EmojiPackStoreOptions) *EmojiPackStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &EmojiPackStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

const emojiPackColumns = `id, scope, user_id, workspace_id, kind, title,
	removed_at, visibility, accessed_at, created_at, updated_at`

const customEmojiColumns = `id, pack_id, user_id, file_hash, name, keywords,
	bound_emojis, animated, width, height, sort_order, removed_at,
	accessed_at, created_at, updated_at`

// EmojiPackRecord mirrors one row of public.emoji_packs.
type EmojiPackRecord struct {
	ID          string
	Scope       string
	UserID      *string
	WorkspaceID *string
	Kind        string
	Title       string
	RemovedAt   *time.Time
	Visibility  string
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CustomEmojiRecord mirrors one row of public.custom_emojis metadata.
type CustomEmojiRecord struct {
	ID          string
	PackID      string
	UserID      *string
	FileHash    string
	Name        string
	Keywords    []string
	BoundEmojis []string
	Animated    bool
	Width       *int
	Height      *int
	SortOrder   int
	RemovedAt   *time.Time
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	URL         *string
	FileType    *string
}

// UserEmojiPackRecord mirrors one public.user_emoji_packs row joined with its
// pack metadata.
type UserEmojiPackRecord struct {
	ID        string
	UserID    string
	PackID    string
	SortOrder int
	CreatedAt time.Time
	Pack      *EmojiPackRecord
}

// ListEmojiPacksParams configures EmojiPackStore.ListEmojiPacks.
type ListEmojiPacksParams struct {
	Scope          *string
	Kind           *string
	IncludeRemoved bool
	Current        int
	PageSize       int
}

// ListEmojiPacksResult is a paginated picker list.
type ListEmojiPacksResult struct {
	Items []*UserEmojiPackRecord
	Total int64
}

// EmojiPackDetail is the metadata projection returned by GetEmojiPack.
type EmojiPackDetail struct {
	Pack        *EmojiPackRecord
	Emojis      []*CustomEmojiRecord
	TotalEmojis int64
	InUserPacks bool
	SortOrder   *int
}

// AddUserEmojiPackInput is the writable payload for AddUserEmojiPack.
type AddUserEmojiPackInput struct {
	PackID    string
	SortOrder *int
}

func (s *EmojiPackStore) requireUser() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if s.userID == "" {
		return invalidInputError("emoji pack store", "user id is required")
	}
	return nil
}

func scanEmojiPack(row rowScanner) (*EmojiPackRecord, error) {
	var (
		rec                 EmojiPackRecord
		userID, workspaceID sql.NullString
		removedAt           sql.NullTime
	)
	if err := row.Scan(&rec.ID, &rec.Scope, &userID, &workspaceID, &rec.Kind, &rec.Title,
		&removedAt, &rec.Visibility, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.RemovedAt = nullableTime(removedAt)
	return &rec, nil
}

func scanCustomEmoji(row rowScanner) (*CustomEmojiRecord, error) {
	var (
		rec                   CustomEmojiRecord
		userID                sql.NullString
		keywordsRaw, boundRaw []byte
		width, height         sql.NullInt64
		removedAt             sql.NullTime
	)
	if err := row.Scan(&rec.ID, &rec.PackID, &userID, &rec.FileHash, &rec.Name,
		&keywordsRaw, &boundRaw, &rec.Animated, &width, &height, &rec.SortOrder,
		&removedAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	keywords, err := decodeJSONStringSlice(keywordsRaw)
	if err != nil {
		return nil, err
	}
	bound, err := decodeJSONStringSlice(boundRaw)
	if err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.Keywords = keywords
	rec.BoundEmojis = bound
	rec.Width = nullableIntValue(width)
	rec.Height = nullableIntValue(height)
	rec.RemovedAt = nullableTime(removedAt)
	return &rec, nil
}

func scanUserEmojiPackJoined(row rowScanner) (*UserEmojiPackRecord, error) {
	var (
		rec                         UserEmojiPackRecord
		pack                        EmojiPackRecord
		packUserID, packWorkspaceID sql.NullString
		removedAt                   sql.NullTime
	)
	if err := row.Scan(&rec.ID, &rec.UserID, &rec.PackID, &rec.SortOrder, &rec.CreatedAt,
		&pack.ID, &pack.Scope, &packUserID, &packWorkspaceID, &pack.Kind, &pack.Title,
		&removedAt, &pack.Visibility, &pack.AccessedAt, &pack.CreatedAt, &pack.UpdatedAt); err != nil {
		return nil, err
	}
	pack.UserID = nullableString(packUserID)
	pack.WorkspaceID = nullableString(packWorkspaceID)
	pack.RemovedAt = nullableTime(removedAt)
	rec.Pack = &pack
	return &rec, nil
}

func (s *EmojiPackStore) accessiblePackSQL(b *queryBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	user := b.add(s.userID)
	conds := []string{
		fmt.Sprintf("(%sscope = 'user' AND %suser_id = %s)", prefix, prefix, user),
	}
	if s.workspaceID != "" {
		ws := b.add(s.workspaceID)
		conds = append(conds, fmt.Sprintf("(%sscope = 'workspace' AND %sworkspace_id = %s)", prefix, prefix, ws))
	}
	conds = append(conds, fmt.Sprintf("%svisibility = 'public'", prefix))
	return "(" + strings.Join(conds, " OR ") + ")"
}

func (s *EmojiPackStore) findAccessiblePack(
	ctx context.Context,
	q dbTX,
	op, packID string,
) (*EmojiPackRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(packID)
	access := s.accessiblePackSQL(b, "emoji_packs")
	query := fmt.Sprintf(
		`SELECT %s FROM emoji_packs WHERE emoji_packs.id = %s AND emoji_packs.removed_at IS NULL AND %s LIMIT 1`,
		prefixedEmojiPackColumns("emoji_packs"), idExpr, access,
	)
	rec, err := scanEmojiPack(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func prefixedEmojiPackColumns(alias string) string {
	cols := []string{
		"id", "scope", "user_id", "workspace_id", "kind", "title",
		"removed_at", "visibility", "accessed_at", "created_at", "updated_at",
	}
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = alias + "." + col
	}
	return strings.Join(out, ", ")
}

func (s *EmojiPackStore) loadPackByID(ctx context.Context, q dbTX, op, packID string) (*EmojiPackRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(packID)
	query := fmt.Sprintf(
		`SELECT %s FROM emoji_packs WHERE emoji_packs.id = %s LIMIT 1`,
		prefixedEmojiPackColumns("emoji_packs"), idExpr,
	)
	rec, err := scanEmojiPack(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *EmojiPackStore) loadUserEmojiPack(
	ctx context.Context,
	q dbTX,
	op, packID string,
) (*UserEmojiPackRecord, error) {
	b := &queryBuilder{}
	userExpr := b.add(s.userID)
	packExpr := b.add(packID)
	query := fmt.Sprintf(`
		SELECT u.id::text, u.user_id, u.pack_id, u.sort_order, u.created_at,
			p.id, p.scope, p.user_id, p.workspace_id, p.kind, p.title,
			p.removed_at, p.visibility, p.accessed_at, p.created_at, p.updated_at
		FROM user_emoji_packs u
		INNER JOIN emoji_packs p ON p.id = u.pack_id
		WHERE u.user_id = %s AND u.pack_id = %s LIMIT 1`, userExpr, packExpr)
	rec, err := scanUserEmojiPackJoined(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// ListEmojiPacks lists the caller's picker packs joined with pack metadata.
func (s *EmojiPackStore) ListEmojiPacks(ctx context.Context, params ListEmojiPacksParams) (ListEmojiPacksResult, error) {
	if err := s.requireUser(); err != nil {
		return ListEmojiPacksResult{}, err
	}
	if err := contextError("list emoji packs", ctx); err != nil {
		return ListEmojiPacksResult{}, err
	}
	if params.Scope != nil && !core.IsValidEmojiPackScope(*params.Scope) {
		return ListEmojiPacksResult{}, invalidInputError("list emoji packs", "scope must be user or workspace")
	}
	if params.Kind != nil && !core.IsValidEmojiPackKind(*params.Kind) {
		return ListEmojiPacksResult{}, invalidInputError("list emoji packs", "kind must be favorites or pack")
	}
	if params.PageSize == 0 {
		params.PageSize = DefaultContactPageSize
	}
	if params.Current < 0 || params.PageSize < 0 {
		return ListEmojiPacksResult{}, invalidInputError("list emoji packs", "negative pagination values")
	}
	offset := params.Current * params.PageSize
	if offset < 0 {
		return ListEmojiPacksResult{}, invalidInputError("list emoji packs", "pagination offset overflow")
	}
	b := &queryBuilder{}
	conditions := []string{"u.user_id = " + b.add(s.userID), s.accessiblePackSQL(b, "p")}
	if params.Scope != nil {
		conditions = append(conditions, "p.scope = "+b.add(*params.Scope))
	}
	if params.Kind != nil {
		conditions = append(conditions, "p.kind = "+b.add(*params.Kind))
	}
	if !params.IncludeRemoved {
		conditions = append(conditions, "p.removed_at IS NULL")
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM user_emoji_packs u INNER JOIN emoji_packs p ON p.id = u.pack_id WHERE %s`, where,
	), b.args...).Scan(&total); err != nil {
		return ListEmojiPacksResult{}, mapDBError("count emoji packs", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, params.PageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(`
		SELECT u.id::text, u.user_id, u.pack_id, u.sort_order, u.created_at,
			p.id, p.scope, p.user_id, p.workspace_id, p.kind, p.title,
			p.removed_at, p.visibility, p.accessed_at, p.created_at, p.updated_at
		FROM user_emoji_packs u
		INNER JOIN emoji_packs p ON p.id = u.pack_id
		WHERE %s
		ORDER BY u.sort_order ASC, u.created_at ASC, u.id ASC
		LIMIT %s OFFSET %s`, where, limitExpr, offsetExpr)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ListEmojiPacksResult{}, mapDBError("list emoji packs", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*UserEmojiPackRecord, 0)
	for rows.Next() {
		rec, scanErr := scanUserEmojiPackJoined(rows)
		if scanErr != nil {
			return ListEmojiPacksResult{}, mapDBError("scan user emoji pack row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return ListEmojiPacksResult{}, mapDBError("iterate user emoji pack rows", ctx, err)
	}
	return ListEmojiPacksResult{Items: items, Total: total}, nil
}

// GetEmojiPack returns one accessible (or previously added) live pack and the
// metadata of its live custom emojis. Image bytes are never read.
func (s *EmojiPackStore) GetEmojiPack(ctx context.Context, packID string) (*EmojiPackDetail, error) {
	return s.GetEmojiPackPage(ctx, packID, 0, 0)
}

// GetEmojiPackPage returns one accessible pack with paginated live emoji
// metadata. A zero pageSize keeps the legacy behavior of returning every live
// emoji.
func (s *EmojiPackStore) GetEmojiPackPage(
	ctx context.Context,
	packID string,
	current, pageSize int,
) (*EmojiPackDetail, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("get emoji pack", ctx); err != nil {
		return nil, err
	}
	if current < 0 || pageSize < 0 {
		return nil, invalidInputError("get emoji pack", "negative pagination values")
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return nil, invalidInputError("get emoji pack", "pack id is required")
	}
	pack, err := s.findAccessiblePack(ctx, s.db, "get emoji pack", packID)
	if err != nil {
		return nil, err
	}
	if pack == nil {
		return nil, contactNotFoundError("get emoji pack", ErrEmojiPackNotFound, "emoji pack not found")
	}
	entry, err := s.loadUserEmojiPack(ctx, s.db, "get emoji pack", packID)
	if err != nil {
		return nil, err
	}
	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM custom_emojis WHERE pack_id = $1 AND removed_at IS NULL`,
		pack.ID,
	).Scan(&total); err != nil {
		return nil, mapDBError("count custom emojis", ctx, err)
	}
	args := []any{pack.ID}
	limitClause := ""
	if pageSize > 0 {
		offset := current * pageSize
		if offset < 0 {
			return nil, invalidInputError("get emoji pack", "pagination offset overflow")
		}
		limitExpr := fmt.Sprintf("$%d", len(args)+1)
		args = append(args, pageSize)
		offsetExpr := fmt.Sprintf("$%d", len(args)+1)
		args = append(args, offset)
		limitClause = fmt.Sprintf(" LIMIT %s OFFSET %s", limitExpr, offsetExpr)
	}
	query := fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.pack_id = $1 AND ce.removed_at IS NULL
		ORDER BY ce.sort_order ASC, ce.created_at ASC, ce.id ASC%s`,
		emojiCatalogColumns, limitClause)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("get emoji pack emojis", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	emojis := make([]*CustomEmojiRecord, 0)
	for rows.Next() {
		rec, scanErr := scanEmojiCatalogRow(rows)
		if scanErr != nil {
			return nil, mapDBError("scan custom emoji row", ctx, scanErr)
		}
		emojis = append(emojis, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate custom emoji rows", ctx, err)
	}
	detail := &EmojiPackDetail{
		Pack:        pack,
		Emojis:      emojis,
		TotalEmojis: total,
	}
	if entry != nil {
		detail.InUserPacks = true
		sortOrder := entry.SortOrder
		detail.SortOrder = &sortOrder
	}
	return detail, nil
}

// AddUserEmojiPack adds one accessible live pack to the caller's picker.
func (s *EmojiPackStore) AddUserEmojiPack(ctx context.Context, input AddUserEmojiPackInput) (*UserEmojiPackRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("add user emoji pack", ctx); err != nil {
		return nil, err
	}
	packID := strings.TrimSpace(input.PackID)
	if packID == "" {
		return nil, invalidInputError("add user emoji pack", "pack id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add user emoji pack transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	pack, err := s.findAccessiblePack(ctx, tx, "add user emoji pack", packID)
	if err != nil {
		return nil, err
	}
	if pack == nil {
		return nil, contactNotFoundError("add user emoji pack", ErrEmojiPackNotFound, "emoji pack not found or not accessible")
	}
	sortOrder := 0
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_emoji_packs (user_id, pack_id, sort_order, created_at)
		VALUES ($1, $2, $3, $4)`, s.userID, pack.ID, sortOrder, s.now()); err != nil {
		return nil, mapDBError("add user emoji pack", ctx, err)
	}
	rec, err := s.loadUserEmojiPack(ctx, tx, "add user emoji pack", pack.ID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, contactNotFoundError("add user emoji pack", ErrEmojiPackEntryNotFound, "user emoji pack entry missing after insert")
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add user emoji pack", ctx, err)
	}
	return rec, nil
}

// UpdateUserEmojiPack updates the sort_order of one caller picker entry.
func (s *EmojiPackStore) UpdateUserEmojiPack(ctx context.Context, packID string, sortOrder int) (*UserEmojiPackRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("update user emoji pack", ctx); err != nil {
		return nil, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return nil, invalidInputError("update user emoji pack", "pack id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update user emoji pack transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `
		UPDATE user_emoji_packs SET sort_order = $1
		WHERE user_id = $2 AND pack_id = $3`, sortOrder, s.userID, packID)
	if err != nil {
		return nil, mapDBError("update user emoji pack", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, mapDBError("update user emoji pack rows affected", ctx, err)
	}
	if affected == 0 {
		return nil, contactNotFoundError("update user emoji pack", ErrEmojiPackEntryNotFound, "user emoji pack entry not found")
	}
	rec, err := s.loadUserEmojiPack(ctx, tx, "update user emoji pack", packID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, contactNotFoundError("update user emoji pack", ErrEmojiPackEntryNotFound, "user emoji pack entry not found")
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update user emoji pack", ctx, err)
	}
	return rec, nil
}

// RemoveUserEmojiPack removes one pack from the caller's picker.
func (s *EmojiPackStore) RemoveUserEmojiPack(ctx context.Context, packID string) (int64, error) {
	if err := s.requireUser(); err != nil {
		return 0, err
	}
	if err := contextError("remove user emoji pack", ctx); err != nil {
		return 0, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return 0, invalidInputError("remove user emoji pack", "pack id is required")
	}
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM user_emoji_packs WHERE user_id = $1 AND pack_id = $2`, s.userID, packID)
	if err != nil {
		return 0, mapDBError("remove user emoji pack", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("remove user emoji pack rows affected", ctx, err)
	}
	return affected, nil
}
