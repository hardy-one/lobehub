package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

const (
	planDocumentFileType = "agent/plan"
	planDocumentSource   = "lobe-agent:"
)

// PlanRecord is the document-backed plan projection consumed by lobe-agent.
type PlanRecord struct {
	ID          string
	Title       string
	Description string
	Content     string
	Metadata    map[string]any
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// PlanDocumentAdapter persists lobe-agent plan documents in public.documents.
type PlanDocumentAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewPlanDocumentAdapter creates the plan document adapter.
func NewPlanDocumentAdapter(db *sql.DB, opts ...PlanAdapterOption) *PlanDocumentAdapter {
	adapter := &PlanDocumentAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

// PlanAdapterOption customizes PlanDocumentAdapter.
type PlanAdapterOption func(*PlanDocumentAdapter)

// WithPlanClock overrides the clock used for plan documents.
func WithPlanClock(now func() time.Time) PlanAdapterOption {
	return func(a *PlanDocumentAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

func (a *PlanDocumentAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: knowledge database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func planDocumentStore(db *sql.DB, scope tools.Scope, now func() time.Time) (*store.DocumentStore, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if trimmed := strings.TrimSpace(scope.WorkspaceID); trimmed != "" {
		workspaceID = &trimmed
	}
	return store.NewDocumentStore(db, store.DocumentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
	}), nil
}

func planFromRecord(rec *store.DocumentRecord) *PlanRecord {
	if rec == nil {
		return nil
	}
	content := ""
	if rec.Content != nil {
		content = *rec.Content
	}
	return &PlanRecord{
		ID:          rec.ID,
		Title:       rec.Title,
		Description: rec.Description,
		Content:     content,
		Metadata:    rec.Metadata,
		CreatedAt:   rec.CreatedAt,
		UpdatedAt:   rec.UpdatedAt,
	}
}

// CreatePlan inserts one agent/plan document associated with topicID.
func (a *PlanDocumentAdapter) CreatePlan(
	ctx context.Context,
	scope tools.Scope,
	topicID, goal, description, content string,
) (*PlanRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" || strings.TrimSpace(goal) == "" {
		return nil, tools.ErrInvalidInput
	}
	documentStore, err := planDocumentStore(a.db, scope, a.now)
	if err != nil {
		return nil, err
	}
	filename := "plan.md"
	source := planDocumentSource + topicID
	metadata := map[string]any{
		"topicId":     topicID,
		"goal":        goal,
		"description": description,
	}
	var visibility *string
	if strings.TrimSpace(scope.WorkspaceID) != "" {
		private := "private"
		visibility = &private
	}
	rec, err := documentStore.Create(ctx, store.CreateDocumentRecord{
		FileType:       planDocumentFileType,
		Visibility:     visibility,
		Title:          stringPtr(goal),
		Description:    stringPtr(description),
		Content:        stringPtr(content),
		Filename:       &filename,
		Source:         source,
		SourceType:     "agent",
		Metadata:       metadata,
		TotalCharCount: utf8.RuneCountInString(content),
		TotalLineCount: strings.Count(content, "\n") + 1,
	})
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	if rec == nil {
		return nil, fmt.Errorf("%w: plan document was not created", tools.ErrUnavailable)
	}
	// Validate the topic is visible in the caller's scope and associate the plan
	// document with it, compensating the document on failure.
	scopeWorkspace := strings.TrimSpace(scope.WorkspaceID)
	var topicFound int
	var topicErr error
	if scopeWorkspace == "" {
		topicErr = a.db.QueryRowContext(ctx, `
			SELECT 1 FROM topics
			WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL
				AND is_deleted IS NOT TRUE LIMIT 1`,
			topicID, strings.TrimSpace(scope.UserID)).Scan(&topicFound)
	} else {
		topicErr = a.db.QueryRowContext(ctx, `
			SELECT 1 FROM topics
			WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
				AND (visibility IS NULL OR visibility = 'public'
					OR (visibility IN ('private', 'owner') AND user_id = $3))
			LIMIT 1`,
			topicID, scopeWorkspace, strings.TrimSpace(scope.UserID)).Scan(&topicFound)
	}
	if errors.Is(topicErr, sql.ErrNoRows) {
		_, _ = documentStore.Delete(context.WithoutCancel(ctx), rec.ID)
		return nil, tools.ErrNotFound
	}
	if topicErr != nil {
		_, _ = documentStore.Delete(context.WithoutCancel(ctx), rec.ID)
		return nil, mapKnowledgeToolError(topicErr)
	}
	workspaceArg := any(nil)
	if scopeWorkspace != "" {
		workspaceArg = scopeWorkspace
	}
	_, assocErr := a.db.ExecContext(ctx, `
		INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (document_id, topic_id) DO NOTHING`,
		rec.ID, topicID, strings.TrimSpace(scope.UserID), workspaceArg, a.now())
	if assocErr != nil {
		_, _ = documentStore.Delete(context.WithoutCancel(ctx), rec.ID)
		return nil, mapKnowledgeToolError(assocErr)
	}
	full, err := documentStore.FindByIDFull(ctx, rec.ID)
	if err != nil {
		_, _ = a.db.ExecContext(context.WithoutCancel(ctx),
			`DELETE FROM topic_documents WHERE document_id = $1`, rec.ID)
		_, _ = documentStore.Delete(context.WithoutCancel(ctx), rec.ID)
		return nil, mapKnowledgeToolError(err)
	}
	if full == nil {
		full = rec
	}
	return planFromRecord(full), nil
}

// GetPlan returns a visible agent/plan document by id.
func (a *PlanDocumentAdapter) GetPlan(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (*PlanRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, tools.ErrInvalidInput
	}
	documentStore, err := planDocumentStore(a.db, scope, a.now)
	if err != nil {
		return nil, err
	}
	rec, err := documentStore.FindByIDFull(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, tools.ErrNotFound
		}
		return nil, mapKnowledgeToolError(err)
	}
	if rec == nil || rec.FileType != planDocumentFileType {
		return nil, tools.ErrNotFound
	}
	return planFromRecord(rec), nil
}

// FindPlanByTopic returns the first visible plan document for topicID, or nil.
func (a *PlanDocumentAdapter) FindPlanByTopic(
	ctx context.Context,
	scope tools.Scope,
	topicID string,
) (*PlanRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return nil, tools.ErrInvalidInput
	}
	documentStore, err := planDocumentStore(a.db, scope, a.now)
	if err != nil {
		return nil, err
	}
	pageSize := 50
	result, err := documentStore.QueryDocuments(ctx, store.QueryDocumentsParams{
		FileTypes:   []string{planDocumentFileType},
		SourceTypes: []string{"agent"},
		PageSize:    &pageSize,
	})
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	source := planDocumentSource + topicID
	for _, item := range result.Items {
		if item.Source != source {
			continue
		}
		full, findErr := documentStore.FindByIDFull(ctx, item.ID)
		if findErr != nil {
			return nil, mapKnowledgeToolError(findErr)
		}
		if full != nil {
			return planFromRecord(full), nil
		}
	}
	return nil, nil
}

// PlanUpdate is the partial patch accepted by UpdatePlan.
type PlanUpdate struct {
	Title       *string
	Description *string
	Content     *string
	Metadata    map[string]any
}

// UpdatePlan patches one visible agent/plan document.
func (a *PlanDocumentAdapter) UpdatePlan(
	ctx context.Context,
	scope tools.Scope,
	id string,
	update PlanUpdate,
) (*PlanRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, tools.ErrInvalidInput
	}
	documentStore, err := planDocumentStore(a.db, scope, a.now)
	if err != nil {
		return nil, err
	}
	current, err := documentStore.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	if current == nil || current.FileType != planDocumentFileType {
		return nil, tools.ErrNotFound
	}
	patch := store.DocumentUpdate{}
	if update.Title != nil {
		patch.Title = store.SetOptional(update.Title)
	}
	if update.Description != nil {
		patch.Description = store.SetOptional(update.Description)
	}
	if update.Content != nil {
		patch.Content = store.SetOptional(update.Content)
		patch.TotalCharCount = store.SetOptional(utf8.RuneCountInString(*update.Content))
		patch.TotalLineCount = store.SetOptional(strings.Count(*update.Content, "\n") + 1)
	}
	if update.Metadata != nil {
		patch.Metadata = store.SetOptional(update.Metadata)
	}
	if _, err := documentStore.Update(ctx, id, patch); err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	updated, err := documentStore.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	if updated == nil {
		return nil, tools.ErrNotFound
	}
	return planFromRecord(updated), nil
}
