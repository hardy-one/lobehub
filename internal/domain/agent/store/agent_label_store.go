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

// AgentLabelStoreOptions configures a per-request AgentLabelStore.
type AgentLabelStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentLabelInput is the insert payload for public.agent_labels.
type CreateAgentLabelInput struct {
	Name        string
	Description *string
	Color       *string
}

// AgentLabelUpdate patches mutable label columns. Omitted fields stay
// unchanged; Set with nil description/color clears the nullable column.
type AgentLabelUpdate struct {
	Name        Optional[string]
	Description Optional[*string]
	Color       Optional[*string]
	Archived    Optional[bool]
}

// Empty reports whether the patch carries no field updates.
func (u AgentLabelUpdate) Empty() bool {
	return !u.Name.Set && !u.Description.Set && !u.Color.Set && !u.Archived.Set
}

// ListAgentLabelsParams filters and paginates labels.
type ListAgentLabelsParams struct {
	Query    *string
	Archived *bool
	Limit    int
	Offset   int
}

// AgentLabelRecord mirrors one public.agent_labels row plus optional usage
// count computed over visible listed agents.
type AgentLabelRecord struct {
	ID          string
	Name        string
	Description *string
	Color       *string
	Archived    bool
	UserID      string
	WorkspaceID *string
	UsageCount  int
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AgentLabelAssignmentRecord mirrors one public.agent_label_assignments row.
type AgentLabelAssignmentRecord struct {
	ID          string
	LabelID     string
	AgentID     string
	UserID      string
	WorkspaceID *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ListAgentLabelAssignmentsParams filters and paginates assignments.
type ListAgentLabelAssignmentsParams struct {
	AgentID *string
	LabelID *string
	Limit   int
	Offset  int
}

// AgentLabelStore is the PostgreSQL store for public.agent_labels and
// public.agent_label_assignments.
type AgentLabelStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentLabelStore creates a per-request label store.
func NewAgentLabelStore(db *sql.DB, opts AgentLabelStoreOptions) *AgentLabelStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentLabelStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

const agentLabelBaseColumns = `l.id::text, l.name, l.description, l.color, l.archived,
	l.user_id, l.workspace_id, l.accessed_at, l.created_at, l.updated_at`

const agentLabelAssignmentColumns = `a.id::text, a.label_id::text, a.agent_id,
	a.user_id, a.workspace_id, a.created_at, a.updated_at`

func (s *AgentLabelStore) requireReady(op string, ctx context.Context) error {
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

func (s *AgentLabelStore) labelScope(b *queryBuilder) []string {
	if s.workspaceID == "" {
		return []string{"l.user_id = " + b.add(s.userID), "l.workspace_id IS NULL"}
	}
	return []string{"l.workspace_id = " + b.add(s.workspaceID)}
}

func (s *AgentLabelStore) assignmentScope(b *queryBuilder) []string {
	if s.workspaceID == "" {
		return []string{"a.user_id = " + b.add(s.userID), "a.workspace_id IS NULL"}
	}
	return []string{"a.workspace_id = " + b.add(s.workspaceID)}
}

// listedAgentScope matches the baseline listedAgentWhere plus agentOwnership
// for alias ag: visible live non-virtual agents plus the inbox.
func (s *AgentLabelStore) listedAgentScope(b *queryBuilder) string {
	return fmt.Sprintf(`%s AND (ag.virtual IS NOT TRUE OR ag.slug = 'inbox')`,
		agentScopeCondition(b, s.userID, s.workspaceID, "ag"))
}

func scanAgentLabel(row rowScanner, withUsage bool) (*AgentLabelRecord, error) {
	var (
		rec         AgentLabelRecord
		description sql.NullString
		color       sql.NullString
		workspaceID sql.NullString
		usage       int
	)
	dest := []any{
		&rec.ID, &rec.Name, &description, &color, &rec.Archived,
		&rec.UserID, &workspaceID, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	}
	if withUsage {
		dest = append(dest, &usage)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.Color = nullableString(color)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.UsageCount = usage
	return &rec, nil
}

func scanAgentLabelAssignment(row rowScanner) (*AgentLabelAssignmentRecord, error) {
	var (
		rec         AgentLabelAssignmentRecord
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.LabelID, &rec.AgentID, &rec.UserID, &workspaceID,
		&rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func (s *AgentLabelStore) getLabelFrom(ctx context.Context, db dbTX, id string) (*AgentLabelRecord, error) {
	const op = "get agent label"
	b := &queryBuilder{}
	conditions := append([]string{"l.id = " + b.add(id) + "::uuid"}, s.labelScope(b)...)
	rec, err := scanAgentLabel(db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_labels l WHERE %s LIMIT 1`,
		agentLabelBaseColumns, joinAnd(conditions)), b.args...), false)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateLabel inserts one label in the store scope.
func (s *AgentLabelStore) CreateLabel(
	ctx context.Context,
	input CreateAgentLabelInput,
) (*AgentLabelRecord, error) {
	const op = "create agent label"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, invalidInputError(op, "name is required")
	}
	if input.Color != nil {
		if err := core.ValidateLabelColor(*input.Color); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	now := s.now()
	b := &queryBuilder{}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	query := fmt.Sprintf(`
		INSERT INTO agent_labels AS l (
			name, description, color, archived, user_id, workspace_id,
			accessed_at, created_at, updated_at
		) VALUES (%s, %s, %s, false, %s, %s, %s, %s, %s)
		RETURNING %s`,
		b.add(name), b.add(nullableStringArg(input.Description)),
		b.add(nullableStringArg(input.Color)), b.add(s.userID), b.add(workspaceArg),
		b.add(now), b.add(now), b.add(now), agentLabelBaseColumns)
	rec, err := scanAgentLabel(s.db.QueryRowContext(ctx, query, b.args...), false)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetLabel returns one scoped label by uuid.
func (s *AgentLabelStore) GetLabel(ctx context.Context, id string) (*AgentLabelRecord, error) {
	const op = "get agent label"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, err
	}
	return s.getLabelFrom(ctx, s.db, normalized)
}

// ListLabels returns one page of scoped labels ordered by name, id along with
// the total count and each label's visible usage count.
func (s *AgentLabelStore) ListLabels(
	ctx context.Context,
	params ListAgentLabelsParams,
) ([]*AgentLabelRecord, int, error) {
	const op = "list agent labels"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	filterConditions := func(b *queryBuilder) []string {
		conditions := s.labelScope(b)
		if params.Query != nil && strings.TrimSpace(*params.Query) != "" {
			pattern := b.add("%" + strings.TrimSpace(*params.Query) + "%")
			conditions = append(conditions,
				fmt.Sprintf("(l.name ILIKE %s OR COALESCE(l.description, '') ILIKE %s)",
					pattern, pattern))
		}
		if params.Archived != nil {
			conditions = append(conditions, "l.archived = "+b.add(*params.Archived))
		}
		return conditions
	}

	cb := &queryBuilder{}
	countWhere := joinAnd(filterConditions(cb))
	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM agent_labels l WHERE "+countWhere, cb.args...).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}

	b := &queryBuilder{}
	where := joinAnd(filterConditions(b))
	usageScope := s.listedAgentScope(b)
	query := fmt.Sprintf(`
		SELECT %s, (
			SELECT count(*) FROM agent_label_assignments a
			JOIN agents ag ON ag.id = a.agent_id
			WHERE a.label_id = l.id AND %s
		) AS usage_count
		FROM agent_labels l
		WHERE %s
		ORDER BY l.name ASC, l.id ASC`, agentLabelBaseColumns, usageScope, where)
	if params.Limit > 0 {
		query += " LIMIT " + b.add(params.Limit)
	}
	if params.Offset > 0 {
		query += " OFFSET " + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentLabelRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentLabel(rows, true)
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

// UpdateLabel patches one scoped label.
func (s *AgentLabelStore) UpdateLabel(
	ctx context.Context,
	id string,
	update AgentLabelUpdate,
) (*AgentLabelRecord, error) {
	const op = "update agent label"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, err
	}
	if update.Empty() {
		return nil, invalidInputError(op, "no updatable fields provided")
	}
	if update.Name.Set && strings.TrimSpace(update.Name.Value) == "" {
		return nil, invalidInputError(op, "name must not be blank")
	}
	if update.Color.Set && update.Color.Value != nil {
		if err := core.ValidateLabelColor(*update.Color.Value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	b := &queryBuilder{}
	sets := []string{"updated_at = " + b.add(s.now())}
	if update.Name.Set {
		sets = append(sets, "name = "+b.add(strings.TrimSpace(update.Name.Value)))
	}
	if update.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(update.Description.Value)))
	}
	if update.Color.Set {
		sets = append(sets, "color = "+b.add(nullableStringArg(update.Color.Value)))
	}
	if update.Archived.Set {
		sets = append(sets, "archived = "+b.add(update.Archived.Value))
	}
	conditions := append([]string{"l.id = " + b.add(normalized) + "::uuid"}, s.labelScope(b)...)
	query := fmt.Sprintf(`
		UPDATE agent_labels l SET %s
		WHERE %s
		RETURNING %s`, strings.Join(sets, ", "), joinAnd(conditions), agentLabelBaseColumns)
	rec, err := scanAgentLabel(s.db.QueryRowContext(ctx, query, b.args...), false)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteLabel hard-deletes one scoped label; assignments cascade through the
// label_id foreign key. Returns false when no scoped row matched.
func (s *AgentLabelStore) DeleteLabel(ctx context.Context, id string) (bool, error) {
	const op = "delete agent label"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return false, err
	}
	b := &queryBuilder{}
	conditions := append([]string{"l.id = " + b.add(normalized) + "::uuid"}, s.labelScope(b)...)
	var deletedID string
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_labels l WHERE %s RETURNING l.id::text`,
		joinAnd(conditions)), b.args...).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return true, nil
}

func (s *AgentLabelStore) ensureListedAgent(ctx context.Context, db dbTX, op, agentID string) error {
	b := &queryBuilder{}
	conditions := []string{"ag.id = " + b.add(agentID), s.listedAgentScope(b)}
	exists, err := rowExists(ctx, db, op, "SELECT 1 FROM agents ag WHERE "+joinAnd(conditions), b.args...)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func (s *AgentLabelStore) agentLabelIDs(ctx context.Context, db dbTX, agentID string) ([]string, error) {
	const op = "list agent label ids"
	b := &queryBuilder{}
	conditions := append([]string{"a.agent_id = " + b.add(agentID)}, s.assignmentScope(b)...)
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT a.label_id::text FROM agent_label_assignments a
		WHERE %s
		ORDER BY a.created_at ASC, a.id ASC`, joinAnd(conditions)), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return ids, nil
}

func normalizeLabelIDList(op string, ids []string) ([]string, error) {
	seen := make(map[string]struct{}, len(ids))
	result := make([]string, 0, len(ids))
	for _, raw := range ids {
		normalized, err := normalizeUUID(raw)
		if err != nil {
			return nil, invalidInputError(op, "label id must be a valid uuid")
		}
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result, nil
}

func uuidInClause(b *queryBuilder, column string, ids []string) string {
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id) + "::uuid"
	}
	return column + " IN (" + strings.Join(placeholders, ", ") + ")"
}

// SetAgentLabels replaces the full label set of one visible listed agent.
// Unknown scope ids fail loudly instead of shrinking the replacement.
func (s *AgentLabelStore) SetAgentLabels(
	ctx context.Context,
	agentID string,
	labelIDs []string,
) ([]string, error) {
	const op = "set agent labels"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	requested, err := normalizeLabelIDList(op, labelIDs)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if err := s.ensureListedAgent(ctx, tx, op, agentID); err != nil {
		return nil, err
	}
	current, err := s.agentLabelIDs(ctx, tx, agentID)
	if err != nil {
		return nil, err
	}
	currentSet := make(map[string]struct{}, len(current))
	for _, id := range current {
		currentSet[id] = struct{}{}
	}

	archivedByID := make(map[string]bool)
	if len(requested) > 0 {
		fb := &queryBuilder{}
		conditions := append([]string{uuidInClause(fb, "l.id", requested)}, s.labelScope(fb)...)
		rows, queryErr := tx.QueryContext(ctx, fmt.Sprintf(`
			SELECT l.id::text, l.archived FROM agent_labels l WHERE %s`, joinAnd(conditions)), fb.args...)
		if queryErr != nil {
			return nil, mapDBError(op, ctx, queryErr)
		}
		for rows.Next() {
			var id string
			var archived bool
			if scanErr := rows.Scan(&id, &archived); scanErr != nil {
				rows.Close()
				return nil, mapDBError(op, ctx, scanErr)
			}
			archivedByID[id] = archived
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			return nil, mapDBError(op, ctx, rowsErr)
		}
		rows.Close()
		for _, id := range requested {
			if _, ok := archivedByID[id]; !ok {
				return nil, ErrLabelNotFound
			}
		}
	}

	nextIDs := make([]string, 0, len(requested))
	nextSet := make(map[string]struct{}, len(requested))
	for _, id := range requested {
		archived := archivedByID[id]
		_, alreadyAssigned := currentSet[id]
		if archived && !alreadyAssigned {
			continue
		}
		nextIDs = append(nextIDs, id)
		nextSet[id] = struct{}{}
	}

	toRemove := make([]string, 0)
	for _, id := range current {
		if _, ok := nextSet[id]; !ok {
			toRemove = append(toRemove, id)
		}
	}
	toAdd := make([]string, 0)
	for _, id := range nextIDs {
		if _, ok := currentSet[id]; !ok {
			toAdd = append(toAdd, id)
		}
	}
	now := s.now()
	if len(toRemove) > 0 {
		b := &queryBuilder{}
		conditions := append([]string{
			"a.agent_id = " + b.add(agentID),
			uuidInClause(b, "a.label_id", toRemove),
		}, s.assignmentScope(b)...)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			DELETE FROM agent_label_assignments a WHERE %s`,
			joinAnd(conditions)), b.args...); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
	}
	if len(toAdd) > 0 {
		b := &queryBuilder{}
		var workspaceArg any
		if s.workspaceID != "" {
			workspaceArg = s.workspaceID
		}
		values := make([]string, 0, len(toAdd))
		for _, labelID := range toAdd {
			values = append(values, fmt.Sprintf("(%s::uuid, %s, %s, %s, %s, %s, %s)",
				b.add(labelID), b.add(agentID), b.add(s.userID), b.add(workspaceArg),
				b.add(now), b.add(now), b.add(now)))
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			INSERT INTO agent_label_assignments (
				label_id, agent_id, user_id, workspace_id,
				accessed_at, created_at, updated_at
			) VALUES %s
			ON CONFLICT (label_id, agent_id) DO NOTHING`, strings.Join(values, ", ")),
			b.args...); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return nextIDs, nil
}

// ToggleAgentLabel applies or removes one label without clobbering concurrent
// edits, returning the effective label id set.
func (s *AgentLabelStore) ToggleAgentLabel(
	ctx context.Context,
	agentID, labelID string,
	assigned bool,
) ([]string, error) {
	const op = "toggle agent label"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	normalizedLabel, err := normalizeUUID(labelID)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if err := s.ensureListedAgent(ctx, tx, op, agentID); err != nil {
		return nil, err
	}
	if !assigned {
		b := &queryBuilder{}
		conditions := append([]string{
			"a.agent_id = " + b.add(agentID),
			"a.label_id = " + b.add(normalizedLabel) + "::uuid",
		}, s.assignmentScope(b)...)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			DELETE FROM agent_label_assignments a WHERE %s`,
			joinAnd(conditions)), b.args...); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		ids, err := s.agentLabelIDs(ctx, tx, agentID)
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		return ids, nil
	}

	lb := &queryBuilder{}
	conditions := append([]string{"l.id = " + lb.add(normalizedLabel) + "::uuid"}, s.labelScope(lb)...)
	var archived bool
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT l.archived FROM agent_labels l WHERE %s LIMIT 1`,
		joinAnd(conditions)), lb.args...).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrLabelNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if archived {
		return nil, ErrLabelArchived
	}
	now := s.now()
	ib := &queryBuilder{}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_label_assignments (
			label_id, agent_id, user_id, workspace_id,
			accessed_at, created_at, updated_at
		) VALUES (%s::uuid, %s, %s, %s, %s, %s, %s)
		ON CONFLICT (label_id, agent_id) DO NOTHING`,
		ib.add(normalizedLabel), ib.add(agentID), ib.add(s.userID), ib.add(workspaceArg),
		ib.add(now), ib.add(now), ib.add(now)), ib.args...); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	ids, err := s.agentLabelIDs(ctx, tx, agentID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return ids, nil
}

// ListAssignments returns one page of scoped label assignments with total.
func (s *AgentLabelStore) ListAssignments(
	ctx context.Context,
	params ListAgentLabelAssignmentsParams,
) ([]*AgentLabelAssignmentRecord, int, error) {
	const op = "list agent label assignments"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	var labelFilter string
	if params.LabelID != nil && strings.TrimSpace(*params.LabelID) != "" {
		normalized, err := normalizeUUID(*params.LabelID)
		if err != nil {
			return nil, 0, err
		}
		labelFilter = normalized
	}
	agentFilter := ""
	if params.AgentID != nil {
		agentFilter = strings.TrimSpace(*params.AgentID)
	}
	buildConditions := func(b *queryBuilder) []string {
		conditions := s.assignmentScope(b)
		if agentFilter != "" {
			conditions = append(conditions, "a.agent_id = "+b.add(agentFilter))
		}
		if labelFilter != "" {
			conditions = append(conditions, "a.label_id = "+b.add(labelFilter)+"::uuid")
		}
		return conditions
	}

	cb := &queryBuilder{}
	countWhere := joinAnd(buildConditions(cb))
	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM agent_label_assignments a WHERE "+countWhere,
		cb.args...).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	b := &queryBuilder{}
	query := "SELECT " + agentLabelAssignmentColumns +
		" FROM agent_label_assignments a WHERE " + joinAnd(buildConditions(b)) +
		" ORDER BY a.created_at ASC, a.id ASC"
	if params.Limit > 0 {
		query += " LIMIT " + b.add(params.Limit)
	}
	if params.Offset > 0 {
		query += " OFFSET " + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentLabelAssignmentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentLabelAssignment(rows)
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
