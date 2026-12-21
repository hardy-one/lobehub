package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	documentViewForbiddenMessage            = "You do not have permission to view this document"
	documentWorkspaceForbiddenMessage       = "You do not have permission to view this resource"
	knowledgeBaseAccessRequiredErrorMessage = "You do not have permission to view this resource"
	knowledgeItemsNotFoundMessage           = "One or more resources were not found or are not accessible"

	knowledgeBaseCreatePermission = "knowledge_base:create"
	knowledgeBaseUpdatePermission = "knowledge_base:update"
	knowledgeBaseDeletePermission = "knowledge_base:delete"
)

// appActor converts the verified kernel actor into the knowledge app actor
// shape used by the wiring access adapters.
func appActor(actor *kernel.ActorContext) app.Actor {
	if actor == nil {
		return app.Actor{}
	}
	return app.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

// assertNotRestricted applies the restricted knowledge-base content guard for
// workspace requests. Personal scope short-circuits inside the adapter; when
// the adapter is absent (unit-test fakes) the guard is a no-op.
func (h *KnowledgeBaseHandler) assertNotRestricted(
	ctx context.Context,
	actor *kernel.ActorContext,
	ids ...string,
) error {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil {
		return nil
	}
	if actor == nil || actor.WorkspaceID() == "" || len(ids) == 0 {
		return nil
	}
	if err := h.knowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase(
		ctx, appActor(actor), ids,
	); err != nil {
		return mapAppError(err)
	}
	return nil
}

// checkDocumentViewAccess resolves the workspace view permission for a
// document. Personal scope and unit-test fakes (nil resolver) are treated as
// allowed and rely on the scoped store read. DB/context errors collapse to
// Connect's sanitized mapping.
func (h *KnowledgeBaseHandler) checkDocumentViewAccess(
	ctx context.Context,
	actor *kernel.ActorContext,
	documentID string,
) (wiring.DocumentViewAccess, error) {
	if h == nil || h.documentViewAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return wiring.DocumentViewAccessAllowed, nil
	}
	access, err := h.documentViewAccess.ResolveDocumentViewAccess(
		ctx, appActor(actor), documentID,
	)
	if err != nil {
		return wiring.DocumentViewAccessNone, mapAppError(err)
	}
	return access, nil
}

// authorizeDocumentView denies a visible workspace document the caller does
// not have permission to view. None is left to the caller/store so missing and
// cross-workspace documents keep their not-found/empty semantics.
func (h *KnowledgeBaseHandler) authorizeDocumentView(
	ctx context.Context,
	actor *kernel.ActorContext,
	documentID string,
) error {
	access, err := h.checkDocumentViewAccess(ctx, actor, documentID)
	if err != nil {
		return err
	}
	if access == wiring.DocumentViewAccessDenied {
		return permissionDenied(documentViewForbiddenMessage)
	}
	return nil
}

// requireWorkspaceMember rejects a caller carrying a workspace scope without an
// active workspace membership before workspace-wide read endpoints.
func (h *KnowledgeBaseHandler) requireWorkspaceMember(
	ctx context.Context,
	actor *kernel.ActorContext,
) error {
	if h == nil || h.db == nil || h.documentViewAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return nil
	}
	active, err := h.documentViewAccess.IsActiveWorkspaceMember(ctx, appActor(actor))
	if err != nil {
		return mapAppError(err)
	}
	if !active {
		return permissionDenied(documentWorkspaceForbiddenMessage)
	}
	return nil
}

// restrictedKnowledgeBaseIDs returns the caller-relative restricted KB ids used
// to exclude their documents from listings.
func (h *KnowledgeBaseHandler) restrictedKnowledgeBaseIDs(
	ctx context.Context,
	actor *kernel.ActorContext,
) ([]string, error) {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return nil, nil
	}
	ids, err := h.knowledgeBaseAccess.RestrictedKnowledgeBaseIDs(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return ids, nil
}

// assertKnowledgeBaseBrowsable mirrors assertKnowledgeBaseBrowsable: personal
// scope passes through, workspace scope requires the library to be in the
// caller's workspace and the caller to be allowed to browse its internal
// content (creator, curator or collaborator edit).
func (h *KnowledgeBaseHandler) assertKnowledgeBaseBrowsable(
	ctx context.Context,
	actor *kernel.ActorContext,
	knowledgeBaseID string,
) error {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return nil
	}
	if err := h.knowledgeBaseAccess.AssertKnowledgeBaseBrowsable(
		ctx, appActor(actor), knowledgeBaseID,
	); err != nil {
		return mapAppError(err)
	}
	return nil
}

// assertScopedPermission mirrors the `withScopedPermission(action)` tRPC
// middleware for workspace-scoped knowledge-base writes.
func (h *KnowledgeBaseHandler) assertScopedPermission(
	ctx context.Context,
	actor *kernel.ActorContext,
	action string,
) error {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return nil
	}
	if err := h.knowledgeBaseAccess.AssertWorkspaceScopedPermission(
		ctx, appActor(actor), action,
	); err != nil {
		return mapAppError(err)
	}
	return nil
}

// workspaceScopedPermissionMatches mirrors getWorkspaceScopedPermissionMatches
// for the caller's workspace. Personal scope returns false,false.
func (h *KnowledgeBaseHandler) workspaceScopedPermissionMatches(
	ctx context.Context,
	actor *kernel.ActorContext,
	action string,
) (bool, bool, error) {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return false, false, nil
	}
	hasAll, hasOwner, err := h.knowledgeBaseAccess.WorkspaceScopedPermissionMatches(
		ctx, appActor(actor), action,
	)
	if err != nil {
		return false, false, mapAppError(err)
	}
	return hasAll, hasOwner, nil
}

// useLevelKnowledgeBaseIDSet returns the workspace's memberRestricted
// knowledge-base ids as a set.
func (h *KnowledgeBaseHandler) useLevelKnowledgeBaseIDSet(
	ctx context.Context,
	actor *kernel.ActorContext,
) (map[string]struct{}, error) {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return map[string]struct{}{}, nil
	}
	ids, err := h.knowledgeBaseAccess.UseLevelKnowledgeBaseIDs(ctx, actor.WorkspaceID())
	if err != nil {
		return nil, mapAppError(err)
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return set, nil
}

// isWorkspaceOwner reports whether the actor is an active owner of its
// workspace. Personal scope returns false.
func (h *KnowledgeBaseHandler) isWorkspaceOwner(
	ctx context.Context,
	actor *kernel.ActorContext,
) (bool, error) {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return false, nil
	}
	owner, err := h.knowledgeBaseAccess.IsWorkspaceOwner(
		ctx, actor.UserID(), actor.WorkspaceID(),
	)
	if err != nil {
		return false, mapAppError(err)
	}
	return owner, nil
}

// assertWorkspaceRowManageable mirrors assertWorkspaceRowManageable: personal
// scope passes through, workspace owners may manage any row, and every other
// member may only manage rows they created.
func (h *KnowledgeBaseHandler) assertWorkspaceRowManageable(
	ctx context.Context,
	actor *kernel.ActorContext,
	rowUserID string,
) error {
	if actor == nil || actor.WorkspaceID() == "" {
		return nil
	}
	if rowUserID == actor.UserID() {
		return nil
	}
	owner, err := h.isWorkspaceOwner(ctx, actor)
	if err != nil {
		return err
	}
	if !owner {
		return permissionDenied("Only the creator or a workspace owner can modify this knowledge base")
	}
	return nil
}

// hasWorkspaceScopedPermission checks the caller's permission in an arbitrary
// target workspace (used for cross-workspace transfer/copy).
func (h *KnowledgeBaseHandler) hasWorkspaceScopedPermission(
	ctx context.Context,
	actor *kernel.ActorContext,
	targetWorkspaceID string,
	action string,
) (bool, error) {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil {
		// Unit-test handlers without a database treat the adapter as absent.
		return true, nil
	}
	if targetWorkspaceID == "" {
		return false, nil
	}
	allowed, err := h.knowledgeBaseAccess.HasWorkspaceScopedPermission(
		ctx, actor.UserID(), targetWorkspaceID, action,
	)
	if err != nil {
		return false, mapAppError(err)
	}
	return allowed, nil
}

// assertKnowledgeItemsAccessible mirrors assertKnowledgeItemsAccessible: every
// mixed `docs_*` / file id must be readable in the caller's scope and none may
// sit in a restricted knowledge base.
func (h *KnowledgeBaseHandler) assertKnowledgeItemsAccessible(
	ctx context.Context,
	actor *kernel.ActorContext,
	ids []string,
) error {
	if len(ids) == 0 {
		return nil
	}
	if h == nil || h.db == nil {
		return nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	documentIDs := make([]string, 0, len(unique))
	fileIDs := make([]string, 0, len(unique))
	for _, id := range unique {
		if strings.HasPrefix(id, "docs_") {
			documentIDs = append(documentIDs, id)
			continue
		}
		fileIDs = append(fileIDs, id)
	}

	found := 0
	if h != nil && h.newDocumentStore != nil && len(documentIDs) > 0 {
		documents, err := h.newDocumentStore(h.db, h.storeDocumentOptions(actor)).
			FindByIDs(ctx, documentIDs)
		if err != nil {
			return mapStoreError(err)
		}
		found += len(documents)
	} else {
		found += len(documentIDs)
	}
	if h != nil && h.newFileStore != nil && len(fileIDs) > 0 {
		files, err := h.newFileStore(h.db, h.storeFileOptions(actor)).
			FindByIDs(ctx, fileIDs)
		if err != nil {
			return mapStoreError(err)
		}
		found += len(files)
	} else {
		found += len(fileIDs)
	}
	if found != len(unique) {
		return newConnectError(connect.CodeNotFound, knowledgeItemsNotFoundMessage)
	}
	return h.assertNotRestricted(ctx, actor, unique...)
}

// storeDocumentOptions mirrors requestStore's actor scope for document reads.
func (h *KnowledgeBaseHandler) storeDocumentOptions(
	actor *kernel.ActorContext,
) store.DocumentStoreOptions {
	var workspaceID *string
	if actor != nil && actor.WorkspaceID() != "" {
		ws := actor.WorkspaceID()
		workspaceID = &ws
	}
	options := store.DocumentStoreOptions{WorkspaceID: workspaceID}
	if actor != nil {
		options.UserID = actor.UserID()
	}
	return options
}

// storeFileOptions mirrors requestStore's actor scope for file reads.
func (h *KnowledgeBaseHandler) storeFileOptions(
	actor *kernel.ActorContext,
) store.FileStoreOptions {
	var workspaceID *string
	if actor != nil && actor.WorkspaceID() != "" {
		ws := actor.WorkspaceID()
		workspaceID = &ws
	}
	options := store.FileStoreOptions{WorkspaceID: workspaceID}
	if actor != nil {
		options.UserID = actor.UserID()
	}
	return options
}
