package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// QueryMemories reads one layer with filters, sorting and offset pagination.
func (s *UserMemoryStore) QueryMemories(
	ctx context.Context,
	query UserMemoryQuery,
) (UserMemoryQueryResult, error) {
	if s == nil || s.db == nil {
		return UserMemoryQueryResult{}, ErrNilDB
	}

	layer := strings.ToLower(strings.TrimSpace(query.Layer))
	if layer == "" {
		layer = core.UserMemoryLayerContext
	}
	if !core.IsValidUserMemoryLayer(layer) {
		return UserMemoryQueryResult{}, &WriteError{
			Op:   "query user memories",
			Kind: WriteErrorInvalidInput,
		}
	}
	page, pageSize := core.NormalizeUserMemoryPaging(query.Page, query.PageSize)
	states, err := normalizeMemoryStates(query.States)
	if err != nil {
		return UserMemoryQueryResult{}, &WriteError{
			Op:   "query user memories",
			Kind: WriteErrorInvalidInput,
		}
	}
	order := "DESC"
	if strings.EqualFold(strings.TrimSpace(query.Order), "asc") {
		order = "ASC"
	}
	sortKey := strings.ToLower(strings.TrimSpace(query.Sort))
	if sortKey == "" {
		sortKey = "capturedat"
	}

	b := &userMemoryArgBuilder{}
	categories := nonEmptyStrings(query.Categories)
	types := nonEmptyStrings(query.Types)
	statuses := nonEmptyStrings(query.Statuses)
	tags := nonEmptyStrings(query.Tags)
	relationships := nonEmptyStrings(query.Relationships)
	searchText := strings.TrimSpace(query.Query)

	parentConditions := []string{
		s.userMemoryVisibilityForQuery(b, "m", states),
		fmt.Sprintf("m.memory_layer = %s", b.add(layer)),
	}
	if len(categories) > 0 {
		parentConditions = append(parentConditions,
			fmt.Sprintf("m.memory_category = ANY(%s::text[])", b.add(categories)))
	}

	var (
		fromSQL   string
		whereSQL  string
		orderSQL  string
		selectSQL string
		scanRow   func(*sql.Rows) (UserMemoryDetailRecord, error)
	)

	switch layer {
	case core.UserMemoryLayerContext:
		fromSQL = fmt.Sprintf(
			`FROM user_memories_contexts c
			 JOIN LATERAL (
				SELECT m.*
				FROM user_memories m
				WHERE %s
					AND (
						m.id = c.user_memory_id
						OR (
							c.user_memory_id IS NULL
							AND jsonb_typeof(c.user_memory_ids) = 'array'
							AND c.user_memory_ids ? m.id
						)
					)
				ORDER BY CASE WHEN m.id = c.user_memory_id THEN 0 ELSE 1 END, m.id
				LIMIT 1
			 ) m ON TRUE`,
			strings.Join(parentConditions, " AND "),
		)
		conditions := []string{
			s.userMemoryChildParentSQL(b, "c", true),
		}
		if len(types) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("c.type = ANY(%s::text[])", b.add(types)))
		}
		if len(statuses) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("c.current_status = ANY(%s::text[])", b.add(statuses)))
		}
		if len(tags) > 0 {
			tagsArg := b.add(tags)
			conditions = append(conditions, fmt.Sprintf(
				"(COALESCE(c.tags, '{}'::text[]) && %[1]s::text[] OR COALESCE(m.tags, '{}'::text[]) && %[1]s::text[])",
				tagsArg,
			))
		}
		if searchText != "" {
			conditions = append(conditions, userMemoryTextSearch(b, searchText,
				"m.title", "m.summary", "m.details",
				"c.title", "c.description", "c.current_status",
			))
		}
		whereSQL = strings.Join(conditions, " AND ")
		primary := "c.captured_at"
		switch sortKey {
		case "scoreurgency":
			primary = "c.score_urgency"
		case "scoreimpact":
			primary = "c.score_impact"
		case "updatedat":
			primary = "c.updated_at"
		}
		orderSQL = userMemoryOrderBy(primary, order, "c.updated_at", "c.created_at", "c.id", "m.id")
		selectSQL = fmt.Sprintf("SELECT %s, %s", userMemoryColumns("m"), userMemoryContextColumns("c"))
		scanRow = func(rows *sql.Rows) (UserMemoryDetailRecord, error) {
			var memRaw userMemoryRaw
			var ctxRaw userMemoryContextRaw
			dest := append(memRaw.dest(), ctxRaw.dest()...)
			if err := rows.Scan(dest...); err != nil {
				return UserMemoryDetailRecord{}, err
			}
			return UserMemoryDetailRecord{Memory: memRaw.record(), Context: ctxRaw.record()}, nil
		}
	case core.UserMemoryLayerActivity:
		fromSQL = fmt.Sprintf(
			`FROM user_memories_activities a
			 JOIN user_memories m
				ON m.id = a.user_memory_id
				AND %s`,
			strings.Join(parentConditions, " AND "),
		)
		conditions := []string{
			s.userMemoryChildParentSQL(b, "a", false),
		}
		if len(types) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("a.type = ANY(%s::text[])", b.add(types)))
		}
		if len(statuses) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("a.status = ANY(%s::text[])", b.add(statuses)))
		}
		if len(tags) > 0 {
			tagsArg := b.add(tags)
			conditions = append(conditions, fmt.Sprintf(
				"(COALESCE(a.tags, '{}'::text[]) && %[1]s::text[] OR COALESCE(m.tags, '{}'::text[]) && %[1]s::text[])",
				tagsArg,
			))
		}
		if searchText != "" {
			conditions = append(conditions, userMemoryTextSearch(b, searchText,
				"m.title", "m.summary", "m.details",
				"a.narrative", "a.notes", "a.feedback",
			))
		}
		whereSQL = strings.Join(conditions, " AND ")
		primary := "a.captured_at"
		switch sortKey {
		case "startsat":
			primary = "a.starts_at"
		case "updatedat":
			primary = "a.updated_at"
		}
		orderSQL = userMemoryOrderBy(primary, order, "a.updated_at", "a.created_at", "a.id", "m.id")
		selectSQL = fmt.Sprintf("SELECT %s, %s", userMemoryColumns("m"), userMemoryActivityColumns("a"))
		scanRow = func(rows *sql.Rows) (UserMemoryDetailRecord, error) {
			var memRaw userMemoryRaw
			var childRaw userMemoryActivityRaw
			dest := append(memRaw.dest(), childRaw.dest()...)
			if err := rows.Scan(dest...); err != nil {
				return UserMemoryDetailRecord{}, err
			}
			return UserMemoryDetailRecord{Memory: memRaw.record(), Activity: childRaw.record()}, nil
		}
	case core.UserMemoryLayerIdentity:
		fromSQL = fmt.Sprintf(
			`FROM user_memories_identities i
			 JOIN user_memories m
				ON m.id = i.user_memory_id
				AND %s`,
			strings.Join(parentConditions, " AND "),
		)
		conditions := []string{
			s.userMemoryChildParentSQL(b, "i", false),
		}
		if len(types) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("i.type = ANY(%s::text[])", b.add(types)))
		}
		if len(relationships) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("i.relationship = ANY(%s::text[])", b.add(relationships)))
		}
		if len(tags) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("COALESCE(i.tags, '{}'::text[]) && %s::text[]", b.add(tags)))
		}
		if searchText != "" {
			conditions = append(conditions, userMemoryTextSearch(b, searchText,
				"m.title", "m.summary", "m.details", "i.description", "i.role",
			))
		}
		whereSQL = strings.Join(conditions, " AND ")
		primary := "i.captured_at"
		switch sortKey {
		case "type":
			primary = "i.type"
		case "updatedat":
			primary = "i.updated_at"
		}
		orderSQL = userMemoryOrderBy(primary, order, "i.updated_at", "i.created_at", "i.id", "m.id")
		selectSQL = fmt.Sprintf("SELECT %s, %s", userMemoryColumns("m"), userMemoryIdentityColumns("i"))
		scanRow = func(rows *sql.Rows) (UserMemoryDetailRecord, error) {
			var memRaw userMemoryRaw
			var childRaw userMemoryIdentityRaw
			dest := append(memRaw.dest(), childRaw.dest()...)
			if err := rows.Scan(dest...); err != nil {
				return UserMemoryDetailRecord{}, err
			}
			return UserMemoryDetailRecord{Memory: memRaw.record(), Identity: childRaw.record()}, nil
		}
	case core.UserMemoryLayerPreference:
		fromSQL = fmt.Sprintf(
			`FROM user_memories_preferences p
			 JOIN user_memories m
				ON m.id = p.user_memory_id
				AND %s`,
			strings.Join(parentConditions, " AND "),
		)
		conditions := []string{
			s.userMemoryChildParentSQL(b, "p", false),
		}
		if len(types) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("p.type = ANY(%s::text[])", b.add(types)))
		}
		if len(tags) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("COALESCE(p.tags, '{}'::text[]) && %s::text[]", b.add(tags)))
		}
		if searchText != "" {
			conditions = append(conditions, userMemoryTextSearch(b, searchText,
				"m.title", "m.summary", "m.details",
				"p.conclusion_directives", "p.suggestions",
			))
		}
		whereSQL = strings.Join(conditions, " AND ")
		primary := "p.captured_at"
		switch sortKey {
		case "scorepriority":
			primary = "p.score_priority"
		case "updatedat":
			primary = "p.updated_at"
		}
		orderSQL = userMemoryOrderBy(primary, order, "p.updated_at", "p.created_at", "p.id", "m.id")
		selectSQL = fmt.Sprintf("SELECT %s, %s", userMemoryColumns("m"), userMemoryPreferenceColumns("p"))
		scanRow = func(rows *sql.Rows) (UserMemoryDetailRecord, error) {
			var memRaw userMemoryRaw
			var childRaw userMemoryPreferenceRaw
			dest := append(memRaw.dest(), childRaw.dest()...)
			if err := rows.Scan(dest...); err != nil {
				return UserMemoryDetailRecord{}, err
			}
			return UserMemoryDetailRecord{Memory: memRaw.record(), Preference: childRaw.record()}, nil
		}
	case core.UserMemoryLayerExperience:
		fromSQL = fmt.Sprintf(
			`FROM user_memories_experiences e
			 JOIN user_memories m
				ON m.id = e.user_memory_id
				AND %s`,
			strings.Join(parentConditions, " AND "),
		)
		conditions := []string{
			s.userMemoryChildParentSQL(b, "e", false),
		}
		if len(types) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("e.type = ANY(%s::text[])", b.add(types)))
		}
		if len(tags) > 0 {
			conditions = append(conditions,
				fmt.Sprintf("COALESCE(e.tags, '{}'::text[]) && %s::text[]", b.add(tags)))
		}
		if searchText != "" {
			conditions = append(conditions, userMemoryTextSearch(b, searchText,
				"m.title", "m.summary", "m.details",
				"e.situation", "e.reasoning", "e.possible_outcome", "e.action", "e.key_learning",
			))
		}
		whereSQL = strings.Join(conditions, " AND ")
		primary := "e.captured_at"
		if sortKey == "updatedat" {
			primary = "e.updated_at"
		}
		orderSQL = userMemoryOrderBy(primary, order, "e.updated_at", "e.created_at", "e.id", "m.id")
		selectSQL = fmt.Sprintf("SELECT %s, %s", userMemoryColumns("m"), userMemoryExperienceColumns("e"))
		scanRow = func(rows *sql.Rows) (UserMemoryDetailRecord, error) {
			var memRaw userMemoryRaw
			var childRaw userMemoryExperienceRaw
			dest := append(memRaw.dest(), childRaw.dest()...)
			if err := rows.Scan(dest...); err != nil {
				return UserMemoryDetailRecord{}, err
			}
			return UserMemoryDetailRecord{Memory: memRaw.record(), Experience: childRaw.record()}, nil
		}
	}

	countQuery := fmt.Sprintf(
		`SELECT COUNT(*)::bigint %s WHERE %s`,
		fromSQL,
		whereSQL,
	)
	var total int64
	if err := s.db.QueryRowContext(ctx, countQuery, b.argsSlice()...).Scan(&total); err != nil {
		return UserMemoryQueryResult{}, mapWriteError("count user memories", ctx, err)
	}

	limitArg := b.add(pageSize)
	offsetArg := b.add((page - 1) * pageSize)
	pageQuery := fmt.Sprintf(
		`%s %s WHERE %s ORDER BY %s LIMIT %s OFFSET %s`,
		selectSQL,
		fromSQL,
		whereSQL,
		orderSQL,
		limitArg,
		offsetArg,
	)
	rows, err := s.db.QueryContext(ctx, pageQuery, b.argsSlice()...)
	if err != nil {
		return UserMemoryQueryResult{}, mapWriteError("query user memories", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]UserMemoryDetailRecord, 0, pageSize)
	for rows.Next() {
		item, scanErr := scanRow(rows)
		if scanErr != nil {
			return UserMemoryQueryResult{}, mapWriteError("scan user memory", ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return UserMemoryQueryResult{}, mapWriteError("iterate user memories", ctx, err)
	}
	return UserMemoryQueryResult{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}, nil
}

// FindMemoryDetail returns one child row and its visible parent memory.
func (s *UserMemoryStore) FindMemoryDetail(
	ctx context.Context,
	layer string,
	id string,
) (*UserMemoryDetailRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	normalizedLayer, ok := core.NormalizeUserMemoryLayer(layer)
	if !ok || normalizedLayer == "" {
		return nil, &WriteError{Op: "find user memory detail", Kind: WriteErrorInvalidInput}
	}

	b := &userMemoryArgBuilder{}
	idArg := b.add(id)
	var (
		childSQL    string
		childAlias  string
		parentID    *string
		detail      UserMemoryDetailRecord
		childScan   func() (*string, error)
		childExists bool
	)

	switch normalizedLayer {
	case core.UserMemoryLayerContext:
		childAlias = "c"
		childSQL = fmt.Sprintf(
			`SELECT %s
			 FROM user_memories_contexts c
			 WHERE c.id = %s AND %s
			 LIMIT 1`,
			userMemoryContextColumns("c"),
			idArg,
			s.userMemoryChildParentSQL(b, "c", true),
		)
		childScan = func() (*string, error) {
			var raw userMemoryContextRaw
			err := s.db.QueryRowContext(ctx, childSQL, b.argsSlice()...).Scan(raw.dest()...)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, mapWriteError("find user memory context", ctx, err)
			}
			rec := raw.record()
			detail.Context = rec
			if rec.UserMemoryID != nil && *rec.UserMemoryID != "" {
				value := *rec.UserMemoryID
				parentID = &value
			} else if len(rec.UserMemoryIDs) > 0 {
				value := rec.UserMemoryIDs[0]
				parentID = &value
			}
			childExists = true
			return parentID, nil
		}
	case core.UserMemoryLayerActivity:
		childAlias = "a"
		childSQL = fmt.Sprintf(
			`SELECT %s
			 FROM user_memories_activities a
			 WHERE a.id = %s AND %s
			 LIMIT 1`,
			userMemoryActivityColumns("a"),
			idArg,
			s.userMemoryChildParentSQL(b, "a", false),
		)
		childScan = func() (*string, error) {
			var raw userMemoryActivityRaw
			err := s.db.QueryRowContext(ctx, childSQL, b.argsSlice()...).Scan(raw.dest()...)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, mapWriteError("find user memory activity", ctx, err)
			}
			rec := raw.record()
			detail.Activity = rec
			parentID = rec.UserMemoryID
			childExists = true
			return parentID, nil
		}
	case core.UserMemoryLayerIdentity:
		childAlias = "i"
		childSQL = fmt.Sprintf(
			`SELECT %s
			 FROM user_memories_identities i
			 WHERE i.id = %s AND %s
			 LIMIT 1`,
			userMemoryIdentityColumns("i"),
			idArg,
			s.userMemoryChildParentSQL(b, "i", false),
		)
		childScan = func() (*string, error) {
			var raw userMemoryIdentityRaw
			err := s.db.QueryRowContext(ctx, childSQL, b.argsSlice()...).Scan(raw.dest()...)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, mapWriteError("find user memory identity", ctx, err)
			}
			rec := raw.record()
			detail.Identity = rec
			parentID = rec.UserMemoryID
			childExists = true
			return parentID, nil
		}
	case core.UserMemoryLayerPreference:
		childAlias = "p"
		childSQL = fmt.Sprintf(
			`SELECT %s
			 FROM user_memories_preferences p
			 WHERE p.id = %s AND %s
			 LIMIT 1`,
			userMemoryPreferenceColumns("p"),
			idArg,
			s.userMemoryChildParentSQL(b, "p", false),
		)
		childScan = func() (*string, error) {
			var raw userMemoryPreferenceRaw
			err := s.db.QueryRowContext(ctx, childSQL, b.argsSlice()...).Scan(raw.dest()...)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, mapWriteError("find user memory preference", ctx, err)
			}
			rec := raw.record()
			detail.Preference = rec
			parentID = rec.UserMemoryID
			childExists = true
			return parentID, nil
		}
	case core.UserMemoryLayerExperience:
		childAlias = "e"
		childSQL = fmt.Sprintf(
			`SELECT %s
			 FROM user_memories_experiences e
			 WHERE e.id = %s AND %s
			 LIMIT 1`,
			userMemoryExperienceColumns("e"),
			idArg,
			s.userMemoryChildParentSQL(b, "e", false),
		)
		childScan = func() (*string, error) {
			var raw userMemoryExperienceRaw
			err := s.db.QueryRowContext(ctx, childSQL, b.argsSlice()...).Scan(raw.dest()...)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, mapWriteError("find user memory experience", ctx, err)
			}
			rec := raw.record()
			detail.Experience = rec
			parentID = rec.UserMemoryID
			childExists = true
			return parentID, nil
		}
	}
	_ = childAlias
	if _, err := childScan(); err != nil {
		return nil, err
	}
	if !childExists || parentID == nil || *parentID == "" {
		return nil, nil
	}

	memory, err := s.FindMemoryByID(ctx, *parentID)
	if err != nil {
		return nil, err
	}
	if memory == nil || memory.MemoryLayer == nil || *memory.MemoryLayer != normalizedLayer {
		return nil, nil
	}
	detail.Memory = memory
	detail.Source, detail.SourceType = s.findDetailSource(ctx, detail)
	return &detail, nil
}

// ListActivities returns recent visible activity rows ordered by created_at DESC.
func (s *UserMemoryStore) ListActivities(
	ctx context.Context,
	limit int,
) ([]UserMemoryActivityRecord, error) {
	return listUserMemoryChildren(ctx, s, "user_memories_activities", "a", "created_at", limit,
		func(rows *sql.Rows) (UserMemoryActivityRecord, error) {
			var raw userMemoryActivityRaw
			err := rows.Scan(raw.dest()...)
			if err != nil {
				return UserMemoryActivityRecord{}, err
			}
			return *raw.record(), nil
		},
	)
}

// ListContexts returns recent visible context rows ordered by created_at DESC.
func (s *UserMemoryStore) ListContexts(
	ctx context.Context,
	limit int,
) ([]UserMemoryContextRecord, error) {
	return listUserMemoryChildren(ctx, s, "user_memories_contexts", "c", "created_at", limit,
		func(rows *sql.Rows) (UserMemoryContextRecord, error) {
			var raw userMemoryContextRaw
			err := rows.Scan(raw.dest()...)
			if err != nil {
				return UserMemoryContextRecord{}, err
			}
			return *raw.record(), nil
		},
	)
}

// ListIdentities returns visible identity rows ordered by captured_at DESC.
func (s *UserMemoryStore) ListIdentities(
	ctx context.Context,
	limit int,
) ([]UserMemoryIdentityRecord, error) {
	return listUserMemoryChildren(ctx, s, "user_memories_identities", "i", "captured_at", limit,
		func(rows *sql.Rows) (UserMemoryIdentityRecord, error) {
			var raw userMemoryIdentityRaw
			err := rows.Scan(raw.dest()...)
			if err != nil {
				return UserMemoryIdentityRecord{}, err
			}
			return *raw.record(), nil
		},
	)
}

// ListPreferences returns recent visible preference rows ordered by created_at DESC.
func (s *UserMemoryStore) ListPreferences(
	ctx context.Context,
	limit int,
) ([]UserMemoryPreferenceRecord, error) {
	return listUserMemoryChildren(ctx, s, "user_memories_preferences", "p", "created_at", limit,
		func(rows *sql.Rows) (UserMemoryPreferenceRecord, error) {
			var raw userMemoryPreferenceRaw
			err := rows.Scan(raw.dest()...)
			if err != nil {
				return UserMemoryPreferenceRecord{}, err
			}
			return *raw.record(), nil
		},
	)
}

// ListExperiences returns recent visible legacy experience rows.
func (s *UserMemoryStore) ListExperiences(
	ctx context.Context,
	limit int,
) ([]UserMemoryExperienceRecord, error) {
	return listUserMemoryChildren(ctx, s, "user_memories_experiences", "e", "created_at", limit,
		func(rows *sql.Rows) (UserMemoryExperienceRecord, error) {
			var raw userMemoryExperienceRaw
			err := rows.Scan(raw.dest()...)
			if err != nil {
				return UserMemoryExperienceRecord{}, err
			}
			return *raw.record(), nil
		},
	)
}

func listUserMemoryChildren[T any](
	ctx context.Context,
	s *UserMemoryStore,
	table string,
	alias string,
	orderColumn string,
	limit int,
	scan func(*sql.Rows) (T, error),
) ([]T, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	b := &userMemoryArgBuilder{}
	visibility := s.userMemoryChildParentSQL(b, alias, alias == "c")
	columns := childColumnsForAlias(alias)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM %s %s
		 WHERE %s
		 ORDER BY %s.%s DESC, %s.id ASC`,
		columns, table, alias, visibility, alias, orderColumn, alias,
	)
	if limit > 0 {
		query += " LIMIT " + b.add(limit)
	}
	rows, err := s.db.QueryContext(ctx, query, b.argsSlice()...)
	if err != nil {
		return nil, mapWriteError("list user memory children", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]T, 0)
	for rows.Next() {
		item, scanErr := scan(rows)
		if scanErr != nil {
			return nil, mapWriteError("scan user memory child", ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate user memory children", ctx, err)
	}
	return items, nil
}

func childColumnsForAlias(alias string) string {
	switch alias {
	case "c":
		return userMemoryContextColumns(alias)
	case "a":
		return userMemoryActivityColumns(alias)
	case "i":
		return userMemoryIdentityColumns(alias)
	case "p":
		return userMemoryPreferenceColumns(alias)
	case "e":
		return userMemoryExperienceColumns(alias)
	default:
		return ""
	}
}

func (s *UserMemoryStore) userMemoryVisibilityForQuery(
	b *userMemoryArgBuilder,
	alias string,
	states []string,
) string {
	userArg := b.add(s.userID)
	conditions := []string{
		fmt.Sprintf("%s.user_id = %s", alias, userArg),
		fmt.Sprintf("%s.is_deleted IS NOT TRUE", alias),
	}
	if len(states) == 0 {
		conditions = append(conditions,
			fmt.Sprintf("(%s.state IS NULL OR %s.state NOT IN ('superseded', 'rejected'))", alias, alias))
	} else {
		conditions = append(conditions,
			fmt.Sprintf("%s.state = ANY(%s::text[])", alias, b.add(states)))
	}
	return strings.Join(conditions, " AND ")
}

func normalizeMemoryStates(states []string) ([]string, error) {
	if len(states) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(states))
	for _, state := range states {
		normalized, ok := core.NormalizeUserMemoryState(state)
		if !ok || normalized == "" {
			return nil, fmt.Errorf("invalid user memory state %q", state)
		}
		out = append(out, normalized)
	}
	return nonEmptyStrings(out), nil
}

func nonEmptyStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func userMemoryTextSearch(
	b *userMemoryArgBuilder,
	query string,
	expressions ...string,
) string {
	queryArg := b.add(strings.ToLower(query))
	parts := make([]string, len(expressions))
	for i, expression := range expressions {
		parts[i] = fmt.Sprintf(
			"POSITION(%s IN lower(COALESCE(%s, ''))) > 0",
			queryArg,
			expression,
		)
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func userMemoryOrderBy(primary, order string, secondary ...string) string {
	parts := []string{fmt.Sprintf("%s %s NULLS LAST", primary, order)}
	for _, expression := range secondary {
		parts = append(parts, fmt.Sprintf("%s %s", expression, order))
	}
	return strings.Join(parts, ", ")
}

func (s *UserMemoryStore) findDetailSource(
	ctx context.Context,
	detail UserMemoryDetailRecord,
) (*UserMemorySourceRecord, *string) {
	var metadata map[string]any
	switch {
	case detail.Context != nil:
		metadata = detail.Context.Metadata
	case detail.Activity != nil:
		metadata = detail.Activity.Metadata
	case detail.Identity != nil:
		metadata = detail.Identity.Metadata
	case detail.Preference != nil:
		metadata = detail.Preference.Metadata
	case detail.Experience != nil:
		metadata = detail.Experience.Metadata
	case detail.Memory != nil:
		metadata = detail.Memory.Metadata
	}
	if metadata == nil {
		return nil, nil
	}
	sourceType := "chat_topic"
	if rawType, ok := metadata["sourceType"].(string); ok && strings.TrimSpace(rawType) != "" {
		sourceType = rawType
	}
	sourceID, _ := metadata["sourceId"].(string)
	if strings.TrimSpace(sourceID) == "" {
		return nil, &sourceType
	}
	var (
		rec       UserMemorySourceRecord
		title     sql.NullString
		agentID   sql.NullString
		sessionID sql.NullString
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT t.id, t.title, t.agent_id, t.session_id
		 FROM topics t
		 WHERE t.id = $1 AND t.user_id = $2 AND t.is_deleted IS NOT TRUE
		 LIMIT 1`,
		sourceID,
		s.userID,
	).Scan(&rec.ID, &title, &agentID, &sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &sourceType
	}
	if err != nil {
		return nil, &sourceType
	}
	rec.Title = nullableStringPtr(title)
	rec.AgentID = nullableStringPtr(agentID)
	rec.SessionID = nullableStringPtr(sessionID)
	return &rec, &sourceType
}
