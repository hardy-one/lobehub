package wiring

import (
	"context"
	"database/sql"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ChannelTrashPortFactory builds Channel trash adapters for the unified
// TrashService. Channel and channelThread are conversation-adjacent roots but
// use the channel owner/member RBAC; they are delegated through this port
// instead of the conversation-only TrashStore switch.
type ChannelTrashPortFactory struct {
	db *sql.DB
}

// NewChannelTrashPortFactory creates a factory bound to db.
func NewChannelTrashPortFactory(db *sql.DB) *ChannelTrashPortFactory {
	return &ChannelTrashPortFactory{db: db}
}

// NewPort builds a caller-scoped adapter.
func (f *ChannelTrashPortFactory) NewPort(userID, workspaceID string) conversation.TrashDomainPort {
	var workspace *string
	if workspaceID != "" {
		ws := workspaceID
		workspace = &ws
	}
	return &channelTrashPort{
		store: store.NewChannelStore(f.db, store.ChannelStoreOptions{
			UserID:      userID,
			WorkspaceID: workspace,
		}),
	}
}

type channelTrashPort struct {
	store *store.ChannelStore
}

var _ conversation.TrashDomainPort = (*channelTrashPort)(nil)

func (p *channelTrashPort) Supports(resourceType string) bool {
	return resourceType == core.TrashResourceTypeChannel ||
		resourceType == core.TrashResourceTypeChannelThread
}

func (p *channelTrashPort) TrashResources(
	ctx context.Context,
	resources []conversation.TrashResourceRef,
) error {
	for _, resource := range resources {
		var err error
		switch resource.ResourceType {
		case core.TrashResourceTypeChannel:
			err = p.store.TrashChannel(ctx, resource.ResourceID)
		case core.TrashResourceTypeChannelThread:
			err = p.store.TrashChannelThread(ctx, resource.ResourceID)
		default:
			return conversation.ErrTrashResourceInvalid
		}
		if err != nil {
			return mapChannelTrashError(err)
		}
	}
	return nil
}

func (p *channelTrashPort) RestoreRoot(ctx context.Context, root conversation.TrashRoot) error {
	var err error
	switch root.ResourceType {
	case core.TrashResourceTypeChannel:
		err = p.store.RestoreChannelFromTrash(ctx, root.ResourceID)
	case core.TrashResourceTypeChannelThread:
		err = p.store.RestoreChannelThreadFromTrash(ctx, root.ResourceID)
	default:
		return conversation.ErrTrashResourceInvalid
	}
	return mapChannelTrashError(err)
}

func (p *channelTrashPort) PurgeRoot(
	ctx context.Context,
	root conversation.TrashRoot,
	_ []conversation.TrashChild,
) error {
	var err error
	switch root.ResourceType {
	case core.TrashResourceTypeChannel:
		err = p.store.PurgeChannelFromTrash(ctx, root.ResourceID)
	case core.TrashResourceTypeChannelThread:
		err = p.store.PurgeChannelThreadFromTrash(ctx, root.ResourceID)
	default:
		return conversation.ErrTrashResourceInvalid
	}
	return mapChannelTrashError(err)
}

func mapChannelTrashError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrChannelNotFound),
		errors.Is(err, store.ErrChannelThreadNotFound):
		return conversation.ErrTrashNotFound
	case errors.Is(err, store.ErrChannelParentTrashed):
		return conversation.ErrTrashParentTrashed
	case errors.Is(err, store.ErrChannelForbidden):
		return store.ErrPermissionDenied
	case errors.Is(err, store.ErrInvalidInput):
		return conversation.ErrTrashResourceInvalid
	default:
		return err
	}
}
