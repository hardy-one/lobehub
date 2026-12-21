package wiring

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.DocumentWriter = (*DocumentWriter)(nil)

// DocumentWriter creates documents through store.DocumentStore.Create.
//
// It owns the PostgreSQL-side work performed by the baseline
// DocumentService.createDocument that is in this task's scope: knowledge-base
// existence lookup and visibility inheritance, the create-path parent guard
// using core.AssertValidDocumentParent, metadata provenance stripping,
// char/line statistics and the knowledge-base mirror file row (same
// transaction; no object storage/global_files upload).
//
// The adapter is immutable after construction and safe for concurrent use.
type DocumentWriter struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
}

// NewDocumentWriter builds a document writer for actor's request scope.
func NewDocumentWriter(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility ...store.CallerAgentVisibility,
) *DocumentWriter {
	return &DocumentWriter{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: firstCallerAgentVisibility(callerAgentVisibility),
	}
}

// CreateDocument validates the knowledge base and parent, then inserts the
// document row. Validation errors are returned before DocumentStore.Create is
// invoked, so refused writes leave no row behind.
func (w *DocumentWriter) CreateDocument(
	ctx context.Context,
	params app.CreateDocumentParams,
) (app.CreateDocumentResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return app.CreateDocumentResult{}, err
	}
	if w == nil || w.db == nil {
		return app.CreateDocumentResult{}, store.ErrNilDB
	}

	documentStore := newDocumentStore(w.db, w.scope, w.callerAgentVisibility)
	knowledgeBaseID := strings.TrimSpace(params.KnowledgeBaseID)
	parentID := strings.TrimSpace(params.ParentID)
	fileType := core.CustomDocumentFileType
	if params.FileType != nil {
		fileType = *params.FileType
	}
	visibility := nonEmptyStringPtr(params.Visibility)

	if knowledgeBaseID != "" {
		knowledgeBase, err := newKnowledgeBaseStore(
			w.db,
			w.scope,
			w.callerAgentVisibility,
		).FindByID(ctx, knowledgeBaseID)
		if err != nil {
			return app.CreateDocumentResult{}, err
		}
		if knowledgeBase == nil {
			return app.CreateDocumentResult{}, app.NewNotFoundError(
				"Knowledge base not found: " + knowledgeBaseID,
			)
		}
		if w.scope.WorkspaceID != "" {
			visibility = nil
			if knowledgeBase.Visibility != "" {
				visibility = stringPtr(knowledgeBase.Visibility)
			}
		}
	}

	if parentID != "" {
		if err := core.AssertValidDocumentParent(
			ctx,
			store.NewDocumentParentLookup(documentStore),
			core.DocumentParentInput{
				KnowledgeBaseID: knowledgeBaseID,
				ParentID:        parentID,
			},
		); err != nil {
			return app.CreateDocumentResult{}, err
		}
	}

	metadata := sanitizeDocumentMetadata(params.Metadata)
	if knowledgeBaseID != "" && fileType == core.CustomFolderFileType {
		copied := make(map[string]any, len(metadata)+1)
		for key, value := range metadata {
			copied[key] = value
		}
		copied["knowledgeBaseId"] = knowledgeBaseID
		metadata = copied
	}

	totalCharCount, totalLineCount := documentContentCounts(params.Content)
	slug := store.Optional[*string]{}
	if params.Slug != nil {
		slug = store.Optional[*string]{Set: true, Value: copyStringPtr(params.Slug)}
	}

	var knowledgeBaseIDPtr *string
	if knowledgeBaseID != "" {
		knowledgeBaseIDPtr = stringPtr(knowledgeBaseID)
	}
	var parentIDPtr *string
	if parentID != "" {
		parentIDPtr = stringPtr(parentID)
	}

	if err := ctx.Err(); err != nil {
		return app.CreateDocumentResult{}, err
	}

	var mirror *store.MirrorFileCreate
	if knowledgeBaseID != "" && fileType != core.CustomFolderFileType {
		mirror = &store.MirrorFileCreate{
			FileType:        fileType,
			Name:            params.Title,
			Size:            totalCharCount,
			URL:             "internal://document/placeholder",
			Metadata:        metadata,
			ParentID:        parentIDPtr,
			Visibility:      visibility,
			KnowledgeBaseID: knowledgeBaseID,
		}
	}

	record, err := documentStore.CreateWithMirrorFile(ctx, store.CreateDocumentRecord{
		Slug:            slug,
		KnowledgeBaseID: knowledgeBaseIDPtr,
		ParentID:        parentIDPtr,
		FileType:        fileType,
		Visibility:      visibility,
		Title:           stringPtr(params.Title),
		Filename:        stringPtr(params.Title),
		Content:         copyStringPtr(params.Content),
		Metadata:        metadata,
		EditorData:      params.EditorData,
		Source:          "document",
		SourceType:      "api",
		TotalCharCount:  totalCharCount,
		TotalLineCount:  totalLineCount,
	}, mirror)
	if err != nil {
		return app.CreateDocumentResult{}, err
	}
	if record == nil {
		return app.CreateDocumentResult{}, errors.New(
			"knowledge/wiring: document store returned no created record",
		)
	}

	return app.CreateDocumentResult{
		ID:              record.ID,
		ParentID:        record.ParentID,
		FileID:          record.FileID,
		KnowledgeBaseID: record.KnowledgeBaseID,
		FileType:        record.FileType,
		Title:           record.Title,
		Visibility:      record.Visibility,
		Content:         copyStringPtr(record.Content),
		EditorData:      record.EditorData,
		Metadata:        record.Metadata,
		CreatedAt:       record.CreatedAt,
		UpdatedAt:       record.UpdatedAt,
	}, nil
}

func documentContentCounts(content *string) (int, int) {
	if content == nil {
		return 0, 0
	}
	return core.MeasureDocumentCharCount(content, nil), strings.Count(*content, "\n") + 1
}

func sanitizeDocumentMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	sanitized := make(map[string]any, len(metadata))
	for key, value := range metadata {
		if key == "agentShare" {
			continue
		}
		sanitized[key] = value
	}
	return sanitized
}
