package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const (
	agentDocumentFolderType = "custom/folder"
	agentDocumentMaxDepth   = 64
)

// LiteXMLNodeEditor is the deferred headless-editor worker port for modifyNodes.
type LiteXMLNodeEditor interface {
	Apply(
		ctx context.Context,
		scope tools.Scope,
		id string,
		operations []map[string]any,
	) (map[string]any, error)
}

// AgentDocumentsAdapter implements tools.AgentDocumentsPort over
// agent_documents + documents.
type AgentDocumentsAdapter struct {
	db     *sql.DB
	now    func() time.Time
	editor LiteXMLNodeEditor
}

var _ tools.AgentDocumentsPort = (*AgentDocumentsAdapter)(nil)

// AgentDocumentsOption customizes AgentDocumentsAdapter.
type AgentDocumentsOption func(*AgentDocumentsAdapter)

// WithLiteXMLNodeEditor injects the headless-editor node operation port.
func WithLiteXMLNodeEditor(editor LiteXMLNodeEditor) AgentDocumentsOption {
	return func(a *AgentDocumentsAdapter) { a.editor = editor }
}

// WithAgentDocumentsClock overrides the clock.
func WithAgentDocumentsClock(now func() time.Time) AgentDocumentsOption {
	return func(a *AgentDocumentsAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// NewAgentDocumentsAdapter creates the agent-documents tool adapter.
func NewAgentDocumentsAdapter(db *sql.DB, opts ...AgentDocumentsOption) *AgentDocumentsAdapter {
	adapter := &AgentDocumentsAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func sanitizeDocumentFilename(title string) string {
	trimmed := strings.TrimSpace(title)
	replacer := strings.NewReplacer("/", "-", "\\", "-", "\x00", "")
	trimmed = strings.TrimSpace(replacer.Replace(trimmed))
	if trimmed == "" {
		trimmed = "document"
	}
	runes := []rune(trimmed)
	if len(runes) > 255 {
		trimmed = string(runes[:255])
	}
	return trimmed
}

func agentDocumentView(
	rec *store.AgentDocumentRecord,
	childCounts map[string]int,
	includeContent bool,
) tools.AgentDocumentRecord {
	title := ""
	if rec.Title != nil {
		title = *rec.Title
	}
	filename := ""
	if rec.Filename != nil {
		filename = *rec.Filename
	}
	out := tools.AgentDocumentRecord{
		ID:              rec.ID,
		AgentDocumentID: rec.ID,
		DocumentID:      rec.DocumentID,
		AgentID:         rec.AgentID,
		Title:           title,
		Filename:        filename,
		ParentID:        rec.ParentID,
		Type:            rec.FileType,
		ChildCount:      childCounts[rec.DocumentID],
		UpdatedAt:       rec.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if includeContent && rec.Content != "" {
		out.Content = rec.Content
	}
	return out
}

func (a *AgentDocumentsAdapter) storeFor(
	ctx context.Context,
	scope tools.Scope,
	write bool,
) (*store.AgentDocumentStore, error) {
	if err := requireAgentScopeAccess(ctx, a.db, scope, write); err != nil {
		return nil, err
	}
	return agentDocumentStoreFor(a.db, scope, a.now)
}

func (a *AgentDocumentsAdapter) findDocument(
	ctx context.Context,
	docStore *store.AgentDocumentStore,
	scope tools.Scope,
	id string,
) (*store.AgentDocumentRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, tools.ErrInvalidInput
	}
	rec, err := docStore.GetByID(ctx, id)
	if err == nil && rec != nil {
		return rec, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrInvalidInput) {
		return nil, mapAgentToolError(err)
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrNotFound
	}
	items, _, listErr := docStore.List(ctx, store.ListAgentDocumentsParams{
		AgentID:    &agentID,
		DocumentID: &id,
		Limit:      1,
	})
	if listErr != nil {
		return nil, mapAgentToolError(listErr)
	}
	if len(items) == 0 {
		return nil, tools.ErrNotFound
	}
	return items[0], nil
}

func (a *AgentDocumentsAdapter) CreateDocument(
	ctx context.Context,
	scope tools.Scope,
	input tools.AgentDocumentCreateInput,
) (tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return tools.AgentDocumentRecord{}, tools.ErrFailedPrecondition
	}
	title := strings.TrimSpace(input.Title)
	content := input.Content
	metadata := map[string]any{
		"scope": input.Scope,
	}
	if input.Scope == "currentTopic" {
		metadata["topicId"] = scope.TopicID
	}
	if input.HintIsSkill {
		metadata["hintIsSkill"] = true
	}
	var parentID *string
	if trimmed := strings.TrimSpace(input.ParentID); trimmed != "" {
		parentID = &trimmed
	}
	filename := sanitizeDocumentFilename(title)
	rec, _, err := docStore.Create(ctx, store.CreateAgentDocumentInput{
		AgentID:    agentID,
		Filename:   filename,
		Content:    content,
		Title:      &title,
		SourceType: stringPtr("agent"),
		ParentID:   parentID,
		Metadata:   metadata,
	})
	if err != nil {
		return tools.AgentDocumentRecord{}, mapAgentToolError(err)
	}
	return agentDocumentView(rec, nil, false), nil
}

func (a *AgentDocumentsAdapter) ListDocuments(
	ctx context.Context,
	scope tools.Scope,
	input tools.AgentDocumentListInput,
) ([]tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	params := store.ListAgentDocumentsParams{
		AgentID: &agentID,
		Limit:   input.Limit,
		Offset:  input.Offset,
	}
	if keyword := strings.TrimSpace(input.TitleContains); keyword != "" {
		params.Keyword = &keyword
	}
	if sourceType := strings.TrimSpace(input.SourceType); sourceType != "" && sourceType != "all" {
		params.SourceType = &sourceType
	}
	if input.Scope == "currentTopic" {
		topicID := strings.TrimSpace(scope.TopicID)
		if topicID == "" {
			return nil, tools.ErrFailedPrecondition
		}
	}
	if parentID := strings.TrimSpace(input.ParentID); parentID != "" {
		params.ParentID = &parentID
	}
	items, _, err := docStore.List(ctx, params)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	counts, err := docStore.CountChildrenByParent(ctx, agentID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	out := make([]tools.AgentDocumentRecord, 0, len(items))
	for _, item := range items {
		if input.Scope == "currentTopic" {
			topicID, _ := item.Metadata["topicId"].(string)
			if topicID != strings.TrimSpace(scope.TopicID) {
				continue
			}
		}
		out = append(out, agentDocumentView(item, counts, false))
	}
	return out, nil
}

func (a *AgentDocumentsAdapter) ReadDocument(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, false)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	rec, err := a.findDocument(ctx, docStore, scope, id)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	return agentDocumentView(rec, nil, true), nil
}

func (a *AgentDocumentsAdapter) ReplaceDocumentContent(
	ctx context.Context,
	scope tools.Scope,
	id, content string,
) (tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	rec, err := a.findDocument(ctx, docStore, scope, id)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	updated, err := docStore.Update(ctx, rec.ID, store.AgentDocumentUpdate{
		Content:    store.SetOptional(&content),
		EditorData: store.SetOptional[any](nil),
	})
	if err != nil {
		return tools.AgentDocumentRecord{}, mapAgentToolError(err)
	}
	return agentDocumentView(updated, nil, false), nil
}

func (a *AgentDocumentsAdapter) ModifyNodes(
	ctx context.Context,
	scope tools.Scope,
	id string,
	operations []map[string]any,
) (map[string]any, error) {
	if err := requireAgentScopeAccess(ctx, a.db, scope, true); err != nil {
		return nil, err
	}
	if a == nil || a.editor == nil {
		return nil, fmt.Errorf("%w: LiteXML node editing requires the headless editor worker", tools.ErrUnavailable)
	}
	return a.editor.Apply(ctx, scope, id, operations)
}

func (a *AgentDocumentsAdapter) removeChildren(
	ctx context.Context,
	docStore *store.AgentDocumentStore,
	agentID, parentDocumentID string,
	depth int,
) error {
	if depth > agentDocumentMaxDepth {
		return fmt.Errorf("%w: document tree is too deep", tools.ErrFailedPrecondition)
	}
	items, _, err := docStore.List(ctx, store.ListAgentDocumentsParams{
		AgentID:  &agentID,
		ParentID: &parentDocumentID,
		Limit:    200,
	})
	if err != nil {
		return mapAgentToolError(err)
	}
	for _, item := range items {
		if item.FileType == agentDocumentFolderType {
			if err := a.removeChildren(ctx, docStore, agentID, item.DocumentID, depth+1); err != nil {
				return err
			}
		}
		if _, err := docStore.SoftDelete(ctx, item.ID, nil); err != nil {
			return mapAgentToolError(err)
		}
	}
	return nil
}

func (a *AgentDocumentsAdapter) RemoveDocument(
	ctx context.Context,
	scope tools.Scope,
	id string,
	withChildren bool,
) (bool, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return false, err
	}
	rec, err := a.findDocument(ctx, docStore, scope, id)
	if err != nil {
		if errors.Is(err, tools.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if withChildren {
		if err := a.removeChildren(ctx, docStore, rec.AgentID, rec.DocumentID, 0); err != nil {
			return false, err
		}
	}
	if _, err := docStore.SoftDelete(ctx, rec.ID, nil); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, mapAgentToolError(err)
	}
	return true, nil
}

func (a *AgentDocumentsAdapter) RenameDocument(
	ctx context.Context,
	scope tools.Scope,
	id, newTitle string,
) (tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	rec, err := a.findDocument(ctx, docStore, scope, id)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	title := strings.TrimSpace(newTitle)
	if title == "" {
		return tools.AgentDocumentRecord{}, tools.ErrInvalidInput
	}
	updated, err := docStore.Update(ctx, rec.ID, store.AgentDocumentUpdate{
		Title: store.SetOptional(&title),
	})
	if err != nil {
		return tools.AgentDocumentRecord{}, mapAgentToolError(err)
	}
	return agentDocumentView(updated, nil, false), nil
}

func (a *AgentDocumentsAdapter) CopyDocument(
	ctx context.Context,
	scope tools.Scope,
	id, newTitle string,
) (tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	rec, err := a.findDocument(ctx, docStore, scope, id)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	title := strings.TrimSpace(newTitle)
	if title == "" {
		original := ""
		if rec.Title != nil {
			original = *rec.Title
		}
		title = strings.TrimSpace(original + " (Copy)")
		if title == " (Copy)" {
			title = "Document (Copy)"
		}
	}
	content := rec.Content
	metadata := make(map[string]any, len(rec.Metadata))
	for key, value := range rec.Metadata {
		metadata[key] = value
	}
	filename := sanitizeDocumentFilename(title)
	fileType := rec.FileType
	copied, _, err := docStore.Create(ctx, store.CreateAgentDocumentInput{
		AgentID:    rec.AgentID,
		Filename:   filename,
		Content:    content,
		Title:      &title,
		SourceType: &rec.SourceType,
		Source:     &rec.Source,
		FileType:   &fileType,
		ParentID:   rec.ParentID,
		Metadata:   metadata,
	})
	if err != nil {
		return tools.AgentDocumentRecord{}, mapAgentToolError(err)
	}
	return agentDocumentView(copied, nil, false), nil
}

func (a *AgentDocumentsAdapter) CreateFolder(
	ctx context.Context,
	scope tools.Scope,
	parentID, title string,
) (tools.AgentDocumentFolderResult, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return tools.AgentDocumentFolderResult{}, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return tools.AgentDocumentFolderResult{}, tools.ErrFailedPrecondition
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return tools.AgentDocumentFolderResult{}, tools.ErrInvalidInput
	}
	var parentArg *string
	if trimmed := strings.TrimSpace(parentID); trimmed != "" {
		parentArg = &trimmed
	}
	params := store.ListAgentDocumentsParams{
		AgentID: &agentID,
		Limit:   200,
	}
	parentFilter := strings.TrimSpace(parentID)
	params.ParentID = &parentFilter
	items, _, listErr := docStore.List(ctx, params)
	if listErr != nil {
		return tools.AgentDocumentFolderResult{}, mapAgentToolError(listErr)
	}
	for _, item := range items {
		if item.FileType != agentDocumentFolderType {
			continue
		}
		itemTitle := ""
		if item.Title != nil {
			itemTitle = *item.Title
		}
		if itemTitle == title {
			return tools.AgentDocumentFolderResult{
				Created:         false,
				AgentDocumentID: item.ID,
				AgentID:         item.AgentID,
				DocumentID:      item.DocumentID,
				Title:           itemTitle,
			}, nil
		}
	}
	fileType := agentDocumentFolderType
	filename := sanitizeDocumentFilename(title)
	created, _, err := docStore.Create(ctx, store.CreateAgentDocumentInput{
		AgentID:    agentID,
		Filename:   filename,
		Content:    "",
		Title:      &title,
		FileType:   &fileType,
		SourceType: stringPtr("agent"),
		ParentID:   parentArg,
	})
	if err != nil {
		return tools.AgentDocumentFolderResult{}, mapAgentToolError(err)
	}
	return tools.AgentDocumentFolderResult{
		Created:         true,
		AgentDocumentID: created.ID,
		AgentID:         created.AgentID,
		DocumentID:      created.DocumentID,
		Title:           title,
	}, nil
}

func (a *AgentDocumentsAdapter) resolveParentDocumentID(
	ctx context.Context,
	docStore *store.AgentDocumentStore,
	agentID, raw string,
) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "root") {
		return nil, nil
	}
	// The tool normally passes the documents.id text value. If it instead
	// passes the agent_documents binding id (uuid), resolve it to its backing
	// document id.
	if rec, err := docStore.GetByID(ctx, raw); err == nil && rec != nil {
		return &rec.DocumentID, nil
	}
	items, _, err := docStore.List(ctx, store.ListAgentDocumentsParams{
		AgentID:    &agentID,
		DocumentID: &raw,
		Limit:      1,
	})
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	if len(items) == 0 {
		return nil, tools.ErrNotFound
	}
	return &items[0].DocumentID, nil
}

func (a *AgentDocumentsAdapter) isDescendant(
	ctx context.Context,
	docStore *store.AgentDocumentStore,
	agentID, candidateDocumentID, ancestorDocumentID string,
) (bool, error) {
	current := candidateDocumentID
	for depth := 0; depth < agentDocumentMaxDepth && current != ""; depth++ {
		if current == ancestorDocumentID {
			return true, nil
		}
		items, _, err := docStore.List(ctx, store.ListAgentDocumentsParams{
			AgentID:    &agentID,
			DocumentID: &current,
			Limit:      1,
		})
		if err != nil {
			return false, mapAgentToolError(err)
		}
		if len(items) == 0 || items[0].ParentID == nil {
			return false, nil
		}
		current = strings.TrimSpace(*items[0].ParentID)
	}
	return false, nil
}

func (a *AgentDocumentsAdapter) MoveDocuments(
	ctx context.Context,
	scope tools.Scope,
	ids []string,
	parentID *string,
) ([]tools.AgentDocumentMoveResultItem, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	var parentDocumentID *string
	if parentID != nil {
		resolved, resolveErr := a.resolveParentDocumentID(ctx, docStore, agentID, *parentID)
		if resolveErr != nil {
			return nil, resolveErr
		}
		parentDocumentID = resolved
	}
	results := make([]tools.AgentDocumentMoveResultItem, 0, len(ids))
	for _, rawID := range ids {
		item := tools.AgentDocumentMoveResultItem{ID: rawID}
		rec, findErr := a.findDocument(ctx, docStore, scope, rawID)
		if findErr != nil {
			item.Status = "failed"
			item.Error = "document not found"
			results = append(results, item)
			continue
		}
		item.DocumentID = rec.DocumentID
		if rec.Title != nil {
			item.Title = *rec.Title
		}
		if parentDocumentID != nil {
			if *parentDocumentID == rec.DocumentID {
				item.Status = "failed"
				item.Error = "cannot move a document into itself"
				results = append(results, item)
				continue
			}
			if rec.FileType == agentDocumentFolderType {
				descendant, descErr := a.isDescendant(ctx, docStore, agentID, *parentDocumentID, rec.DocumentID)
				if descErr != nil {
					return nil, descErr
				}
				if descendant {
					item.Status = "failed"
					item.Error = "cannot move a folder into its own descendant"
					results = append(results, item)
					continue
				}
			}
		}
		currentParent := ""
		if rec.ParentID != nil {
			currentParent = strings.TrimSpace(*rec.ParentID)
		}
		targetParent := ""
		if parentDocumentID != nil {
			targetParent = *parentDocumentID
		}
		if currentParent == targetParent {
			item.Status = "unchanged"
			results = append(results, item)
			continue
		}
		if _, updateErr := docStore.Update(ctx, rec.ID, store.AgentDocumentUpdate{
			ParentID: store.SetOptional(parentDocumentID),
		}); updateErr != nil {
			item.Status = "failed"
			item.Error = "move failed"
			results = append(results, item)
			continue
		}
		item.Status = "moved"
		results = append(results, item)
	}
	return results, nil
}

func (a *AgentDocumentsAdapter) UpdateLoadRule(
	ctx context.Context,
	scope tools.Scope,
	id string,
	rule map[string]any,
) (tools.AgentDocumentRecord, error) {
	docStore, err := a.storeFor(ctx, scope, true)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	rec, err := a.findDocument(ctx, docStore, scope, id)
	if err != nil {
		return tools.AgentDocumentRecord{}, err
	}
	policy := map[string]any{"loadRule": rule}
	updated, err := docStore.Update(ctx, rec.ID, store.AgentDocumentUpdate{
		Policy: store.SetOptional[any](policy),
	})
	if err != nil {
		return tools.AgentDocumentRecord{}, mapAgentToolError(err)
	}
	return agentDocumentView(updated, nil, false), nil
}
