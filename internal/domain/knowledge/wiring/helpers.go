package wiring

import (
	"context"
	"database/sql"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func normalizeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func firstCallerAgentVisibility(
	values []store.CallerAgentVisibility,
) store.CallerAgentVisibility {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func workspaceIDPtr(workspaceID string) *string {
	if strings.TrimSpace(workspaceID) == "" {
		return nil
	}
	value := workspaceID
	return &value
}

func newDocumentStore(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility store.CallerAgentVisibility,
) *store.DocumentStore {
	return store.NewDocumentStore(db, store.DocumentStoreOptions{
		UserID:                actor.UserID,
		WorkspaceID:           workspaceIDPtr(actor.WorkspaceID),
		CallerAgentVisibility: callerAgentVisibility,
	})
}

func newKnowledgeBaseStore(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility store.CallerAgentVisibility,
) *store.KnowledgeBaseStore {
	return store.NewKnowledgeBaseStore(db, store.KnowledgeBaseStoreOptions{
		UserID:                actor.UserID,
		WorkspaceID:           workspaceIDPtr(actor.WorkspaceID),
		CallerAgentVisibility: callerAgentVisibility,
	})
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func stringPtr(value string) *string {
	copied := value
	return &copied
}

func nonEmptyStringPtr(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return copyStringPtr(value)
}
