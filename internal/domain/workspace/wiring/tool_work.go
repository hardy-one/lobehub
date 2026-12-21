package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// WorkAdapterOption customizes WorkAdapter.
type WorkAdapterOption func(*WorkAdapter)

// WithWorkClock overrides the clock used by the scoped Work store.
func WithWorkClock(now func() time.Time) WorkAdapterOption {
	return func(a *WorkAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// WorkAdapter implements tools.WorkPort over public.works/work_versions.
type WorkAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.WorkPort = (*WorkAdapter)(nil)

// NewWorkAdapter builds the real work tool port over db.
func NewWorkAdapter(db *sql.DB, opts ...WorkAdapterOption) *WorkAdapter {
	adapter := &WorkAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *WorkAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *WorkAdapter) storeFor(scope tools.Scope) (*store.WorkStore, error) {
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	return store.NewWorkStore(a.db, store.WorkStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func workMetadata(input tools.WorkCreateInput) map[string]any {
	items := make([]any, 0, len(input.Items))
	for _, item := range input.Items {
		entry := map[string]any{"image": item.Image}
		if strings.TrimSpace(item.Caption) != "" {
			entry["caption"] = item.Caption
		}
		items = append(items, entry)
	}
	metadata := map[string]any{
		"agentEditable": true,
		"imageCount":    len(items),
		"items":         items,
	}
	if len(items) == 0 {
		delete(metadata, "items")
	}
	if strings.TrimSpace(input.CoverImage) != "" {
		metadata["coverImage"] = input.CoverImage
	}
	return metadata
}

func mergeWorkMetadata(existing map[string]any, input tools.WorkUpdateInput) map[string]any {
	metadata := make(map[string]any, len(existing)+4)
	for key, value := range existing {
		metadata[key] = value
	}
	metadata["agentEditable"] = true
	if input.Items != nil {
		items := make([]any, 0, len(input.Items))
		for _, item := range input.Items {
			entry := map[string]any{"image": item.Image}
			if strings.TrimSpace(item.Caption) != "" {
				entry["caption"] = item.Caption
			}
			items = append(items, entry)
		}
		metadata["items"] = items
		metadata["imageCount"] = len(items)
	}
	if input.CoverImage != nil {
		if strings.TrimSpace(*input.CoverImage) == "" {
			delete(metadata, "coverImage")
		} else {
			metadata["coverImage"] = *input.CoverImage
		}
	}
	return metadata
}

func workSummary(rec *store.WorkRecord, fallbackTitle string) tools.WorkSummary {
	title := fallbackTitle
	if rec.Title != nil && strings.TrimSpace(*rec.Title) != "" {
		title = *rec.Title
	}
	url := ""
	if rec.URL != nil {
		url = *rec.URL
	}
	imageCount := 0
	if rec.Metadata != nil {
		if value, ok := asInt(rec.Metadata["imageCount"]); ok {
			imageCount = value
		}
	}
	workType := rec.Type
	if workType == "external" {
		workType = "link"
	}
	return tools.WorkSummary{
		WorkID:     rec.ID,
		Title:      title,
		Type:       workType,
		URL:        url,
		ImageCount: imageCount,
	}
}

func asInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err == nil {
			return int(parsed), true
		}
	}
	return 0, false
}

func workTopicMatches(scope tools.Scope, rec *store.WorkRecord) bool {
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" || rec.OriginTopicID == nil || strings.TrimSpace(*rec.OriginTopicID) == "" {
		return true
	}
	return strings.TrimSpace(*rec.OriginTopicID) == topicID
}

func (a *WorkAdapter) agentEditable(rec *store.WorkRecord) bool {
	if rec == nil || rec.Metadata == nil {
		return false
	}
	editable, _ := rec.Metadata["agentEditable"].(bool)
	return editable
}

func (a *WorkAdapter) createWorkVersion(
	ctx context.Context,
	workStore *store.WorkStore,
	scope tools.Scope,
	rec *store.WorkRecord,
	changeType, toolName string,
) error {
	metadata := rec.Metadata
	input := store.CreateWorkVersionInput{
		WorkID:          rec.ID,
		Title:           rec.Title,
		Description:     rec.Description,
		URL:             rec.URL,
		ChangeType:      changeType,
		ToolName:        toolName,
		ToolIdentifier:  tools.WorkIdentifier,
		TopicID:         workspaceStringPtr(scope.TopicID),
		MessageID:       workspaceStringPtr(scope.MessageID),
		RootOperationID: workspaceStringPtr(scope.OperationID),
		ToolCallID:      workspaceStringPtr(scope.ToolCallID),
		AgentID:         workspaceStringPtr(scope.AgentID),
		Metadata:        metadata,
	}
	if _, err := workStore.CreateVersion(ctx, input); err != nil {
		return mapWorkspaceToolError(err)
	}
	return nil
}

// CreateWork registers a collection or link Work in caller scope.
func (a *WorkAdapter) CreateWork(
	ctx context.Context,
	scope tools.Scope,
	input tools.WorkCreateInput,
) (tools.WorkSummary, error) {
	if err := a.ready(); err != nil {
		return tools.WorkSummary{}, err
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return tools.WorkSummary{}, err
	}
	workStore := store.NewWorkStore(a.db, store.WorkStoreOptions{
		UserID: userID, WorkspaceID: workspaceID, Clock: a.now,
	})
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return tools.WorkSummary{}, tools.ErrInvalidInput
	}
	description := strings.TrimSpace(input.Description)
	metadata := workMetadata(input)

	switch input.Type {
	case "collection":
		id, idErr := kernel.NewPrefixedID(kernel.NamespaceWorks)
		if idErr != nil {
			return tools.WorkSummary{}, fmt.Errorf("%w: cannot allocate work id", tools.ErrUnavailable)
		}
		workID := id.String()
		rec, createErr := workStore.Create(ctx, store.CreateWorkInput{
			ID:             workID,
			Type:           "collection",
			ResourceType:   "collection",
			ResourceID:     &workID,
			Title:          &title,
			Description:    workspaceStringPtr(description),
			ToolName:       "lobe-work",
			ToolIdentifier: tools.WorkIdentifier,
			OriginTopicID:  workspaceStringPtr(scope.TopicID),
			OriginAgentID:  workspaceStringPtr(scope.AgentID),
			Visibility:     "private",
			Metadata:       metadata,
		})
		if createErr != nil {
			return tools.WorkSummary{}, mapWorkspaceToolError(createErr)
		}
		if err := a.createWorkVersion(ctx, workStore, scope, rec, "created", "createWork"); err != nil {
			return tools.WorkSummary{}, err
		}
		return workSummary(rec, title), nil
	case "link":
		url := strings.TrimSpace(input.URL)
		if url == "" {
			return tools.WorkSummary{}, tools.ErrInvalidInput
		}
		resourceID := fmt.Sprintf("%s:%s:%s", userID, strings.TrimSpace(scope.TopicID), url)
		existing, findErr := workStore.FindByResource(ctx, "link", resourceID)
		changeType := "created"
		var rec *store.WorkRecord
		if findErr == nil && existing != nil {
			rec = existing
			changeType = "updated"
		} else if findErr != nil && !errors.Is(findErr, store.ErrWorkNotFound) {
			return tools.WorkSummary{}, mapWorkspaceToolError(findErr)
		} else {
			id, idErr := kernel.NewPrefixedID(kernel.NamespaceWorks)
			if idErr != nil {
				return tools.WorkSummary{}, fmt.Errorf("%w: cannot allocate work id", tools.ErrUnavailable)
			}
			created, createErr := workStore.Create(ctx, store.CreateWorkInput{
				ID:             id.String(),
				Type:           "link",
				ResourceType:   "link",
				ResourceID:     &resourceID,
				Title:          &title,
				Description:    workspaceStringPtr(description),
				URL:            &url,
				ToolName:       "lobe-work",
				ToolIdentifier: tools.WorkIdentifier,
				OriginTopicID:  workspaceStringPtr(scope.TopicID),
				OriginAgentID:  workspaceStringPtr(scope.AgentID),
				Visibility:     "private",
				Metadata:       metadata,
			})
			if createErr != nil {
				return tools.WorkSummary{}, mapWorkspaceToolError(createErr)
			}
			rec = created
		}
		if err := a.createWorkVersion(ctx, workStore, scope, rec, changeType, "createWork"); err != nil {
			return tools.WorkSummary{}, err
		}
		return workSummary(rec, title), nil
	default:
		return tools.WorkSummary{}, tools.ErrInvalidInput
	}
}

func (a *WorkAdapter) loadEditableWork(
	ctx context.Context,
	workStore *store.WorkStore,
	scope tools.Scope,
	workID string,
) (*store.WorkRecord, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return nil, tools.ErrInvalidInput
	}
	rec, err := workStore.FindByID(ctx, workID)
	if err != nil {
		return nil, mapWorkspaceToolError(err)
	}
	if rec == nil {
		return nil, tools.ErrNotFound
	}
	if rec.UserID != strings.TrimSpace(scope.UserID) {
		return nil, tools.ErrPermissionDenied
	}
	if !workTopicMatches(scope, rec) {
		return nil, tools.ErrNotFound
	}
	if !a.agentEditable(rec) {
		return nil, fmt.Errorf("%w: work was not created by the agent", tools.ErrFailedPrecondition)
	}
	if rec.Type != "collection" && rec.Type != "link" && rec.Type != "external" {
		return nil, fmt.Errorf("%w: only file, link and collection works are editable", tools.ErrFailedPrecondition)
	}
	return rec, nil
}

// UpdateWork appends a new version to an agent-created Work in this run.
func (a *WorkAdapter) UpdateWork(
	ctx context.Context,
	scope tools.Scope,
	input tools.WorkUpdateInput,
) (tools.WorkSummary, error) {
	if err := a.ready(); err != nil {
		return tools.WorkSummary{}, err
	}
	workStore, err := a.storeFor(scope)
	if err != nil {
		return tools.WorkSummary{}, err
	}
	rec, err := a.loadEditableWork(ctx, workStore, scope, input.WorkID)
	if err != nil {
		return tools.WorkSummary{}, err
	}
	if input.Items != nil && rec.Type != "collection" {
		return tools.WorkSummary{}, fmt.Errorf("%w: only a collection takes images", tools.ErrInvalidInput)
	}
	patch := store.WorkUpdate{}
	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if title == "" {
			return tools.WorkSummary{}, tools.ErrInvalidInput
		}
		patch.Title = store.SetOptional(&title)
	}
	if input.Description != nil {
		description := strings.TrimSpace(*input.Description)
		patch.Description = store.SetOptional(&description)
	}
	if input.Items != nil || input.CoverImage != nil {
		metadata := mergeWorkMetadata(rec.Metadata, input)
		patch.Metadata = store.SetOptional(metadata)
	}
	if !patch.Title.Set && !patch.Description.Set && !patch.Metadata.Set {
		return tools.WorkSummary{}, tools.ErrInvalidInput
	}
	updated, err := workStore.Update(ctx, rec.ID, patch)
	if err != nil {
		return tools.WorkSummary{}, mapWorkspaceToolError(err)
	}
	if err := a.createWorkVersion(ctx, workStore, scope, updated, "updated", "updateWork"); err != nil {
		return tools.WorkSummary{}, err
	}
	return workSummary(updated, ""), nil
}

// DeleteWork soft-deletes an agent-created Work that is not referenced.
func (a *WorkAdapter) DeleteWork(
	ctx context.Context,
	scope tools.Scope,
	workID string,
) (tools.WorkDeleted, error) {
	if err := a.ready(); err != nil {
		return tools.WorkDeleted{}, err
	}
	workStore, err := a.storeFor(scope)
	if err != nil {
		return tools.WorkDeleted{}, err
	}
	rec, err := a.loadEditableWork(ctx, workStore, scope, workID)
	if err != nil {
		return tools.WorkDeleted{}, err
	}
	referenced, refErr := workStore.IsReferenced(ctx, rec.ID)
	if refErr != nil {
		return tools.WorkDeleted{}, mapWorkspaceToolError(refErr)
	}
	if referenced {
		return tools.WorkDeleted{}, fmt.Errorf("%w: work is referenced by a project, goal or delivery", tools.ErrConflict)
	}
	deleted, err := workStore.SoftDelete(ctx, rec.ID)
	if err != nil {
		return tools.WorkDeleted{}, mapWorkspaceToolError(err)
	}
	if !deleted {
		return tools.WorkDeleted{}, tools.ErrNotFound
	}
	title := ""
	if rec.Title != nil {
		title = *rec.Title
	}
	return tools.WorkDeleted{WorkID: rec.ID, Title: title}, nil
}
