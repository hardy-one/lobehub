package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// AgentMailHandler adapts the integration AgentMailService RPCs to the
// app-layer AgentMailService.
type AgentMailHandler struct {
	service *app.AgentMailService
}

var _ integrationv1connect.AgentMailServiceHandler = (*AgentMailHandler)(nil)

// NewAgentMailHandler builds a handler over the PostgreSQL pool.
func NewAgentMailHandler(db *sql.DB, opts ...HandlerOption) *AgentMailHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.AgentMailServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithAgentMailClock(cfg.clock))
	}
	return &AgentMailHandler{service: app.NewAgentMailService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *AgentMailHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewAgentMailServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *AgentMailHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func agentMailAddressesFromProto(values []*integrationv1.AgentMailAddress) []store.AgentMailAddress {
	if len(values) == 0 {
		return []store.AgentMailAddress{}
	}
	out := make([]store.AgentMailAddress, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		var name *string
		if value.Name != nil {
			copied := *value.Name
			name = &copied
		}
		out = append(out, store.AgentMailAddress{Address: value.GetAddress(), Name: name})
	}
	return out
}

func agentMailAddressesToProto(values []store.AgentMailAddress) []*integrationv1.AgentMailAddress {
	if len(values) == 0 {
		return nil
	}
	out := make([]*integrationv1.AgentMailAddress, 0, len(values))
	for _, value := range values {
		var name *string
		if value.Name != nil {
			copied := *value.Name
			name = &copied
		}
		out = append(out, &integrationv1.AgentMailAddress{Address: value.Address, Name: name})
	}
	return out
}

func agentMailAttachmentsFromProto(values []*integrationv1.AgentMailAttachment) []store.AgentMailAttachment {
	if len(values) == 0 {
		return []store.AgentMailAttachment{}
	}
	out := make([]store.AgentMailAttachment, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		var contentType, filename *string
		if value.ContentType != nil {
			copied := *value.ContentType
			contentType = &copied
		}
		if value.Filename != nil {
			copied := *value.Filename
			filename = &copied
		}
		var size *int64
		if value.Size != nil {
			copied := *value.Size
			size = &copied
		}
		out = append(out, store.AgentMailAttachment{
			ContentType: contentType,
			Filename:    filename,
			Index:       value.GetIndex(),
			Size:        size,
		})
	}
	return out
}

func agentMailAttachmentsToProto(values []store.AgentMailAttachment) []*integrationv1.AgentMailAttachment {
	if len(values) == 0 {
		return nil
	}
	out := make([]*integrationv1.AgentMailAttachment, 0, len(values))
	for _, value := range values {
		var contentType, filename *string
		if value.ContentType != nil {
			copied := *value.ContentType
			contentType = &copied
		}
		if value.Filename != nil {
			copied := *value.Filename
			filename = &copied
		}
		var size *int64
		if value.Size != nil {
			copied := *value.Size
			size = &copied
		}
		out = append(out, &integrationv1.AgentMailAttachment{
			ContentType: contentType,
			Filename:    filename,
			Index:       value.Index,
			Size:        size,
		})
	}
	return out
}

func toProtoAgentMail(rec *store.AgentMailRecord) (*integrationv1.AgentMail, error) {
	if rec == nil {
		return nil, nil
	}
	deliveredAt, err := toProtoTimestamp(rec.DeliveredAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	references := make([]string, len(rec.References))
	copy(references, rec.References)
	codes := make([]string, len(rec.Codes))
	copy(codes, rec.Codes)
	return &integrationv1.AgentMail{
		Id:                rec.ID,
		AgentId:           rec.AgentID,
		UserId:            rec.UserID,
		WorkspaceId:       rec.WorkspaceID,
		AccountId:         rec.AccountID,
		SignalId:          rec.SignalID,
		Direction:         rec.Direction,
		Provider:          rec.Provider,
		ProviderMessageId: rec.ProviderMessageID,
		MessageId:         rec.MessageID,
		InReplyTo:         rec.InReplyTo,
		References:        references,
		ThreadKey:         rec.ThreadKey,
		FromAddress:       rec.FromAddress,
		FromName:          rec.FromName,
		To:                agentMailAddressesToProto(rec.To),
		Cc:                agentMailAddressesToProto(rec.Cc),
		ReplyTo:           agentMailAddressesToProto(rec.ReplyTo),
		Subject:           rec.Subject,
		Text:              rec.Text,
		Attachments:       agentMailAttachmentsToProto(rec.Attachments),
		Codes:             codes,
		DeliveredAt:       deliveredAt,
		AccessedAt:        accessedAt,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}

func toProtoAgentMailCursor(cursor *store.AgentMailCursor) (*integrationv1.AgentMailCursor, error) {
	if cursor == nil {
		return nil, nil
	}
	deliveredAt, err := toProtoTimestamp(cursor.DeliveredAt)
	if err != nil {
		return nil, err
	}
	return &integrationv1.AgentMailCursor{Id: cursor.ID, DeliveredAt: deliveredAt}, nil
}

func toProtoAgentMailbox(rec *store.AgentMailboxRecord) (*integrationv1.AgentMailbox, error) {
	if rec == nil {
		return nil, nil
	}
	lastDeliveredAt, err := toProtoOptionalTimestamp(rec.LastDeliveredAt)
	if err != nil {
		return nil, err
	}
	return &integrationv1.AgentMailbox{
		Id:              rec.ID,
		AgentId:         rec.AgentID,
		Provider:        rec.Provider,
		Identifier:      rec.Identifier,
		DisplayName:     rec.DisplayName,
		Status:          rec.Status,
		MessageCount:    rec.MessageCount,
		ThreadCount:     rec.ThreadCount,
		LastDeliveredAt: lastDeliveredAt,
	}, nil
}

// RecordAgentMail records one provider message idempotently.
func (h *AgentMailHandler) RecordAgentMail(
	ctx context.Context,
	req *connect.Request[integrationv1.RecordAgentMailRequest],
) (*connect.Response[integrationv1.RecordAgentMailResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	deliveredAt, err := timestampFromProto(msg.DeliveredAt, "deliveredAt")
	if err != nil {
		return nil, err
	}
	if deliveredAt == nil {
		return nil, invalidArgument("deliveredAt is required")
	}
	rec, created, err := h.service.RecordAgentMail(ctx, appActor(actor), store.RecordAgentMailInput{
		AgentID:           msg.GetAgentId(),
		AccountID:         msg.GetAccountId(),
		SignalID:          msg.SignalId,
		Direction:         msg.GetDirection(),
		Provider:          msg.GetProvider(),
		ProviderMessageID: msg.GetProviderMessageId(),
		MessageID:         msg.MessageId,
		InReplyTo:         msg.InReplyTo,
		References:        msg.GetReferences(),
		ThreadKey:         msg.ThreadKey,
		FromAddress:       msg.GetFromAddress(),
		FromName:          msg.FromName,
		To:                agentMailAddressesFromProto(msg.GetTo()),
		Cc:                agentMailAddressesFromProto(msg.GetCc()),
		ReplyTo:           agentMailAddressesFromProto(msg.GetReplyTo()),
		Subject:           msg.Subject,
		Text:              msg.GetText(),
		Attachments:       agentMailAttachmentsFromProto(msg.GetAttachments()),
		Codes:             msg.GetCodes(),
		DeliveredAt:       *deliveredAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	mail, err := toProtoAgentMail(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RecordAgentMailResponse{
		Mail:    mail,
		Created: created,
	}), nil
}

// GetAgentMail returns one visible mail row.
func (h *AgentMailHandler) GetAgentMail(
	ctx context.Context,
	req *connect.Request[integrationv1.GetAgentMailRequest],
) (*connect.Response[integrationv1.GetAgentMailResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetAgentMail(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mail, err := toProtoAgentMail(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetAgentMailResponse{Mail: mail}), nil
}

// ListAgentMails lists visible mail rows with keyset pagination.
func (h *AgentMailHandler) ListAgentMails(
	ctx context.Context,
	req *connect.Request[integrationv1.ListAgentMailsRequest],
) (*connect.Response[integrationv1.ListAgentMailsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := store.ListAgentMailsParams{
		AgentID:         msg.AgentId,
		AccountID:       msg.AccountId,
		Direction:       msg.Direction,
		Provider:        msg.Provider,
		ThreadKey:       msg.ThreadKey,
		FromContains:    msg.FromContains,
		SubjectContains: msg.SubjectContains,
		QueryContains:   msg.QueryContains,
	}
	if msg.Limit != nil {
		params.Limit = int(*msg.Limit)
	}
	if msg.Before != nil {
		deliveredAt, err := timestampFromProto(msg.Before.DeliveredAt, "before.deliveredAt")
		if err != nil {
			return nil, err
		}
		if msg.Before.GetId() == "" || deliveredAt == nil {
			return nil, invalidArgument("before requires id and deliveredAt")
		}
		params.Before = &store.AgentMailCursor{
			ID:          msg.Before.GetId(),
			DeliveredAt: *deliveredAt,
		}
	}
	if msg.DeliveredAfter != nil {
		after, err := timestampFromProto(msg.DeliveredAfter, "deliveredAfter")
		if err != nil {
			return nil, err
		}
		params.DeliveredAfter = after
	}
	if msg.DeliveredBefore != nil {
		before, err := timestampFromProto(msg.DeliveredBefore, "deliveredBefore")
		if err != nil {
			return nil, err
		}
		params.DeliveredBefore = before
	}
	records, cursor, err := h.service.ListAgentMails(ctx, appActor(actor), params)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.AgentMail, 0, len(records))
	for _, rec := range records {
		mail, err := toProtoAgentMail(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, mail)
	}
	nextCursor, err := toProtoAgentMailCursor(cursor)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ListAgentMailsResponse{
		Items:      items,
		NextCursor: nextCursor,
	}), nil
}

// ListAgentMailThread lists one account's thread oldest-first.
func (h *AgentMailHandler) ListAgentMailThread(
	ctx context.Context,
	req *connect.Request[integrationv1.ListAgentMailThreadRequest],
) (*connect.Response[integrationv1.ListAgentMailThreadResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListAgentMailThread(
		ctx, appActor(actor), req.Msg.GetAccountId(), req.Msg.GetThreadKey(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	messages := make([]*integrationv1.AgentMail, 0, len(records))
	for _, rec := range records {
		mail, err := toProtoAgentMail(rec)
		if err != nil {
			return nil, internalError()
		}
		messages = append(messages, mail)
	}
	return connect.NewResponse(&integrationv1.ListAgentMailThreadResponse{
		Messages: messages,
	}), nil
}

// ListAgentMailboxes lists visible mail-capable accounts with derived counts.
func (h *AgentMailHandler) ListAgentMailboxes(
	ctx context.Context,
	req *connect.Request[integrationv1.ListAgentMailboxesRequest],
) (*connect.Response[integrationv1.ListAgentMailboxesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListAgentMailboxes(ctx, appActor(actor), req.Msg.AgentId)
	if err != nil {
		return nil, mapAppError(err)
	}
	mailboxes := make([]*integrationv1.AgentMailbox, 0, len(records))
	for _, rec := range records {
		mailbox, err := toProtoAgentMailbox(rec)
		if err != nil {
			return nil, internalError()
		}
		mailboxes = append(mailboxes, mailbox)
	}
	return connect.NewResponse(&integrationv1.ListAgentMailboxesResponse{
		Mailboxes: mailboxes,
	}), nil
}

// MarkAgentMailRead touches accessed_at for one visible mail row.
func (h *AgentMailHandler) MarkAgentMailRead(
	ctx context.Context,
	req *connect.Request[integrationv1.MarkAgentMailReadRequest],
) (*connect.Response[integrationv1.MarkAgentMailReadResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.MarkAgentMailRead(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mail, err := toProtoAgentMail(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.MarkAgentMailReadResponse{Mail: mail}), nil
}

// DeleteAgentMail hard-deletes one visible mail row.
func (h *AgentMailHandler) DeleteAgentMail(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteAgentMailRequest],
) (*connect.Response[integrationv1.DeleteAgentMailResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteAgentMail(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteAgentMailResponse{
		Deleted: deleted,
	}), nil
}
