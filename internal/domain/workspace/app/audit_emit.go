package app

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// EmitWorkspaceAudit is the shared app-layer helper that appends one audit
// event through the reusable AuditLogWriter port. Workspace and actor identity
// are bound from verified values, never from request metadata. Personal
// (workspace-less) scopes have no audit log and are a no-op.
func EmitWorkspaceAudit(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	workspaceID string,
	userID string,
	action string,
	resourceType string,
	resourceID string,
	metadata map[string]any,
) error {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return nil
	}
	if now == nil {
		now = time.Now
	}
	var writer workspace.AuditLogWriter = store.NewAuditLogStore(db, store.AuditLogStoreOptions{
		UserID:      strings.TrimSpace(userID),
		WorkspaceID: &ws,
		Clock:       now,
	})
	input := workspace.AuditLogAppend{
		Action:   action,
		Metadata: metadata,
	}
	if value := strings.TrimSpace(resourceType); value != "" {
		input.ResourceType = &value
	}
	if value := strings.TrimSpace(resourceID); value != "" {
		input.ResourceID = &value
	}
	_, err := writer.AppendAuditLog(ctx, input)
	return err
}

func emitActorAudit(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	actor Actor,
	action string,
	resourceType string,
	resourceID string,
	metadata map[string]any,
) error {
	return EmitWorkspaceAudit(
		ctx, db, now, actor.WorkspaceID, actor.UserID,
		action, resourceType, resourceID, metadata,
	)
}

func optionalStringValue(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}
