package api

import (
	"context"
	"net/mail"
	"strings"
	"time"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func validateInvitationEmail(email string) (string, error) {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return "", invalidArgument("email must not be empty")
	}
	address, err := mail.ParseAddress(trimmed)
	if err != nil || address.Address != trimmed {
		return "", invalidArgument("invalid email")
	}
	return trimmed, nil
}

func requiredInvitationToken(value string) (string, error) {
	token := strings.TrimSpace(value)
	if token == "" {
		return "", invalidArgument("token is required")
	}
	return token, nil
}

func requiredInvitationID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", invalidArgument("id is required")
	}
	return id, nil
}

// CreateWorkspaceInvitation creates a single-use invitation.
func (h *WorkspaceHandler) CreateWorkspaceInvitation(ctx context.Context, req *connect.Request[workspacev1.CreateWorkspaceInvitationRequest]) (*connect.Response[workspacev1.CreateWorkspaceInvitationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workspaceID, err := effectiveWorkspaceID(msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	role, err := roleFromProtoForAdd(msg.GetRole())
	if err != nil {
		return nil, err
	}
	input := store.CreateInvitationInput{
		WorkspaceID: workspaceID,
		Role:        role,
	}
	if msg.Email != nil {
		email, validateErr := validateInvitationEmail(*msg.Email)
		if validateErr != nil {
			return nil, validateErr
		}
		input.Email = &email
	}
	record, err := h.invitationStore(actor).CreateInvitation(ctx, input)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "member.invited", "invitation", record.ID, map[string]any{
		"email": optionalString(record.Email),
		"role":  record.Role,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	invitation, err := toProtoWorkspaceInvitation(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateWorkspaceInvitationResponse{
		Invitation: invitation,
	}), nil
}

// CreateWorkspaceLinkInvitation creates a reusable share link.
func (h *WorkspaceHandler) CreateWorkspaceLinkInvitation(ctx context.Context, req *connect.Request[workspacev1.CreateWorkspaceLinkInvitationRequest]) (*connect.Response[workspacev1.CreateWorkspaceLinkInvitationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workspaceID, err := effectiveWorkspaceID(msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	role, err := roleFromProtoForAdd(msg.GetRole())
	if err != nil {
		return nil, err
	}
	var expiresAt *time.Time
	if msg.ExpiresAt != nil {
		if err := msg.ExpiresAt.CheckValid(); err != nil {
			return nil, invalidArgument("invalid expiresAt")
		}
		value := msg.ExpiresAt.AsTime()
		expiresAt = &value
	}
	record, err := h.invitationStore(actor).CreateLinkInvitation(ctx, store.CreateLinkInvitationInput{
		WorkspaceID: workspaceID,
		Role:        role,
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "invitation.link_created", "invitation", record.ID, map[string]any{
		"role": record.Role,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	invitation, err := toProtoWorkspaceInvitation(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateWorkspaceLinkInvitationResponse{
		Invitation: invitation,
	}), nil
}

// FindWorkspaceInvitationByToken resolves an invitation by its secret token.
func (h *WorkspaceHandler) FindWorkspaceInvitationByToken(ctx context.Context, req *connect.Request[workspacev1.FindWorkspaceInvitationByTokenRequest]) (*connect.Response[workspacev1.FindWorkspaceInvitationByTokenResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	token, err := requiredInvitationToken(req.Msg.GetToken())
	if err != nil {
		return nil, err
	}
	record, err := h.invitationTokenStore(actor).FindByToken(ctx, token)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace invitation not found")
	}
	invitation, err := toProtoWorkspaceInvitation(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.FindWorkspaceInvitationByTokenResponse{
		Invitation: invitation,
	}), nil
}

// ListWorkspacePendingInvitations lists pending single-use invitations.
func (h *WorkspaceHandler) ListWorkspacePendingInvitations(ctx context.Context, req *connect.Request[workspacev1.ListWorkspacePendingInvitationsRequest]) (*connect.Response[workspacev1.ListWorkspacePendingInvitationsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	records, err := h.invitationStore(actor).ListPendingInvitations(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items, err := toProtoWorkspaceInvitations(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ListWorkspacePendingInvitationsResponse{Items: items}), nil
}

// ListWorkspaceLinkInvitations lists live reusable share links.
func (h *WorkspaceHandler) ListWorkspaceLinkInvitations(ctx context.Context, req *connect.Request[workspacev1.ListWorkspaceLinkInvitationsRequest]) (*connect.Response[workspacev1.ListWorkspaceLinkInvitationsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	records, err := h.invitationStore(actor).ListLinkInvitations(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items, err := toProtoWorkspaceInvitations(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ListWorkspaceLinkInvitationsResponse{Items: items}), nil
}

// CountWorkspaceLinkInvitations counts live reusable share links.
func (h *WorkspaceHandler) CountWorkspaceLinkInvitations(ctx context.Context, req *connect.Request[workspacev1.CountWorkspaceLinkInvitationsRequest]) (*connect.Response[workspacev1.CountWorkspaceLinkInvitationsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	count, err := h.invitationStore(actor).CountLinkInvitations(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.CountWorkspaceLinkInvitationsResponse{Count: count}), nil
}

// RevokeWorkspaceInvitation marks one invitation revoked.
func (h *WorkspaceHandler) RevokeWorkspaceInvitation(ctx context.Context, req *connect.Request[workspacev1.RevokeWorkspaceInvitationRequest]) (*connect.Response[workspacev1.RevokeWorkspaceInvitationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	id, err := requiredInvitationID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	record, err := h.invitationStore(actor).RevokeInvitation(ctx, workspaceID, id)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace invitation not found")
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "invitation.revoked", "invitation", record.ID, nil); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	invitation, err := toProtoWorkspaceInvitation(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RevokeWorkspaceInvitationResponse{
		Invitation: invitation,
	}), nil
}

// RevokeWorkspaceLinkInvitation revokes one live reusable share link.
func (h *WorkspaceHandler) RevokeWorkspaceLinkInvitation(ctx context.Context, req *connect.Request[workspacev1.RevokeWorkspaceLinkInvitationRequest]) (*connect.Response[workspacev1.RevokeWorkspaceLinkInvitationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	id, err := requiredInvitationID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	revoked, err := h.invitationStore(actor).RevokeLinkInvitation(ctx, workspaceID, id)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if revoked {
		if err := h.recordAudit(ctx, actor, workspaceID, "invitation.link_revoked", "invitation", id, nil); err != nil {
			return nil, mapWorkspaceStoreError(err)
		}
	}
	return connect.NewResponse(&workspacev1.RevokeWorkspaceLinkInvitationResponse{
		Revoked: revoked,
	}), nil
}

// UpdateWorkspaceInvitationStatus transitions an invitation status.
func (h *WorkspaceHandler) UpdateWorkspaceInvitationStatus(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceInvitationStatusRequest]) (*connect.Response[workspacev1.UpdateWorkspaceInvitationStatusResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	id, err := requiredInvitationID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	status, err := invitationTransitionStatusFromProto(req.Msg.GetStatus())
	if err != nil {
		return nil, err
	}
	record, err := h.invitationStore(actor).UpdateInvitationStatus(ctx, workspaceID, id, status)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace invitation not found")
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "invitation.status_updated", "invitation", record.ID, map[string]any{
		"status": record.Status,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	invitation, err := toProtoWorkspaceInvitation(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceInvitationStatusResponse{
		Invitation: invitation,
	}), nil
}

// AcceptWorkspaceInvitation accepts an invitation token.
func (h *WorkspaceHandler) AcceptWorkspaceInvitation(ctx context.Context, req *connect.Request[workspacev1.AcceptWorkspaceInvitationRequest]) (*connect.Response[workspacev1.AcceptWorkspaceInvitationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	token, err := requiredInvitationToken(req.Msg.GetToken())
	if err != nil {
		return nil, err
	}
	record, err := h.lifecycle.AcceptInvitation(ctx, appActor(actor), token)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace invitation not found")
	}
	invitation, err := toProtoWorkspaceInvitation(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AcceptWorkspaceInvitationResponse{
		Invitation: invitation,
	}), nil
}
