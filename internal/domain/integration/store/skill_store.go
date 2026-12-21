package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const skillColumns = `id, name, description, identifier, source, manifest, content,
	editor_data, resources, zip_file_hash, upstream, latest_version,
	draft_document_id, forked_from, owner_agent_id, visibility, user_id,
	workspace_id, accessed_at, created_at, updated_at`

// SkillStore is the per-request PostgreSQL store for public.agent_skills.
// Reads are scoped to the caller's personal or workspace library and apply the
// baseline visibility-aware filter (public rows plus the caller's own private
// rows in a workspace) plus the recycle-bin flag. Agent-owned rows are only
// addressable when the owning agent is usable in the caller's scope.
type SkillStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewSkillStore creates a per-request skill store.
func NewSkillStore(db *sql.DB, opts SkillStoreOptions) *SkillStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &SkillStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanSkill(row rowScanner) (*SkillRecord, error) {
	var (
		rec             SkillRecord
		manifestRaw     []byte
		content         sql.NullString
		editorDataRaw   []byte
		resourcesRaw    []byte
		zipHash         sql.NullString
		upstreamRaw     []byte
		latestVersion   sql.NullInt64
		draftDocumentID sql.NullString
		forkedFromRaw   []byte
		ownerAgentID    sql.NullString
		workspaceID     sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Name,
		&rec.Description,
		&rec.Identifier,
		&rec.Source,
		&manifestRaw,
		&content,
		&editorDataRaw,
		&resourcesRaw,
		&zipHash,
		&upstreamRaw,
		&latestVersion,
		&draftDocumentID,
		&forkedFromRaw,
		&ownerAgentID,
		&rec.Visibility,
		&rec.UserID,
		&workspaceID,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Content = nullableString(content)
	rec.ZipFileHash = nullableString(zipHash)
	rec.DraftDocumentID = nullableString(draftDocumentID)
	rec.OwnerAgentID = nullableString(ownerAgentID)
	rec.WorkspaceID = nullableString(workspaceID)
	if latestVersion.Valid {
		value := int(latestVersion.Int64)
		rec.LatestVersion = &value
	}
	var err error
	if rec.Manifest, err = decodeJSONObject(manifestRaw); err != nil {
		return nil, err
	}
	if rec.EditorData, err = decodeJSONObject(editorDataRaw); err != nil {
		return nil, err
	}
	if rec.Resources, err = decodeJSONObject(resourcesRaw); err != nil {
		return nil, err
	}
	if rec.Upstream, err = decodeJSONObject(upstreamRaw); err != nil {
		return nil, err
	}
	if rec.ForkedFrom, err = decodeJSONObject(forkedFromRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *SkillStore) requireReady(op string, ctx context.Context) error {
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

func (s *SkillStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

// skillScopeConditions returns the ownership, visibility and soft-delete
// predicates for agent_skills (personal: caller + workspace NULL; workspace:
// workspace match + public/own-private visibility).
func (s *SkillStore) skillScopeConditions(b *queryBuilder, alias string) []string {
	col := func(name string) string { return agentColumn(alias, name) }
	conditions := []string{
		col("is_deleted") + " IS NOT TRUE",
		"(" + col("owner_agent_id") + " IS NULL OR " +
			agentUsableExistsSQL(b, col("owner_agent_id"), s.userID, s.workspaceID) + ")",
	}
	if s.workspaceID == "" {
		return append(conditions,
			col("user_id")+" = "+b.add(s.userID),
			col("workspace_id")+" IS NULL",
		)
	}
	workspace := b.add(s.workspaceID)
	user := b.add(s.userID)
	return append(conditions,
		col("workspace_id")+" = "+workspace,
		"("+col("visibility")+" IS NULL OR "+col("visibility")+" = 'public' OR ("+
			col("visibility")+" IN ('private', 'owner') AND "+col("user_id")+" = "+user+"))",
	)
}

func resolveUsableAgentVisibility(
	ctx context.Context,
	q dbTX,
	op, userID, workspaceID, agentID string,
) (string, error) {
	if strings.TrimSpace(agentID) == "" {
		return "", invalidInputError(op, "agent id is required")
	}
	b := &queryBuilder{}
	conditions := appendAgentScopeConditions(b, []string{"id = " + b.add(agentID)}, "", userID, workspaceID)
	var visibility sql.NullString
	err := q.QueryRowContext(ctx,
		"SELECT visibility FROM agents WHERE "+strings.Join(conditions, " AND "),
		b.args...,
	).Scan(&visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return "", referenceError(op, "agent is missing or outside scope")
	}
	if err != nil {
		return "", mapDBError(op+" resolve agent visibility", ctx, err)
	}
	if !visibility.Valid || visibility.String == "public" {
		return "public", nil
	}
	return "private", nil
}

// GetByID returns one visible skill by id.
func (s *SkillStore) GetByID(ctx context.Context, id string) (*SkillRecord, error) {
	if err := s.requireReady("get skill", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, invalidInputError("get skill", "id is required")
	}
	b := &queryBuilder{}
	conditions := append(s.skillScopeConditions(b, ""), "id = "+b.add(id))
	rec, err := scanSkill(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skills WHERE %s LIMIT 1`,
		skillColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get skill", ctx, err)
	}
	return rec, nil
}

// GetByIdentifier returns one visible skill by identifier, preferring an
// agent-owned row over a library row with the same identifier.
func (s *SkillStore) GetByIdentifier(ctx context.Context, identifier string) (*SkillRecord, error) {
	if err := s.requireReady("get skill by identifier", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(identifier) == "" {
		return nil, invalidInputError("get skill by identifier", "identifier is required")
	}
	b := &queryBuilder{}
	conditions := append(s.skillScopeConditions(b, ""), "identifier = "+b.add(identifier))
	rec, err := scanSkill(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skills WHERE %s
		ORDER BY (owner_agent_id IS NOT NULL) DESC, updated_at DESC, id ASC
		LIMIT 1`, skillColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get skill by identifier", ctx, err)
	}
	return rec, nil
}

// GetByName returns one visible skill by case-insensitive name. When
// preferAgentID is set, that agent's own skill wins over a library skill.
func (s *SkillStore) GetByName(
	ctx context.Context,
	name, preferAgentID string,
) (*SkillRecord, error) {
	if err := s.requireReady("get skill by name", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		return nil, invalidInputError("get skill by name", "name is required")
	}
	b := &queryBuilder{}
	conditions := append(s.skillScopeConditions(b, ""), "lower(name) = lower("+b.add(name)+")")
	order := "(owner_agent_id IS NULL) DESC, updated_at DESC, id ASC"
	if strings.TrimSpace(preferAgentID) != "" {
		order = "(owner_agent_id = " + b.add(preferAgentID) + ") DESC NULLS LAST, " +
			"(owner_agent_id IS NULL) DESC, updated_at DESC, id ASC"
	}
	rec, err := scanSkill(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skills WHERE %s
		ORDER BY %s LIMIT 1`, skillColumns, strings.Join(conditions, " AND "), order),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get skill by name", ctx, err)
	}
	return rec, nil
}

// List returns visible skills filtered by source, agent ownership and a
// case-insensitive name/description query, ordered updated_at DESC, id ASC,
// plus the unpaginated total count.
func (s *SkillStore) List(ctx context.Context, query SkillQuery) ([]*SkillRecord, int64, error) {
	if err := s.requireReady("list skills", ctx); err != nil {
		return nil, 0, err
	}
	if query.Limit == 0 {
		query.Limit = 50
	}
	if query.Limit < 0 {
		return nil, 0, invalidInputError("list skills", "limit must not be negative")
	}
	if query.Offset < 0 {
		return nil, 0, invalidInputError("list skills", "offset must not be negative")
	}
	agentID := strings.TrimSpace(query.AgentID)
	if agentID != "" {
		if err := validateAgentUsable(ctx, s.db, "list skills", s.userID, s.workspaceID, agentID); err != nil {
			return nil, 0, err
		}
	}
	buildConditions := func(b *queryBuilder) []string {
		conditions := s.skillScopeConditions(b, "")
		if agentID == "" {
			conditions = append(conditions, "owner_agent_id IS NULL")
		} else if query.OwnedOnly {
			conditions = append(conditions, "owner_agent_id = "+b.add(agentID))
		} else {
			conditions = append(conditions, "(owner_agent_id IS NULL OR owner_agent_id = "+b.add(agentID)+")")
		}
		if value := strings.TrimSpace(query.Source); value != "" {
			conditions = append(conditions, "source = "+b.add(value))
		}
		if text := strings.TrimSpace(query.Query); text != "" {
			pattern := "%" + text + "%"
			placeholder := b.add(pattern)
			conditions = append(conditions,
				fmt.Sprintf("(name ILIKE %s OR description ILIKE %s)", placeholder, placeholder))
		}
		return conditions
	}

	countBuilder := &queryBuilder{}
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM agent_skills WHERE %s`,
		strings.Join(buildConditions(countBuilder), " AND ")),
		countBuilder.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError("count skills", ctx, err)
	}

	b := &queryBuilder{}
	whereSQL := strings.Join(buildConditions(b), " AND ")
	limitSQL := b.add(query.Limit)
	offsetSQL := b.add(query.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skills
		WHERE %s
		ORDER BY updated_at DESC, id ASC
		LIMIT %s OFFSET %s`, skillColumns, whereSQL, limitSQL, offsetSQL),
		b.args...,
	)
	if err != nil {
		return nil, 0, mapDBError("list skills", ctx, err)
	}
	defer rows.Close()
	items := make([]*SkillRecord, 0)
	for rows.Next() {
		rec, err := scanSkill(rows)
		if err != nil {
			return nil, 0, mapDBError("list skills", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError("list skills", ctx, err)
	}
	return items, total, nil
}

// Create inserts one skill row, optionally with its initial version 1 in the
// same transaction. Agent-owned skills validate the owning agent's usability
// and mirror its visibility.
func (s *SkillStore) Create(
	ctx context.Context,
	input CreateSkillInput,
) (*SkillRecord, *SkillVersionRecord, error) {
	if err := s.requireReady("create skill", ctx); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(input.ID) == "" || strings.TrimSpace(input.Name) == "" ||
		strings.TrimSpace(input.Description) == "" || strings.TrimSpace(input.Identifier) == "" {
		return nil, nil, invalidInputError("create skill", "id, name, description and identifier are required")
	}
	if strings.TrimSpace(input.Source) == "" {
		input.Source = "user"
	}
	if strings.TrimSpace(input.Visibility) == "" {
		input.Visibility = "public"
	}
	manifestArg, err := encodeJSONObjectArg(orEmptyObject(input.Manifest))
	if err != nil {
		return nil, nil, invalidInputError("create skill", err.Error())
	}
	editorArg, err := encodeJSONObjectArg(input.EditorData)
	if err != nil {
		return nil, nil, invalidInputError("create skill", err.Error())
	}
	resourcesArg, err := encodeJSONObjectArg(orEmptyObject(input.Resources))
	if err != nil {
		return nil, nil, invalidInputError("create skill", err.Error())
	}
	upstreamArg, err := encodeJSONObjectArg(input.Upstream)
	if err != nil {
		return nil, nil, invalidInputError("create skill", err.Error())
	}
	forkedArg, err := encodeJSONObjectArg(input.ForkedFrom)
	if err != nil {
		return nil, nil, invalidInputError("create skill", err.Error())
	}
	workspaceArg := s.workspaceArg()
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, mapDBError("create skill", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ownerArg := nullableStringArg(input.OwnerAgentID)
	if input.OwnerAgentID != nil && strings.TrimSpace(*input.OwnerAgentID) != "" {
		visibility, err := resolveUsableAgentVisibility(
			ctx, tx, "create skill", s.userID, s.workspaceID, *input.OwnerAgentID,
		)
		if err != nil {
			return nil, nil, err
		}
		input.Visibility = visibility
	} else {
		ownerArg = nil
	}
	var latestVersion any
	if input.InitialVersion != nil {
		latestVersion = 1
	}
	rec, err := scanSkill(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_skills (
			id, name, description, identifier, source, manifest, content,
			editor_data, resources, zip_file_hash, upstream, latest_version,
			draft_document_id, forked_from, owner_agent_id, visibility,
			user_id, workspace_id, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6::jsonb, $7, $8::jsonb, $9::jsonb, $10,
			$11::jsonb, $12, NULL, $13::jsonb, $14, $15, $16, $17, $18, $18, $18
		) RETURNING %s`, skillColumns),
		input.ID, input.Name, input.Description, input.Identifier, input.Source,
		manifestArg, nullableStringArg(input.Content), editorArg, resourcesArg,
		nullableStringArg(input.ZipFileHash), upstreamArg, latestVersion,
		forkedArg, ownerArg, input.Visibility, s.userID, workspaceArg, now,
	))
	if err != nil {
		return nil, nil, mapDBError("create skill", ctx, err)
	}
	var version *SkillVersionRecord
	if input.InitialVersion != nil {
		version, err = insertSkillVersionRow(
			ctx, tx, "create skill version", rec.ID, s.userID, workspaceArg,
			1, input.InitialVersion, now,
		)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, mapDBError("commit create skill", ctx, err)
	}
	return rec, version, nil
}

// Update patches metadata fields of one visible skill row.
func (s *SkillStore) Update(
	ctx context.Context,
	id string,
	input SkillUpdate,
) (*SkillRecord, error) {
	if err := s.requireReady("update skill", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, invalidInputError("update skill", "id is required")
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 12)
	if input.Name.Set {
		if strings.TrimSpace(input.Name.Value) == "" {
			return nil, invalidInputError("update skill", "name must not be empty")
		}
		sets = append(sets, "name = "+b.add(input.Name.Value))
	}
	if input.Description.Set {
		if strings.TrimSpace(input.Description.Value) == "" {
			return nil, invalidInputError("update skill", "description must not be empty")
		}
		sets = append(sets, "description = "+b.add(input.Description.Value))
	}
	if input.Identifier.Set {
		if strings.TrimSpace(input.Identifier.Value) == "" {
			return nil, invalidInputError("update skill", "identifier must not be empty")
		}
		sets = append(sets, "identifier = "+b.add(input.Identifier.Value))
	}
	if input.Source.Set {
		if strings.TrimSpace(input.Source.Value) == "" {
			return nil, invalidInputError("update skill", "source must not be empty")
		}
		sets = append(sets, "source = "+b.add(input.Source.Value))
	}
	if input.Manifest.Set {
		if input.Manifest.Value == nil {
			return nil, invalidInputError("update skill", "manifest cannot be cleared")
		}
		arg, err := encodeJSONObjectArg(input.Manifest.Value)
		if err != nil {
			return nil, invalidInputError("update skill", err.Error())
		}
		sets = append(sets, "manifest = "+b.add(arg)+"::jsonb")
	}
	if input.Content.Set {
		sets = append(sets, "content = "+b.add(nullableStringArg(input.Content.Value)))
	}
	if input.EditorData.Set {
		arg, err := encodeJSONObjectArg(input.EditorData.Value)
		if err != nil {
			return nil, invalidInputError("update skill", err.Error())
		}
		sets = append(sets, "editor_data = "+b.add(arg)+"::jsonb")
	}
	if input.Resources.Set {
		arg, err := encodeJSONObjectArg(input.Resources.Value)
		if err != nil {
			return nil, invalidInputError("update skill", err.Error())
		}
		sets = append(sets, "resources = "+b.add(arg)+"::jsonb")
	}
	if input.ZipFileHash.Set {
		sets = append(sets, "zip_file_hash = "+b.add(nullableStringArg(input.ZipFileHash.Value)))
	}
	if input.Upstream.Set {
		arg, err := encodeJSONObjectArg(input.Upstream.Value)
		if err != nil {
			return nil, invalidInputError("update skill", err.Error())
		}
		sets = append(sets, "upstream = "+b.add(arg)+"::jsonb")
	}
	if input.Visibility.Set {
		if strings.TrimSpace(input.Visibility.Value) == "" {
			return nil, invalidInputError("update skill", "visibility must not be empty")
		}
		sets = append(sets, "visibility = "+b.add(input.Visibility.Value))
	}
	if len(sets) == 0 {
		return nil, invalidInputError("update skill", "no fields to update")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	conditions := append([]string{"id = " + b.add(id)}, s.skillScopeConditions(b, "")...)
	rec, err := scanSkill(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_skills SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), skillColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update skill", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one visible skill row; versions and bindings cascade.
// It returns the number of removed rows.
func (s *SkillStore) Delete(ctx context.Context, id string) (int64, error) {
	if err := s.requireReady("delete skill", ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(id) == "" {
		return 0, invalidInputError("delete skill", "id is required")
	}
	b := &queryBuilder{}
	conditions := append([]string{"id = " + b.add(id)}, s.skillScopeConditions(b, "")...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_skills WHERE %s`, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("delete skill", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete skill", ctx, err)
	}
	return affected, nil
}
