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

// ProjectKnowledgeBaseStore is the PostgreSQL store for
// public.project_knowledge_bases. It is immutable after construction and safe
// for concurrent use.
type ProjectKnowledgeBaseStore struct {
	db    *sql.DB
	scope workScope
	now   func() time.Time
}

// NewProjectKnowledgeBaseStore creates a per-request project knowledge base
// binding store. A nil db is accepted; every operation then returns ErrNilDB.
func NewProjectKnowledgeBaseStore(
	db *sql.DB,
	opts ProjectKnowledgeBaseStoreOptions,
) *ProjectKnowledgeBaseStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectKnowledgeBaseStore{
		db:    db,
		scope: newWorkScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ProjectKnowledgeBaseStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

// List returns the user knowledge bases bound to one visible project, joined
// only against live knowledge bases visible in caller scope and excluding
// agent/project-dedicated libraries.
func (s *ProjectKnowledgeBaseStore) List(
	ctx context.Context,
	projectID string,
	limit int32,
	offset int32,
) ([]ProjectKnowledgeBaseRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list project knowledge bases", ctx); err != nil {
		return nil, 0, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, 0, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	limit, err := validateProjectWorkPage(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	project, err := s.scope.projectAccess(ctx, s.db, projectID, false, false)
	if err != nil {
		return nil, 0, mapWorkError("authorize list project knowledge bases", ctx, err)
	}

	b := &workSQLBuilder{}
	kbScope := s.scope.knowledgeBaseReadableSQL(b, "kb")
	projectArg := b.bind(project.ID)
	projectWSArg := b.bind(nullableStringArg(project.WorkspaceID))
	where := fmt.Sprintf(
		"pkb.project_id = %s AND pkb.workspace_id IS NOT DISTINCT FROM %s AND %s",
		projectArg, projectWSArg, kbScope,
	)

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM project_knowledge_bases pkb
		INNER JOIN knowledge_bases kb ON kb.id = pkb.knowledge_base_id
		WHERE %s`, where),
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapWorkError("count project knowledge bases", ctx, err)
	}

	limitArg := b.bind(limit)
	offsetArg := b.bind(offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_knowledge_bases pkb
		INNER JOIN knowledge_bases kb ON kb.id = pkb.knowledge_base_id
		WHERE %s
		ORDER BY pkb.sort_order ASC, pkb.created_at ASC, pkb.id ASC
		LIMIT %s OFFSET %s`,
		projectKnowledgeBaseColumnsAliased, where, limitArg, offsetArg,
	), b.args...)
	if err != nil {
		return nil, 0, mapWorkError("list project knowledge bases", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectKnowledgeBaseRecord, 0)
	for rows.Next() {
		record, scanErr := scanProjectKnowledgeBase(rows)
		if scanErr != nil {
			return nil, 0, mapWorkError("scan project knowledge base", ctx, scanErr)
		}
		items = append(items, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapWorkError("iterate project knowledge bases", ctx, err)
	}
	return items, total, nil
}

// Add binds one visible user knowledge base to a writable project. A shared
// workspace project only accepts public knowledge bases. Re-adding the pair
// updates enabled/sort_order in place while preserving the binding id, creator
// and creation timestamp.
func (s *ProjectKnowledgeBaseStore) Add(
	ctx context.Context,
	input AddProjectKnowledgeBaseInput,
) (*ProjectKnowledgeBaseRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("add project knowledge base", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	knowledgeBaseID := strings.TrimSpace(input.KnowledgeBaseID)
	if projectID == "" || knowledgeBaseID == "" {
		return nil, fmt.Errorf("%w: project id and knowledge base id are required", ErrInvalidInput)
	}
	id, err := validateUUIDArg("project knowledge base id", input.ID)
	if err != nil {
		return nil, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	sortOrder := int32(0)
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin add project knowledge base transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, err := s.scope.projectAccess(ctx, tx, projectID, true, true)
	if err != nil {
		return nil, mapWorkError("authorize add project knowledge base", ctx, err)
	}
	kb, err := s.scope.knowledgeBaseAccess(ctx, tx, knowledgeBaseID, true)
	if err != nil {
		return nil, mapWorkError("load knowledge base for project", ctx, err)
	}
	if project.WorkspaceID != nil && project.Visibility == "public" && kb.Visibility != "public" {
		return nil, ErrWorkSharedResource
	}

	now := s.now()
	binding, err := scanProjectKnowledgeBase(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_knowledge_bases (
			id, project_id, knowledge_base_id, added_by_user_id, workspace_id,
			enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $8, $8)
		ON CONFLICT (project_id, knowledge_base_id) DO UPDATE
		SET enabled = EXCLUDED.enabled,
			sort_order = EXCLUDED.sort_order,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, projectKnowledgeBaseColumns),
		id,
		project.ID,
		kb.ID,
		s.scope.userID,
		nullableStringArg(project.WorkspaceID),
		enabled,
		sortOrder,
		now,
	))
	if err != nil {
		return nil, mapWorkError("add project knowledge base", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit add project knowledge base", ctx, err)
	}
	return binding, nil
}

// Update patches one project knowledge base binding's enabled flag and sort
// order.
func (s *ProjectKnowledgeBaseStore) Update(
	ctx context.Context,
	projectID string,
	knowledgeBaseID string,
	patch UpdateProjectKnowledgeBaseInput,
) (*ProjectKnowledgeBaseRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update project knowledge base", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if projectID == "" || knowledgeBaseID == "" {
		return nil, fmt.Errorf("%w: project id and knowledge base id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin update project knowledge base transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, err := s.scope.projectAccess(ctx, tx, projectID, true, true)
	if err != nil {
		return nil, mapWorkError("authorize update project knowledge base", ctx, err)
	}
	var (
		binding     ProjectKnowledgeBaseRecord
		addedByID   sql.NullString
		workspaceID sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_knowledge_bases
		WHERE project_id = $1 AND knowledge_base_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3
		FOR UPDATE`, projectKnowledgeBaseColumns),
		project.ID, knowledgeBaseID, nullableStringArg(project.WorkspaceID),
	).Scan(
		&binding.ID,
		&binding.ProjectID,
		&binding.KnowledgeBaseID,
		&addedByID,
		&workspaceID,
		&binding.Enabled,
		&binding.SortOrder,
		&binding.AccessedAt,
		&binding.CreatedAt,
		&binding.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectKnowledgeBaseNotFound
	}
	if err != nil {
		return nil, mapWorkError("lock project knowledge base", ctx, err)
	}
	binding.AddedByUserID = nullableString(addedByID)
	binding.WorkspaceID = nullableString(workspaceID)
	if patch.Enabled.Set {
		binding.Enabled = patch.Enabled.Value
	}
	if patch.SortOrder.Set {
		binding.SortOrder = patch.SortOrder.Value
	}
	now := s.now()
	updated, err := scanProjectKnowledgeBase(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_knowledge_bases
		SET enabled = $1, sort_order = $2, updated_at = $3
		WHERE id = $4::uuid
		RETURNING %s`, projectKnowledgeBaseColumns),
		binding.Enabled, binding.SortOrder, now, binding.ID,
	))
	if err != nil {
		return nil, mapWorkError("update project knowledge base", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit update project knowledge base", ctx, err)
	}
	return updated, nil
}

// Remove deletes one knowledge base binding, leaving the knowledge base row
// intact.
func (s *ProjectKnowledgeBaseStore) Remove(
	ctx context.Context,
	projectID string,
	knowledgeBaseID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("remove project knowledge base", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if projectID == "" || knowledgeBaseID == "" {
		return false, fmt.Errorf("%w: project id and knowledge base id are required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWorkError("begin remove project knowledge base transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, err := s.scope.projectAccess(ctx, tx, projectID, true, false)
	if err != nil {
		return false, mapWorkError("authorize remove project knowledge base", ctx, err)
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_knowledge_bases
		WHERE project_id = $1 AND knowledge_base_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3`,
		project.ID, knowledgeBaseID, nullableStringArg(project.WorkspaceID),
	)
	if err != nil {
		return false, mapWorkError("remove project knowledge base", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapWorkError("remove project knowledge base rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapWorkError("commit remove project knowledge base", ctx, err)
	}
	return affected > 0, nil
}
