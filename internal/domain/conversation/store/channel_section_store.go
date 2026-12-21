package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func (s *ChannelStore) channelSectionScopeSQL(b *queryBuilder, table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	userExpr := b.add(s.userID)
	if s.workspaceID == "" {
		return fmt.Sprintf("(%suser_id = %s AND %sworkspace_id IS NULL)", prefix, userExpr, prefix)
	}
	wsExpr := b.add(s.workspaceID)
	return fmt.Sprintf("(%suser_id = %s AND %sworkspace_id = %s AND %s)",
		prefix, userExpr, prefix, wsExpr, s.workspaceMembershipSQL(b))
}

func (s *ChannelStore) channelSectionByID(
	ctx context.Context,
	q dbTX,
	op, sectionID string,
) (*ChannelSectionRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(sectionID)
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	query := fmt.Sprintf(
		`SELECT %s FROM channel_sections WHERE id::text = %s AND %s LIMIT 1`,
		channelSectionColumns, idExpr, scope,
	)
	rec, err := scanChannelSection(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) sectionNameConflict(
	ctx context.Context,
	q dbTX,
	op, name, excludeID string,
) (bool, error) {
	b := &queryBuilder{}
	nameExpr := b.add(name)
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	conditions := []string{"name = " + nameExpr, scope}
	if excludeID != "" {
		conditions = append(conditions, "id::text <> "+b.add(excludeID))
	}
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM channel_sections WHERE %s LIMIT 1`, strings.Join(conditions, " AND "),
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check section name", ctx, err)
	}
	return true, nil
}

// CreateSection inserts one caller-owned sidebar section in caller scope.
// The section name is unique per (user_id, workspace_id).
func (s *ChannelStore) CreateSection(
	ctx context.Context,
	input CreateChannelSectionInput,
) (*ChannelSectionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel section", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel section"); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, invalidInputError("create channel section", "section name is required")
	}
	collapsed := false
	if input.Collapsed != nil {
		collapsed = *input.Collapsed
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel section transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	conflict, err := s.sectionNameConflict(ctx, tx, "create channel section", name, "")
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, channelConflictError("create channel section", nil, "section name already exists in scope")
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_sections (
			user_id, workspace_id, name, sort, collapsed, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $6)
		RETURNING %s`, channelSectionColumns),
		s.userID, nullableStringArg(s.workspaceIDOrNil()), name,
		nullableIntArgPtr(input.Sort), collapsed, now,
	)
	rec, err := scanChannelSection(row)
	if err != nil {
		return nil, mapDBError("create channel section", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel section", ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) workspaceIDOrNil() *string {
	if s == nil || s.workspaceID == "" {
		return nil
	}
	ws := s.workspaceID
	return &ws
}

// FindSection returns one caller-owned section or (nil, nil).
func (s *ChannelStore) FindSection(ctx context.Context, sectionID string) (*ChannelSectionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel section", ctx); err != nil {
		return nil, err
	}
	sectionID = strings.TrimSpace(sectionID)
	if sectionID == "" {
		return nil, nil
	}
	return s.channelSectionByID(ctx, s.db, "find channel section", sectionID)
}

// QuerySections lists every caller-owned section in caller scope ordered by
// sort ASC NULLS LAST then created_at ASC.
func (s *ChannelStore) QuerySections(ctx context.Context) ([]*ChannelSectionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query channel sections", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	query := fmt.Sprintf(`
		SELECT %s FROM channel_sections WHERE %s
		ORDER BY sort ASC NULLS LAST, created_at ASC, id ASC`,
		channelSectionColumns, scope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query channel sections", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelSectionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelSection(rows)
		if scanErr != nil {
			return nil, mapDBError("scan channel section row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate channel section rows", ctx, err)
	}
	return items, nil
}

// UpdateSection applies a partial update to a caller-owned section.
func (s *ChannelStore) UpdateSection(
	ctx context.Context,
	sectionID string,
	patch ChannelSectionUpdate,
) (*ChannelSectionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update channel section", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "update channel section"); err != nil {
		return nil, err
	}
	sectionID = strings.TrimSpace(sectionID)
	if sectionID == "" {
		return nil, invalidInputError("update channel section", "section id is required")
	}
	if patch.Name.Set && strings.TrimSpace(patch.Name.Value) == "" {
		return nil, invalidInputError("update channel section", "section name cannot be empty")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update channel section transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	target, err := s.channelSectionByID(ctx, tx, "update channel section", sectionID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if patch.Name.Set {
		name := strings.TrimSpace(patch.Name.Value)
		conflict, conflictErr := s.sectionNameConflict(ctx, tx, "update channel section", name, sectionID)
		if conflictErr != nil {
			return nil, conflictErr
		}
		if conflict {
			return nil, channelConflictError("update channel section", nil, "section name already exists in scope")
		}
		patch.Name.Value = name
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 4)
	if patch.Name.Set {
		sets = append(sets, "name = "+b.add(patch.Name.Value))
	}
	if patch.Sort.Set {
		sets = append(sets, "sort = "+b.add(patch.Sort.Value))
	}
	if patch.Collapsed.Set {
		sets = append(sets, "collapsed = "+b.add(patch.Collapsed.Value))
	}
	now := s.now()
	sets = append(sets, "updated_at = "+b.add(now))
	idExpr := b.add(sectionID)
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	query := fmt.Sprintf(
		`UPDATE channel_sections SET %s WHERE id::text = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, channelSectionColumns,
	)
	updated, err := scanChannelSection(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update channel section", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update channel section", ctx, err)
	}
	return updated, nil
}

// DeleteSection removes one caller-owned section; channel_members.section_id
// references are cleared by the foreign key.
func (s *ChannelStore) DeleteSection(ctx context.Context, sectionID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete channel section", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "delete channel section"); err != nil {
		return 0, err
	}
	sectionID = strings.TrimSpace(sectionID)
	if sectionID == "" {
		return 0, invalidInputError("delete channel section", "section id is required")
	}
	b := &queryBuilder{}
	idExpr := b.add(sectionID)
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM channel_sections WHERE id::text = %s AND %s`, idExpr, scope,
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete channel section", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete channel section rows affected", ctx, err)
	}
	return affected, nil
}

// ReorderSections assigns sort = index for every caller-owned section. The
// provided ids must be unique and cover the caller's entire section set.
func (s *ChannelStore) ReorderSections(ctx context.Context, ids []string) ([]*ChannelSectionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("reorder channel sections", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "reorder channel sections"); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, invalidInputError("reorder channel sections", "ids are required")
	}
	normalized := make([]string, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for i, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, invalidInputError("reorder channel sections", "section id is required")
		}
		if _, ok := seen[id]; ok {
			return nil, invalidInputError("reorder channel sections", "section ids must be unique")
		}
		seen[id] = struct{}{}
		normalized[i] = id
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin reorder channel sections transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	var count int
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM channel_sections WHERE %s`, scope,
	), b.args...).Scan(&count); err != nil {
		return nil, mapDBError("count channel sections", ctx, err)
	}
	if count != len(normalized) {
		return nil, invalidInputError("reorder channel sections", "reorder must include every section in scope")
	}
	now := s.now()
	for index, id := range normalized {
		qb := &queryBuilder{}
		sortExpr := qb.add(index)
		nowExpr := qb.add(now)
		idExpr := qb.add(id)
		updateScope := s.channelSectionScopeSQL(qb, "channel_sections")
		result, err := tx.ExecContext(ctx, fmt.Sprintf(
			`UPDATE channel_sections SET sort = %s, updated_at = %s WHERE id::text = %s AND %s`,
			sortExpr, nowExpr, idExpr, updateScope,
		), qb.args...)
		if err != nil {
			return nil, mapDBError("reorder channel sections", ctx, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, mapDBError("reorder channel sections rows affected", ctx, err)
		}
		if affected != 1 {
			return nil, channelNotFoundError("reorder channel sections", ErrChannelSectionNotFound, "section is missing or outside caller scope")
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit reorder channel sections", ctx, err)
	}
	return s.QuerySections(ctx)
}

// QuerySectionsPage lists caller-owned sections in caller scope ordered by
// sort ASC NULLS LAST then created_at, with pagination and total.
func (s *ChannelStore) QuerySectionsPage(
	ctx context.Context,
	params QueryChannelSectionsParams,
) (QueryChannelSectionsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelSectionsResult{}, ErrNilDB
	}
	if err := contextError("query channel sections page", ctx); err != nil {
		return QueryChannelSectionsResult{}, err
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelSectionsResult{}, invalidInputError("query channel sections page", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelSectionsResult{}, invalidInputError("query channel sections page", "pagination offset overflow")
	}
	b := &queryBuilder{}
	scope := s.channelSectionScopeSQL(b, "channel_sections")
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM channel_sections WHERE %s`, scope,
	), b.args...).Scan(&total); err != nil {
		return QueryChannelSectionsResult{}, mapDBError("count channel sections", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(`
		SELECT %s FROM channel_sections WHERE %s
		ORDER BY sort ASC NULLS LAST, created_at ASC, id ASC
		LIMIT %s OFFSET %s`, channelSectionColumns, scope, limitExpr, offsetExpr)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelSectionsResult{}, mapDBError("query channel sections page", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelSectionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelSection(rows)
		if scanErr != nil {
			return QueryChannelSectionsResult{}, mapDBError("scan channel section row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelSectionsResult{}, mapDBError("iterate channel section rows", ctx, err)
	}
	return QueryChannelSectionsResult{Items: items, Total: total}, nil
}
