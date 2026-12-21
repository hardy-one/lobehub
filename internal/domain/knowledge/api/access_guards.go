package api

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	documentViewForbiddenMessage            = "You do not have permission to view this document"
	documentWorkspaceForbiddenMessage       = "You do not have permission to view this resource"
	knowledgeBaseAccessRequiredErrorMessage = "You do not have permission to view this resource"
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
	if h == nil || h.knowledgeBaseAccess == nil {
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
	if h == nil || h.documentViewAccess == nil || actor == nil || actor.WorkspaceID() == "" {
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
	if h == nil || h.knowledgeBaseAccess == nil || actor == nil || actor.WorkspaceID() == "" {
		return nil, nil
	}
	ids, err := h.knowledgeBaseAccess.RestrictedKnowledgeBaseIDs(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return ids, nil
}
