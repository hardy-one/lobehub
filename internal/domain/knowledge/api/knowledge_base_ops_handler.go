package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	transferSameWorkspaceMessage = "Cannot transfer to the same workspace"

	publishOutsideWorkspaceMessage    = "Cannot publish a knowledge base outside of a workspace"
	visibilityOutsideWorkspaceMessage = "Knowledge base visibility only applies inside a workspace"
	publishCreatorOnlyMessage         = "Only the creator can publish a private knowledge base to the workspace"
	visibilityCreatorOnlyMessage      = "Only the creator can change a knowledge base’s visibility"

	dedicatedKnowledgeBaseMessage       = "This knowledge base belongs to an agent or project"
	transferForeignContentMessage       = "Only workspace owners can transfer a knowledge base containing others' files"
	targetWorkspaceNoWriteAccessMessage = "No write access to target workspace"
	reorderPositionInvalidMessage       = "position must be before or after"
	reorderSortTypeInvalidMessage       = "sortType must be asc or desc"
	reorderSorterInvalidMessage         = "sorter is invalid"
	defaultKnowledgeBaseAccessLevel     = "edit"
)

// SetKnowledgeBaseVisibility flips a workspace knowledge base's visibility.
// Baseline setKnowledgeBaseVisibility: workspace only, creator only; the
// store reconciles creator-owned linked files and documents.
func (h *KnowledgeBaseHandler) SetKnowledgeBaseVisibility(
	ctx context.Context,
	req *connect.Request[knowledgev1.SetKnowledgeBaseVisibilityRequest],
) (*connect.Response[knowledgev1.SetKnowledgeBaseVisibilityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if actor.WorkspaceID() == "" {
		return nil, invalidArgument(visibilityOutsideWorkspaceMessage)
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	visibility, err := mapVisibilityToStore(req.Msg.GetVisibility())
	if err != nil {
		return nil, err
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if existing.UserID != actor.UserID() {
		return nil, permissionDenied(visibilityCreatorOnlyMessage)
	}
	if _, err := st.SetVisibility(ctx, id, visibility); err != nil {
		return nil, mapStoreError(err)
	}
	h.publishKnowledgeBaseVisibilityEvent(
		ctx, actor, id, existing.Visibility, visibility,
		knowledgeBaseActionSetVisibility, nil,
	)
	return connect.NewResponse(&knowledgev1.SetKnowledgeBaseVisibilityResponse{Success: true}), nil
}

// PublishKnowledgeBaseToWorkspace publishes a private workspace knowledge base
// to the workspace. Baseline publishKnowledgeBaseToWorkspace: workspace only,
// creator only, sets visibility to public.
func (h *KnowledgeBaseHandler) PublishKnowledgeBaseToWorkspace(
	ctx context.Context,
	req *connect.Request[knowledgev1.PublishKnowledgeBaseToWorkspaceRequest],
) (*connect.Response[knowledgev1.PublishKnowledgeBaseToWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if actor.WorkspaceID() == "" {
		return nil, invalidArgument(publishOutsideWorkspaceMessage)
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if existing.UserID != actor.UserID() {
		return nil, permissionDenied(publishCreatorOnlyMessage)
	}
	if _, err := st.SetVisibility(ctx, id, "public"); err != nil {
		return nil, mapStoreError(err)
	}
	h.publishKnowledgeBaseVisibilityEvent(
		ctx, actor, id, existing.Visibility, "public",
		knowledgeBaseActionPublish, nil,
	)
	return connect.NewResponse(&knowledgev1.PublishKnowledgeBaseToWorkspaceResponse{Success: true}), nil
}

// TransferKnowledgeBase rehomes a knowledge base and its linked files and
// documents. Baseline transferKnowledgeBase.
func (h *KnowledgeBaseHandler) TransferKnowledgeBase(
	ctx context.Context,
	req *connect.Request[knowledgev1.TransferKnowledgeBaseRequest],
) (*connect.Response[knowledgev1.TransferKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseCreatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id := msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	targetWorkspaceID := normalizeTargetWorkspaceID(msg.TargetWorkspaceId)
	if (targetWorkspaceID == nil && actor.WorkspaceID() == "") ||
		(targetWorkspaceID != nil && *targetWorkspaceID == actor.WorkspaceID()) {
		return nil, invalidArgument(transferSameWorkspaceMessage)
	}
	targetVisibility, err := mapOptionalVisibilityToStore(msg.TargetVisibility)
	if err != nil {
		return nil, err
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if existing.Type == "agent" || existing.Type == "project" {
		return nil, permissionDenied(dedicatedKnowledgeBaseMessage)
	}
	if err := h.assertWorkspaceRowManageable(ctx, actor, existing.UserID); err != nil {
		return nil, err
	}
	if actor.WorkspaceID() != "" {
		owner, ownerErr := h.isWorkspaceOwner(ctx, actor)
		if ownerErr != nil {
			return nil, ownerErr
		}
		if !owner {
			hasForeign, foreignErr := st.HasForeignLinkedRows(ctx, id)
			if foreignErr != nil {
				return nil, mapStoreError(foreignErr)
			}
			if hasForeign {
				return nil, permissionDenied(transferForeignContentMessage)
			}
		}
	}
	if err := h.requireTargetWorkspaceExists(ctx, targetWorkspaceID); err != nil {
		return nil, err
	}
	if targetWorkspaceID != nil {
		allowed, permErr := h.hasWorkspaceScopedPermission(
			ctx, actor, *targetWorkspaceID, knowledgeBaseCreatePermission,
		)
		if permErr != nil {
			return nil, permErr
		}
		if !allowed {
			return nil, permissionDenied(targetWorkspaceNoWriteAccessMessage)
		}
	}
	if err := h.checkFileTransferStorageQuota(ctx, actor, st, id, targetWorkspaceID); err != nil {
		return nil, err
	}

	transferredID, err := st.TransferTo(ctx, id, targetWorkspaceID, actor.UserID(), targetVisibility)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if err := h.reconcileTransferredPermissions(
		ctx, actor, id, targetWorkspaceID, targetVisibility,
	); err != nil {
		return nil, err
	}
	if targetWorkspaceID != nil && targetVisibility != nil {
		h.publishKnowledgeBaseVisibilityEvent(
			ctx, actor, id, existing.Visibility, *targetVisibility,
			knowledgeBaseActionTransfer, targetWorkspaceID,
		)
	}
	return connect.NewResponse(&knowledgev1.TransferKnowledgeBaseResponse{Id: transferredID}), nil
}

// reconcileTransferredPermissions mirrors the baseline permission cleanup after
// transferTo: the source workspace's permission rows are removed, and a public
// arrival in a destination workspace receives the default access level.
func (h *KnowledgeBaseHandler) reconcileTransferredPermissions(
	ctx context.Context,
	actor *kernel.ActorContext,
	knowledgeBaseID string,
	targetWorkspaceID *string,
	targetVisibility *string,
) error {
	if h == nil || h.db == nil || actor == nil {
		return nil
	}
	if actor.WorkspaceID() != "" {
		remover := wiring.NewResourcePermissionRemover(h.db, appActor(actor))
		if err := remover.RemoveAllResourcePermissions(
			ctx, actor.WorkspaceID(), app.ResourceTypeKnowledgeBase, []string{knowledgeBaseID},
		); err != nil {
			return mapStoreError(err)
		}
	}
	if targetWorkspaceID != nil && targetVisibility != nil && *targetVisibility == "public" {
		writer := wiring.NewResourcePermissionWriter(h.db, app.Actor{
			UserID:      actor.UserID(),
			WorkspaceID: *targetWorkspaceID,
		})
		if err := writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
			WorkspaceID:  *targetWorkspaceID,
			ResourceType: app.ResourceTypeKnowledgeBase,
			ResourceID:   knowledgeBaseID,
			AccessLevel:  defaultKnowledgeBaseAccessLevel,
			CreatedBy:    actor.UserID(),
		}); err != nil {
			return mapStoreError(err)
		}
	}
	return nil
}

// CopyKnowledgeBaseToWorkspace duplicates a knowledge base into the target
// scope. Baseline copyKnowledgeBaseToWorkspace.
func (h *KnowledgeBaseHandler) CopyKnowledgeBaseToWorkspace(
	ctx context.Context,
	req *connect.Request[knowledgev1.CopyKnowledgeBaseToWorkspaceRequest],
) (*connect.Response[knowledgev1.CopyKnowledgeBaseToWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseCreatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id := msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	targetWorkspaceID := normalizeTargetWorkspaceID(msg.TargetWorkspaceId)
	targetVisibility, err := mapOptionalVisibilityToStore(msg.TargetVisibility)
	if err != nil {
		return nil, err
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if err := h.assertWorkspaceRowManageable(ctx, actor, existing.UserID); err != nil {
		return nil, err
	}
	if err := h.requireTargetWorkspaceExists(ctx, targetWorkspaceID); err != nil {
		return nil, err
	}
	if targetWorkspaceID != nil {
		allowed, permErr := h.hasWorkspaceScopedPermission(
			ctx, actor, *targetWorkspaceID, knowledgeBaseCreatePermission,
		)
		if permErr != nil {
			return nil, permErr
		}
		if !allowed {
			return nil, permissionDenied(targetWorkspaceNoWriteAccessMessage)
		}
	}
	if err := h.checkFileTransferStorageQuota(ctx, actor, st, id, targetWorkspaceID); err != nil {
		return nil, err
	}

	copiedID, err := st.CopyToWorkspace(ctx, id, targetWorkspaceID, actor.UserID(), targetVisibility)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if actor.WorkspaceID() != "" || targetWorkspaceID != nil {
		copiedVisibility := "public"
		if targetWorkspaceID != nil && targetVisibility != nil {
			copiedVisibility = *targetVisibility
		}
		h.publishKnowledgeBaseVisibilityEvent(
			ctx, actor, copiedID, existing.Visibility, copiedVisibility,
			knowledgeBaseActionCopy, targetWorkspaceID,
		)
	}
	return connect.NewResponse(&knowledgev1.CopyKnowledgeBaseToWorkspaceResponse{Id: copiedID}), nil
}

// ReorderKnowledgeItems persists a new sibling order inside a library folder.
// Baseline reorderKnowledgeItems.
func (h *KnowledgeBaseHandler) ReorderKnowledgeItems(
	ctx context.Context,
	req *connect.Request[knowledgev1.ReorderKnowledgeItemsRequest],
) (*connect.Response[knowledgev1.ReorderKnowledgeItemsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	knowledgeBaseID := msg.GetKnowledgeBaseId()
	if knowledgeBaseID == "" {
		return nil, invalidArgument("knowledgeBaseId is required")
	}
	if len(msg.GetDragIds()) == 0 || len(msg.GetDragIds()) > 10_000 {
		return nil, invalidArgument("dragIds must contain between 1 and 10000 entries")
	}
	targetID := msg.GetTargetId()
	if targetID == "" {
		return nil, invalidArgument("targetId is required")
	}
	position, err := mapReorderPosition(msg.GetPosition())
	if err != nil {
		return nil, err
	}
	sorter, err := mapKnowledgeItemSorter(msg.Sorter)
	if err != nil {
		return nil, err
	}
	sortType, err := mapSortDirection(msg.SortType)
	if err != nil {
		return nil, err
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, knowledgeBaseID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); err != nil {
		return nil, err
	}
	itemIDs := append(append([]string{}, msg.GetDragIds()...), targetID)
	if err := h.assertKnowledgeItemsAccessible(ctx, actor, itemIDs); err != nil {
		return nil, err
	}

	success, err := st.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: knowledgeBaseID,
		DragIDs:         msg.GetDragIds(),
		TargetID:        targetID,
		Position:        position,
		ParentID:        msg.ParentId,
		Sorter:          sorter,
		SortType:        sortType,
	})
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.ReorderKnowledgeItemsResponse{Success: success}), nil
}

// RepairKnowledgeTree detaches unreachable document tops in a library.
// Baseline repairKnowledgeTree.
func (h *KnowledgeBaseHandler) RepairKnowledgeTree(
	ctx context.Context,
	req *connect.Request[knowledgev1.RepairKnowledgeTreeRequest],
) (*connect.Response[knowledgev1.RepairKnowledgeTreeResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	knowledgeBaseID := req.Msg.GetKnowledgeBaseId()
	if knowledgeBaseID == "" {
		return nil, invalidArgument("knowledgeBaseId is required")
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, knowledgeBaseID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); err != nil {
		return nil, err
	}
	repaired, err := st.ReRootUnreachableDocuments(ctx, knowledgeBaseID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.RepairKnowledgeTreeResponse{Repaired: repaired}), nil
}

// GetKnowledgeTreeHealth reports unreachable document tops in a library.
// Baseline knowledge.getKnowledgeTreeHealth.
func (h *KnowledgeBaseHandler) GetKnowledgeTreeHealth(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetKnowledgeTreeHealthRequest],
) (*connect.Response[knowledgev1.GetKnowledgeTreeHealthResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	knowledgeBaseID := req.Msg.GetKnowledgeBaseId()
	if knowledgeBaseID == "" {
		return nil, invalidArgument("knowledgeBaseId is required")
	}

	st := h.requestStore(actor)
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); err != nil {
		return nil, err
	}
	health, err := st.InspectDocumentTree(ctx, knowledgeBaseID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.GetKnowledgeTreeHealthResponse{
		Cycle:       mapKnowledgeTreeIssues(health.Cycle, false),
		Orphan:      mapKnowledgeTreeIssues(health.Orphan, true),
		Unreachable: health.Unreachable,
	}), nil
}

// GetAgentSpaces lists the dedicated knowledge-base spaces of visible agents.
// Baseline getAgentSpaces (with the restricted-KB filter).
func (h *KnowledgeBaseHandler) GetAgentSpaces(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetAgentSpacesRequest],
) (*connect.Response[knowledgev1.GetAgentSpacesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if h.agentSpacesDisabled {
		return connect.NewResponse(&knowledgev1.GetAgentSpacesResponse{
			Spaces: []*knowledgev1.AgentKnowledgeSpace{},
		}), nil
	}
	if err := h.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}

	records, err := h.requestStore(actor).AgentSpaces(ctx)
	if err != nil {
		return nil, mapStoreError(err)
	}
	restrictedSet := make(map[string]struct{})
	if actor.WorkspaceID() != "" {
		restrictedIDs, restrictedErr := h.restrictedKnowledgeBaseIDs(ctx, actor)
		if restrictedErr != nil {
			return nil, restrictedErr
		}
		for _, id := range restrictedIDs {
			restrictedSet[id] = struct{}{}
		}
	}

	spaces := make([]*knowledgev1.AgentKnowledgeSpace, 0, len(records))
	for _, rec := range records {
		if _, restricted := restrictedSet[rec.ID]; restricted {
			continue
		}
		spaces = append(spaces, &knowledgev1.AgentKnowledgeSpace{
			Id:              rec.ID,
			AgentId:         rec.AgentID,
			Title:           optionalText(rec.Title),
			Avatar:          optionalText(rec.Avatar),
			Description:     optionalText(rec.Description),
			BackgroundColor: optionalText(rec.BackgroundColor),
		})
	}
	return connect.NewResponse(&knowledgev1.GetAgentSpacesResponse{Spaces: spaces}), nil
}

func mapKnowledgeTreeIssues(
	issues []store.KnowledgeTreeHealthIssue,
	includeParent bool,
) []*knowledgev1.KnowledgeTreeHealthIssue {
	messages := make([]*knowledgev1.KnowledgeTreeHealthIssue, 0, len(issues))
	for _, issue := range issues {
		message := &knowledgev1.KnowledgeTreeHealthIssue{
			Id:   issue.ID,
			Name: issue.Name,
		}
		if includeParent && issue.ParentID != "" {
			parentID := issue.ParentID
			message.ParentId = &parentID
		}
		messages = append(messages, message)
	}
	return messages
}

func normalizeTargetWorkspaceID(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func mapOptionalVisibilityToStore(
	value *knowledgev1.KnowledgeBaseVisibility,
) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := mapVisibilityToStore(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func mapReorderPosition(value knowledgev1.ReorderPosition) (string, error) {
	switch value {
	case knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE:
		return "before", nil
	case knowledgev1.ReorderPosition_REORDER_POSITION_AFTER:
		return "after", nil
	default:
		return "", invalidArgument(reorderPositionInvalidMessage)
	}
}

func mapKnowledgeItemSorter(value *knowledgev1.KnowledgeItemSorter) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_CUSTOM:
		return "custom", nil
	case knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_NAME:
		return "name", nil
	case knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_CREATED_AT:
		return "createdAt", nil
	case knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_SIZE:
		return "size", nil
	case knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_UPDATED_AT:
		return "updatedAt", nil
	default:
		return "", invalidArgument(reorderSorterInvalidMessage)
	}
}

func mapSortDirection(value *knowledgev1.SortDirection) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case knowledgev1.SortDirection_SORT_DIRECTION_ASC:
		return "asc", nil
	case knowledgev1.SortDirection_SORT_DIRECTION_DESC:
		return "desc", nil
	default:
		return "", invalidArgument(reorderSortTypeInvalidMessage)
	}
}
