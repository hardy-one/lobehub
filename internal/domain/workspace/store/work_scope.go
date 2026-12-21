package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// workScope is the per-request workspace/personal boundary shared by the Work,
// WorkVersion, ProjectWork and ProjectKnowledgeBase stores.
type workScope struct {
	userID      string
	workspaceID string
}

func newWorkScope(userID string, workspaceID *string) workScope {
	normalized := ""
	if workspaceID != nil {
		normalized = strings.TrimSpace(*workspaceID)
	}
	return workScope{
		userID:      strings.TrimSpace(userID),
		workspaceID: normalized,
	}
}

// authorize enforces the bounded context's member/editor boundary. Personal
// scopes have no workspace membership table and only require a caller user id.
func (s workScope) authorize(ctx context.Context, q queryRower, write bool) error {
	if s.userID == "" {
		return fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	if s.workspaceID == "" {
		return nil
	}
	if write {
		return requireActiveEditor(ctx, q, s.workspaceID, s.userID)
	}
	return requireActiveMember(ctx, q, s.workspaceID, s.userID)
}

type workSQLBuilder struct {
	args []any
}

func (b *workSQLBuilder) bind(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

// ownershipSQL builds the scope + visibility predicate for works. live adds
// the recycle-bin exclusion; non-live is used only by restore/purge so the
// same visibility boundary still hides another user's private Works.
func (s workScope) ownershipSQL(b *workSQLBuilder, alias string, live bool) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	userArg := b.bind(s.userID)
	var clause string
	if s.workspaceID != "" {
		wsArg := b.bind(s.workspaceID)
		clause = fmt.Sprintf(
			"%sworkspace_id = %s AND (%svisibility <> 'private' OR %suser_id = %s)",
			prefix, wsArg, prefix, prefix, userArg,
		)
	} else {
		clause = fmt.Sprintf(
			"%sworkspace_id IS NULL AND %suser_id = %s",
			prefix, prefix, userArg,
		)
	}
	if live {
		return fmt.Sprintf(
			"(%s AND %sis_deleted IS NOT TRUE AND %sdeleted_at IS NULL)",
			clause, prefix, prefix,
		)
	}
	return "(" + clause + ")"
}

func (s workScope) findWork(
	ctx context.Context,
	q queryRower,
	id string,
	includeTrashed bool,
	lock bool,
) (*WorkRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	b := &workSQLBuilder{}
	where := s.ownershipSQL(b, "", !includeTrashed)
	idArg := b.bind(id)
	query := fmt.Sprintf(
		`SELECT %s FROM works WHERE id = %s AND %s LIMIT 1`,
		workColumns, idArg, where,
	)
	if lock {
		query += ` FOR UPDATE`
	}
	rec, err := scanWork(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

type workProjectInfo struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Visibility  string
}

// projectAccess resolves one project visible in the caller's scope. The
// workspace/personal scope is enforced in SQL; private projects stay visible
// to their creator and active project members. Writes reject a project member
// whose role is viewer.
func (s workScope) projectAccess(
	ctx context.Context,
	q queryRower,
	projectID string,
	write bool,
	lock bool,
) (*workProjectInfo, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	if err := s.authorize(ctx, q, write); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	var query string
	if s.workspaceID != "" {
		idArg := b.bind(projectID)
		wsArg := b.bind(s.workspaceID)
		query = fmt.Sprintf(`
			SELECT id, user_id, workspace_id, visibility
			FROM projects
			WHERE id = %s AND workspace_id = %s
				AND is_deleted IS NOT TRUE AND deleted_at IS NULL
			LIMIT 1`, idArg, wsArg)
	} else {
		idArg := b.bind(projectID)
		userArg := b.bind(s.userID)
		query = fmt.Sprintf(`
			SELECT id, user_id, workspace_id, visibility
			FROM projects
			WHERE id = %s AND workspace_id IS NULL AND user_id = %s
				AND is_deleted IS NOT TRUE AND deleted_at IS NULL
			LIMIT 1`, idArg, userArg)
	}
	if lock {
		query += ` FOR UPDATE`
	}
	var (
		project     workProjectInfo
		workspaceID sql.NullString
	)
	err := q.QueryRowContext(ctx, query, b.args...).Scan(
		&project.ID, &project.UserID, &workspaceID, &project.Visibility,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWorkProjectNotFound
	}
	if err != nil {
		return nil, err
	}
	project.WorkspaceID = nullableString(workspaceID)

	isMember := false
	projectRole := ""
	if s.workspaceID != "" {
		var role sql.NullString
		memberErr := q.QueryRowContext(ctx, `
			SELECT role FROM project_members
			WHERE project_id = $1 AND workspace_id = $2 AND user_id = $3
			LIMIT 1`,
			project.ID, s.workspaceID, s.userID,
		).Scan(&role)
		if memberErr != nil && !errors.Is(memberErr, sql.ErrNoRows) {
			return nil, memberErr
		}
		if memberErr == nil && role.Valid {
			isMember = true
			projectRole = role.String
		}
	}
	if project.Visibility == "private" && project.UserID != s.userID && !isMember {
		return nil, ErrWorkProjectNotFound
	}
	if write && isMember && projectRole == core.RoleViewer {
		return nil, fmt.Errorf("%w: project viewer cannot modify project resources", ErrPermissionDenied)
	}
	return &project, nil
}

// knowledgeBaseReadableSQL builds the scope + visibility + user-registry
// predicate for knowledge_bases joined under alias (default "kb"). It also
// excludes deleted rows and libraries dedicated to an agent or project.
func (s workScope) knowledgeBaseReadableSQL(b *workSQLBuilder, alias string) string {
	if alias == "" {
		alias = "kb"
	}
	prefix := alias + "."
	userArg := b.bind(s.userID)
	var scopeClause string
	if s.workspaceID != "" {
		wsArg := b.bind(s.workspaceID)
		scopeClause = fmt.Sprintf(
			"%sworkspace_id = %s AND (%svisibility <> 'private' OR %suser_id = %s)",
			prefix, wsArg, prefix, prefix, userArg,
		)
	} else {
		scopeClause = fmt.Sprintf(
			"%sworkspace_id IS NULL AND %suser_id = %s",
			prefix, prefix, userArg,
		)
	}
	return fmt.Sprintf(
		"(%s AND %sis_deleted IS NOT TRUE AND %sdeleted_at IS NULL "+
			"AND (%stype IS NULL OR %stype NOT IN ('agent', 'project')))",
		scopeClause, prefix, prefix, prefix, prefix,
	)
}

type workKnowledgeBaseInfo struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Visibility  string
	Type        *string
}

func (s workScope) knowledgeBaseAccess(
	ctx context.Context,
	q queryRower,
	knowledgeBaseID string,
	lock bool,
) (*workKnowledgeBaseInfo, error) {
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if knowledgeBaseID == "" {
		return nil, fmt.Errorf("%w: knowledge base id is required", ErrInvalidInput)
	}
	if err := s.authorize(ctx, q, false); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	readable := s.knowledgeBaseReadableSQL(b, "kb")
	idArg := b.bind(knowledgeBaseID)
	query := fmt.Sprintf(`
		SELECT kb.id, kb.user_id, kb.workspace_id, kb.visibility, kb.type
		FROM knowledge_bases kb
		WHERE kb.id = %s AND %s
		LIMIT 1`, idArg, readable)
	if lock {
		query += ` FOR SHARE OF kb`
	}
	var (
		info        workKnowledgeBaseInfo
		workspaceID sql.NullString
		kbType      sql.NullString
	)
	err := q.QueryRowContext(ctx, query, b.args...).Scan(
		&info.ID, &info.UserID, &workspaceID, &info.Visibility, &kbType,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWorkKnowledgeBaseNotFound
	}
	if err != nil {
		return nil, err
	}
	info.WorkspaceID = nullableString(workspaceID)
	info.Type = nullableString(kbType)
	return &info, nil
}

func encodeWorkCursor(rec *WorkRecord) string {
	return rec.UpdatedAt.UTC().Format(time.RFC3339Nano) + "|" + rec.ID
}

func decodeWorkCursor(cursor string) (time.Time, string, bool) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return time.Time{}, "", false
	}
	separator := strings.LastIndex(cursor, "|")
	if separator <= 0 || separator == len(cursor)-1 {
		return time.Time{}, "", false
	}
	parsed, err := time.Parse(time.RFC3339Nano, cursor[:separator])
	if err != nil {
		return time.Time{}, "", false
	}
	return parsed, cursor[separator+1:], true
}

func optionalJSONObjectArg(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := encodeJSONObject(value)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func validateUUIDArg(op, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %s must be a valid uuid", ErrInvalidInput, op)
	}
	return parsed.String(), nil
}

func trimCreateString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func isUniqueViolationError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isKnownWorkStoreError(err error) bool {
	return errors.Is(err, ErrInvalidInput) ||
		errors.Is(err, ErrPermissionDenied) ||
		errors.Is(err, ErrReferenceViolation) ||
		errors.Is(err, ErrConflict) ||
		errors.Is(err, ErrWorkNotFound) ||
		errors.Is(err, ErrWorkIDConflict) ||
		errors.Is(err, ErrWorkResourceConflict) ||
		errors.Is(err, ErrWorkVersionNotFound) ||
		errors.Is(err, ErrWorkVersionConflict) ||
		errors.Is(err, ErrWorkVersionCurrent) ||
		errors.Is(err, ErrWorkProjectNotFound) ||
		errors.Is(err, ErrWorkKnowledgeBaseNotFound) ||
		errors.Is(err, ErrWorkSharedResource) ||
		errors.Is(err, ErrWorkReferenced) ||
		errors.Is(err, ErrProjectWorkNotFound) ||
		errors.Is(err, ErrProjectWorkConflict) ||
		errors.Is(err, ErrProjectKnowledgeBaseNotFound) ||
		errors.Is(err, ErrProjectKnowledgeBaseConflict)
}

func mapWorkError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if isKnownWorkStoreError(err) {
		return err
	}
	return mapDBError(op, ctx, err)
}
