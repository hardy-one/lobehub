package api

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// freeDocumentHistoryWindow mirrors FREE_DOCUMENT_HISTORY_WINDOW_DAYS (30
// days) from src/const/documentHistory.ts and getFreeDocumentHistorySince in
// apps/server/src/routers/lambda/document.ts.
const freeDocumentHistoryWindow = 30 * 24 * time.Hour

func workspaceIDOption(actor *kernel.ActorContext) *string {
	if ws := actor.WorkspaceID(); ws != "" {
		return &ws
	}
	return nil
}

func (h *KnowledgeBaseHandler) clockNow() time.Time {
	now := time.Now
	if h != nil && h.now != nil {
		now = h.now
	}
	return now()
}

func (h *KnowledgeBaseHandler) historySince() time.Time {
	return h.clockNow().Add(-freeDocumentHistoryWindow)
}

func (h *KnowledgeBaseHandler) requestDocumentStore(actor *kernel.ActorContext) (documentStore, error) {
	if h == nil || h.newDocumentStore == nil {
		return nil, internalError()
	}
	return h.newDocumentStore(h.db, store.DocumentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	}), nil
}

func (h *KnowledgeBaseHandler) requestHistoryStore(actor *kernel.ActorContext) (documentHistoryStore, error) {
	if h == nil || h.newHistoryStore == nil {
		return nil, internalError()
	}
	return h.newHistoryStore(h.db, store.DocumentHistoryStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	}), nil
}

// GetDocument returns one visible document with its complete content and
// editor state.
func (h *KnowledgeBaseHandler) GetDocument(ctx context.Context, req *connect.Request[knowledgev1.GetDocumentRequest]) (*connect.Response[knowledgev1.GetDocumentResponse], error) {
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

	if err := h.assertNotRestricted(ctx, actor, id); err != nil {
		return nil, err
	}

	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	rec, err := st.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if rec == nil {
		if actor.WorkspaceID() != "" {
			access, viewErr := h.checkDocumentViewAccess(ctx, actor, id)
			if viewErr != nil {
				return nil, viewErr
			}
			if access == wiring.DocumentViewAccessDenied {
				return nil, permissionDenied(documentViewForbiddenMessage)
			}
		}
		return nil, documentNotFoundError()
	}
	if actor.WorkspaceID() != "" {
		access, viewErr := h.checkDocumentViewAccess(ctx, actor, id)
		if viewErr != nil {
			return nil, viewErr
		}
		if access == wiring.DocumentViewAccessDenied {
			return nil, permissionDenied(documentViewForbiddenMessage)
		}
		if access != wiring.DocumentViewAccessAllowed {
			return nil, documentNotFoundError()
		}
	}
	document, err := mapDocumentRecord(*rec)
	if err != nil {
		return nil, internalError()
	}
	if documentSourceNeedsResolution(rec) {
		resolved, resolveErr := h.resolveDocumentSource(ctx, *rec)
		if resolveErr != nil {
			return nil, resolveErr
		}
		document.Source = resolved
	}
	return connect.NewResponse(&knowledgev1.GetDocumentResponse{Document: document}), nil
}

// documentSourceNeedsResolution mirrors the baseline getDocumentById guard:
// only file-backed documents whose stored source is not an absolute http(s)
// URL are resolved through the file URL accessor.
func documentSourceNeedsResolution(rec *store.DocumentRecord) bool {
	if rec == nil || rec.Source == "" {
		return false
	}
	if rec.SourceType != "file" && rec.FileID == "" {
		return false
	}
	lower := strings.ToLower(rec.Source)
	return !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")
}

// resolveDocumentSource mirrors FileService.getFileAccessUrl({ fileId, id,
// url }) for a document source: production callers receive the /f/{id} proxy
// URL using file_id (falling back to the document id); development callers
// receive the public or SigV4 presigned URL for the stored key.
func (h *KnowledgeBaseHandler) resolveDocumentSource(
	ctx context.Context,
	rec store.DocumentRecord,
) (string, error) {
	if h == nil || h.urlAccessor == nil {
		return "", newConnectError(
			connect.CodeFailedPrecondition, "object storage is not configured",
		)
	}
	fileID := rec.FileID
	if fileID == "" {
		fileID = rec.ID
	}
	resolved, err := h.urlAccessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
		ID:       fileID,
		FileType: rec.FileType,
		Name:     rec.Filename,
		URL:      rec.Source,
		Metadata: rec.Metadata,
	})
	if err != nil {
		return "", mapFileURLError(err)
	}
	return resolved, nil
}

// ListDocumentHistory returns a reverse-chronological page of history for a
// visible document.
func (h *KnowledgeBaseHandler) ListDocumentHistory(ctx context.Context, req *connect.Request[knowledgev1.ListDocumentHistoryRequest]) (*connect.Response[knowledgev1.ListDocumentHistoryResponse], error) {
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

	input := store.ListDocumentHistoryInput{DocumentID: documentID}
	if msg.Limit != nil {
		if msg.GetLimit() < 1 {
			return nil, invalidArgument("limit must be at least 1")
		}
		limit := int(msg.GetLimit())
		input.Limit = &limit
	}
	if msg.IncludeCurrent != nil {
		includeCurrent := msg.GetIncludeCurrent()
		input.IncludeCurrent = &includeCurrent
	}
	if (msg.BeforeId != nil) != (msg.BeforeSavedAt != nil) {
		return nil, invalidArgument("beforeId and beforeSavedAt must be provided together")
	}
	if msg.BeforeId != nil {
		beforeID := msg.GetBeforeId()
		input.BeforeID = &beforeID
	}
	if msg.BeforeSavedAt != nil {
		if err := msg.BeforeSavedAt.CheckValid(); err != nil {
			return nil, invalidArgument("beforeSavedAt must be a valid timestamp")
		}
		beforeSavedAt := msg.BeforeSavedAt.AsTime()
		input.BeforeSavedAt = &beforeSavedAt
	}

	if err := h.assertNotRestricted(ctx, actor, documentID); err != nil {
		return nil, err
	}
	if err := h.authorizeDocumentView(ctx, actor, documentID); err != nil {
		return nil, err
	}

	st, err := h.requestHistoryStore(actor)
	if err != nil {
		return nil, err
	}
	since := h.historySince()
	result, err := st.ListHistory(ctx, input, store.DocumentHistoryAccessOptions{HistorySince: &since})
	if err != nil {
		return nil, mapStoreError(err)
	}
	items, err := mapHistoryListItems(result.Items)
	if err != nil {
		return nil, internalError()
	}

	response := &knowledgev1.ListDocumentHistoryResponse{Items: items}
	if result.NextBeforeID != nil {
		nextID := *result.NextBeforeID
		response.NextBeforeId = &nextID
	}
	if result.NextBeforeSavedAt != nil {
		response.NextBeforeSavedAt = timestamppb.New(*result.NextBeforeSavedAt)
	}
	return connect.NewResponse(response), nil
}

// GetDocumentHistoryItem returns one history snapshot (or the synthetic head).
func (h *KnowledgeBaseHandler) GetDocumentHistoryItem(ctx context.Context, req *connect.Request[knowledgev1.GetDocumentHistoryItemRequest]) (*connect.Response[knowledgev1.GetDocumentHistoryItemResponse], error) {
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
	historyID := msg.GetHistoryId()
	if historyID == "" {
		return nil, invalidArgument("historyId is required")
	}

	if err := h.assertNotRestricted(ctx, actor, documentID); err != nil {
		return nil, err
	}
	if err := h.authorizeDocumentView(ctx, actor, documentID); err != nil {
		return nil, err
	}

	st, err := h.requestHistoryStore(actor)
	if err != nil {
		return nil, err
	}
	since := h.historySince()
	item, err := st.GetHistory(ctx, documentID, historyID, store.DocumentHistoryAccessOptions{HistorySince: &since})
	if err != nil {
		return nil, mapStoreError(err)
	}
	mapped, err := mapHistoryItem(item)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetDocumentHistoryItemResponse{Item: mapped}), nil
}

// CompareDocumentHistoryItems reads the two requested history snapshots for
// comparison.
func (h *KnowledgeBaseHandler) CompareDocumentHistoryItems(ctx context.Context, req *connect.Request[knowledgev1.CompareDocumentHistoryItemsRequest]) (*connect.Response[knowledgev1.CompareDocumentHistoryItemsResponse], error) {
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
	fromHistoryID := msg.GetFromHistoryId()
	if fromHistoryID == "" {
		return nil, invalidArgument("fromHistoryId is required")
	}
	toHistoryID := msg.GetToHistoryId()
	if toHistoryID == "" {
		return nil, invalidArgument("toHistoryId is required")
	}

	if err := h.assertNotRestricted(ctx, actor, documentID); err != nil {
		return nil, err
	}
	if err := h.authorizeDocumentView(ctx, actor, documentID); err != nil {
		return nil, err
	}

	st, err := h.requestHistoryStore(actor)
	if err != nil {
		return nil, err
	}
	since := h.historySince()
	result, err := st.GetHistoryItems(ctx, documentID, fromHistoryID, toHistoryID, store.DocumentHistoryAccessOptions{HistorySince: &since})
	if err != nil {
		return nil, mapStoreError(err)
	}
	from, err := mapHistoryItem(&result.From)
	if err != nil {
		return nil, internalError()
	}
	to, err := mapHistoryItem(&result.To)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CompareDocumentHistoryItemsResponse{From: from, To: to}), nil
}
