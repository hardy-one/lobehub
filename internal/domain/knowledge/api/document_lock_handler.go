package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func mapDocumentLockResult(result app.DocumentLockResult) *knowledgev1.DocumentLock {
	lock := &knowledgev1.DocumentLock{LockedByOther: result.LockedByOther}
	if result.ExpiresAt != nil {
		lock.ExpiresAt = timestamppb.New(*result.ExpiresAt)
	}
	if result.HolderID != "" {
		holder := result.HolderID
		lock.HolderId = &holder
	}
	if result.OwnerID != "" {
		owner := result.OwnerID
		lock.OwnerId = &owner
	}
	return lock
}

func unlockedDocumentLock() *knowledgev1.DocumentLock {
	return &knowledgev1.DocumentLock{LockedByOther: false}
}

func (h *KnowledgeBaseHandler) lockStore() app.DocumentEditLockStore {
	if h == nil {
		return nil
	}
	return h.editLockStore
}

func isCollaborativeDocument(actor *kernel.ActorContext, rec *store.DocumentRecord) bool {
	if actor == nil || actor.WorkspaceID() == "" || rec == nil {
		return false
	}
	if rec.WorkspaceID == "" {
		return false
	}
	return rec.Visibility != "private"
}

// AcquireDocumentLock acquires or refreshes the collaborative edit lease.
func (h *KnowledgeBaseHandler) AcquireDocumentLock(
	ctx context.Context,
	req *connect.Request[knowledgev1.AcquireDocumentLockRequest],
) (*connect.Response[knowledgev1.AcquireDocumentLockResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	if err := h.assertNotRestricted(ctx, actor, id); err != nil {
		return nil, err
	}
	if actor.WorkspaceID() == "" {
		return connect.NewResponse(&knowledgev1.AcquireDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	doc, err := st.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if !isCollaborativeDocument(actor, doc) {
		return connect.NewResponse(&knowledgev1.AcquireDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	lockStore := h.lockStore()
	if lockStore == nil {
		return connect.NewResponse(&knowledgev1.AcquireDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	ownerID := actor.UserID()
	if req.Msg.OwnerId != nil && *req.Msg.OwnerId != "" {
		ownerID = *req.Msg.OwnerId
	}
	result, acquireErr := lockStore.AcquireEditLock(
		ctx, actor.UserID(), documentResourceType, id, ownerID,
	)
	if acquireErr != nil {
		return connect.NewResponse(&knowledgev1.AcquireDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	return connect.NewResponse(&knowledgev1.AcquireDocumentLockResponse{Lock: mapDocumentLockResult(result)}), nil
}

// GetDocumentLock reads the active edit lease without acquiring it.
func (h *KnowledgeBaseHandler) GetDocumentLock(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetDocumentLockRequest],
) (*connect.Response[knowledgev1.GetDocumentLockResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	if err := h.assertNotRestricted(ctx, actor, id); err != nil {
		return nil, err
	}
	if actor.WorkspaceID() == "" {
		return connect.NewResponse(&knowledgev1.GetDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	doc, err := st.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if !isCollaborativeDocument(actor, doc) {
		return connect.NewResponse(&knowledgev1.GetDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	lockStore := h.lockStore()
	if lockStore == nil {
		return connect.NewResponse(&knowledgev1.GetDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	holder, err := lockStore.GetActiveEditLock(ctx, documentResourceType, id)
	if err != nil || holder == nil {
		return connect.NewResponse(&knowledgev1.GetDocumentLockResponse{Lock: unlockedDocumentLock()}), nil
	}
	lockedByOther := false
	if holder.OwnerID != "" {
		lockedByOther = req.Msg.OwnerId == nil || *req.Msg.OwnerId != holder.OwnerID
	} else {
		lockedByOther = holder.UserID != actor.UserID()
	}
	lock := &knowledgev1.DocumentLock{LockedByOther: lockedByOther}
	if holder.ExpiresAt != nil {
		lock.ExpiresAt = timestamppb.New(*holder.ExpiresAt)
	}
	if holder.UserID != "" {
		holderID := holder.UserID
		lock.HolderId = &holderID
	}
	if holder.OwnerID != "" {
		ownerID := holder.OwnerID
		lock.OwnerId = &ownerID
	}
	return connect.NewResponse(&knowledgev1.GetDocumentLockResponse{Lock: lock}), nil
}

// ReleaseDocumentLock releases the caller's edit lease.
func (h *KnowledgeBaseHandler) ReleaseDocumentLock(
	ctx context.Context,
	req *connect.Request[knowledgev1.ReleaseDocumentLockRequest],
) (*connect.Response[knowledgev1.ReleaseDocumentLockResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	if err := h.assertNotRestricted(ctx, actor, id); err != nil {
		return nil, err
	}
	if actor.WorkspaceID() == "" {
		return connect.NewResponse(&knowledgev1.ReleaseDocumentLockResponse{}), nil
	}
	ownerID := actor.UserID()
	if req.Msg.OwnerId != nil && *req.Msg.OwnerId != "" {
		ownerID = *req.Msg.OwnerId
	}
	if store := h.lockStore(); store != nil {
		_, _ = store.ReleaseEditLock(ctx, actor.UserID(), documentResourceType, id, ownerID)
	}
	return connect.NewResponse(&knowledgev1.ReleaseDocumentLockResponse{}), nil
}
