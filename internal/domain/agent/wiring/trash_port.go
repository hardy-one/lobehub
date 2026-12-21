package wiring

import (
	"context"
	"database/sql"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
)

// TrashPortFactory builds agent recycle-bin adapters for the unified
// TrashService.
type TrashPortFactory struct {
	db            *sql.DB
	objectDeleter store.FileObjectDeleter
}

// TrashPortOption customizes the agent trash adapter factory.
type TrashPortOption func(*TrashPortFactory)

// WithTrashObjectDeleter wires the stored-object cleanup port into agent
// purges. Without it purge stays DB-only.
func WithTrashObjectDeleter(deleter store.FileObjectDeleter) TrashPortOption {
	return func(f *TrashPortFactory) {
		if deleter != nil {
			f.objectDeleter = deleter
		}
	}
}

// NewTrashPortFactory creates a factory bound to db.
func NewTrashPortFactory(db *sql.DB, opts ...TrashPortOption) *TrashPortFactory {
	factory := &TrashPortFactory{db: db}
	for _, opt := range opts {
		if opt != nil {
			opt(factory)
		}
	}
	return factory
}

// NewPort builds a caller-scoped adapter.
func (f *TrashPortFactory) NewPort(userID, workspaceID string) conversation.TrashDomainPort {
	var workspace *string
	if workspaceID != "" {
		ws := workspaceID
		workspace = &ws
	}
	return &trashPort{
		store: store.NewAgentStore(f.db, store.AgentStoreOptions{
			UserID:        userID,
			WorkspaceID:   workspace,
			ObjectDeleter: f.objectDeleter,
		}),
		userID:      userID,
		workspaceID: workspace,
	}
}

type trashPort struct {
	store       *store.AgentStore
	userID      string
	workspaceID *string
}

var _ conversation.TrashDomainPort = (*trashPort)(nil)

func (p *trashPort) Supports(resourceType string) bool {
	return resourceType == "agent"
}

func (p *trashPort) TrashResources(
	ctx context.Context,
	resources []conversation.TrashResourceRef,
) error {
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ResourceID)
	}
	if _, err := p.store.TrashAgents(ctx, ids); err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return mapAgentTrashError(err)
		}
		// A retried trash of already-trashed agents converges.
		if _, trashedErr := p.store.GetTrashedByIDs(ctx, ids); trashedErr != nil {
			return mapAgentTrashError(trashedErr)
		}
	}
	return nil
}

func (p *trashPort) RestoreRoot(ctx context.Context, root conversation.TrashRoot) error {
	if _, err := p.store.RestoreAgents(ctx, []string{root.ResourceID}); err != nil {
		return mapAgentTrashError(err)
	}
	return nil
}

func (p *trashPort) PurgeRoot(
	ctx context.Context,
	root conversation.TrashRoot,
	_ []conversation.TrashChild,
) error {
	if _, err := p.store.PurgeAgents(ctx, []string{root.ResourceID}); err != nil {
		return mapAgentTrashError(err)
	}
	return nil
}

func mapAgentTrashError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return conversation.ErrTrashNotFound
	case errors.Is(err, store.ErrInvalidInput):
		return conversation.ErrTrashResourceInvalid
	case errors.Is(err, store.ErrAgentTransferInProgress),
		errors.Is(err, store.ErrAgentCopyInProgress),
		errors.Is(err, store.ErrAgentSharedTransfer),
		errors.Is(err, store.ErrAgentOwnedGroup),
		errors.Is(err, store.ErrAgentWorktreeCleanupPending),
		errors.Is(err, store.ErrAgentFileObjectCleanup):
		return conversation.ErrTrashPurgeBlocked
	default:
		return err
	}
}
