package api

import (
	"context"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

// GetWorkspaceUserPreference returns the caller's effective preference bag.
func (h *WorkspaceHandler) GetWorkspaceUserPreference(ctx context.Context, req *connect.Request[workspacev1.GetWorkspaceUserPreferenceRequest]) (*connect.Response[workspacev1.GetWorkspaceUserPreferenceResponse], error) {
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
	preference, err := h.userSettingsStore(actor).GetPreference(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	converted, err := toProtoStruct(preference)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkspaceUserPreferenceResponse{
		Preference: converted,
	}), nil
}

// UpsertWorkspaceUserPreference replaces the caller's stored preference bag.
func (h *WorkspaceHandler) UpsertWorkspaceUserPreference(ctx context.Context, req *connect.Request[workspacev1.UpsertWorkspaceUserPreferenceRequest]) (*connect.Response[workspacev1.UpsertWorkspaceUserPreferenceResponse], error) {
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
	var preference map[string]any
	if req.Msg.Preference != nil {
		preference = req.Msg.Preference.AsMap()
	}
	record, err := h.userSettingsStore(actor).Upsert(ctx, workspaceID, preference)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	settings, err := toProtoWorkspaceUserSettings(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpsertWorkspaceUserPreferenceResponse{
		Settings: settings,
	}), nil
}

// UpdateWorkspaceUserPreference merges a patch into the stored preference bag.
func (h *WorkspaceHandler) UpdateWorkspaceUserPreference(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceUserPreferenceRequest]) (*connect.Response[workspacev1.UpdateWorkspaceUserPreferenceResponse], error) {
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
	var patch map[string]any
	if req.Msg.Patch != nil {
		patch = req.Msg.Patch.AsMap()
	}
	record, err := h.userSettingsStore(actor).UpdatePreference(ctx, workspaceID, patch)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	settings, err := toProtoWorkspaceUserSettings(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceUserPreferenceResponse{
		Settings: settings,
	}), nil
}

// DeleteWorkspaceUserSettings removes the caller's preference row.
func (h *WorkspaceHandler) DeleteWorkspaceUserSettings(ctx context.Context, req *connect.Request[workspacev1.DeleteWorkspaceUserSettingsRequest]) (*connect.Response[workspacev1.DeleteWorkspaceUserSettingsResponse], error) {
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
	deleted, err := h.userSettingsStore(actor).Delete(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteWorkspaceUserSettingsResponse{
		Deleted: deleted,
	}), nil
}
