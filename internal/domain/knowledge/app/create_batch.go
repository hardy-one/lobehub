package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

type resolvedCreateDocument struct {
	input    CreateDocumentInput
	parentID string
	resolved core.ResolvedDocumentWrite
}

// CreateDocumentsFromInput mirrors the baseline createDocuments router
// procedure.
//
// Every document is resolved and validated before the first row is written:
// parent slug resolution, serialized editorData parsing, Markdown/editorData
// resolution, deduplicated parent and knowledge-base guards, the explicit
// parent guard and the per-document character limit all run in a read-only
// preflight. A refusal in that preflight leaves the database untouched.
//
// Rows are then created sequentially through DocumentWriter, matching the
// baseline DocumentService.createDocuments (Promise.all per document, no
// batch transaction). A writer or permission failure after some rows have
// been created leaves those rows in place; nothing is rolled back. In
// workspace scope, the default `edit` access level is seeded for every
// non-private created document after all creates succeed, as in the baseline.
func CreateDocumentsFromInput(
	ctx context.Context,
	wctx *DocumentWriteContext,
	inputs []CreateDocumentInput,
) ([]CreateDocumentResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wctx == nil {
		return nil, configError(ErrDocumentWriteContextRequired)
	}
	if wctx.DocumentWriter == nil {
		return nil, configError(ErrDocumentWriterRequired)
	}
	if wctx.Actor.WorkspaceID != "" && wctx.ResourcePermissions == nil {
		return nil, configError(ErrResourcePermissionRequired)
	}
	if len(inputs) == 0 {
		return []CreateDocumentResult{}, nil
	}

	items := make([]resolvedCreateDocument, 0, len(inputs))
	for _, input := range inputs {
		resolvedParentID := input.ParentID
		if resolvedParentID != "" {
			if wctx.Documents == nil {
				return nil, configError(ErrDocumentLookupRequired)
			}
			docBySlug, err := wctx.Documents.FindBySlug(ctx, resolvedParentID)
			if err != nil {
				return nil, mapPortError(err, "find parent document by slug")
			}
			if docBySlug != nil {
				resolvedParentID = docBySlug.ID
			}
		}

		parsedEditorData, err := parseEditorData(input.EditorData)
		if err != nil {
			return nil, err
		}
		resolved, err := core.ResolveDocumentWrite(ctx, wctx.SnapshotBuilder, core.ResolveDocumentWriteParams{
			Content:    copyStringPtr(input.Content),
			EditorData: parsedEditorData,
			FileType:   derefString(input.FileType),
			Title:      input.Title,
		})
		if err != nil {
			return nil, mapWriteError(err, "resolve document write")
		}

		items = append(items, resolvedCreateDocument{
			input:    input,
			parentID: resolvedParentID,
			resolved: resolved,
		})
	}

	seenParents := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.parentID == "" {
			continue
		}
		if _, ok := seenParents[item.parentID]; ok {
			continue
		}
		seenParents[item.parentID] = struct{}{}
		if err := AssertCanCreateUnderParent(ctx, wctx, item.parentID); err != nil {
			return nil, err
		}
	}

	seenKnowledgeBases := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.input.KnowledgeBaseID == "" {
			continue
		}
		if _, ok := seenKnowledgeBases[item.input.KnowledgeBaseID]; ok {
			continue
		}
		seenKnowledgeBases[item.input.KnowledgeBaseID] = struct{}{}
		if err := AssertCanCreateInKnowledgeBase(ctx, wctx, item.input.KnowledgeBaseID); err != nil {
			return nil, err
		}
	}

	for _, item := range items {
		knowledgeBaseID := strings.TrimSpace(item.input.KnowledgeBaseID)
		parentID := strings.TrimSpace(item.parentID)
		if parentID == "" {
			continue
		}
		if wctx.Documents == nil {
			return nil, configError(ErrDocumentLookupRequired)
		}
		if err := core.AssertValidDocumentParent(
			ctx,
			coreDocumentLookup{lookup: wctx.Documents},
			core.DocumentParentInput{
				KnowledgeBaseID: knowledgeBaseID,
				ParentID:        parentID,
			},
		); err != nil {
			return nil, mapWriteError(err, "assert valid document parent")
		}
	}

	for _, item := range items {
		charCount := core.MeasureDocumentCharCount(item.resolved.Content, item.resolved.EditorData)
		if err := core.AssertDocumentWriteWithinLimit(ctx, wctx.CharLimitChecker, core.AssertDocumentWriteWithinLimitParams{
			CharCount:         charCount,
			PreviousCharCount: 0,
			Source:            core.DocumentWriteSourceUser,
			UserID:            wctx.Actor.UserID,
			WorkspaceID:       workspaceIDPtr(wctx.Actor.WorkspaceID),
		}); err != nil {
			return nil, mapWriteError(err, "check document write limit")
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	results := make([]CreateDocumentResult, 0, len(items))
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		created, err := wctx.DocumentWriter.CreateDocument(ctx, CreateDocumentParams{
			Content:         item.resolved.Content,
			EditorData:      item.resolved.EditorData,
			FileType:        copyStringPtr(item.input.FileType),
			KnowledgeBaseID: item.input.KnowledgeBaseID,
			Metadata:        item.input.Metadata,
			ParentID:        item.parentID,
			Slug:            copyStringPtr(item.input.Slug),
			Title:           item.input.Title,
			Visibility:      copyStringPtr(item.input.Visibility),
		})
		if err != nil {
			return nil, mapPortError(err, "create document")
		}
		results = append(results, created)
	}

	if wctx.Actor.WorkspaceID != "" {
		for _, created := range results {
			if created.Visibility == "private" {
				continue
			}
			if err := wctx.ResourcePermissions.SetAccessLevel(ctx, SetAccessLevelParams{
				WorkspaceID:  wctx.Actor.WorkspaceID,
				ResourceType: ResourceTypeDocument,
				ResourceID:   created.ID,
				AccessLevel:  DefaultDocumentAccessLevel,
				CreatedBy:    wctx.Actor.UserID,
			}); err != nil {
				return nil, mapPortError(err, "set document access level")
			}
		}
	}
	return results, nil
}
