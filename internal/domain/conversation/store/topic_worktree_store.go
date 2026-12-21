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

// OwnedWorktreeTopicRow is the minimal topic projection owned-worktree
// cleanup operates on (trashed topics included).
type OwnedWorktreeTopicRow struct {
	ID        string
	UserID    string
	Status    *string
	IsDeleted *bool
	Metadata  map[string]any
}

const ownedWorktreeRowColumns = `id, user_id, status, is_deleted, metadata`

func scanOwnedWorktreeTopicRow(row rowScanner) (*OwnedWorktreeTopicRow, error) {
	var (
		rec        OwnedWorktreeTopicRow
		status     sql.NullString
		isDeleted  sql.NullBool
		metadataJS []byte
	)
	if err := row.Scan(&rec.ID, &rec.UserID, &status, &isDeleted, &metadataJS); err != nil {
		return nil, err
	}
	rec.Status = nullableString(status)
	rec.IsDeleted = nullableBool(isDeleted)
	metadata, err := decodeJSONObject(metadataJS)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	return &rec, nil
}

func (s *TopicStore) queryOwnedWorktreeRows(
	ctx context.Context,
	op string,
	where string,
	args ...any,
) ([]OwnedWorktreeTopicRow, error) {
	query := fmt.Sprintf(`SELECT %s FROM topics WHERE %s`, ownedWorktreeRowColumns, where)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]OwnedWorktreeTopicRow, 0)
	for rows.Next() {
		rec, scanErr := scanOwnedWorktreeTopicRow(rows)
		if scanErr != nil {
			return nil, mapDBError(op+" scan", ctx, scanErr)
		}
		items = append(items, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate", ctx, err)
	}
	return items, nil
}

// FindOwnedWorktreeTopics returns topics by id including trashed rows.
func (s *TopicStore) FindOwnedWorktreeTopics(
	ctx context.Context,
	ids []string,
) ([]OwnedWorktreeTopicRow, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find owned worktree topics", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []OwnedWorktreeTopicRow{}, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.trashScopeSQL(b)
	return s.queryOwnedWorktreeRows(ctx, "find owned worktree topics", fmt.Sprintf(
		`id IN (%s) AND %s`, strings.Join(placeholders, ", "), scope,
	), b.args...)
}

func ownedWorktreeArrayContainment(entries ...map[string]any) string {
	encoded, err := encodeJSONArg(entries)
	if err != nil {
		return "false"
	}
	return encoded
}

// FindPendingOwnedWorktreeTopics returns topics with a cleanup waiting on
// deviceID — or, with deviceID nil, cleanups recorded without a device.
func (s *TopicStore) FindPendingOwnedWorktreeTopics(
	ctx context.Context,
	deviceID *string,
) ([]OwnedWorktreeTopicRow, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find pending owned worktree topics", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	scope := s.trashScopeSQL(b)
	var pendingEntry, runningEntry map[string]any
	if deviceID != nil && strings.TrimSpace(*deviceID) != "" {
		pendingEntry = map[string]any{"cleanup": map[string]any{"state": "pending"}, "deviceId": *deviceID}
		runningEntry = map[string]any{"cleanup": map[string]any{"state": "running"}, "deviceId": *deviceID}
	} else {
		pendingEntry = map[string]any{"cleanup": map[string]any{"state": "pending"}}
		runningEntry = map[string]any{"cleanup": map[string]any{"state": "running"}}
	}
	conditions := []string{scope}
	if deviceID == nil || strings.TrimSpace(*deviceID) == "" {
		conditions = append(conditions, "user_id = "+b.add(s.userID))
	}
	pendingPlaceholder := b.add(ownedWorktreeArrayContainment(pendingEntry))
	runningPlaceholder := b.add(ownedWorktreeArrayContainment(runningEntry))
	conditions = append(conditions, fmt.Sprintf(
		`(COALESCE(metadata -> 'ownedWorktrees' @> %s::jsonb, false)
			OR COALESCE(metadata -> 'ownedWorktrees' @> %s::jsonb, false))`,
		pendingPlaceholder, runningPlaceholder,
	))
	rows, err := s.queryOwnedWorktreeRows(ctx, "find pending owned worktree topics",
		strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return nil, err
	}
	if deviceID != nil && strings.TrimSpace(*deviceID) != "" {
		return rows, nil
	}
	// Without a device id only records that never registered a device are
	// local; a device-bound cleanup belongs to that device.
	filtered := make([]OwnedWorktreeTopicRow, 0, len(rows))
	for _, row := range rows {
		hasLocal := false
		for _, entry := range core.ResolveOwnedWorktrees(row.Metadata, s.nowISO()) {
			if entry.DeviceID == nil && entry.Cleanup != nil &&
				(entry.Cleanup.State == "pending" || entry.Cleanup.State == "running") {
				hasLocal = true
				break
			}
		}
		if hasLocal {
			filtered = append(filtered, row)
		}
	}
	return filtered, nil
}

// FindOwnersOfWorktree returns topics owning the worktree at path (by record
// or legacy markers), trashed ones included.
func (s *TopicStore) FindOwnersOfWorktree(
	ctx context.Context,
	path string,
) ([]OwnedWorktreeTopicRow, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find owners of worktree", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return []OwnedWorktreeTopicRow{}, nil
	}
	b := &queryBuilder{}
	scope := s.trashScopeSQL(b)
	containsPlaceholder := b.add(ownedWorktreeArrayContainment(map[string]any{"path": path}))
	sessionPathPlaceholder := b.add(path)
	gitContainment, _ := encodeJSONArg(map[string]any{"activeWorktree": path, "autoCreated": true})
	gitPlaceholder := b.add(gitContainment)
	where := fmt.Sprintf(`
		%s AND (
			COALESCE(metadata -> 'ownedWorktrees' @> %s::jsonb, false)
			OR metadata -> 'workingDirectoryConfig' ->> 'sessionPath' = %s
			OR COALESCE(metadata -> 'workingDirectoryConfig' -> 'git' @> %s::jsonb, false)
		)`, scope, containsPlaceholder, sessionPathPlaceholder, gitPlaceholder)
	rows, err := s.queryOwnedWorktreeRows(ctx, "find owners of worktree", where, b.args...)
	if err != nil {
		return nil, err
	}
	filtered := make([]OwnedWorktreeTopicRow, 0, len(rows))
	now := s.nowISO()
	for _, row := range rows {
		for _, entry := range core.ResolveOwnedWorktrees(row.Metadata, now) {
			if core.SameWorktreePath(entry.Path, path) {
				filtered = append(filtered, row)
				break
			}
		}
	}
	return filtered, nil
}

// CountLiveTopicsUsingWorktree mirrors TopicModel.countLiveTopicsUsingWorktree:
// how many other topics (recycle bin included) still run in or below path.
func (s *TopicStore) CountLiveTopicsUsingWorktree(
	ctx context.Context,
	excludeIDs []string,
	path string,
) (int, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count live topics using worktree", ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(path) == "" {
		return 0, nil
	}
	base := strings.TrimRight(path, "/\\")
	variants := []string{path}
	if base != "" && base != path {
		variants = append(variants, base)
	}
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(base)
	patterns := []string{escaped + "/%", escaped + "\\%"}

	b := &queryBuilder{}
	conditions := []string{s.trashScopeSQL(b)}
	if len(excludeIDs) > 0 {
		placeholders := make([]string, len(excludeIDs))
		for i, id := range excludeIDs {
			placeholders[i] = b.add(id)
		}
		conditions = append(conditions, "id NOT IN ("+strings.Join(placeholders, ", ")+")")
	}
	pathExprs := []string{
		`metadata -> 'workingDirectoryConfig' -> 'git' ->> 'activeWorktree'`,
		`metadata -> 'workingDirectoryConfig' ->> 'sessionPath'`,
		`metadata -> 'workingDirectoryConfig' ->> 'path'`,
		`metadata ->> 'workingDirectory'`,
	}
	pathConditions := make([]string, 0, len(pathExprs)*3)
	for _, expr := range pathExprs {
		placeholders := make([]string, len(variants))
		for i, variant := range variants {
			placeholders[i] = b.add(variant)
		}
		pathConditions = append(pathConditions,
			fmt.Sprintf("%s IN (%s)", expr, strings.Join(placeholders, ", ")))
		for _, pattern := range patterns {
			pathConditions = append(pathConditions,
				fmt.Sprintf(`%s LIKE %s ESCAPE '\'`, expr, b.add(pattern)))
		}
	}
	conditions = append(conditions, "("+strings.Join(pathConditions, " OR ")+")")
	rows, err := s.queryOwnedWorktreeRows(ctx, "count live topics using worktree",
		strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		retired := (row.IsDeleted != nil && *row.IsDeleted) ||
			(row.Status != nil && core.IsRetiredTopicStatus(*row.Status))
		if !retired || ownedWorktreeInFlight(row) {
			count++
		}
	}
	return count, nil
}

func ownedWorktreeInFlight(row OwnedWorktreeTopicRow) bool {
	if row.Status != nil && *row.Status == "running" {
		return true
	}
	if running, ok := row.Metadata["runningOperation"].(map[string]any); ok && running != nil {
		return true
	}
	if reservation, ok := row.Metadata["taskCallbackReservation"].(map[string]any); ok && reservation != nil {
		if expiresAt, ok := reservation["expiresAt"].(string); ok && expiresAt != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, expiresAt); err == nil {
				return parsed.After(time.Now())
			}
		}
	}
	return false
}

// UpdateOwnedWorktree rewrites one owned-worktree record under a row lock.
// apply receives the resolved record (including legacy backfills) and returns
// the replacement, or nil to leave the row untouched.
func (s *TopicStore) UpdateOwnedWorktree(
	ctx context.Context,
	topicID string,
	path string,
	apply func(entry core.OwnedWorktree, row OwnedWorktreeTopicRow) *core.OwnedWorktree,
) (*core.OwnedWorktree, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update owned worktree", ctx); err != nil {
		return nil, err
	}
	if apply == nil {
		return nil, invalidInputError("update owned worktree", "update callback is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update owned worktree transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockID := lockBuilder.add(topicID)
	lockScope := s.trashScopeSQL(lockBuilder)
	row, err := scanOwnedWorktreeTopicRow(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topics WHERE id = %s AND %s FOR UPDATE`,
		ownedWorktreeRowColumns, lockID, lockScope,
	), lockBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lock owned worktree topic", ctx, err)
	}
	now := s.nowISO()
	owned := core.ResolveOwnedWorktrees(row.Metadata, now)
	index := -1
	for i := range owned {
		if core.SameWorktreePath(owned[i].Path, path) {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, nil
	}
	next := apply(owned[index], *row)
	if next == nil {
		return nil, nil
	}
	owned[index] = *next
	metadata := core.WithOwnedWorktrees(row.Metadata, owned)
	metadataArg, err := encodeJSONObjectArg(metadata)
	if err != nil {
		return nil, invalidInputError("update owned worktree", err.Error())
	}
	updateBuilder := &queryBuilder{}
	metadataPlaceholder := updateBuilder.add(metadataArg)
	updateID := updateBuilder.add(topicID)
	updateScope := s.trashScopeSQL(updateBuilder)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE topics SET metadata = %s::jsonb WHERE id = %s AND %s`,
		metadataPlaceholder, updateID, updateScope,
	), updateBuilder.args...); err != nil {
		return nil, mapDBError("update owned worktree", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update owned worktree", ctx, err)
	}
	return next, nil
}

func (s *TopicStore) nowISO() string {
	if s == nil || s.now == nil {
		return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	return s.now().UTC().Format("2006-01-02T15:04:05.000Z")
}
