package api

import (
	"context"
	"encoding/json"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func mapRequiredSaveSource(
	value knowledgev1.DocumentHistorySaveSource,
) (store.DocumentHistorySaveSource, error) {
	switch value {
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE:
		return store.DocumentHistorySaveSourceAutosave, nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL:
		return store.DocumentHistorySaveSourceManual, nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE:
		return store.DocumentHistorySaveSourceRestore, nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM:
		return store.DocumentHistorySaveSourceSystem, nil
	case knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_LLM_CALL:
		return store.DocumentHistorySaveSourceLLMCall, nil
	default:
		return "", invalidArgument("saveSource is invalid")
	}
}

// SaveDocumentHistory creates or coalesces one history version for a visible
// document (baseline saveDocumentHistory).
func (h *KnowledgeBaseHandler) SaveDocumentHistory(
	ctx context.Context,
	req *connect.Request[knowledgev1.SaveDocumentHistoryRequest],
) (*connect.Response[knowledgev1.SaveDocumentHistoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	documentID := msg.GetDocumentId()
	if documentID == "" {
		return nil, invalidArgument("documentId is required")
	}
	if utf16CodeUnitLength(msg.GetEditorData()) > maxDocumentEditorDataChars {
		return nil, invalidArgument("editorData is too long")
	}
	saveSource, err := mapRequiredSaveSource(msg.GetSaveSource())
	if err != nil {
		return nil, err
	}

	if err := h.assertNotRestricted(ctx, actor, documentID); err != nil {
		return nil, err
	}
	if err := h.authorizeDocumentView(ctx, actor, documentID); err != nil {
		return nil, err
	}

	var rawEditorData any
	if err := json.Unmarshal([]byte(msg.GetEditorData()), &rawEditorData); err != nil {
		return nil, invalidArgument("editorData must be valid JSON")
	}
	editorData := core.NormalizeEditorDataDiffNodes(rawEditorData)

	st, err := h.requestHistoryStore(actor)
	if err != nil {
		return nil, err
	}
	result, err := st.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: documentID,
		EditorData: editorData,
		SaveSource: saveSource,
		SavedAt:    h.clockNow(),
	})
	if err != nil {
		return nil, mapStoreError(err)
	}
	if result == nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.SaveDocumentHistoryResponse{
		HistoryId: result.ID,
		SavedAt:   timestamppb.New(result.SavedAt),
	}), nil
}

// SnapshotPageVersion verifies edit access to a visible page and stores its
// live collaboration room as a version. Native collaboration rooms are not
// wired yet, so a visible editable page has no live room and returns
// recorded=false, matching the baseline fallback.
func (h *KnowledgeBaseHandler) SnapshotPageVersion(
	ctx context.Context,
	req *connect.Request[knowledgev1.SnapshotPageVersionRequest],
) (*connect.Response[knowledgev1.SnapshotPageVersionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	documentID := msg.GetDocumentId()
	if documentID == "" {
		return nil, invalidArgument("documentId is required")
	}
	if msg.GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL {
		return nil, invalidArgument("saveSource must be manual")
	}

	if err := h.assertNotRestricted(ctx, actor, documentID); err != nil {
		return nil, err
	}

	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	doc, err := st.FindByIDFull(ctx, documentID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if doc == nil {
		return nil, documentNotFoundError()
	}

	if h == nil || h.canEditDocumentPage == nil {
		return nil, internalError()
	}
	canEdit, err := h.canEditDocumentPage(ctx, app.Actor{
		UserID:      actor.UserID(),
		WorkspaceID: actor.WorkspaceID(),
	}, documentID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if !canEdit {
		return nil, permissionDenied("No permission to edit this page")
	}
	return connect.NewResponse(&knowledgev1.SnapshotPageVersionResponse{Recorded: false}), nil
}
