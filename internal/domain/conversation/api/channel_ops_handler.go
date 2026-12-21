package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ChannelOpsHandler adapts the generated ChannelOpsService ConnectRPC
// interface to the PostgreSQL ChannelStore through the app ChannelOpsService.
// Actor and workspace scope come exclusively from the verified
// kernel.ActorContext; request messages never carry a caller identity.
type ChannelOpsHandler struct {
	db *sql.DB
}

var _ conversationv1connect.ChannelOpsServiceHandler = (*ChannelOpsHandler)(nil)

// NewChannelOpsHandler builds a channel ops handler over the PostgreSQL pool.
func NewChannelOpsHandler(db *sql.DB) *ChannelOpsHandler {
	return &ChannelOpsHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for
// ChannelOpsService.
func (h *ChannelOpsHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewChannelOpsServiceHandler(h, opts...)
}

// Mount registers ChannelOpsService on mux at the generated ConnectRPC path.
func (h *ChannelOpsHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ChannelOpsHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *ChannelOpsHandler) service(actor *kernel.ActorContext) *app.ChannelOpsService {
	repo := store.NewChannelStore(h.db, store.ChannelStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewChannelOpsService(repo)
}

func channelOpsPagination(current, pageSize *int32) (int, int, error) {
	c := 0
	size := 0
	if current != nil {
		if *current < 0 {
			return 0, 0, invalidArgument("current must be non-negative")
		}
		c = int(*current)
	}
	if pageSize != nil {
		if *pageSize < 1 || *pageSize > 100 {
			return 0, 0, invalidArgument("pageSize must be between 1 and 100")
		}
		size = int(*pageSize)
	}
	return c, size, nil
}

func channelOpsIntPtr(value *int32) *int {
	if value == nil {
		return nil
	}
	v := int(*value)
	return &v
}

func (h *ChannelOpsHandler) CreateChannelSection(ctx context.Context, req *connect.Request[conversationv1.CreateChannelSectionRequest]) (*connect.Response[conversationv1.CreateChannelSectionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	name := strings.TrimSpace(req.Msg.GetName())
	if name == "" {
		return nil, invalidArgument("name is required")
	}
	rec, err := h.service(actor).CreateSection(ctx, store.CreateChannelSectionInput{
		Name:      name,
		Sort:      channelOpsIntPtr(req.Msg.Sort),
		Collapsed: copyBool(req.Msg.Collapsed),
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	section, err := channelSectionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelSectionResponse{Section: section}), nil
}

func (h *ChannelOpsHandler) GetChannelSection(ctx context.Context, req *connect.Request[conversationv1.GetChannelSectionRequest]) (*connect.Response[conversationv1.GetChannelSectionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FindSection(ctx, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel section not found")
	}
	section, err := channelSectionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelSectionResponse{Section: section}), nil
}

func (h *ChannelOpsHandler) ListChannelSections(ctx context.Context, req *connect.Request[conversationv1.ListChannelSectionsRequest]) (*connect.Response[conversationv1.ListChannelSectionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QuerySectionsPage(ctx, store.QueryChannelSectionsParams{
		Current: current, PageSize: pageSize,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelSectionRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelSectionsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelOpsHandler) UpdateChannelSection(ctx context.Context, req *connect.Request[conversationv1.UpdateChannelSectionRequest]) (*connect.Response[conversationv1.UpdateChannelSectionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	var patch store.ChannelSectionUpdate
	if req.Msg.Name != nil {
		name := strings.TrimSpace(*req.Msg.Name)
		if name == "" {
			return nil, invalidArgument("name cannot be empty")
		}
		patch.Name = store.SetOptional(name)
	}
	if req.Msg.Sort != nil {
		patch.Sort = store.SetOptional(int(*req.Msg.Sort))
	}
	if req.Msg.Collapsed != nil {
		patch.Collapsed = store.SetOptional(*req.Msg.Collapsed)
	}
	rec, err := h.service(actor).UpdateSection(ctx, id, patch)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel section not found")
	}
	section, err := channelSectionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateChannelSectionResponse{Section: section}), nil
}

func (h *ChannelOpsHandler) DeleteChannelSection(ctx context.Context, req *connect.Request[conversationv1.DeleteChannelSectionRequest]) (*connect.Response[conversationv1.DeleteChannelSectionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DeleteSection(ctx, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError("channel section not found")
	}
	return connect.NewResponse(&conversationv1.DeleteChannelSectionResponse{Deleted: deleted}), nil
}

func (h *ChannelOpsHandler) ReorderChannelSections(ctx context.Context, req *connect.Request[conversationv1.ReorderChannelSectionsRequest]) (*connect.Response[conversationv1.ReorderChannelSectionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if len(req.Msg.GetIds()) == 0 {
		return nil, invalidArgument("ids are required")
	}
	records, err := h.service(actor).ReorderSections(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelSectionRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ReorderChannelSectionsResponse{Items: items, Total: int64(len(items))}), nil
}

func (h *ChannelOpsHandler) AttachChannelMessageFile(ctx context.Context, req *connect.Request[conversationv1.AttachChannelMessageFileRequest]) (*connect.Response[conversationv1.AttachChannelMessageFileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	fileID, err := requireID(req.Msg.GetFileId(), "fileId")
	if err != nil {
		return nil, err
	}
	if req.Msg.SortOrder != nil && *req.Msg.SortOrder < 0 {
		return nil, invalidArgument("sortOrder must be non-negative")
	}
	rec, err := h.service(actor).AttachMessageFile(ctx, channelID, store.AttachChannelMessageFileInput{
		MessageID: messageID,
		FileID:    fileID,
		SortOrder: channelOpsIntPtr(req.Msg.SortOrder),
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	file, err := channelMessageFileRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AttachChannelMessageFileResponse{File: file}), nil
}

func (h *ChannelOpsHandler) DetachChannelMessageFile(ctx context.Context, req *connect.Request[conversationv1.DetachChannelMessageFileRequest]) (*connect.Response[conversationv1.DetachChannelMessageFileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	fileID, err := requireID(req.Msg.GetFileId(), "fileId")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DetachMessageFile(ctx, channelID, messageID, fileID)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError("channel message file attachment not found")
	}
	return connect.NewResponse(&conversationv1.DetachChannelMessageFileResponse{Deleted: deleted}), nil
}

func (h *ChannelOpsHandler) ListChannelMessageFiles(ctx context.Context, req *connect.Request[conversationv1.ListChannelMessageFilesRequest]) (*connect.Response[conversationv1.ListChannelMessageFilesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QueryMessageFilesPage(ctx, channelID, messageID, current, pageSize)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelMessageFileRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMessageFilesResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelOpsHandler) CreateChannelMemberGrant(ctx context.Context, req *connect.Request[conversationv1.CreateChannelMemberGrantRequest]) (*connect.Response[conversationv1.CreateChannelMemberGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	memberID, err := requireID(req.Msg.GetMemberId(), "memberId")
	if err != nil {
		return nil, err
	}
	deviceOwnerID, err := requireID(req.Msg.GetDeviceOwnerId(), "deviceOwnerId")
	if err != nil {
		return nil, err
	}
	deviceID, err := requireID(req.Msg.GetDeviceId(), "deviceId")
	if err != nil {
		return nil, err
	}
	workingDirectory, err := requireID(req.Msg.GetWorkingDirectory(), "workingDirectory")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID:        channelID,
		MemberID:         memberID,
		DeviceOwnerID:    deviceOwnerID,
		DeviceID:         deviceID,
		WorkingDirectory: workingDirectory,
		Metadata:         protoStructMap(req.Msg.Metadata),
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	grant, err := channelMemberGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelMemberGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) GetChannelMemberGrant(ctx context.Context, req *connect.Request[conversationv1.GetChannelMemberGrantRequest]) (*connect.Response[conversationv1.GetChannelMemberGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FindMemberGrant(ctx, channelID, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel member grant not found")
	}
	grant, err := channelMemberGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelMemberGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) ListChannelMemberGrants(ctx context.Context, req *connect.Request[conversationv1.ListChannelMemberGrantsRequest]) (*connect.Response[conversationv1.ListChannelMemberGrantsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	var status *string
	if req.Msg.Status != nil {
		mapped, mapErr := channelGrantStatusFromProto(*req.Msg.Status)
		if mapErr != nil {
			return nil, mapErr
		}
		status = &mapped
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QueryMemberGrants(ctx, store.QueryChannelMemberGrantsParams{
		ChannelID: channelID,
		Status:    status,
		Current:   current,
		PageSize:  pageSize,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelMemberGrantRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMemberGrantsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelOpsHandler) DecideChannelMemberGrant(ctx context.Context, req *connect.Request[conversationv1.DecideChannelMemberGrantRequest]) (*connect.Response[conversationv1.DecideChannelMemberGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).DecideMemberGrant(ctx, channelID, id, req.Msg.GetApproved())
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel member grant not found")
	}
	grant, err := channelMemberGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.DecideChannelMemberGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) RevokeChannelMemberGrant(ctx context.Context, req *connect.Request[conversationv1.RevokeChannelMemberGrantRequest]) (*connect.Response[conversationv1.RevokeChannelMemberGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	reason, err := channelMemberGrantRevokeReasonFromProto(req.Msg.Reason)
	if err != nil {
		return nil, err
	}
	var reasonPtr *string
	if req.Msg.Reason != nil {
		reasonPtr = &reason
	}
	rec, err := h.service(actor).RevokeMemberGrant(ctx, channelID, id, reasonPtr)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel member grant not found")
	}
	grant, err := channelMemberGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RevokeChannelMemberGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) CreateChannelAgentGrant(ctx context.Context, req *connect.Request[conversationv1.CreateChannelAgentGrantRequest]) (*connect.Response[conversationv1.CreateChannelAgentGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	memberID, err := requireID(req.Msg.GetMemberId(), "memberId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID:       channelID,
		MemberID:        memberID,
		GranteeMemberID: copyString(req.Msg.GranteeMemberId),
		ThreadID:        copyString(req.Msg.ThreadId),
		Metadata:        protoStructMap(req.Msg.Metadata),
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	grant, err := channelAgentGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelAgentGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) GetChannelAgentGrant(ctx context.Context, req *connect.Request[conversationv1.GetChannelAgentGrantRequest]) (*connect.Response[conversationv1.GetChannelAgentGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FindAgentGrant(ctx, channelID, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel agent grant not found")
	}
	grant, err := channelAgentGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelAgentGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) ListChannelAgentGrants(ctx context.Context, req *connect.Request[conversationv1.ListChannelAgentGrantsRequest]) (*connect.Response[conversationv1.ListChannelAgentGrantsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	var status *string
	if req.Msg.Status != nil {
		mapped, mapErr := channelGrantStatusFromProto(*req.Msg.Status)
		if mapErr != nil {
			return nil, mapErr
		}
		status = &mapped
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QueryAgentGrants(ctx, store.QueryChannelAgentGrantsParams{
		ChannelID: channelID,
		Status:    status,
		Current:   current,
		PageSize:  pageSize,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelAgentGrantRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelAgentGrantsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelOpsHandler) DecideChannelAgentGrant(ctx context.Context, req *connect.Request[conversationv1.DecideChannelAgentGrantRequest]) (*connect.Response[conversationv1.DecideChannelAgentGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).DecideAgentGrant(ctx, channelID, id, req.Msg.GetApproved())
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel agent grant not found")
	}
	grant, err := channelAgentGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.DecideChannelAgentGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) RevokeChannelAgentGrant(ctx context.Context, req *connect.Request[conversationv1.RevokeChannelAgentGrantRequest]) (*connect.Response[conversationv1.RevokeChannelAgentGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	reason, err := channelAgentGrantRevokeReasonFromProto(req.Msg.Reason)
	if err != nil {
		return nil, err
	}
	var reasonPtr *string
	if req.Msg.Reason != nil {
		reasonPtr = &reason
	}
	rec, err := h.service(actor).RevokeAgentGrant(ctx, channelID, id, reasonPtr)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel agent grant not found")
	}
	grant, err := channelAgentGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RevokeChannelAgentGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) CreateChannelCredentialGrant(ctx context.Context, req *connect.Request[conversationv1.CreateChannelCredentialGrantRequest]) (*connect.Response[conversationv1.CreateChannelCredentialGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID, err := requireID(req.Msg.GetAgentId(), "agentId")
	if err != nil {
		return nil, err
	}
	key, err := requireID(req.Msg.GetKey(), "key")
	if err != nil {
		return nil, err
	}
	if req.Msg.GetCredentialId() <= 0 {
		return nil, invalidArgument("credentialId must be positive")
	}
	scope, err := channelCredentialGrantScopeFromProto(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	expiresAt, err := protoTimestampToTime(req.Msg.ExpiresAt, "expiresAt", false)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID:           agentID,
		Key:               key,
		CredentialID:      int(req.Msg.GetCredentialId()),
		Scope:             scope,
		ChannelID:         copyString(req.Msg.ChannelId),
		ThreadID:          copyString(req.Msg.ThreadId),
		SourceMessageID:   copyString(req.Msg.SourceMessageId),
		RequesterID:       copyString(req.Msg.RequesterId),
		ContinueMessageID: copyString(req.Msg.ContinueMessageId),
		ExpiresAt:         expiresAt,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	grant, err := channelCredentialGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelCredentialGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) GetChannelCredentialGrant(ctx context.Context, req *connect.Request[conversationv1.GetChannelCredentialGrantRequest]) (*connect.Response[conversationv1.GetChannelCredentialGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FindCredentialGrant(ctx, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel credential grant not found")
	}
	grant, err := channelCredentialGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelCredentialGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) ListChannelCredentialGrants(ctx context.Context, req *connect.Request[conversationv1.ListChannelCredentialGrantsRequest]) (*connect.Response[conversationv1.ListChannelCredentialGrantsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	var scope *string
	if req.Msg.Scope != nil {
		mapped, mapErr := channelCredentialGrantScopeFromProto(*req.Msg.Scope)
		if mapErr != nil {
			return nil, mapErr
		}
		scope = &mapped
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{
		AgentID:        copyString(req.Msg.AgentId),
		Key:            copyString(req.Msg.Key),
		Scope:          scope,
		ChannelID:      copyString(req.Msg.ChannelId),
		IncludeRevoked: req.Msg.GetIncludeRevoked(),
		IncludeExpired: req.Msg.GetIncludeExpired(),
		Current:        current,
		PageSize:       pageSize,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelCredentialGrantRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelCredentialGrantsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelOpsHandler) RevokeChannelCredentialGrant(ctx context.Context, req *connect.Request[conversationv1.RevokeChannelCredentialGrantRequest]) (*connect.Response[conversationv1.RevokeChannelCredentialGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	reason, err := channelCredentialGrantRevokeReasonFromProto(req.Msg.Reason)
	if err != nil {
		return nil, err
	}
	var reasonPtr *string
	if req.Msg.Reason != nil {
		reasonPtr = &reason
	}
	rec, err := h.service(actor).RevokeCredentialGrant(ctx, id, reasonPtr)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel credential grant not found")
	}
	grant, err := channelCredentialGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RevokeChannelCredentialGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) ResolveChannelCredentialGrant(ctx context.Context, req *connect.Request[conversationv1.ResolveChannelCredentialGrantRequest]) (*connect.Response[conversationv1.ResolveChannelCredentialGrantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).ResolveCredentialGrant(ctx, id, copyString(req.Msg.OperationId))
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel credential grant not found")
	}
	grant, err := channelCredentialGrantRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ResolveChannelCredentialGrantResponse{Grant: grant}), nil
}

func (h *ChannelOpsHandler) CreateChannelJob(ctx context.Context, req *connect.Request[conversationv1.CreateChannelJobRequest]) (*connect.Response[conversationv1.CreateChannelJobResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	memberID, err := requireID(req.Msg.GetMemberId(), "memberId")
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID:         channelID,
		MemberID:          memberID,
		MessageID:         messageID,
		ThreadID:          copyString(req.Msg.ThreadId),
		RequesterMemberID: copyString(req.Msg.RequesterMemberId),
		TopicID:           copyString(req.Msg.TopicId),
		OperationID:       copyString(req.Msg.OperationId),
		DeviceID:          copyString(req.Msg.DeviceId),
		WorkingDirectory:  copyString(req.Msg.WorkingDirectory),
		Manifest:          protoStructMap(req.Msg.Manifest),
		ExecutionConfig:   protoStructMap(req.Msg.ExecutionConfig),
		Wake:              protoStructMap(req.Msg.Wake),
		Ask:               protoStructMap(req.Msg.Ask),
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	job, err := channelJobRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelJobResponse{Job: job}), nil
}

func (h *ChannelOpsHandler) GetChannelJob(ctx context.Context, req *connect.Request[conversationv1.GetChannelJobRequest]) (*connect.Response[conversationv1.GetChannelJobResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FindJob(ctx, channelID, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel job not found")
	}
	job, err := channelJobRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelJobResponse{Job: job}), nil
}

func (h *ChannelOpsHandler) ListChannelJobs(ctx context.Context, req *connect.Request[conversationv1.ListChannelJobsRequest]) (*connect.Response[conversationv1.ListChannelJobsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	var status *string
	if req.Msg.Status != nil {
		mapped, mapErr := channelJobStatusFromProto(*req.Msg.Status)
		if mapErr != nil {
			return nil, mapErr
		}
		status = &mapped
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QueryJobs(ctx, store.QueryChannelJobsParams{
		ChannelID:         channelID,
		Status:            status,
		MemberID:          copyString(req.Msg.MemberId),
		RequesterMemberID: copyString(req.Msg.RequesterMemberId),
		Current:           current,
		PageSize:          pageSize,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelJobRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelJobsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelOpsHandler) UpdateChannelJobStatus(ctx context.Context, req *connect.Request[conversationv1.UpdateChannelJobStatusRequest]) (*connect.Response[conversationv1.UpdateChannelJobStatusResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	status, err := channelJobStatusFromProto(req.Msg.GetStatus())
	if err != nil {
		return nil, err
	}
	var blockedReason *string
	if req.Msg.BlockedReason != nil {
		v := *req.Msg.BlockedReason
		blockedReason = &v
	}
	var blockedCode *string
	if req.Msg.BlockedCode != nil {
		mapped, mapErr := channelJobBlockCodeFromProto(req.Msg.BlockedCode)
		if mapErr != nil {
			return nil, mapErr
		}
		blockedCode = &mapped
	}
	rec, err := h.service(actor).UpdateJobStatus(ctx, channelID, id, store.ChannelJobStatusUpdate{
		Status:        status,
		BlockedReason: blockedReason,
		BlockedCode:   blockedCode,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel job not found")
	}
	job, err := channelJobRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateChannelJobStatusResponse{Job: job}), nil
}

func (h *ChannelOpsHandler) CancelChannelJob(ctx context.Context, req *connect.Request[conversationv1.CancelChannelJobRequest]) (*connect.Response[conversationv1.CancelChannelJobResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CancelJob(ctx, channelID, id)
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("channel job not found")
	}
	job, err := channelJobRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CancelChannelJobResponse{Job: job}), nil
}

func (h *ChannelOpsHandler) AppendChannelAudit(ctx context.Context, req *connect.Request[conversationv1.AppendChannelAuditRequest]) (*connect.Response[conversationv1.AppendChannelAuditResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	event, err := requireID(req.Msg.GetEvent(), "event")
	if err != nil {
		return nil, err
	}
	targetID, err := requireID(req.Msg.GetTargetId(), "targetId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: channelID,
		Event:     event,
		TargetID:  targetID,
		Details:   protoStructMap(req.Msg.Details),
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	audit, err := channelAuditRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AppendChannelAuditResponse{Audit: audit}), nil
}

func (h *ChannelOpsHandler) ListChannelAudit(ctx context.Context, req *connect.Request[conversationv1.ListChannelAuditRequest]) (*connect.Response[conversationv1.ListChannelAuditResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	current, pageSize, err := channelOpsPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).QueryAudit(ctx, store.QueryChannelAuditParams{
		ChannelID: channelID,
		Event:     copyString(req.Msg.Event),
		TargetID:  copyString(req.Msg.TargetId),
		Current:   current,
		PageSize:  pageSize,
	})
	if err != nil {
		return nil, mapChannelOpsStoreError(err)
	}
	items, err := channelAuditRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelAuditResponse{Items: items, Total: result.Total}), nil
}
