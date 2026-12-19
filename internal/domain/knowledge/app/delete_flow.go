package app

import (
	"context"
	"errors"
)

const (
	messageDocumentNotFound  = "Document not found"
	messageDocumentsNotFound = "One or more documents were not found or are not accessible"
)

// ErrDocumentDeleterRequired is returned when the delete flow is called
// without a DocumentDeleter port.
var ErrDocumentDeleterRequired = errors.New("knowledge/app: document deleter is required")

// ErrResourcePermissionRemoverRequired is returned when a workspace delete is
// called without a ResourcePermissionRemover port.
var ErrResourcePermissionRemoverRequired = errors.New("knowledge/app: resource permission remover is required")

// DeleteDocumentFromInput mirrors documentRouter.deleteDocument:
//
//  1. the document must be visible in the caller's scope, otherwise NOT_FOUND;
//  2. in workspace scope the restricted knowledge-base content guard runs;
//  3. DocumentDeleter hard-deletes the document and its visible folder
//     descendants;
//  4. in workspace scope every resource permission row for the document is
//     removed.
//
// Any refusal before step 3 leaves the document untouched. A failure removing
// permissions after the delete leaves the document deleted, matching the
// baseline router's ordering.
func DeleteDocumentFromInput(
	ctx context.Context,
	wctx *DocumentWriteContext,
	id string,
) (int64, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if wctx == nil {
		return 0, configError(ErrDocumentWriteContextRequired)
	}
	if wctx.Documents == nil {
		return 0, configError(ErrDocumentLookupRequired)
	}
	if wctx.DocumentDeleter == nil {
		return 0, configError(ErrDocumentDeleterRequired)
	}
	if wctx.Actor.WorkspaceID != "" && wctx.ResourcePermissionRemove == nil {
		return 0, configError(ErrResourcePermissionRemoverRequired)
	}

	current, err := wctx.Documents.FindByID(ctx, id)
	if err != nil {
		return 0, mapPortError(err, "find document")
	}
	if current == nil {
		return 0, NewNotFoundError(messageDocumentNotFound)
	}
	if err := assertContentsNotInRestrictedKnowledgeBase(ctx, wctx, []string{id}); err != nil {
		return 0, err
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}
	deleted, err := wctx.DocumentDeleter.DeleteDocument(ctx, id)
	if err != nil {
		return 0, mapPortError(err, "delete document")
	}
	if deleted == 0 {
		return 0, NewNotFoundError(messageDocumentNotFound)
	}

	if wctx.Actor.WorkspaceID != "" {
		if err := wctx.ResourcePermissionRemove.RemoveAllResourcePermissions(
			ctx,
			wctx.Actor.WorkspaceID,
			ResourceTypeDocument,
			[]string{id},
		); err != nil {
			return deleted, mapPortError(err, "remove document permissions")
		}
	}
	return deleted, nil
}

// DeleteDocumentsFromInput mirrors documentRouter.deleteDocuments:
//
//  1. duplicate ids are collapsed preserving first occurrence;
//  2. every requested id must be visible in the caller's scope, otherwise a
//     single NOT_FOUND is returned before anything is deleted;
//  3. in workspace scope the restricted knowledge-base content guard runs on
//     all deduplicated ids before anything is deleted;
//  4. each document is deleted sequentially through DocumentDeleter (folder
//     descendants included). There is no batch transaction, matching the
//     baseline Promise.all: a failure part-way leaves earlier deletions in
//     place;
//  5. in workspace scope every permission row for the requested ids is
//     removed after all deletes succeed.
func DeleteDocumentsFromInput(
	ctx context.Context,
	wctx *DocumentWriteContext,
	ids []string,
) (int64, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if wctx == nil {
		return 0, configError(ErrDocumentWriteContextRequired)
	}
	if wctx.Documents == nil {
		return 0, configError(ErrDocumentLookupRequired)
	}
	if wctx.DocumentDeleter == nil {
		return 0, configError(ErrDocumentDeleterRequired)
	}
	if wctx.Actor.WorkspaceID != "" && wctx.ResourcePermissionRemove == nil {
		return 0, configError(ErrResourcePermissionRemoverRequired)
	}

	unique := dedupeStrings(ids)
	if len(unique) == 0 {
		return 0, nil
	}

	found, err := wctx.Documents.FindByIDs(ctx, unique)
	if err != nil {
		return 0, mapPortError(err, "find documents")
	}
	foundIDs := make(map[string]struct{}, len(found))
	for _, record := range found {
		if record != nil {
			foundIDs[record.ID] = struct{}{}
		}
	}
	for _, id := range unique {
		if _, ok := foundIDs[id]; !ok {
			return 0, NewNotFoundError(messageDocumentsNotFound)
		}
	}
	if err := assertContentsNotInRestrictedKnowledgeBase(ctx, wctx, unique); err != nil {
		return 0, err
	}

	var deleted int64
	for _, id := range unique {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		affected, err := wctx.DocumentDeleter.DeleteDocument(ctx, id)
		if err != nil {
			return deleted, mapPortError(err, "delete document")
		}
		deleted += affected
	}

	if wctx.Actor.WorkspaceID != "" {
		if err := wctx.ResourcePermissionRemove.RemoveAllResourcePermissions(
			ctx,
			wctx.Actor.WorkspaceID,
			ResourceTypeDocument,
			unique,
		); err != nil {
			return deleted, mapPortError(err, "remove document permissions")
		}
	}
	return deleted, nil
}

func dedupeStrings(values []string) []string {
	unique := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}
