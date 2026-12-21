package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

const (
	messageParentDocumentNotFound = "Parent document not found"
	messageInvalidEditorData      = "Invalid editorData JSON"
)

// AssertCanCreateUnderParent mirrors assertCanCreateUnderParent in
// apps/server/src/services/document/writeFlow.ts:44-57.
//
// In personal scope or without a parent id it returns nil without touching any
// port. In workspace scope the parent must exist, belong to the caller's
// workspace and not be private to another user; otherwise it fails with
// NOT_FOUND "Parent document not found". Afterwards the parent must not be
// restricted knowledge-base content (FORBIDDEN from the access port).
func AssertCanCreateUnderParent(
	ctx context.Context,
	wctx *DocumentWriteContext,
	parentID string,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if wctx == nil {
		return configError(ErrDocumentWriteContextRequired)
	}
	if wctx.Actor.WorkspaceID == "" || parentID == "" {
		return nil
	}
	if wctx.ResourceMeta == nil {
		return configError(ErrResourceMetaReaderRequired)
	}

	meta, err := wctx.ResourceMeta.GetResourceMeta(ctx, ResourceTypeDocument, parentID)
	if err != nil {
		return mapPortError(err, "get parent document resource meta")
	}
	if meta == nil ||
		meta.WorkspaceID != wctx.Actor.WorkspaceID ||
		(meta.Visibility == "private" && meta.UserID != wctx.Actor.UserID) {
		return NewNotFoundError(messageParentDocumentNotFound)
	}
	return assertContentsNotInRestrictedKnowledgeBase(ctx, wctx, []string{parentID})
}

// AssertCanCreateInKnowledgeBase mirrors assertCanCreateInKnowledgeBase in
// writeFlow.ts:64-72. Personal scope or a blank id returns nil. In workspace
// scope it trims the id and asks the knowledge-base access port whether the
// caller may browse the library; the port's error is propagated (typed errors
// keep their kind/message).
func AssertCanCreateInKnowledgeBase(
	ctx context.Context,
	wctx *DocumentWriteContext,
	knowledgeBaseID string,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if wctx == nil {
		return configError(ErrDocumentWriteContextRequired)
	}
	if wctx.Actor.WorkspaceID == "" {
		return nil
	}
	id := strings.TrimSpace(knowledgeBaseID)
	if id == "" {
		return nil
	}
	if wctx.KnowledgeBaseAccess == nil {
		return configError(ErrKnowledgeBaseAccessRequired)
	}
	if err := wctx.KnowledgeBaseAccess.AssertKnowledgeBaseBrowsable(ctx, wctx.Actor, id); err != nil {
		return mapPortError(err, "assert knowledge base browsable")
	}
	return nil
}

// CreateDocumentFromInput mirrors createDocumentFromInput in writeFlow.ts:172-193.
//
// Order of operations (identical to the baseline):
//  1. resolve input.parentId as a folder slug through DocumentLookup.FindBySlug
//     when set (a slug that is not found is kept as an id);
//  2. AssertCanCreateUnderParent on the resolved parent;
//  3. AssertCanCreateInKnowledgeBase on the knowledge base id;
//  4. parse serialized editorData and run core.ResolveDocumentWrite;
//  5. enforce the per-document character limit through
//     core.AssertDocumentWriteWithinLimit (source user, previous count 0);
//  6. create through DocumentWriter;
//  7. in workspace scope, seed the document's default access level (`edit`)
//     when the created document is not private.
//
// Any refusal before step 6 leaves DocumentWriter uncalled.
func CreateDocumentFromInput(
	ctx context.Context,
	wctx *DocumentWriteContext,
	input CreateDocumentInput,
) (CreateDocumentResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return CreateDocumentResult{}, err
	}
	if wctx == nil {
		return CreateDocumentResult{}, configError(ErrDocumentWriteContextRequired)
	}
	if wctx.DocumentWriter == nil {
		return CreateDocumentResult{}, configError(ErrDocumentWriterRequired)
	}
	// Validated up front so a workspace create cannot write a document and
	// then fail to seed its permission row.
	if wctx.Actor.WorkspaceID != "" && wctx.ResourcePermissions == nil {
		return CreateDocumentResult{}, configError(ErrResourcePermissionRequired)
	}

	resolvedParentID := input.ParentID
	if resolvedParentID != "" {
		if wctx.Documents == nil {
			return CreateDocumentResult{}, configError(ErrDocumentLookupRequired)
		}
		docBySlug, err := wctx.Documents.FindBySlug(ctx, resolvedParentID)
		if err != nil {
			return CreateDocumentResult{}, mapPortError(err, "find parent document by slug")
		}
		if docBySlug != nil {
			resolvedParentID = docBySlug.ID
		}
	}

	if err := AssertCanCreateUnderParent(ctx, wctx, resolvedParentID); err != nil {
		return CreateDocumentResult{}, err
	}
	if err := AssertCanCreateInKnowledgeBase(ctx, wctx, input.KnowledgeBaseID); err != nil {
		return CreateDocumentResult{}, err
	}

	parsedEditorData, err := parseEditorData(input.EditorData)
	if err != nil {
		return CreateDocumentResult{}, err
	}
	resolved, err := core.ResolveDocumentWrite(ctx, wctx.SnapshotBuilder, core.ResolveDocumentWriteParams{
		Content:    copyStringPtr(input.Content),
		EditorData: parsedEditorData,
		FileType:   derefString(input.FileType),
		Title:      input.Title,
	})
	if err != nil {
		return CreateDocumentResult{}, mapWriteError(err, "resolve document write")
	}

	charCount := core.MeasureDocumentCharCount(resolved.Content, resolved.EditorData)
	if err := core.AssertDocumentWriteWithinLimit(ctx, wctx.CharLimitChecker, core.AssertDocumentWriteWithinLimitParams{
		CharCount:         charCount,
		PreviousCharCount: 0,
		Source:            core.DocumentWriteSourceUser,
		UserID:            wctx.Actor.UserID,
		WorkspaceID:       workspaceIDPtr(wctx.Actor.WorkspaceID),
	}); err != nil {
		return CreateDocumentResult{}, mapWriteError(err, "check document write limit")
	}

	if err := ctx.Err(); err != nil {
		return CreateDocumentResult{}, err
	}

	created, err := wctx.DocumentWriter.CreateDocument(ctx, CreateDocumentParams{
		Content:         resolved.Content,
		EditorData:      resolved.EditorData,
		FileType:        copyStringPtr(input.FileType),
		KnowledgeBaseID: input.KnowledgeBaseID,
		Metadata:        input.Metadata,
		ParentID:        resolvedParentID,
		Slug:            copyStringPtr(input.Slug),
		Title:           input.Title,
		Visibility:      copyStringPtr(input.Visibility),
	})
	if err != nil {
		return CreateDocumentResult{}, mapPortError(err, "create document")
	}

	if wctx.Actor.WorkspaceID != "" && created.Visibility != "private" {
		if err := wctx.ResourcePermissions.SetAccessLevel(ctx, SetAccessLevelParams{
			WorkspaceID:  wctx.Actor.WorkspaceID,
			ResourceType: ResourceTypeDocument,
			ResourceID:   created.ID,
			AccessLevel:  DefaultDocumentAccessLevel,
			CreatedBy:    wctx.Actor.UserID,
		}); err != nil {
			return CreateDocumentResult{}, mapPortError(err, "set document access level")
		}
	}
	if input.OperationID != "" && wctx.WorkRegistrar != nil {
		_ = wctx.WorkRegistrar.RegisterDocumentWork(ctx, DocumentWorkRegistrationParams{
			Actor:          wctx.Actor,
			DocumentID:     created.ID,
			OperationID:    input.OperationID,
			ChangeType:     "created",
			ToolName:       "createDocument",
			ToolIdentifier: "lobehub-document",
		})
	}
	return created, nil
}

// UpdateDocumentFromInput mirrors updateDocumentFromInput in writeFlow.ts:194-267.
//
// Order of operations (identical to the baseline):
//  1. reject restricted knowledge-base content for the document id;
//  2. load the current document when parentId is present or a content-only
//     write lacks fileType/title;
//  3. when parentId is present and actually changes, re-check the old parent,
//     check the new parent, and run core.AssertValidDocumentParent for the new
//     parent (self, existence, library, folder and cycle rules). An unchanged
//     parent is not re-checked;
//  4. parse serialized editorData and run core.ResolveDocumentWrite with
//     fileType/title falling back to the stored document;
//  5. update through RoomWriter;
//  6. if the update added mentions and returned savedAt in workspace scope,
//     run the best-effort mention notification fan-out (deferred through
//     AfterResponse when provided, otherwise immediately; errors are ignored).
func UpdateDocumentFromInput(
	ctx context.Context,
	wctx *DocumentWriteContext,
	input UpdateDocumentInput,
) (UpdateDocumentResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return UpdateDocumentResult{}, err
	}
	if wctx == nil {
		return UpdateDocumentResult{}, configError(ErrDocumentWriteContextRequired)
	}
	if wctx.RoomWriter == nil {
		return UpdateDocumentResult{}, configError(ErrRoomWriterRequired)
	}

	editorDataString := input.EditorData != nil && *input.EditorData != ""
	needsStoredDocument := input.Content != nil &&
		!editorDataString &&
		(input.FileType == nil || input.Title == nil)

	if err := assertContentsNotInRestrictedKnowledgeBase(ctx, wctx, []string{input.ID}); err != nil {
		return UpdateDocumentResult{}, err
	}

	var currentDocument *DocumentRecord
	if input.ParentID.Set || needsStoredDocument {
		if wctx.Documents == nil {
			return UpdateDocumentResult{}, configError(ErrDocumentLookupRequired)
		}
		doc, err := wctx.Documents.FindByID(ctx, input.ID)
		if err != nil {
			return UpdateDocumentResult{}, mapPortError(err, "find document")
		}
		currentDocument = doc
	}

	if input.ParentID.Set {
		currentParentID := ""
		if currentDocument != nil {
			currentParentID = currentDocument.ParentID
		}
		if !parentsEqual(currentParentID, input.ParentID) {
			if currentParentID != "" {
				if err := AssertCanCreateUnderParent(ctx, wctx, currentParentID); err != nil {
					return UpdateDocumentResult{}, err
				}
			}
			if input.ParentID.Value != nil && *input.ParentID.Value != "" {
				nextParentID := *input.ParentID.Value
				if err := AssertCanCreateUnderParent(ctx, wctx, nextParentID); err != nil {
					return UpdateDocumentResult{}, err
				}
				if wctx.Documents == nil {
					return UpdateDocumentResult{}, configError(ErrDocumentLookupRequired)
				}
				fileBacked := currentDocument != nil && currentDocument.FileID != ""
				knowledgeBaseID := ""
				if currentDocument != nil {
					knowledgeBaseID = currentDocument.KnowledgeBaseID
				}
				if err := core.AssertValidDocumentParent(
					ctx,
					coreDocumentLookup{lookup: wctx.Documents},
					core.DocumentParentInput{
						DocumentID:      input.ID,
						FileBacked:      fileBacked,
						KnowledgeBaseID: knowledgeBaseID,
						ParentID:        nextParentID,
					},
				); err != nil {
					return UpdateDocumentResult{}, mapWriteError(err, "assert valid document parent")
				}
			}
		}
	}

	parsedEditorData, err := parseEditorData(input.EditorData)
	if err != nil {
		return UpdateDocumentResult{}, err
	}
	effectiveFileType := ""
	effectiveTitle := ""
	if input.FileType != nil {
		effectiveFileType = *input.FileType
	} else if currentDocument != nil {
		effectiveFileType = currentDocument.FileType
	}
	if input.Title != nil {
		effectiveTitle = *input.Title
	} else if currentDocument != nil {
		effectiveTitle = currentDocument.Title
	}

	resolved, err := core.ResolveDocumentWrite(ctx, wctx.SnapshotBuilder, core.ResolveDocumentWriteParams{
		Content:    copyStringPtr(input.Content),
		EditorData: parsedEditorData,
		FileType:   effectiveFileType,
		Title:      effectiveTitle,
	})
	if err != nil {
		return UpdateDocumentResult{}, mapWriteError(err, "resolve document write")
	}

	if err := ctx.Err(); err != nil {
		return UpdateDocumentResult{}, err
	}

	result, err := wctx.RoomWriter.UpdateDocumentThroughRoom(ctx, input.ID, UpdateDocumentParams{
		BreakAutosaveWindow:  input.BreakAutosaveWindow,
		Content:              resolved.Content,
		EditorData:           resolved.EditorData,
		ExpectedUpdatedAt:    input.ExpectedUpdatedAt,
		FileType:             input.FileType,
		History:              input.History,
		LockOwnerID:          input.LockOwnerID,
		Metadata:             input.Metadata,
		Origin:               input.Origin,
		ParentID:             input.ParentID,
		RestoreFromHistoryID: input.RestoreFromHistoryID,
		SaveSource:           input.SaveSource,
		Title:                input.Title,
		WriteSource:          input.WriteSource,
	}, wctx.Actor)
	if err != nil {
		return UpdateDocumentResult{}, mapPortError(err, "update document through room")
	}

	if result.Changed && wctx.Actor.WorkspaceID != "" && wctx.ResourceEvents != nil {
		_ = wctx.ResourceEvents.PublishResourceEvent(ctx, ResourceEvent{
			ActorID:      wctx.Actor.UserID,
			ResourceType: "document",
			ResourceID:   input.ID,
			Type:         "doc.updated",
		})
	}
	if wctx.Actor.WorkspaceID != "" && len(result.AddedMentionUserIDs) > 0 && result.SavedAt != nil {
		notifyMentionBestEffort(ctx, wctx, input.ID, result.AddedMentionUserIDs, *result.SavedAt)
	}
	if input.OperationID != "" &&
		(input.Content != nil || input.Title != nil) &&
		wctx.WorkRegistrar != nil {
		_ = wctx.WorkRegistrar.RegisterDocumentWork(ctx, DocumentWorkRegistrationParams{
			Actor:          wctx.Actor,
			DocumentID:     input.ID,
			OperationID:    input.OperationID,
			ChangeType:     "updated",
			ToolName:       "updateDocument",
			ToolIdentifier: "lobehub-document",
		})
	}
	return result, nil
}

func assertContentsNotInRestrictedKnowledgeBase(
	ctx context.Context,
	wctx *DocumentWriteContext,
	ids []string,
) error {
	if wctx.Actor.WorkspaceID == "" || len(ids) == 0 {
		return nil
	}
	if wctx.KnowledgeBaseAccess == nil {
		return configError(ErrKnowledgeBaseAccessRequired)
	}
	if err := wctx.KnowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase(
		ctx,
		wctx.Actor,
		ids,
	); err != nil {
		return mapPortError(err, "assert contents not in restricted knowledge base")
	}
	return nil
}

// notifyMentionBestEffort mirrors notifyDocumentMentionsBestEffort in
// writeFlow.ts:80-135 (the helper is invoked only when workspace scope,
// addedMentionUserIds and savedAt are present).
func notifyMentionBestEffort(
	ctx context.Context,
	wctx *DocumentWriteContext,
	documentID string,
	mentionedUserIDs []string,
	savedAt time.Time,
) {
	recipients := make([]string, 0, len(mentionedUserIDs))
	seen := make(map[string]struct{}, len(mentionedUserIDs))
	for _, userID := range mentionedUserIDs {
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		if userID == wctx.Actor.UserID {
			continue
		}
		recipients = append(recipients, userID)
	}
	if len(recipients) == 0 {
		return
	}
	// Mention delivery is best-effort: a missing optional port must never fail
	// the update that already succeeded.
	if wctx.ResourceMeta == nil ||
		wctx.WorkspacePermissions == nil ||
		wctx.DocumentContentAccess == nil ||
		wctx.MentionNotifier == nil {
		return
	}

	work := func() {
		defer func() { _ = recover() }()
		workCtx := context.WithoutCancel(ctx)

		meta, err := wctx.ResourceMeta.GetResourceMeta(workCtx, ResourceTypeDocument, documentID)
		if err != nil || meta == nil {
			return
		}
		permissionsByUserID, err := wctx.WorkspacePermissions.GetWorkspaceUsersPermissions(
			workCtx,
			WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           append([]string(nil), recipients...),
				WorkspaceID:       wctx.Actor.WorkspaceID,
			},
		)
		if err != nil {
			return
		}
		for _, recipientUserID := range recipients {
			grantedPermissions, ok := permissionsByUserID[recipientUserID]
			if !ok {
				continue
			}
			canView, err := wctx.DocumentContentAccess.CanViewDocumentContent(
				workCtx,
				CanViewDocumentContentParams{
					GrantedPermissions: grantedPermissions,
					Meta:               *meta,
					ResourceID:         documentID,
					UserID:             recipientUserID,
					WorkspaceID:        wctx.Actor.WorkspaceID,
				},
			)
			if err != nil {
				// Baseline catches the whole batch failure and logs it; mention
				// delivery never changes the update result.
				return
			}
			if !canView {
				continue
			}
			_ = wctx.MentionNotifier.NotifyDocumentMention(workCtx, DocumentMentionParams{
				ActorUserID:     wctx.Actor.UserID,
				DocumentID:      documentID,
				RecipientUserID: recipientUserID,
				SavedAt:         savedAt,
				WorkspaceID:     wctx.Actor.WorkspaceID,
			})
		}
	}

	if wctx.AfterResponse != nil {
		func() {
			defer func() { _ = recover() }()
			wctx.AfterResponse.ScheduleAfterResponse(work)
		}()
		return
	}
	work()
}

type coreDocumentLookup struct {
	lookup DocumentLookup
}

func (l coreDocumentLookup) FindByID(
	ctx context.Context,
	id string,
) (*core.DocumentParentRecord, error) {
	record, err := l.lookup.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	return &core.DocumentParentRecord{
		ID:              record.ID,
		FileType:        record.FileType,
		KnowledgeBaseID: record.KnowledgeBaseID,
	}, nil
}

func (l coreDocumentLookup) IsAncestorOf(
	ctx context.Context,
	ancestorID string,
	nodeID string,
) (bool, error) {
	return l.lookup.IsAncestorOf(ctx, ancestorID, nodeID)
}

func parseEditorData(raw *string) (any, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal([]byte(*raw), &value); err != nil {
		return nil, &Error{
			kind:    ErrorKindBadRequest,
			message: messageInvalidEditorData,
			cause:   err,
		}
	}
	return value, nil
}

func mapPortError(err error, operation string) error {
	return mapWriteError(err, operation)
}

func mapWriteError(err error, operation string) error {
	if err == nil {
		return nil
	}
	if isContextError(err) {
		return err
	}
	if _, ok := AsError(err); ok {
		return err
	}
	var parentErr *core.DocumentParentError
	if errors.As(err, &parentErr) && parentErr != nil {
		return &Error{
			kind:    ErrorKindBadRequest,
			message: parentErr.Error(),
			cause:   parentErr,
		}
	}
	var limitErr *core.DocumentCharLimitError
	if errors.As(err, &limitErr) && limitErr != nil {
		return &Error{
			kind:    ErrorKindBadRequest,
			message: limitErr.Error(),
			cause:   limitErr,
			data:    limitErr.Data,
		}
	}
	return internalError(operation, err)
}

func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func normalizeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func parentsEqual(currentParentID string, next OptionalString) bool {
	if !next.Set {
		return true
	}
	if next.Value == nil {
		return currentParentID == ""
	}
	// A current SQL NULL ("") never equals an explicit string, even "".
	return currentParentID != "" && currentParentID == *next.Value
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func workspaceIDPtr(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	copied := workspaceID
	return &copied
}
