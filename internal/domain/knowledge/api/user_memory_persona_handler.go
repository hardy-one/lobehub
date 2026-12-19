package api

import (
	"context"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
)

// GetPersona returns the latest persona document, or an empty response.
func (h *UserMemoryHandler) GetPersona(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetPersonaRequest],
) (*connect.Response[knowledgev1.GetPersonaResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	profile := ""
	if msg.Profile != nil {
		profile = *msg.Profile
	}
	persona, err := h.service(actor).GetPersona(ctx, profile)
	if err != nil {
		return nil, mapAppError(err)
	}
	if persona == nil {
		return connect.NewResponse(&knowledgev1.GetPersonaResponse{}), nil
	}
	message, err := personaToProto(persona)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetPersonaResponse{Persona: message}), nil
}

// ListPersonaVersions returns personal-scope persona history versions.
func (h *UserMemoryHandler) ListPersonaVersions(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListPersonaVersionsRequest],
) (*connect.Response[knowledgev1.ListPersonaVersionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	limit := 0
	if msg.Limit != nil {
		limit = int(*msg.Limit)
	}
	versions, err := h.service(actor).ListPersonaVersions(ctx, limit)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserPersonaDocumentHistory, 0, len(versions))
	for _, version := range versions {
		items = append(items, personaHistoryToProto(version))
	}
	return connect.NewResponse(&knowledgev1.ListPersonaVersionsResponse{Versions: items}), nil
}

// RestorePersonaVersion restores one history snapshot as a new version.
func (h *UserMemoryHandler) RestorePersonaVersion(
	ctx context.Context,
	req *connect.Request[knowledgev1.RestorePersonaVersionRequest],
) (*connect.Response[knowledgev1.RestorePersonaVersionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	document, err := h.service(actor).RestorePersonaVersion(ctx, msg.GetHistoryId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.RestorePersonaVersionResponse{
		HistoryId:      msg.GetHistoryId(),
		PersonaVersion: int32(document.Version),
	}), nil
}

// DeletePersona deletes the caller's persona document and history.
func (h *UserMemoryHandler) DeletePersona(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeletePersonaRequest],
) (*connect.Response[knowledgev1.DeletePersonaResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := userMemoryRequestMessage(req); err != nil {
		return nil, err
	}
	if err := h.service(actor).DeletePersona(ctx); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeletePersonaResponse{Success: true}), nil
}
