package api

import (
	"context"
	"database/sql"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TopicCommentHandler adapts the ConversationService TopicComment RPCs to the
// PostgreSQL TopicCommentStore through the app TopicCommentService. Actor and
// workspace scope come exclusively from the verified kernel.ActorContext.
type TopicCommentHandler struct {
	db *sql.DB
}

// NewTopicCommentHandler builds a handler over the PostgreSQL pool.
func NewTopicCommentHandler(db *sql.DB) *TopicCommentHandler {
	return &TopicCommentHandler{db: db}
}

func (h *TopicCommentHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *TopicCommentHandler) topicCommentService(actor *kernel.ActorContext) *app.TopicCommentService {
	repo := store.NewTopicCommentStore(h.db, store.TopicCommentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	workspaceID := ""
	if value := workspaceIDOption(actor); value != nil {
		workspaceID = *value
	}
	guard := conversationwiring.NewTopicCommentPermissionGuard(
		h.db,
		conversationwiring.TopicCommentPermissionGuardOptions{
			UserID:      actor.UserID(),
			WorkspaceID: workspaceID,
		},
	)
	return app.NewTopicCommentServiceWithPermissions(repo, guard)
}

func validateTopicCommentPage(cursor *string, limit *int32) (string, int, error) {
	var cursorValue string
	if cursor != nil {
		if *cursor == "" {
			return "", 0, invalidArgument("cursor must be non-empty")
		}
		cursorValue = *cursor
	}
	var limitValue int
	if limit != nil {
		if *limit < 1 || *limit > 50 {
			return "", 0, invalidArgument("limit must be between 1 and 50")
		}
		limitValue = int(*limit)
	}
	return cursorValue, limitValue, nil
}

// GetTopicComment returns one visible comment by id.
func (h *TopicCommentHandler) GetTopicComment(ctx context.Context, req *connect.Request[conversationv1.GetTopicCommentRequest]) (*connect.Response[conversationv1.GetTopicCommentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.topicCommentService(actor).FindByID(ctx, id, store.TopicCommentReadOptions{})
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	if rec == nil {
		return nil, topicCommentNotFoundError()
	}
	comment, err := topicCommentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicCommentResponse{Comment: comment}), nil
}

// ListTopicCommentThreads lists root comment threads for a visible topic.
func (h *TopicCommentHandler) ListTopicCommentThreads(ctx context.Context, req *connect.Request[conversationv1.ListTopicCommentThreadsRequest]) (*connect.Response[conversationv1.ListTopicCommentThreadsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetTopicId()) == "" {
		return nil, invalidArgument("topicId is required")
	}
	cursor, limit, err := validateTopicCommentPage(msg.Cursor, msg.Limit)
	if err != nil {
		return nil, err
	}
	var messageID *string
	if msg.MessageId != nil {
		if strings.TrimSpace(*msg.MessageId) == "" {
			return nil, invalidArgument("messageId must be non-empty")
		}
		messageID = copyString(msg.MessageId)
	}
	page, err := h.topicCommentService(actor).ListThreads(ctx, store.ListTopicCommentThreadsParams{
		TopicID:   msg.GetTopicId(),
		MessageID: messageID,
		Cursor:    cursor,
		Limit:     limit,
	}, store.TopicCommentReadOptions{})
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	items := make([]*conversationv1.TopicCommentThread, 0, len(page.Items))
	for _, item := range page.Items {
		root, mapErr := topicCommentRecordToProto(item.Root)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, &conversationv1.TopicCommentThread{
			Root:       root,
			ReplyCount: item.ReplyCount,
		})
	}
	resp := &conversationv1.ListTopicCommentThreadsResponse{Items: items}
	if page.NextCursor != "" {
		next := page.NextCursor
		resp.NextCursor = &next
	}
	return connect.NewResponse(resp), nil
}

// ListTopicCommentReplies lists replies for one root comment.
func (h *TopicCommentHandler) ListTopicCommentReplies(ctx context.Context, req *connect.Request[conversationv1.ListTopicCommentRepliesRequest]) (*connect.Response[conversationv1.ListTopicCommentRepliesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetRootCommentId()) == "" {
		return nil, invalidArgument("rootCommentId is required")
	}
	cursor, limit, err := validateTopicCommentPage(msg.Cursor, msg.Limit)
	if err != nil {
		return nil, err
	}
	page, err := h.topicCommentService(actor).ListReplies(ctx, store.ListTopicCommentRepliesParams{
		RootCommentID: msg.GetRootCommentId(),
		Cursor:        cursor,
		Limit:         limit,
	}, store.TopicCommentReadOptions{})
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	items, err := topicCommentsToProto(page.Items)
	if err != nil {
		return nil, internalError()
	}
	resp := &conversationv1.ListTopicCommentRepliesResponse{
		Items: items,
		Total: copyInt64(page.Total),
	}
	if page.NextCursor != "" {
		next := page.NextCursor
		resp.NextCursor = &next
	}
	return connect.NewResponse(resp), nil
}

// CreateTopicComment creates one workspace topic comment idempotently.
func (h *TopicCommentHandler) CreateTopicComment(ctx context.Context, req *connect.Request[conversationv1.CreateTopicCommentRequest]) (*connect.Response[conversationv1.CreateTopicCommentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := store.CreateTopicCommentInput{
		TopicID:         msg.GetTopicId(),
		ClientID:        msg.GetClientId(),
		Content:         msg.GetContent(),
		MessageID:       copyString(msg.MessageId),
		ParentCommentID: copyString(msg.ParentCommentId),
	}
	if msg.EditorData != nil {
		input.EditorData = msg.EditorData.AsInterface()
	}
	result, err := h.topicCommentService(actor).Create(ctx, input)
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	comment, err := topicCommentRecordToProto(result.Comment)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateTopicCommentResponse{
		Comment:     comment,
		IsDuplicate: result.IsDuplicate,
	}), nil
}

// UpdateTopicComment updates one active comment authored by the caller.
func (h *TopicCommentHandler) UpdateTopicComment(ctx context.Context, req *connect.Request[conversationv1.UpdateTopicCommentRequest]) (*connect.Response[conversationv1.UpdateTopicCommentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	patch := store.UpdateTopicCommentInput{}
	if msg.Content != nil {
		patch.Content = store.SetOptional(*msg.Content)
	}
	if msg.EditorData != nil {
		patch.EditorData = store.SetOptional(msg.EditorData.AsInterface())
	}
	if !patch.Content.Set && !patch.EditorData.Set {
		return nil, invalidArgument("an update field is required")
	}
	result, err := h.topicCommentService(actor).Update(ctx, msg.GetId(), patch)
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	if result == nil || result.Comment == nil {
		return nil, topicCommentNotFoundError()
	}
	comment, err := topicCommentRecordToProto(result.Comment)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateTopicCommentResponse{Comment: comment}), nil
}

// DeleteTopicComment deletes one active comment owned by the caller.
func (h *TopicCommentHandler) DeleteTopicComment(ctx context.Context, req *connect.Request[conversationv1.DeleteTopicCommentRequest]) (*connect.Response[conversationv1.DeleteTopicCommentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if workspaceIDOption(actor) == nil {
		return nil, invalidArgument("workspace id is required for topic comments")
	}
	if strings.TrimSpace(req.Msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	mode, moderated, err := h.topicCommentService(actor).DeleteWithPermissions(ctx, req.Msg.GetId())
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	if mode == "" {
		return nil, topicCommentNotFoundError()
	}
	protoMode, err := topicCommentDeleteModeToProto(mode)
	if err != nil {
		return nil, internalError()
	}
	resp := &conversationv1.DeleteTopicCommentResponse{Mode: protoMode}
	if moderated != nil {
		comment, mapErr := topicCommentRecordToProto(moderated)
		if mapErr != nil {
			return nil, internalError()
		}
		resp.Comment = comment
	}
	return connect.NewResponse(resp), nil
}

// ModerateRemoveTopicComment recoverably removes another author's active
// comment for the 30-day moderation window.
func (h *TopicCommentHandler) ModerateRemoveTopicComment(ctx context.Context, req *connect.Request[conversationv1.ModerateRemoveTopicCommentRequest]) (*connect.Response[conversationv1.ModerateRemoveTopicCommentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if workspaceIDOption(actor) == nil {
		return nil, invalidArgument("workspace id is required for topic comments")
	}
	if strings.TrimSpace(req.Msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.topicCommentService(actor).ModerateRemove(ctx, req.Msg.GetId())
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	if rec == nil {
		return nil, topicCommentNotFoundError()
	}
	comment, err := topicCommentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	expiresAt, err := toProtoOptionalTimestamp(rec.ModerationExpiresAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ModerateRemoveTopicCommentResponse{
		Comment:             comment,
		ModerationExpiresAt: expiresAt,
	}), nil
}

// RestoreTopicComment restores one moderated comment within its recovery window.
func (h *TopicCommentHandler) RestoreTopicComment(ctx context.Context, req *connect.Request[conversationv1.RestoreTopicCommentRequest]) (*connect.Response[conversationv1.RestoreTopicCommentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if strings.TrimSpace(req.Msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.topicCommentService(actor).RestoreModerated(ctx, req.Msg.GetId())
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	if rec == nil {
		return nil, topicCommentNotFoundError()
	}
	comment, err := topicCommentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RestoreTopicCommentResponse{Comment: comment}), nil
}

// GetTopicCommentSummary returns live totals and per-message thread counts.
func (h *TopicCommentHandler) GetTopicCommentSummary(ctx context.Context, req *connect.Request[conversationv1.GetTopicCommentSummaryRequest]) (*connect.Response[conversationv1.GetTopicCommentSummaryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if strings.TrimSpace(req.Msg.GetTopicId()) == "" {
		return nil, invalidArgument("topicId is required")
	}
	summary, err := h.topicCommentService(actor).Summary(ctx, req.Msg.GetTopicId())
	if err != nil {
		return nil, mapTopicCommentStoreError(err)
	}
	counts := make(map[string]int64, len(summary.CountByMessage))
	for key, value := range summary.CountByMessage {
		counts[key] = value
	}
	return connect.NewResponse(&conversationv1.GetTopicCommentSummaryResponse{
		Summary: &conversationv1.TopicCommentSummary{
			Total:          summary.Total,
			CountByMessage: counts,
		},
	}), nil
}
