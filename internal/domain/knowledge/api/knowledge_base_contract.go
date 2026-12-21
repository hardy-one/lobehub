package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	knowledgeBaseResourceType               = "knowledgeBase"
	knowledgeBaseVisibilityChangedEventType = "knowledgeBase.visibilityChanged"

	knowledgeBaseActionSetVisibility = "setVisibility"
	knowledgeBaseActionPublish       = "publishToWorkspace"
	knowledgeBaseActionTransfer      = "transfer"
	knowledgeBaseActionCopy          = "copy"
)

// requireTargetWorkspaceExists rejects a transfer/copy whose target workspace
// row is absent with Connect NotFound instead of letting a foreign-key failure
// collapse to the generic Internal error. Personal destinations (nil) and
// unit-test handlers without a database adapter pass through.
func (h *KnowledgeBaseHandler) requireTargetWorkspaceExists(
	ctx context.Context,
	targetWorkspaceID *string,
) error {
	if h == nil || h.knowledgeBaseAccess == nil || targetWorkspaceID == nil {
		return nil
	}
	exists, err := h.knowledgeBaseAccess.WorkspaceExists(ctx, *targetWorkspaceID)
	if err != nil {
		return mapAppError(err)
	}
	if !exists {
		return newConnectError(connect.CodeNotFound, "target workspace not found")
	}
	return nil
}

// checkFileTransferStorageQuota mirrors the baseline
// businessFileTransferStorageCheck call before transferTo/copyToWorkspace. A
// nil port disables quota enforcement (the default OSS behavior); otherwise
// the knowledge base's linked file usage is measured and passed to the port.
func (h *KnowledgeBaseHandler) checkFileTransferStorageQuota(
	ctx context.Context,
	actor *kernel.ActorContext,
	st knowledgeBaseStore,
	knowledgeBaseID string,
	targetWorkspaceID *string,
) error {
	if h == nil || h.storageQuota == nil {
		return nil
	}
	additionalSize, err := st.CountFileUsage(ctx, knowledgeBaseID)
	if err != nil {
		return mapStoreError(err)
	}
	if err := h.storageQuota.CheckFileTransferStorage(ctx, app.FileTransferStorageCheckParams{
		AdditionalSize:    additionalSize,
		TargetUserID:      actor.UserID(),
		TargetWorkspaceID: targetWorkspaceID,
	}); err != nil {
		if errors.Is(err, app.ErrStorageQuotaExceeded) {
			return newConnectError(connect.CodeResourceExhausted, "storage quota exceeded")
		}
		return mapAppError(err)
	}
	return nil
}

// publishKnowledgeBaseVisibilityEvent fans a knowledge-base visibility change
// to the injected resource-event publisher best-effort (mirrors
// publishResourceEvent swallowing transport failures). The default publisher
// is a no-op.
func (h *KnowledgeBaseHandler) publishKnowledgeBaseVisibilityEvent(
	ctx context.Context,
	actor *kernel.ActorContext,
	knowledgeBaseID string,
	previousVisibility string,
	visibility string,
	action string,
	targetWorkspaceID *string,
) {
	if h == nil || h.resourceEvents == nil || actor == nil || knowledgeBaseID == "" {
		return
	}
	data := map[string]any{
		"action":             action,
		"previousVisibility": previousVisibility,
		"visibility":         visibility,
	}
	if targetWorkspaceID != nil {
		data["targetWorkspaceId"] = *targetWorkspaceID
	}
	_ = h.resourceEvents.PublishResourceEvent(ctx, app.ResourceEvent{
		ActorID:      actor.UserID(),
		ResourceType: knowledgeBaseResourceType,
		ResourceID:   knowledgeBaseID,
		Type:         knowledgeBaseVisibilityChangedEventType,
		Data:         data,
	})
}
