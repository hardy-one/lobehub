package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// FavoriteLimit mirrors FAVORITE_LIMIT (1000): the most favorites one
	// sidebar may hold.
	FavoriteLimit = 1000
	// FavoriteTitleMaxLength mirrors FAVORITE_TITLE_MAX_LENGTH (512 code points).
	FavoriteTitleMaxLength = 512

	favoriteSelectColumns = `id, user_id, workspace_id, type, target_id, path, title, icon,
		sort_order, accessed_at, created_at, updated_at`
)

// ErrFavoriteLimitReached is returned when adding a new target would exceed
// FavoriteLimit in the caller's sidebar.
var ErrFavoriteLimitReached = errors.New("identity/store: favorite limit reached")

var favoriteTypes = map[string]struct{}{
	"agent":     {},
	"dashboard": {},
	"goal":      {},
	"group":     {},
	"library":   {},
	"page":      {},
	"project":   {},
	"route":     {},
	"task":      {},
	"topic":     {},
}

// IsFavoriteType reports whether value is one of FAVORITE_TYPES.
func IsFavoriteType(value string) bool {
	_, ok := favoriteTypes[value]
	return ok
}

// FavoriteStoreOptions configures a per-request sidebar store. WorkspaceID
// nil/blank selects personal scope (workspace_id IS NULL); a value selects that
// workspace. All rows remain pinned to UserID.
type FavoriteStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// FavoriteRecord mirrors one public.user_favorites row.
type FavoriteRecord struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Type        string
	TargetID    string
	Path        string
	Title       string
	Icon        *string
	SortOrder   int32
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AddFavoriteParams inserts or refreshes one favorite target.
type AddFavoriteParams struct {
	Type     string
	TargetID string
	Path     string
	Title    string
	Icon     *string
}

// FavoriteListOptions filters and paginates one sidebar listing.
type FavoriteListOptions struct {
	Type   *string
	Limit  int
	Offset int
}

// FavoriteStore is the PostgreSQL store for public.user_favorites, aligned
// with FavoriteModel (packages/database/src/models/favorite.ts).
type FavoriteStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewFavoriteStore creates a per-request favorite store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewFavoriteStore(db *sql.DB, opts FavoriteStoreOptions) *FavoriteStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &FavoriteStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeStoreWorkspace(opts.WorkspaceID),
		now:         now,
	}
}

func (s *FavoriteStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if _, err := requireStoreDataUserID(s.userID); err != nil {
		return err
	}
	return nil
}

func (s *FavoriteStore) scope(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id IS NULL", alias, start, alias),
			[]any{s.userID}
	}
	return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id = $%d", alias, start, alias, start+1),
		[]any{s.userID, s.workspaceID}
}

func (s *FavoriteStore) utcNow() time.Time {
	return s.now().UTC()
}

func normalizeFavoriteLimit(limit int) (int, error) {
	if limit == 0 {
		return FavoriteLimit, nil
	}
	if limit < 1 || limit > FavoriteLimit {
		return 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrDataInvalidArgument, FavoriteLimit)
	}
	return limit, nil
}

func validateFavoriteType(value string) error {
	if !IsFavoriteType(value) {
		return fmt.Errorf("%w: invalid favorite type", ErrDataInvalidArgument)
	}
	return nil
}

func requireFavoriteTarget(targetID string) (string, error) {
	if strings.TrimSpace(targetID) == "" {
		return "", fmt.Errorf("%w: target id is required", ErrDataInvalidArgument)
	}
	return targetID, nil
}

func scanFavorite(scanner rowScanner) (*FavoriteRecord, error) {
	var (
		rec         FavoriteRecord
		workspaceID sql.NullString
		icon        sql.NullString
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &rec.Type, &rec.TargetID,
		&rec.Path, &rec.Title, &icon, &rec.SortOrder,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableStringValue(workspaceID)
	rec.Icon = nullableStringValue(icon)
	rec.AccessedAt = rec.AccessedAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return &rec, nil
}

// Add inserts a favorite at the top of the caller's sidebar (one below the
// current minimum sort_order), or refreshes the existing row for the same
// (type, target_id) in place while preserving its sort_order. The limit check
// and insert run under one per-sidebar advisory lock so concurrent adds cannot
// both see room for one more row.
func (s *FavoriteStore) Add(ctx context.Context, params AddFavoriteParams) (*FavoriteRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("add favorite", ctx); err != nil {
		return nil, err
	}
	if err := validateFavoriteType(params.Type); err != nil {
		return nil, err
	}
	targetID, err := requireFavoriteTarget(params.TargetID)
	if err != nil {
		return nil, err
	}
	if _, err := requireStoreDataText(params.Path, "path"); err != nil {
		return nil, err
	}
	if _, err := requireStoreDataText(params.Title, "title"); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("add favorite", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockKey := fmt.Sprintf("user-favorites:%s:%s", s.userID, s.scopeKeySuffix())
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lockKey); err != nil {
		return nil, mapStoreDataError("lock favorite sidebar", ctx, err)
	}

	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	var count, existing int64
	countQuery := fmt.Sprintf(`SELECT count(*)::bigint,
		count(*) FILTER (WHERE type = $%d AND target_id = $%d)::bigint
		FROM user_favorites WHERE %s`,
		len(scopeArgs)+1, len(scopeArgs)+2, scopeSQL)
	args := append(append([]any{}, scopeArgs...), params.Type, targetID)
	if err := tx.QueryRowContext(ctx, countQuery, args...).Scan(&count, &existing); err != nil {
		return nil, mapStoreDataError("count favorites", ctx, err)
	}
	if existing == 0 && count >= FavoriteLimit {
		return nil, ErrFavoriteLimitReached
	}

	now := s.utcNow()
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	var iconArg any
	if params.Icon != nil {
		iconArg = *params.Icon
	}

	// The sort_order subquery reads the same scope as the insert; placeholders
	// $1/$2 are shared with the leading user_id/workspace_id values.
	scopePlaceholders := "user_id = $1 AND workspace_id IS NULL"
	if s.workspaceID != "" {
		scopePlaceholders = "user_id = $1 AND workspace_id = $2"
	}
	sortExpr := fmt.Sprintf(`COALESCE((SELECT MIN(sort_order) - 1 FROM user_favorites WHERE %s), 0)`, scopePlaceholders)
	insertQuery := fmt.Sprintf(`INSERT INTO user_favorites
		(id, user_id, workspace_id, type, target_id, path, title, icon, sort_order, accessed_at, created_at, updated_at)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, %s, $8, $8, $8)
		ON CONFLICT %s DO UPDATE SET
			icon = EXCLUDED.icon,
			path = EXCLUDED.path,
			title = EXCLUDED.title,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, sortExpr, favoriteConflictTarget(s.workspaceID != ""), favoriteSelectColumns)
	insertArgs := []any{s.userID, workspaceArg, params.Type, targetID, params.Path, params.Title, iconArg, now}
	row := tx.QueryRowContext(ctx, insertQuery, insertArgs...)
	rec, err := scanFavorite(row)
	if err != nil {
		return nil, mapStoreDataError("add favorite", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit add favorite", ctx, err)
	}
	return rec, nil
}

func favoriteConflictTarget(workspaceScoped bool) string {
	if workspaceScoped {
		return `(user_id, workspace_id, type, target_id) WHERE workspace_id IS NOT NULL`
	}
	return `(user_id, type, target_id) WHERE workspace_id IS NULL`
}

func (s *FavoriteStore) scopeKeySuffix() string {
	if s.workspaceID == "" {
		return "personal"
	}
	return s.workspaceID
}

// Remove deletes one favorite row by id within the caller's sidebar. Missing
// or out-of-scope ids are an idempotent no-op returning false.
func (s *FavoriteStore) Remove(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("remove favorite", ctx); err != nil {
		return false, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return false, fmt.Errorf("%w: id must be a valid uuid", ErrDataInvalidArgument)
	}
	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	query := fmt.Sprintf(`DELETE FROM user_favorites WHERE id = $%d AND %s`,
		len(scopeArgs)+1, scopeSQL)
	args := append(append([]any{}, scopeArgs...), id)
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, mapStoreDataError("remove favorite", ctx, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("remove favorite rows", ctx, err)
	}
	return affected > 0, nil
}

// RemoveByTarget deletes the caller's favorite for one (type, target_id).
func (s *FavoriteStore) RemoveByTarget(ctx context.Context, favoriteType, targetID string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("remove favorite by target", ctx); err != nil {
		return false, err
	}
	if err := validateFavoriteType(favoriteType); err != nil {
		return false, err
	}
	if _, err := requireFavoriteTarget(targetID); err != nil {
		return false, err
	}
	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	query := fmt.Sprintf(`DELETE FROM user_favorites WHERE type = $%d AND target_id = $%d AND %s`,
		len(scopeArgs)+1, len(scopeArgs)+2, scopeSQL)
	args := append(append([]any{}, scopeArgs...), favoriteType, targetID)
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, mapStoreDataError("remove favorite by target", ctx, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("remove favorite by target rows", ctx, err)
	}
	return affected > 0, nil
}

// List returns one page of favorites ordered by sort_order ASC, created_at
// ASC, id ASC plus the total matching count.
func (s *FavoriteStore) List(ctx context.Context, opts FavoriteListOptions) ([]FavoriteRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := dataContextError("list favorites", ctx); err != nil {
		return nil, 0, err
	}
	limit, err := normalizeFavoriteLimit(opts.Limit)
	if err != nil {
		return nil, 0, err
	}
	if opts.Offset < 0 {
		return nil, 0, fmt.Errorf("%w: offset must not be negative", ErrDataInvalidArgument)
	}
	if opts.Type != nil && *opts.Type != "" {
		if err := validateFavoriteType(*opts.Type); err != nil {
			return nil, 0, err
		}
	}

	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	conditions := []string{scopeSQL}
	args := append([]any{}, scopeArgs...)
	if opts.Type != nil && *opts.Type != "" {
		args = append(args, *opts.Type)
		conditions = append(conditions, fmt.Sprintf("type = $%d", len(args)))
	}
	where := strings.Join(conditions, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*)::bigint FROM user_favorites WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, mapStoreDataError("count favorites", ctx, err)
	}

	limitPlaceholder := len(args) + 1
	offsetPlaceholder := len(args) + 2
	listArgs := append(append([]any{}, args...), limit, opts.Offset)
	query := fmt.Sprintf(`SELECT %s FROM user_favorites WHERE %s
		ORDER BY sort_order ASC, created_at ASC, id ASC
		LIMIT $%d OFFSET $%d`, favoriteSelectColumns, where, limitPlaceholder, offsetPlaceholder)
	rows, err := s.db.QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, mapStoreDataError("list favorites", ctx, err)
	}
	defer rows.Close()
	out := make([]FavoriteRecord, 0)
	for rows.Next() {
		rec, scanErr := scanFavorite(rows)
		if scanErr != nil {
			return nil, 0, mapStoreDataError("scan favorite", ctx, scanErr)
		}
		out = append(out, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapStoreDataError("iterate favorites", ctx, err)
	}
	return out, total, nil
}

// Check returns the caller's favorite row for one (type, target_id), or nil.
func (s *FavoriteStore) Check(ctx context.Context, favoriteType, targetID string) (*FavoriteRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("check favorite", ctx); err != nil {
		return nil, err
	}
	if err := validateFavoriteType(favoriteType); err != nil {
		return nil, err
	}
	if _, err := requireFavoriteTarget(targetID); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	query := fmt.Sprintf(`SELECT %s FROM user_favorites
		WHERE type = $%d AND target_id = $%d AND %s LIMIT 1`,
		favoriteSelectColumns, len(scopeArgs)+1, len(scopeArgs)+2, scopeSQL)
	args := append(append([]any{}, scopeArgs...), favoriteType, targetID)
	rec, err := scanFavorite(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreDataError("check favorite", ctx, err)
	}
	return rec, nil
}

// Count returns the caller's favorite count, optionally filtered by type.
func (s *FavoriteStore) Count(ctx context.Context, favoriteType *string) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("count favorites", ctx); err != nil {
		return 0, err
	}
	if favoriteType != nil && *favoriteType != "" {
		if err := validateFavoriteType(*favoriteType); err != nil {
			return 0, err
		}
	}
	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	conditions := []string{scopeSQL}
	args := append([]any{}, scopeArgs...)
	if favoriteType != nil && *favoriteType != "" {
		args = append(args, *favoriteType)
		conditions = append(conditions, fmt.Sprintf("type = $%d", len(args)))
	}
	var count int64
	query := `SELECT count(*)::bigint FROM user_favorites WHERE ` + strings.Join(conditions, " AND ")
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, mapStoreDataError("count favorites", ctx, err)
	}
	return count, nil
}

// FavoriteUpdateParams describes a partial update to one favorite row. Path
// and Title are plain (NOT NULL) optional fields; Icon is tri-state because
// user_favorites.icon is nullable.
type FavoriteUpdateParams struct {
	ID    string
	Icon  Optional[*string]
	Path  Optional[string]
	Title Optional[string]
}

// Reorder rewrites sort_order for the caller's sidebar to the given order.
// Ids outside this sidebar are ignored; favorites missing from ids keep their
// relative order ahead of the listed ones, matching FavoriteModel.reorder.
func (s *FavoriteStore) Reorder(ctx context.Context, ids []string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := dataContextError("reorder favorites", ctx); err != nil {
		return err
	}
	if len(ids) > FavoriteLimit {
		return fmt.Errorf("%w: ids must contain at most %d entries", ErrDataInvalidArgument, FavoriteLimit)
	}
	listed := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return fmt.Errorf("%w: id must be a valid uuid", ErrDataInvalidArgument)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		listed = append(listed, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapStoreDataError("begin reorder favorites", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scope("user_favorites", 1)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`SELECT id FROM user_favorites
		WHERE %s ORDER BY sort_order ASC, created_at ASC, id ASC`, scopeSQL), scopeArgs...)
	if err != nil {
		return mapStoreDataError("list favorites for reorder", ctx, err)
	}
	existing := make([]string, 0)
	existingSet := make(map[string]struct{})
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return mapStoreDataError("scan favorite for reorder", ctx, scanErr)
		}
		existing = append(existing, id)
		existingSet[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return mapStoreDataError("iterate favorites for reorder", ctx, err)
	}
	rows.Close()

	order := make([]string, 0, len(existing))
	for _, id := range existing {
		if _, inListed := seen[id]; !inListed {
			order = append(order, id)
		}
	}
	for _, id := range listed {
		if _, ok := existingSet[id]; ok {
			order = append(order, id)
		}
	}

	for index, id := range order {
		args := append(append([]any{}, scopeArgs...), index, id)
		query := fmt.Sprintf(`UPDATE user_favorites SET sort_order = $%d
			WHERE %s AND id = $%d`, len(scopeArgs)+1, scopeSQL, len(scopeArgs)+2)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return mapStoreDataError("update favorite sort order", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapStoreDataError("commit reorder favorites", ctx, err)
	}
	return nil
}

// Update applies a partial update to one favorite in the caller's sidebar and
// returns the updated row. Missing or out-of-scope ids return ErrDataNotFound.
func (s *FavoriteStore) Update(ctx context.Context, params FavoriteUpdateParams) (*FavoriteRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("update favorite", ctx); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(params.ID); err != nil {
		return nil, fmt.Errorf("%w: id must be a valid uuid", ErrDataInvalidArgument)
	}
	sets := make([]string, 0, 4)
	args := make([]any, 0, 6)
	if params.Icon.Set {
		args = append(args, ptrValue(params.Icon.Value))
		sets = append(sets, fmt.Sprintf("icon = $%d", len(args)))
	}
	if params.Path.Set {
		if _, err := requireStoreDataText(params.Path.Value, "path"); err != nil {
			return nil, err
		}
		args = append(args, params.Path.Value)
		sets = append(sets, fmt.Sprintf("path = $%d", len(args)))
	}
	if params.Title.Set {
		if _, err := requireStoreDataText(params.Title.Value, "title"); err != nil {
			return nil, err
		}
		args = append(args, params.Title.Value)
		sets = append(sets, fmt.Sprintf("title = $%d", len(args)))
	}
	if len(sets) == 0 {
		return nil, fmt.Errorf("%w: value must contain at least one field", ErrDataInvalidArgument)
	}
	args = append(args, s.utcNow())
	sets = append(sets, fmt.Sprintf("updated_at = $%d", len(args)))
	scopeSQL, scopeArgs := s.scope("user_favorites", len(args)+1)
	args = append(args, scopeArgs...)
	args = append(args, params.ID)
	query := fmt.Sprintf(`UPDATE user_favorites SET %s
		WHERE %s AND id = $%d RETURNING %s`,
		strings.Join(sets, ", "), scopeSQL, len(args), favoriteSelectColumns)
	rec, err := scanFavorite(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDataNotFound
	}
	if err != nil {
		return nil, mapStoreDataError("update favorite", ctx, err)
	}
	return rec, nil
}
