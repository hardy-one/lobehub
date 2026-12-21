package api

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// Document transport backstops mirroring DOCUMENT_CONTENT_MAX_LENGTH and
// DOCUMENT_EDITOR_DATA_MAX_LENGTH in the baseline zod schemas. They are
// measured in UTF-16 code units, matching JavaScript String#length.
const (
	maxDocumentContentLength   = 10_000_000
	maxDocumentEditorDataChars = 50_000_000
)

// requestWriteContext builds the production write/delete context for the
// authenticated request actor. A blank workspace id selects personal scope.
func (h *KnowledgeBaseHandler) requestWriteContext(
	actor *kernel.ActorContext,
) (*app.DocumentWriteContext, error) {
	if h == nil || h.newWriteContext == nil {
		return nil, internalError()
	}
	wctx := h.newWriteContext(app.Actor{
		UserID:      actor.UserID(),
		WorkspaceID: actor.WorkspaceID(),
	})
	if wctx == nil {
		return nil, internalError()
	}
	return wctx, nil
}

// loadCreatedDocument re-reads the complete created row in the caller's scope
// so the response exposes the full Document projection rather than the partial
// app.CreateDocumentResult.
func (h *KnowledgeBaseHandler) loadCreatedDocument(
	ctx context.Context,
	actor *kernel.ActorContext,
	id string,
) (*knowledgev1.Document, error) {
	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	rec, err := st.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	document, err := mapDocumentRecord(*rec)
	if err != nil {
		return nil, internalError()
	}
	return document, nil
}

// CreateDocument creates one document through the shared app write flow.
func (h *KnowledgeBaseHandler) CreateDocument(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateDocumentRequest],
) (*connect.Response[knowledgev1.CreateDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := mapCreateDocumentRequest(req.Msg)
	if err != nil {
		return nil, err
	}
	wctx, err := h.requestWriteContext(actor)
	if err != nil {
		return nil, err
	}
	created, err := app.CreateDocumentFromInput(ctx, wctx, input)
	if err != nil {
		return nil, mapAppError(err)
	}
	document, err := h.loadCreatedDocument(ctx, actor, created.ID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&knowledgev1.CreateDocumentResponse{Document: document}), nil
}

// CreateDocuments creates several documents in input order.
func (h *KnowledgeBaseHandler) CreateDocuments(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateDocumentsRequest],
) (*connect.Response[knowledgev1.CreateDocumentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	inputs := make([]app.CreateDocumentInput, 0, len(req.Msg.GetDocuments()))
	for _, item := range req.Msg.GetDocuments() {
		if item == nil {
			return nil, invalidArgument("document is required")
		}
		input, mapErr := mapCreateDocumentInput(item)
		if mapErr != nil {
			return nil, mapErr
		}
		inputs = append(inputs, input)
	}
	wctx, err := h.requestWriteContext(actor)
	if err != nil {
		return nil, err
	}
	created, err := app.CreateDocumentsFromInput(ctx, wctx, inputs)
	if err != nil {
		return nil, mapAppError(err)
	}
	documents := make([]*knowledgev1.Document, 0, len(created))
	for _, item := range created {
		document, loadErr := h.loadCreatedDocument(ctx, actor, item.ID)
		if loadErr != nil {
			return nil, loadErr
		}
		documents = append(documents, document)
	}
	return connect.NewResponse(&knowledgev1.CreateDocumentsResponse{Documents: documents}), nil
}

// UpdateDocument updates one visible document through the shared write flow.
func (h *KnowledgeBaseHandler) UpdateDocument(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateDocumentRequest],
) (*connect.Response[knowledgev1.UpdateDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetId() == "" {
		return nil, invalidArgument("id is required")
	}
	if err := validateDocumentContent(msg.Content); err != nil {
		return nil, err
	}
	if err := validateDocumentEditorData(msg.EditorData); err != nil {
		return nil, err
	}

	input := app.UpdateDocumentInput{
		ID:                   msg.GetId(),
		BreakAutosaveWindow:  cloneBoolPointer(msg.BreakAutosaveWindow),
		Content:              optionalStringPtr(msg.Content),
		EditorData:           optionalStringPtr(msg.EditorData),
		FileType:             optionalStringPtr(msg.FileType),
		LockOwnerID:          optionalStringPtr(msg.LockOwnerId),
		Metadata:             mapOptionalMetadata(msg.Metadata),
		OperationID:          msg.GetOperationId(),
		RestoreFromHistoryID: optionalStringPtr(msg.RestoreFromHistoryId),
		Title:                optionalStringPtr(msg.Title),
		WriteSource:          core.DocumentWriteSourceUser,
	}
	if msg.ExpectedUpdatedAt != nil {
		if err := msg.ExpectedUpdatedAt.CheckValid(); err != nil {
			return nil, invalidArgument("expectedUpdatedAt must be a valid timestamp")
		}
		expected := msg.ExpectedUpdatedAt.AsTime()
		input.ExpectedUpdatedAt = &expected
	}
	switch {
	case msg.ParentId == nil:
		input.ParentID = app.AbsentString()
	case *msg.ParentId == "":
		input.ParentID = app.NullString()
	default:
		input.ParentID = app.StringValue(*msg.ParentId)
	}
	saveSource, err := mapDocumentSaveSource(msg.SaveSource)
	if err != nil {
		return nil, err
	}
	input.SaveSource = saveSource

	wctx, err := h.requestWriteContext(actor)
	if err != nil {
		return nil, err
	}
	result, err := app.UpdateDocumentFromInput(ctx, wctx, input)
	if err != nil {
		return nil, mapAppError(err)
	}
	response := &knowledgev1.UpdateDocumentResponse{
		AddedMentionUserIds: append([]string(nil), result.AddedMentionUserIDs...),
		HistoryAppended:     result.HistoryAppended,
		Id:                  result.ID,
		UpdatedAt:           timestamppb.New(result.UpdatedAt),
	}
	if result.SavedAt != nil {
		response.SavedAt = timestamppb.New(*result.SavedAt)
	}
	return connect.NewResponse(response), nil
}

// DeleteDocument hard-deletes one visible document and its visible folder
// descendants.
func (h *KnowledgeBaseHandler) DeleteDocument(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteDocumentRequest],
) (*connect.Response[knowledgev1.DeleteDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	wctx, err := h.requestWriteContext(actor)
	if err != nil {
		return nil, err
	}
	deleted, err := app.DeleteDocumentFromInput(ctx, wctx, id)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteDocumentResponse{Deleted: deleted}), nil
}

// DeleteDocuments hard-deletes a batch of visible documents.
func (h *KnowledgeBaseHandler) DeleteDocuments(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteDocumentsRequest],
) (*connect.Response[knowledgev1.DeleteDocumentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	ids := req.Msg.GetIds()
	for _, id := range ids {
		if id == "" {
			return nil, invalidArgument("document id is required")
		}
	}
	wctx, err := h.requestWriteContext(actor)
	if err != nil {
		return nil, err
	}
	deleted, err := app.DeleteDocumentsFromInput(ctx, wctx, ids)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteDocumentsResponse{Deleted: deleted}), nil
}

func mapCreateDocumentRequest(msg *knowledgev1.CreateDocumentRequest) (app.CreateDocumentInput, error) {
	if err := validateDocumentContent(msg.Content); err != nil {
		return app.CreateDocumentInput{}, err
	}
	if err := validateDocumentEditorData(msg.EditorData); err != nil {
		return app.CreateDocumentInput{}, err
	}
	visibility, err := mapDocumentVisibility(msg.Visibility)
	if err != nil {
		return app.CreateDocumentInput{}, err
	}
	return app.CreateDocumentInput{
		Content:         optionalStringPtr(msg.Content),
		EditorData:      optionalStringPtr(msg.EditorData),
		FileType:        optionalStringPtr(msg.FileType),
		KnowledgeBaseID: msg.GetKnowledgeBaseId(),
		Metadata:        mapOptionalMetadata(msg.Metadata),
		OperationID:     msg.GetOperationId(),
		ParentID:        msg.GetParentId(),
		Slug:            optionalStringPtr(msg.Slug),
		Title:           msg.GetTitle(),
		Visibility:      visibility,
	}, nil
}

func mapCreateDocumentInput(msg *knowledgev1.CreateDocumentInput) (app.CreateDocumentInput, error) {
	if err := validateDocumentContent(msg.Content); err != nil {
		return app.CreateDocumentInput{}, err
	}
	if err := validateDocumentEditorData(msg.EditorData); err != nil {
		return app.CreateDocumentInput{}, err
	}
	visibility, err := mapDocumentVisibility(msg.Visibility)
	if err != nil {
		return app.CreateDocumentInput{}, err
	}
	return app.CreateDocumentInput{
		Content:         optionalStringPtr(msg.Content),
		EditorData:      optionalStringPtr(msg.EditorData),
		FileType:        optionalStringPtr(msg.FileType),
		KnowledgeBaseID: msg.GetKnowledgeBaseId(),
		Metadata:        mapOptionalMetadata(msg.Metadata),
		ParentID:        msg.GetParentId(),
		Slug:            optionalStringPtr(msg.Slug),
		Title:           msg.GetTitle(),
		Visibility:      visibility,
	}, nil
}

func mapDocumentVisibility(value *knowledgev1.DocumentVisibility) (*string, error) {
	if value == nil {
		return nil, nil
	}
	var mapped string
	switch *value {
	case knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE:
		mapped = "private"
	case knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC:
		mapped = "public"
	default:
		return nil, invalidArgument("visibility must be private or public")
	}
	return &mapped, nil
}

func mapDocumentSaveSource(value *knowledgev1.DocumentHistorySaveSource) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE:
		return string(store.DocumentHistorySaveSourceAutosave), nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL:
		return string(store.DocumentHistorySaveSourceManual), nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE:
		return string(store.DocumentHistorySaveSourceRestore), nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM:
		return string(store.DocumentHistorySaveSourceSystem), nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_LLM_CALL:
		return string(store.DocumentHistorySaveSourceLLMCall), nil
	default:
		return "", invalidArgument("saveSource is invalid")
	}
}

func mapOptionalMetadata(metadata *structpb.Struct) map[string]any {
	if metadata == nil {
		return nil
	}
	return metadata.AsMap()
}

func validateDocumentContent(content *string) error {
	if content == nil {
		return nil
	}
	if utf16CodeUnitLength(*content) > maxDocumentContentLength {
		return invalidArgument("content is too long")
	}
	return nil
}

func validateDocumentEditorData(editorData *string) error {
	if editorData == nil {
		return nil
	}
	if utf16CodeUnitLength(*editorData) > maxDocumentEditorDataChars {
		return invalidArgument("editorData is too long")
	}
	return nil
}

func utf16CodeUnitLength(value string) int {
	length := 0
	for _, r := range value {
		if r > 0xffff {
			length += 2
		} else {
			length++
		}
	}
	return length
}

func cloneBoolPointer(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
