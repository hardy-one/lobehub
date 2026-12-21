package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func (h *TopicHandler) worktreeService(actor *kernel.ActorContext) *app.TopicWorktreeService {
	return app.NewTopicWorktreeService(h.topicStore(actor), app.TopicWorktreeServiceOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func validateOwnedWorktreeTarget(topicID, path string) error {
	if strings.TrimSpace(topicID) == "" {
		return invalidArgument("topicId is required")
	}
	if path == "" {
		return invalidArgument("path is required")
	}
	return nil
}

func validateWorktreeTrigger(trigger string) error {
	switch trigger {
	case "archived", "discarded", "trashed":
		return nil
	default:
		return invalidArgument("trigger must be archived, discarded or trashed")
	}
}

// IssueWorktreeReceipt issues a signed creation receipt when configured.
func (h *TopicHandler) IssueWorktreeReceipt(
	ctx context.Context,
	req *connect.Request[conversationv1.IssueWorktreeReceiptRequest],
) (*connect.Response[conversationv1.IssueWorktreeReceiptResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if h.db == nil {
		return nil, internalError()
	}
	receipt := h.worktreeService(actor).IssueReceipt()
	return connect.NewResponse(&conversationv1.IssueWorktreeReceiptResponse{
		Receipt: worktreeReceiptToProto(receipt),
	}), nil
}

// DiscardOwnedWorktree claims a kept worktree for discard.
func (h *TopicHandler) DiscardOwnedWorktree(
	ctx context.Context,
	req *connect.Request[conversationv1.DiscardOwnedWorktreeRequest],
) (*connect.Response[conversationv1.DiscardOwnedWorktreeResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := validateOwnedWorktreeTarget(req.Msg.GetTopicId(), req.Msg.GetPath()); err != nil {
		return nil, err
	}
	entry, err := h.worktreeService(actor).Discard(
		ctx, req.Msg.GetTopicId(), req.Msg.GetPath(), req.Msg.GetLocal(),
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DiscardOwnedWorktreeResponse{
		Entry: ownedWorktreeToProto(entry),
	}), nil
}

// KeepOwnedWorktree marks an owned worktree as kept.
func (h *TopicHandler) KeepOwnedWorktree(
	ctx context.Context,
	req *connect.Request[conversationv1.KeepOwnedWorktreeRequest],
) (*connect.Response[conversationv1.KeepOwnedWorktreeResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := validateOwnedWorktreeTarget(req.Msg.GetTopicId(), req.Msg.GetPath()); err != nil {
		return nil, err
	}
	entry, err := h.worktreeService(actor).Keep(ctx, req.Msg.GetTopicId(), req.Msg.GetPath())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.KeepOwnedWorktreeResponse{
		Entry: ownedWorktreeToProto(entry),
	}), nil
}

// ClaimLocalWorktreeCleanups claims cleanups that wait on a desktop.
func (h *TopicHandler) ClaimLocalWorktreeCleanups(
	ctx context.Context,
	req *connect.Request[conversationv1.ClaimLocalWorktreeCleanupsRequest],
) (*connect.Response[conversationv1.ClaimLocalWorktreeCleanupsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	cleanups, err := h.worktreeService(actor).ClaimLocalCleanups(
		ctx, optionalStringPtr(req.Msg.DeviceId), nil,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	items := make([]*conversationv1.LocalWorktreeCleanup, 0, len(cleanups))
	for _, cleanup := range cleanups {
		items = append(items, &conversationv1.LocalWorktreeCleanup{
			Discard: cleanup.Discard,
			Entry:   ownedWorktreeToProto(&cleanup.Entry),
			TopicId: cleanup.TopicID,
		})
	}
	return connect.NewResponse(&conversationv1.ClaimLocalWorktreeCleanupsResponse{
		Cleanups: items,
	}), nil
}

// ReportOwnedWorktreeCleanup records a device cleanup result.
func (h *TopicHandler) ReportOwnedWorktreeCleanup(
	ctx context.Context,
	req *connect.Request[conversationv1.ReportOwnedWorktreeCleanupRequest],
) (*connect.Response[conversationv1.ReportOwnedWorktreeCleanupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := validateOwnedWorktreeTarget(req.Msg.GetTopicId(), req.Msg.GetPath()); err != nil {
		return nil, err
	}
	if err := validateWorktreeTrigger(req.Msg.GetTrigger()); err != nil {
		return nil, err
	}
	result := req.Msg.GetResult()
	if result == nil {
		return nil, invalidArgument("result is required")
	}
	switch result.GetOutcome() {
	case "dirty", "error", "locked", "refused", "removed", "unreachable":
	default:
		return nil, invalidArgument("result.outcome is not a known cleanup outcome")
	}
	input := store.WorktreeCleanupResultInput{
		Outcome:            result.GetOutcome(),
		Branch:             optionalStringPtr(result.Branch),
		Error:              optionalStringPtr(result.Error),
		UnpushedSubmodules: optionalIntPtr(result.UnpushedSubmodules),
	}
	if result.DirtyFiles != nil {
		dirty := int(*result.DirtyFiles)
		input.DirtyFiles = &dirty
	}
	entry, err := h.worktreeService(actor).RecordCleanupResult(
		ctx, req.Msg.GetTopicId(), req.Msg.GetPath(), req.Msg.GetTrigger(), input,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.ReportOwnedWorktreeCleanupResponse{
		Entry: ownedWorktreeToProto(entry),
	}), nil
}

// RestoreOwnedWorktree restores a retired topic's owned worktree state.
func (h *TopicHandler) RestoreOwnedWorktree(
	ctx context.Context,
	req *connect.Request[conversationv1.RestoreOwnedWorktreeRequest],
) (*connect.Response[conversationv1.RestoreOwnedWorktreeResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := validateOwnedWorktreeTarget(req.Msg.GetTopicId(), req.Msg.GetPath()); err != nil {
		return nil, err
	}
	var result *store.WorktreeRestoreResult
	if raw := req.Msg.GetResult(); raw != nil {
		switch raw.GetOutcome() {
		case "branchMissing", "error", "refused", "restored":
		default:
			return nil, invalidArgument("result.outcome is not a known restore outcome")
		}
		result = &store.WorktreeRestoreResult{
			Branch:  optionalStringPtr(raw.Branch),
			Error:   optionalStringPtr(raw.Error),
			Outcome: raw.GetOutcome(),
		}
	}
	restored, err := h.worktreeService(actor).Restore(
		ctx, req.Msg.GetTopicId(), req.Msg.GetPath(), req.Msg.GetLocal(), result,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RestoreOwnedWorktreeResponse{
		Result: worktreeRestoreResultToProto(restored),
	}), nil
}

func optionalIntPtr(value *int32) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}
