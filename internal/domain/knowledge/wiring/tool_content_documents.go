package wiring

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// NotebookAdapterOption customizes NotebookAdapter.
type NotebookAdapterOption func(*NotebookAdapter)

// WithNotebookClock overrides the clock used by the scoped document stores.
func WithNotebookClock(now func() time.Time) NotebookAdapterOption {
	return func(a *NotebookAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// NotebookAdapter implements tools.NotebookPort over the knowledge document
// write flow and scoped document store. Topic/task associations are written to
// topic_documents/task_documents inside the caller's verified scope.
type NotebookAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.NotebookPort = (*NotebookAdapter)(nil)

// NewNotebookAdapter builds the real notebook tool port over db.
func NewNotebookAdapter(db *sql.DB, opts ...NotebookAdapterOption) *NotebookAdapter {
	adapter := &NotebookAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *NotebookAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

func (a *NotebookAdapter) documentStore(actor app.Actor) *store.DocumentStore {
	return store.NewDocumentStore(a.db, store.DocumentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
}

func (a *NotebookAdapter) requireMember(ctx context.Context, actor app.Actor) error {
	if actor.WorkspaceID == "" {
		return nil
	}
	active, err := NewDocumentViewAccessResolver(
		a.db,
		WithDocumentViewAccessClock(a.now),
	).IsActiveWorkspaceMember(ctx, actor)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	if !active {
		return tools.ErrPermissionDenied
	}
	return nil
}

func notebookRecordToDocument(record *store.DocumentRecord) tools.NotebookDocument {
	if record == nil {
		return tools.NotebookDocument{}
	}
	content := ""
	if record.Content != nil {
		content = *record.Content
	}
	title := record.Title
	if strings.TrimSpace(title) == "" {
		title = "Untitled"
	}
	sourceType := record.SourceType
	if sourceType == "api" || sourceType == "" {
		sourceType = "ai"
	}
	docType := record.FileType
	if strings.TrimSpace(docType) == "" {
		docType = "markdown"
	}
	return tools.NotebookDocument{
		ID:          record.ID,
		Title:       title,
		Description: record.Description,
		Content:     content,
		Type:        docType,
		SourceType:  sourceType,
		WordCount:   record.TotalCharCount,
		CreatedAt:   formatToolTime(record.CreatedAt),
		UpdatedAt:   formatToolTime(record.UpdatedAt),
	}
}

func (a *NotebookAdapter) loadDocument(
	ctx context.Context,
	actor app.Actor,
	id string,
) (*store.DocumentRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, tools.ErrInvalidInput
	}
	record, err := a.documentStore(actor).FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	if record == nil {
		return nil, tools.ErrNotFound
	}
	if actor.WorkspaceID != "" {
		if err := NewKnowledgeBaseAccess(
			a.db,
			WithKnowledgeBaseAccessClock(a.now),
		).AssertContentsNotInRestrictedKnowledgeBase(ctx, actor, []string{id}); err != nil {
			return nil, mapKnowledgeToolError(err)
		}
	}
	return record, nil
}

func (a *NotebookAdapter) topicVisible(
	ctx context.Context,
	actor app.Actor,
	topicID string,
) error {
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return tools.ErrFailedPrecondition
	}
	var query string
	var args []any
	if actor.WorkspaceID == "" {
		query = `SELECT 1 FROM topics
			WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL
				AND is_deleted IS NOT TRUE AND sender_id IS NULL
			LIMIT 1`
		args = []any{topicID, actor.UserID}
	} else {
		query = `SELECT 1 FROM topics
			WHERE id = $1 AND workspace_id = $2
				AND is_deleted IS NOT TRUE AND sender_id IS NULL
				AND (visibility IS NULL OR visibility = 'public'
					OR (visibility IN ('private', 'owner') AND user_id = $3))
			LIMIT 1`
		args = []any{topicID, actor.WorkspaceID, actor.UserID}
	}
	var one int
	err := a.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return tools.ErrNotFound
	}
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

func (a *NotebookAdapter) taskVisible(
	ctx context.Context,
	actor app.Actor,
	taskID string,
) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	var query string
	var args []any
	if actor.WorkspaceID == "" {
		query = `SELECT 1 FROM tasks
			WHERE id = $1 AND workspace_id IS NULL AND created_by_user_id = $2
				AND is_deleted IS NOT TRUE
			LIMIT 1`
		args = []any{taskID, actor.UserID}
	} else {
		query = `SELECT 1 FROM tasks
			WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
				AND (visibility IS NULL OR visibility = 'public' OR created_by_user_id = $3)
			LIMIT 1`
		args = []any{taskID, actor.WorkspaceID, actor.UserID}
	}
	var one int
	err := a.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return tools.ErrNotFound
	}
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

func (a *NotebookAdapter) associateTopic(
	ctx context.Context,
	actor app.Actor,
	documentID, topicID string,
) error {
	var workspaceID any
	if actor.WorkspaceID != "" {
		workspaceID = actor.WorkspaceID
	}
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (document_id, topic_id) DO NOTHING`,
		documentID, topicID, actor.UserID, workspaceID, a.now().UTC(),
	)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

func (a *NotebookAdapter) associateTask(
	ctx context.Context,
	actor app.Actor,
	documentID, taskID string,
) error {
	if strings.TrimSpace(taskID) == "" {
		return nil
	}
	if err := a.taskVisible(ctx, actor, taskID); err != nil {
		return err
	}
	var workspaceID any
	if actor.WorkspaceID != "" {
		workspaceID = actor.WorkspaceID
	}
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO task_documents (
			task_id, document_id, user_id, workspace_id, visibility, pinned_by, created_at
		) VALUES ($1, $2, $3, $4, 'public', 'agent', $5)
		ON CONFLICT (task_id, document_id) DO NOTHING`,
		taskID, documentID, actor.UserID, workspaceID, a.now().UTC(),
	)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

// CreateDocument creates a notebook document in the caller's scope and
// associates it with the current topic (and optional task).
func (a *NotebookAdapter) CreateDocument(
	ctx context.Context,
	scope tools.Scope,
	input tools.NotebookCreateInput,
) (tools.NotebookDocument, error) {
	if err := a.ready(); err != nil {
		return tools.NotebookDocument{}, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return tools.NotebookDocument{}, err
	}
	title := strings.TrimSpace(input.Title)
	content := input.Content
	if title == "" || strings.TrimSpace(content) == "" {
		return tools.NotebookDocument{}, tools.ErrInvalidInput
	}
	topicID := strings.TrimSpace(input.TopicID)
	if topicID == "" {
		topicID = strings.TrimSpace(scope.TopicID)
	}
	if topicID == "" {
		return tools.NotebookDocument{}, tools.ErrFailedPrecondition
	}
	if err := a.requireMember(ctx, actor); err != nil {
		return tools.NotebookDocument{}, err
	}
	if err := a.topicVisible(ctx, actor, topicID); err != nil {
		return tools.NotebookDocument{}, err
	}
	if err := a.taskVisible(ctx, actor, input.TaskID); err != nil {
		return tools.NotebookDocument{}, err
	}
	fileType := strings.TrimSpace(input.Type)
	if fileType == "" {
		fileType = "markdown"
	}
	writeContext := NewDocumentWriteContext(a.db, actor)
	created, err := app.CreateDocumentFromInput(ctx, writeContext, app.CreateDocumentInput{
		Content:  &content,
		FileType: &fileType,
		Title:    title,
	})
	if err != nil {
		return tools.NotebookDocument{}, mapKnowledgeToolError(err)
	}
	compensate := func() {
		cleanupCtx := context.WithoutCancel(ctx)
		_, _ = a.db.ExecContext(cleanupCtx,
			`DELETE FROM topic_documents WHERE document_id = $1`, created.ID)
		_, _ = a.db.ExecContext(cleanupCtx,
			`DELETE FROM task_documents WHERE document_id = $1`, created.ID)
		_, _ = app.DeleteDocumentFromInput(cleanupCtx, writeContext, created.ID)
	}
	if desc := strings.TrimSpace(input.Description); desc != "" {
		_, updateErr := a.documentStore(actor).Update(ctx, created.ID, store.DocumentUpdate{
			Description: store.SetOptional(&desc),
		})
		if updateErr != nil {
			compensate()
			return tools.NotebookDocument{}, mapKnowledgeToolError(updateErr)
		}
	}
	if err := a.associateTopic(ctx, actor, created.ID, topicID); err != nil {
		compensate()
		return tools.NotebookDocument{}, err
	}
	if err := a.associateTask(ctx, actor, created.ID, input.TaskID); err != nil {
		compensate()
		return tools.NotebookDocument{}, err
	}
	record, err := a.loadDocument(ctx, actor, created.ID)
	if err != nil {
		compensate()
		return tools.NotebookDocument{}, err
	}
	return notebookRecordToDocument(record), nil
}

// UpdateDocument updates title and/or content of an existing notebook document.
func (a *NotebookAdapter) UpdateDocument(
	ctx context.Context,
	scope tools.Scope,
	input tools.NotebookUpdateInput,
) (tools.NotebookDocument, error) {
	if err := a.ready(); err != nil {
		return tools.NotebookDocument{}, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return tools.NotebookDocument{}, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return tools.NotebookDocument{}, tools.ErrInvalidInput
	}
	if err := a.requireMember(ctx, actor); err != nil {
		return tools.NotebookDocument{}, err
	}
	current, err := a.loadDocument(ctx, actor, id)
	if err != nil {
		return tools.NotebookDocument{}, err
	}
	update := app.UpdateDocumentInput{ID: id, WriteSource: core.DocumentWriteSourceAgent}
	if input.Title != nil {
		title := *input.Title
		update.Title = &title
	}
	if input.Content != nil {
		content := *input.Content
		update.Content = &content
	}
	if input.Title == nil && input.Content == nil {
		return notebookRecordToDocument(current), nil
	}
	writeContext := NewDocumentWriteContext(a.db, actor)
	if _, err := app.UpdateDocumentFromInput(ctx, writeContext, update); err != nil {
		return tools.NotebookDocument{}, mapKnowledgeToolError(err)
	}
	record, err := a.loadDocument(ctx, actor, id)
	if err != nil {
		return tools.NotebookDocument{}, err
	}
	return notebookRecordToDocument(record), nil
}

// GetDocument returns one visible notebook document.
func (a *NotebookAdapter) GetDocument(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (tools.NotebookDocument, error) {
	if err := a.ready(); err != nil {
		return tools.NotebookDocument{}, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return tools.NotebookDocument{}, err
	}
	if err := a.requireMember(ctx, actor); err != nil {
		return tools.NotebookDocument{}, err
	}
	record, err := a.loadDocument(ctx, actor, id)
	if err != nil {
		return tools.NotebookDocument{}, err
	}
	return notebookRecordToDocument(record), nil
}

// DeleteDocument deletes one visible notebook document and its topic/task
// associations.
func (a *NotebookAdapter) DeleteDocument(
	ctx context.Context,
	scope tools.Scope,
	id string,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return tools.ErrInvalidInput
	}
	if err := a.requireMember(ctx, actor); err != nil {
		return err
	}
	if _, err := a.loadDocument(ctx, actor, id); err != nil {
		return err
	}
	if _, err := a.db.ExecContext(
		ctx,
		`DELETE FROM topic_documents WHERE document_id = $1`,
		id,
	); err != nil {
		return mapKnowledgeToolError(err)
	}
	if _, err := a.db.ExecContext(
		ctx,
		`DELETE FROM task_documents WHERE document_id = $1`,
		id,
	); err != nil {
		return mapKnowledgeToolError(err)
	}
	writeContext := NewDocumentWriteContext(a.db, actor)
	if _, err := app.DeleteDocumentFromInput(ctx, writeContext, id); err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

// PageAgentAdapter implements tools.PageAgentPort over the knowledge document
// store. It rewrites the page markdown, extracts a leading H1 as the page title
// and rebuilds the Lexical editor snapshot through the knowledge snapshot
// builder.
type PageAgentAdapter struct {
	db              *sql.DB
	now             func() time.Time
	snapshotBuilder core.MarkdownSnapshotBuilder
}

var _ tools.PageAgentPort = (*PageAgentAdapter)(nil)

// PageAgentAdapterOption customizes PageAgentAdapter.
type PageAgentAdapterOption func(*PageAgentAdapter)

// WithPageAgentClock overrides the clock used by the scoped document stores.
func WithPageAgentClock(now func() time.Time) PageAgentAdapterOption {
	return func(a *PageAgentAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// WithPageAgentSnapshotBuilder overrides the markdown snapshot builder.
func WithPageAgentSnapshotBuilder(builder core.MarkdownSnapshotBuilder) PageAgentAdapterOption {
	return func(a *PageAgentAdapter) {
		if builder != nil {
			a.snapshotBuilder = builder
		}
	}
}

// NewPageAgentAdapter builds the real page-agent tool port over db.
func NewPageAgentAdapter(db *sql.DB, opts ...PageAgentAdapterOption) *PageAgentAdapter {
	adapter := &PageAgentAdapter{
		db:              db,
		now:             time.Now,
		snapshotBuilder: NewMarkdownSnapshotBuilder(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *PageAgentAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

func (a *PageAgentAdapter) requireMember(ctx context.Context, actor app.Actor) error {
	if actor.WorkspaceID == "" {
		return nil
	}
	active, err := NewDocumentViewAccessResolver(
		a.db,
		WithDocumentViewAccessClock(a.now),
	).IsActiveWorkspaceMember(ctx, actor)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	if !active {
		return tools.ErrPermissionDenied
	}
	return nil
}

func pageAgentExtractTitle(markdown string) (title string, body string) {
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") {
			extracted := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			if extracted != "" {
				remaining := append([]string{}, lines[:index]...)
				remaining = append(remaining, lines[index+1:]...)
				return extracted, strings.Join(remaining, "\n")
			}
		}
		break
	}
	return "", normalized
}

func lexicalRootChildCount(snapshot core.MarkdownEditorSnapshot) int {
	root, ok := snapshot.EditorData.(map[string]any)
	if !ok {
		return 0
	}
	rootObj, ok := root["root"].(map[string]any)
	if !ok {
		return 0
	}
	children, ok := rootObj["children"].([]any)
	if !ok {
		return 0
	}
	return len(children)
}

// InitPage replaces the whole page with the supplied markdown.
func (a *PageAgentAdapter) InitPage(
	ctx context.Context,
	scope tools.Scope,
	input tools.PageAgentInitInput,
) (tools.PageAgentInitResult, error) {
	if err := a.ready(); err != nil {
		return tools.PageAgentInitResult{}, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return tools.PageAgentInitResult{}, err
	}
	documentID := strings.TrimSpace(scope.DocumentID)
	if documentID == "" {
		return tools.PageAgentInitResult{}, tools.ErrFailedPrecondition
	}
	if err := a.requireMember(ctx, actor); err != nil {
		return tools.PageAgentInitResult{}, err
	}
	documents := store.NewDocumentStore(a.db, store.DocumentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	current, err := documents.FindByIDFull(ctx, documentID)
	if err != nil {
		return tools.PageAgentInitResult{}, mapKnowledgeToolError(err)
	}
	if current == nil {
		return tools.PageAgentInitResult{}, tools.ErrNotFound
	}
	if actor.WorkspaceID != "" {
		if err := NewKnowledgeBaseAccess(
			a.db,
			WithKnowledgeBaseAccessClock(a.now),
		).AssertContentsNotInRestrictedKnowledgeBase(ctx, actor, []string{documentID}); err != nil {
			return tools.PageAgentInitResult{}, mapKnowledgeToolError(err)
		}
	}

	title, body := pageAgentExtractTitle(input.Markdown)
	content := input.Markdown
	if title != "" {
		content = body
	}
	snapshot, err := a.snapshotBuilder.CreateMarkdownSnapshot(ctx, content)
	if err != nil {
		return tools.PageAgentInitResult{}, mapKnowledgeToolError(err)
	}
	normalized := snapshot.Content
	if normalized == "" {
		normalized = content
	}
	patch := store.DocumentUpdate{
		Content:        store.SetOptional(&normalized),
		EditorData:     store.SetOptionalAny(snapshot.EditorData),
		TotalCharCount: store.SetOptional(core.MeasureDocumentCharCount(&normalized, snapshot.EditorData)),
		TotalLineCount: store.SetOptional(strings.Count(normalized, "\n") + 1),
	}
	if title != "" {
		patch.Title = store.SetOptional(&title)
	}
	if _, err := documents.Update(ctx, documentID, patch); err != nil {
		return tools.PageAgentInitResult{}, mapKnowledgeToolError(err)
	}
	updated, err := documents.FindByIDFull(ctx, documentID)
	if err != nil {
		return tools.PageAgentInitResult{}, mapKnowledgeToolError(err)
	}
	if updated == nil {
		return tools.PageAgentInitResult{}, tools.ErrNotFound
	}
	contentText := ""
	if title != "" {
		contentText = "Page replaced with " +
			formatBlockCount(lexicalRootChildCount(snapshot)) +
			"; title set to \"" + title + "\"."
	} else {
		contentText = "Page replaced with " + formatBlockCount(lexicalRootChildCount(snapshot)) + "."
	}
	changed := title != "" ||
		updated.Content == nil ||
		*updated.Content != normalized ||
		current.Title != updated.Title
	return tools.PageAgentInitResult{
		Content:   contentText,
		Changed:   changed,
		NodeCount: lexicalRootChildCount(snapshot),
		RootID:    "root",
	}, nil
}

func formatBlockCount(count int) string {
	if count == 1 {
		return "1 block"
	}
	return itoa(count) + " blocks"
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}
