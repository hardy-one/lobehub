package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

var _ app.DocumentWorkRegistrar = (*DocumentWorkRegistrar)(nil)

const (
	documentWorkToolIdentifier = "lobehub-document"
	workDescriptionPreviewMax  = 120
	maxWorkVersionRetries      = 5
)

// DocumentWorkRegistrar credits a document write to an owned running agent
// operation as a document Work version. It replaces registerRunDocumentWork +
// WorkModel.registerDocument from the baseline for the document write path.
//
// The adapter is immutable and safe for concurrent use. Every method is
// best-effort from the caller's point of view: a missing/not-running operation,
// a document outside the caller's scope or a Work bookkeeping error never
// fails the document write.
type DocumentWorkRegistrar struct {
	db *sql.DB
}

type workQueryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewDocumentWorkRegistrar builds the real-PG document Work registrar.
func NewDocumentWorkRegistrar(db *sql.DB) *DocumentWorkRegistrar {
	return &DocumentWorkRegistrar{db: db}
}

type ownedOperation struct {
	ID                string
	AgentID           *string
	TopicID           *string
	Status            string
	ParentOperationID *string
}

type workDocumentSnapshot struct {
	ID          string
	UserID      string
	Visibility  string
	Title       *string
	Filename    *string
	Description *string
	Content     *string
}

// RegisterDocumentWork mirrors registerRunDocumentWork + WorkModel.registerDocument:
//   - only an owned running operation can claim the document;
//   - the root operation is resolved through parent_operation_id;
//   - the backing document must be visible in the caller's ordinary scope;
//   - one immutable Work version is appended and the Work current projection
//     is updated in the same transaction.
func (r *DocumentWorkRegistrar) RegisterDocumentWork(
	ctx context.Context,
	params app.DocumentWorkRegistrationParams,
) error {
	if r == nil || r.db == nil {
		return store.ErrNilDB
	}
	if params.OperationID == "" || params.DocumentID == "" || params.Actor.UserID == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	for attempt := 0; attempt < maxWorkVersionRetries; attempt++ {
		err := r.registerOnce(ctx, params)
		if err == nil {
			return nil
		}
		if !isUniqueViolation(err) || attempt == maxWorkVersionRetries-1 {
			return err
		}
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (r *DocumentWorkRegistrar) registerOnce(
	ctx context.Context,
	params app.DocumentWorkRegistrationParams,
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	operation, err := findOwnedOperation(ctx, tx, params.Actor, params.OperationID)
	if err != nil {
		return err
	}
	if operation == nil || operation.Status != "running" {
		return nil
	}

	root, err := resolveRootOperation(ctx, tx, params.Actor, operation)
	if err != nil {
		return err
	}

	doc, err := findWorkDocument(ctx, tx, params.Actor, params.DocumentID)
	if err != nil {
		return err
	}
	if doc == nil {
		return nil
	}

	changeType := strings.TrimSpace(params.ChangeType)
	if changeType == "" {
		changeType = "updated"
	}
	toolName := strings.TrimSpace(params.ToolName)
	if toolName == "" {
		toolName = "updateDocument"
	}
	toolIdentifier := strings.TrimSpace(params.ToolIdentifier)
	if toolIdentifier == "" {
		toolIdentifier = documentWorkToolIdentifier
	}

	now := time.Now().UTC()
	description := workDescriptionPreview(doc.Description)
	if description == nil {
		description = workDescriptionPreview(doc.Content)
	}
	workspaceArg := workspaceIDPtr(params.Actor.WorkspaceID)
	workID, err := kernel.NewPrefixedIDSize(kernel.NamespaceWorks, 12)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO works (
			id, type, resource_type, resource_id, title, description, identifier,
			tool_name, tool_identifier, origin_topic_id, origin_agent_id,
			user_id, workspace_id, visibility, created_at, updated_at
		) VALUES (
			$1, 'document', 'document', $2, $3, $4, $5,
			$6, $7, $8, $9, $10, $11, $12, $13, $13
		) ON CONFLICT DO NOTHING`,
		workID.String(),
		doc.ID,
		doc.Title,
		description,
		doc.Filename,
		toolName,
		toolIdentifier,
		root.TopicID,
		root.AgentID,
		doc.UserID,
		workspaceArg,
		doc.Visibility,
		now,
	)
	if err != nil {
		return err
	}

	lockedWorkID, err := lockDocumentWork(ctx, tx, params.Actor, doc.ID)
	if err != nil {
		return err
	}
	if lockedWorkID == "" {
		return fmt.Errorf("knowledge/wiring: document Work %s was not resolved", doc.ID)
	}

	var nextVersion int32
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0) + 1
		FROM work_versions
		WHERE work_id = $1`, lockedWorkID).Scan(&nextVersion); err != nil {
		return err
	}

	var versionID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO work_versions (
			work_id, version, title, description, content, identifier, status, url,
			change_type, tool_name, tool_identifier, topic_id, root_operation_id,
			agent_id, created_at
		) VALUES (
			$1, $2, $3, $4, NULL, $5, NULL, NULL,
			$6, $7, $8, $9, $10, $11, $12
		) RETURNING id::text`,
		lockedWorkID,
		nextVersion,
		doc.Title,
		description,
		doc.Filename,
		changeType,
		toolName,
		toolIdentifier,
		root.TopicID,
		root.ID,
		root.AgentID,
		now,
	).Scan(&versionID)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE works
		SET current_version_id = $1::uuid,
			title = $2,
			description = $3,
			identifier = $4,
			status = NULL,
			url = NULL,
			tool_name = $5,
			tool_identifier = $6,
			user_id = $7,
			visibility = $8,
			updated_at = $9
		WHERE id = $10`,
		versionID,
		doc.Title,
		description,
		doc.Filename,
		toolName,
		toolIdentifier,
		doc.UserID,
		doc.Visibility,
		now,
		lockedWorkID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func findOwnedOperation(
	ctx context.Context,
	q workQueryer,
	actor app.Actor,
	operationID string,
) (*ownedOperation, error) {
	args := []any{operationID}
	var scopeSQL string
	if actor.WorkspaceID != "" {
		args = append(args, actor.WorkspaceID)
		scopeSQL = fmt.Sprintf("workspace_id = $%d", len(args))
	} else {
		args = append(args, actor.UserID)
		scopeSQL = fmt.Sprintf("user_id = $%d AND workspace_id IS NULL", len(args))
	}
	query := fmt.Sprintf(`
		SELECT id, agent_id, topic_id, status, parent_operation_id
		FROM agent_operations
		WHERE id = $1 AND (%s)
			AND NOT EXISTS (
				SELECT 1 FROM topics
				WHERE topics.id = agent_operations.topic_id
					AND topics.sender_id IS NOT NULL
			)
		LIMIT 1`, scopeSQL)

	var (
		op       ownedOperation
		agentID  sql.NullString
		topicID  sql.NullString
		parentID sql.NullString
	)
	err := q.QueryRowContext(ctx, query, args...).Scan(
		&op.ID, &agentID, &topicID, &op.Status, &parentID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	op.AgentID = nullableStringPtr(agentID)
	op.TopicID = nullableStringPtr(topicID)
	op.ParentOperationID = nullableStringPtr(parentID)
	return &op, nil
}

func resolveRootOperation(
	ctx context.Context,
	q workQueryer,
	actor app.Actor,
	operation *ownedOperation,
) (*ownedOperation, error) {
	root := operation
	visited := map[string]struct{}{}
	for root.ParentOperationID != nil && *root.ParentOperationID != "" {
		if _, ok := visited[root.ID]; ok {
			return nil, fmt.Errorf("knowledge/wiring: invalid operation ancestry")
		}
		visited[root.ID] = struct{}{}
		parent, err := findOwnedOperation(ctx, q, actor, *root.ParentOperationID)
		if err != nil {
			return nil, err
		}
		if parent == nil {
			return nil, fmt.Errorf("knowledge/wiring: operation ancestry is not accessible")
		}
		root = parent
	}
	return root, nil
}

func findWorkDocument(
	ctx context.Context,
	q workQueryer,
	actor app.Actor,
	documentID string,
) (*workDocumentSnapshot, error) {
	args := []any{documentID}
	var scopeSQL string
	if actor.WorkspaceID != "" {
		args = append(args, actor.WorkspaceID, actor.UserID)
		scopeSQL = fmt.Sprintf(
			"workspace_id = $2 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $3))",
		)
	} else {
		args = append(args, actor.UserID)
		scopeSQL = "workspace_id IS NULL AND user_id = $2"
	}
	query := fmt.Sprintf(`
		SELECT id, user_id, visibility, title, filename, description, content
		FROM documents
		WHERE id = $1 AND (%s)
			AND is_deleted IS NOT TRUE
			AND NOT COALESCE(metadata ? 'agentShare', false)
		LIMIT 1`, scopeSQL)

	var (
		doc         workDocumentSnapshot
		title       sql.NullString
		filename    sql.NullString
		description sql.NullString
		content     sql.NullString
	)
	err := q.QueryRowContext(ctx, query, args...).Scan(
		&doc.ID, &doc.UserID, &doc.Visibility,
		&title, &filename, &description, &content,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	doc.Title = nullableStringPtr(title)
	doc.Filename = nullableStringPtr(filename)
	doc.Description = nullableStringPtr(description)
	doc.Content = nullableStringPtr(content)
	return &doc, nil
}

func lockDocumentWork(
	ctx context.Context,
	q workQueryer,
	actor app.Actor,
	documentID string,
) (string, error) {
	args := []any{documentID}
	var scopeSQL string
	if actor.WorkspaceID != "" {
		args = append(args, actor.WorkspaceID, actor.UserID, actor.UserID)
		scopeSQL = `workspace_id = $2
			AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $3))
			AND (
				user_id = $4 OR EXISTS (
					SELECT 1 FROM documents d
					WHERE d.id = works.resource_id
						AND (d.visibility = 'public' OR d.user_id = $4)
				)
			)`
	} else {
		args = append(args, actor.UserID)
		scopeSQL = "workspace_id IS NULL AND user_id = $2"
	}
	query := fmt.Sprintf(`
		SELECT id FROM works
		WHERE resource_type = 'document' AND resource_id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
			AND NOT COALESCE(metadata ? 'agentShare', false)
		ORDER BY created_at ASC, id ASC
		LIMIT 1
		FOR UPDATE`, scopeSQL)
	var workID string
	err := q.QueryRowContext(ctx, query, args...).Scan(&workID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return workID, nil
}

func workDescriptionPreview(value *string) *string {
	if value == nil {
		return nil
	}
	normalized := strings.Join(strings.Fields(*value), " ")
	if normalized == "" {
		return nil
	}
	if utf16Length(normalized) <= workDescriptionPreviewMax {
		return &normalized
	}
	trimmed := truncateUTF16(normalized, workDescriptionPreviewMax) + "..."
	return &trimmed
}

func utf16Length(value string) int {
	length := 0
	for _, r := range value {
		if r > 0xffff {
			length += 2
		} else {
			length++
		}
	}
	return length
}

func truncateUTF16(value string, max int) string {
	length := 0
	for index, r := range value {
		units := 1
		if r > 0xffff {
			units = 2
		}
		if length+units > max {
			return value[:index]
		}
		length += units
	}
	return value
}

func nullableStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}
