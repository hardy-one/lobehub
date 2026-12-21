// Package wiring binds the agent domain's stores and application services to
// the in-process builtin tool ports.
package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

func actorFromScope(scope tools.Scope) (app.Actor, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return app.Actor{}, tools.ErrPermissionDenied
	}
	return app.Actor{
		UserID:      userID,
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
	}, nil
}

func agentStoreFor(db *sql.DB, scope tools.Scope, now func() time.Time) (*store.AgentStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewAgentStore(db, store.AgentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       now,
	}), nil
}

func agentDocumentStoreFor(
	db *sql.DB,
	scope tools.Scope,
	now func() time.Time,
) (*store.AgentDocumentStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewAgentDocumentStore(db, store.AgentDocumentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       now,
	}), nil
}

func requireAgentScopeAccess(
	ctx context.Context,
	db *sql.DB,
	scope tools.Scope,
	write bool,
) error {
	if db == nil {
		return fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return tools.ErrPermissionDenied
	}
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		return nil
	}
	role, err := store.NewMembershipStore(db).ActiveRole(ctx, workspaceID, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotMember) {
			return tools.ErrPermissionDenied
		}
		return mapAgentToolError(err)
	}
	if write && !core.CanWriteWorkspace(role) {
		return tools.ErrPermissionDenied
	}
	return nil
}

func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	value, _ := args[key].(string)
	return strings.TrimSpace(value)
}

func mapAgentToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, store.ErrNilDB) {
		return fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	if kind, ok := app.ErrorKindOf(err); ok {
		switch kind {
		case app.ErrorKindBadRequest:
			return fmt.Errorf("%w: invalid agent input", tools.ErrInvalidInput)
		case app.ErrorKindUnauthenticated:
			return fmt.Errorf("%w: authentication is required", tools.ErrPermissionDenied)
		case app.ErrorKindForbidden:
			return fmt.Errorf("%w: agent operation is not permitted", tools.ErrPermissionDenied)
		case app.ErrorKindNotFound:
			return fmt.Errorf("%w: agent resource not found", tools.ErrNotFound)
		case app.ErrorKindConflict:
			return fmt.Errorf("%w: agent resource conflict", tools.ErrConflict)
		case app.ErrorKindFailedPrecondition:
			return fmt.Errorf("%w: agent operation is not available in the current state", tools.ErrFailedPrecondition)
		case app.ErrorKindUnavailable:
			return fmt.Errorf("%w: agent dependency is unavailable", tools.ErrUnavailable)
		default:
			return err
		}
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return fmt.Errorf("%w: invalid agent input", tools.ErrInvalidInput)
	case errors.Is(err, store.ErrNotMember), errors.Is(err, store.ErrScopeMismatch):
		return fmt.Errorf("%w: agent operation is not permitted", tools.ErrPermissionDenied)
	case errors.Is(err, store.ErrAgentOwnedGroup), errors.Is(err, store.ErrAgentSharedTransfer):
		return fmt.Errorf("%w: agent operation is not available in the current state", tools.ErrFailedPrecondition)
	case errors.Is(err, store.ErrTransferRequestPending):
		return fmt.Errorf("%w: agent resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrTransferRequestNotFound):
		return fmt.Errorf("%w: agent resource not found", tools.ErrNotFound)
	case errors.Is(err, store.ErrTransferRequestNotPending),
		errors.Is(err, store.ErrTransferRequestExpired),
		errors.Is(err, store.ErrTransferRequestStale):
		return fmt.Errorf("%w: agent operation is not available in the current state", tools.ErrFailedPrecondition)
	case errors.Is(err, store.ErrConflict),
		errors.Is(err, store.ErrAgentIDConflict),
		errors.Is(err, store.ErrAgentSlugConflict),
		errors.Is(err, store.ErrDocumentBindingConflict),
		errors.Is(err, store.ErrAgentTransferInProgress),
		errors.Is(err, store.ErrAgentCopyInProgress),
		errors.Is(err, store.ErrAccountRoutingConflict),
		errors.Is(err, store.ErrAccountAgentConflict),
		errors.Is(err, store.ErrLabelNameConflict),
		errors.Is(err, store.ErrShareSlugConflict),
		errors.Is(err, store.ErrOperationConflict),
		errors.Is(err, store.ErrHistoryJobAssociationConflict):
		return fmt.Errorf("%w: agent resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrNotFound),
		errors.Is(err, store.ErrReferenceViolation),
		errors.Is(err, store.ErrLabelNotFound):
		return fmt.Errorf("%w: agent resource not found", tools.ErrNotFound)
	default:
		return err
	}
}

func normalizeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func agentScopeReady(scope tools.Scope) (userID string, workspaceID string, err error) {
	userID = strings.TrimSpace(scope.UserID)
	if userID == "" {
		return "", "", tools.ErrPermissionDenied
	}
	workspaceID = strings.TrimSpace(scope.WorkspaceID)
	return userID, workspaceID, nil
}

func requireActiveWorkspaceMember(
	ctx context.Context,
	db *sql.DB,
	workspaceID, userID string,
) error {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" {
		return nil
	}
	var one int
	err := db.QueryRowContext(ctx, `
		SELECT 1 FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return tools.ErrPermissionDenied
	}
	if err != nil {
		return mapDBError("check workspace member", ctx, err)
	}
	return nil
}

func mapDBError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, sql.ErrNoRows) {
		return tools.ErrNotFound
	}
	return fmt.Errorf("agent/wiring: %s: %w", op, tools.ErrUnavailable)
}

type operationRow struct {
	ID                string
	UserID            string
	WorkspaceID       *string
	ParentOperationID *string
	TaskID            *string
	TopicID           *string
	AgentID           *string
	Status            string
	Metadata          map[string]any
}

func loadOperation(
	ctx context.Context,
	db *sql.DB,
	scope tools.Scope,
	operationID string,
) (*operationRow, error) {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return nil, err
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	if err := requireActiveWorkspaceMember(ctx, db, workspaceID, userID); err != nil {
		return nil, err
	}
	query := `SELECT id, user_id, workspace_id, parent_operation_id, task_id,
		topic_id, agent_id, status, metadata
		FROM agent_operations
		WHERE id = $1 AND user_id = $2`
	args := []any{operationID, userID}
	if workspaceID == "" {
		query += ` AND workspace_id IS NULL`
	} else {
		query += ` AND workspace_id = $3`
		args = append(args, workspaceID)
	}
	query += ` LIMIT 1`
	var (
		row         operationRow
		workspace   sql.NullString
		parent      sql.NullString
		task        sql.NullString
		topic       sql.NullString
		agent       sql.NullString
		metadataRaw []byte
	)
	err = db.QueryRowContext(ctx, query, args...).Scan(
		&row.ID, &row.UserID, &workspace, &parent, &task, &topic, &agent,
		&row.Status, &metadataRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, tools.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("load operation", ctx, err)
	}
	row.WorkspaceID = nullableString(workspace)
	row.ParentOperationID = nullableString(parent)
	row.TaskID = nullableString(task)
	row.TopicID = nullableString(topic)
	row.AgentID = nullableString(agent)
	if len(metadataRaw) > 0 {
		var value any
		if decodeErr := json.Unmarshal(metadataRaw, &value); decodeErr == nil {
			if object, ok := value.(map[string]any); ok {
				row.Metadata = object
			}
		}
	}
	if row.Metadata == nil {
		row.Metadata = map[string]any{}
	}
	return &row, nil
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func stringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func updateOperationMetadata(
	ctx context.Context,
	db *sql.DB,
	scope tools.Scope,
	operationID string,
	mutate func(metadata map[string]any) error,
) (map[string]any, error) {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return nil, err
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	if err := requireActiveWorkspaceMember(ctx, db, workspaceID, userID); err != nil {
		return nil, err
	}
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin metadata update", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var metadataRaw []byte
	err = tx.QueryRowContext(ctx, `
		SELECT metadata FROM agent_operations
		WHERE id = $1 AND user_id = $2 AND workspace_id IS NOT DISTINCT FROM $3
		FOR UPDATE`, operationID, userID, workspaceArg).Scan(&metadataRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, tools.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("lock operation metadata", ctx, err)
	}
	metadata := map[string]any{}
	if len(metadataRaw) > 0 {
		var value any
		if decodeErr := json.Unmarshal(metadataRaw, &value); decodeErr != nil {
			return nil, tools.ErrFailedPrecondition
		}
		if object, ok := value.(map[string]any); ok {
			metadata = object
		}
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	if err := mutate(metadata); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, tools.ErrInvalidInput
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE agent_operations SET metadata = $4::jsonb, updated_at = $5
		WHERE id = $1 AND user_id = $2 AND workspace_id IS NOT DISTINCT FROM $3`,
		operationID, userID, workspaceArg, string(encoded), time.Now().UTC(),
	); err != nil {
		return nil, mapDBError("update operation metadata", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit operation metadata", ctx, err)
	}
	return metadata, nil
}

func mapAnySlice(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []string:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, item)
		}
		return out
	default:
		return []any{}
	}
}
