package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// TopicDocumentAdapter binds topic_documents to tool ports.
type TopicDocumentAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewTopicDocumentAdapter creates the topic-document association adapter.
func NewTopicDocumentAdapter(db *sql.DB) *TopicDocumentAdapter {
	return &TopicDocumentAdapter{db: db, now: time.Now}
}

func (a *TopicDocumentAdapter) storeFor(scope tools.Scope) (*store.TopicDocumentStore, error) {
	if a == nil || a.db == nil {
		return nil, fmt.Errorf("%w: conversation database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewTopicDocumentStore(a.db, store.TopicDocumentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

// Associate links documentID to topicID in caller scope.
func (a *TopicDocumentAdapter) Associate(
	ctx context.Context,
	scope tools.Scope,
	documentID, topicID string,
) error {
	topicStore, err := a.storeFor(scope)
	if err != nil {
		return err
	}
	if _, err := topicStore.Associate(ctx, documentID, topicID); err != nil {
		return mapConversationToolError(err)
	}
	return nil
}

// ListByTopic lists documents associated with topicID, optionally filtered by
// core file-type kind.
func (a *TopicDocumentAdapter) ListByTopic(
	ctx context.Context,
	scope tools.Scope,
	topicID string,
	filterType *string,
) ([]*store.TopicDocumentRecord, error) {
	topicStore, err := a.storeFor(scope)
	if err != nil {
		return nil, err
	}
	items, err := topicStore.FindByTopicID(ctx, topicID, filterType)
	if err != nil {
		return nil, mapConversationToolError(err)
	}
	return items, nil
}

// ProjectTopicAdapter reads and updates project runner state on topics.
type ProjectTopicAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewProjectTopicAdapter creates the topic adapter for builtin-project.
func NewProjectTopicAdapter(db *sql.DB) *ProjectTopicAdapter {
	return &ProjectTopicAdapter{db: db, now: time.Now}
}

func (a *ProjectTopicAdapter) storeFor(scope tools.Scope) (*store.TopicStore, error) {
	if a == nil || a.db == nil {
		return nil, fmt.Errorf("%w: conversation database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewTopicStore(a.db, store.TopicStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func (a *ProjectTopicAdapter) loadTopic(
	ctx context.Context,
	scope tools.Scope,
	topicID string,
) (*store.TopicRecord, error) {
	topicStore, err := a.storeFor(scope)
	if err != nil {
		return nil, err
	}
	rec, err := topicStore.FindByID(ctx, strings.TrimSpace(topicID))
	if err != nil {
		return nil, mapConversationToolError(err)
	}
	if rec == nil {
		return nil, tools.ErrNotFound
	}
	return rec, nil
}

// TopicProjectID returns the topic's bound project id (empty when unset).
func (a *ProjectTopicAdapter) TopicProjectID(
	ctx context.Context,
	scope tools.Scope,
	topicID string,
) (string, error) {
	rec, err := a.loadTopic(ctx, scope, topicID)
	if err != nil {
		return "", err
	}
	if rec.ProjectID == nil {
		return "", nil
	}
	return strings.TrimSpace(*rec.ProjectID), nil
}

// TopicWorkingDirectoryID returns the topic's current project directory id.
func (a *ProjectTopicAdapter) TopicWorkingDirectoryID(
	ctx context.Context,
	scope tools.Scope,
	topicID string,
) (*string, error) {
	rec, err := a.loadTopic(ctx, scope, topicID)
	if err != nil {
		return nil, err
	}
	if rec.ProjectWorkingDirectoryID == nil || strings.TrimSpace(*rec.ProjectWorkingDirectoryID) == "" {
		return nil, nil
	}
	value := strings.TrimSpace(*rec.ProjectWorkingDirectoryID)
	return &value, nil
}

// TopicMetadata returns the topic metadata map.
func (a *ProjectTopicAdapter) TopicMetadata(
	ctx context.Context,
	scope tools.Scope,
	topicID string,
) (map[string]any, error) {
	rec, err := a.loadTopic(ctx, scope, topicID)
	if err != nil {
		return nil, err
	}
	return rec.Metadata, nil
}

// RequestWorkingDirectoryMove records a pending runner switch for the topic.
func (a *ProjectTopicAdapter) RequestWorkingDirectoryMove(
	ctx context.Context,
	scope tools.Scope,
	topicID, directoryID string,
) error {
	topicStore, err := a.storeFor(scope)
	if err != nil {
		return err
	}
	rec, err := topicStore.UpdateMetadata(ctx, strings.TrimSpace(topicID), map[string]any{
		"pendingProjectWorkingDirectoryId": directoryID,
	})
	if err != nil {
		return mapConversationToolError(err)
	}
	if rec == nil {
		return tools.ErrNotFound
	}
	return nil
}

// RequestPersonalDeviceMove records a pending conversation-local device move.
func (a *ProjectTopicAdapter) RequestPersonalDeviceMove(
	ctx context.Context,
	scope tools.Scope,
	topicID, deviceID, path string,
) error {
	topicStore, err := a.storeFor(scope)
	if err != nil {
		return err
	}
	rec, err := topicStore.UpdateMetadata(ctx, strings.TrimSpace(topicID), map[string]any{
		"pendingPersonalDeviceMove": map[string]any{
			"deviceId": deviceID,
			"path":     path,
		},
	})
	if err != nil {
		return mapConversationToolError(err)
	}
	if rec == nil {
		return tools.ErrNotFound
	}
	return nil
}
