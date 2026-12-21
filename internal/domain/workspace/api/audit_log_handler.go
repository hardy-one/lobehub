package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const maxAuditLogPageLimit = int32(200)

// AuditLogHandler adapts WorkspaceAuditService to AuditLogService and the
// PostgreSQL append-only audit store. Actor and workspace scope come only from
// kernel.ActorContext injected by the edge authn layer.
type AuditLogHandler struct {
	db      *sql.DB
	service *workspaceapp.AuditLogService
}

var _ workspacev1connect.WorkspaceAuditServiceHandler = (*AuditLogHandler)(nil)

// NewAuditLogHandler builds the workspace audit handler over db.
func NewAuditLogHandler(
	db *sql.DB,
	opts ...workspaceapp.ServiceOption,
) *AuditLogHandler {
	return &AuditLogHandler{
		db:      db,
		service: workspaceapp.NewAuditLogService(db, opts...),
	}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *AuditLogHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewWorkspaceAuditServiceHandler(h, opts...)
}

// Mount registers WorkspaceAuditService on mux at its generated path.
func (h *AuditLogHandler) Mount(
	mux *http.ServeMux,
	opts ...connect.HandlerOption,
) {
	if h == nil || mux == nil {
		return
	}
	path, handler := workspacev1connect.NewWorkspaceAuditServiceHandler(h, opts...)
	mux.Handle(path, handler)
}

func (h *AuditLogHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous ||
		!actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

// ListAuditLogs lists the caller workspace's immutable audit records.
func (h *AuditLogHandler) ListAuditLogs(
	ctx context.Context,
	req *connect.Request[workspacev1.ListAuditLogsRequest],
) (*connect.Response[workspacev1.ListAuditLogsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetLimit() < 0 || msg.GetLimit() > maxAuditLogPageLimit {
		return nil, invalidArgument("limit must be between 0 and 200")
	}
	startTime, err := auditTimestamp(msg.GetStartTime(), "startTime")
	if err != nil {
		return nil, err
	}
	endTime, err := auditTimestamp(msg.GetEndTime(), "endTime")
	if err != nil {
		return nil, err
	}
	page, err := h.service.ListAuditLogs(ctx, appActor(actor), store.AuditLogFilter{
		StartTime:    startTime,
		EndTime:      endTime,
		UserIDs:      msg.GetUserIds(),
		ResourceType: msg.GetResourceType(),
		ResourceID:   msg.GetResourceId(),
		Action:       msg.GetAction(),
		Query:        msg.GetQ(),
		Cursor:       msg.GetCursor(),
		Limit:        msg.GetLimit(),
	})
	if err != nil {
		return nil, mapAuditLogStoreError(err)
	}

	items := make([]*workspacev1.WorkspaceAuditLog, 0, len(page.Items))
	for index := range page.Items {
		item, mapErr := toProtoAuditLog(&page.Items[index])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListAuditLogsResponse{
		Items:      items,
		NextCursor: optionalString(page.NextCursor),
	}), nil
}

// GetAuditLog returns one record from the caller workspace by id.
func (h *AuditLogHandler) GetAuditLog(
	ctx context.Context,
	req *connect.Request[workspacev1.GetAuditLogRequest],
) (*connect.Response[workspacev1.GetAuditLogResponse], error) {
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
	record, err := h.service.GetAuditLog(ctx, appActor(actor), id)
	if err != nil {
		return nil, mapAuditLogStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("audit log not found")
	}
	item, err := toProtoAuditLog(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetAuditLogResponse{AuditLog: item}), nil
}

func auditTimestamp(
	value *timestamppb.Timestamp,
	field string,
) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument(field + " must be a valid timestamp")
	}
	parsed := value.AsTime().UTC()
	return &parsed, nil
}
