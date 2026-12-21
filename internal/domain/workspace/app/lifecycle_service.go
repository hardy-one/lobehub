package app

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// Actor is the verified identity and workspace scope supplied by the API
// adapter from kernel.ActorContext. Request payloads never carry a caller id.
type Actor struct {
	UserID      string
	WorkspaceID string
}

// ServiceOption customizes a LifecycleService.
type ServiceOption func(*LifecycleService)

// WithClock overrides the clock used by workspace lifecycle store writes.
func WithClock(now func() time.Time) ServiceOption {
	return func(s *LifecycleService) {
		if now != nil {
			s.now = now
		}
	}
}

// LifecycleService is the app-layer entry point for workspace invitation
// acceptance and member departure flows. The store operations it calls own the
// PostgreSQL transaction boundary: invitation validation + membership upsert
// commit together, and member departure cleanup commits or rolls back as one
// unit across workspace-owned and shared cross-domain tables.
type LifecycleService struct {
	db  *sql.DB
	now func() time.Time
}

// NewLifecycleService creates the workspace lifecycle service over db.
func NewLifecycleService(db *sql.DB, opts ...ServiceOption) *LifecycleService {
	s := &LifecycleService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func workspaceIDOption(actor Actor) *string {
	trimmed := strings.TrimSpace(actor.WorkspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (s *LifecycleService) memberStore(actor Actor) *store.WorkspaceMemberStore {
	return store.NewWorkspaceMemberStore(s.db, store.WorkspaceMemberStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: workspaceIDOption(actor),
		Clock:       s.now,
	})
}

// AcceptInvitation validates the invitation token and atomically joins the
// actor to the invitation's workspace. Token lookups are intentionally not
// pinned to the actor's current workspace because the invitee is not yet a
// member; the store still enforces status, expiry and email ownership.
func (s *LifecycleService) AcceptInvitation(
	ctx context.Context,
	actor Actor,
	token string,
) (*store.WorkspaceInvitationRecord, error) {
	invitations := store.NewWorkspaceInvitationStore(s.db, store.WorkspaceInvitationStoreOptions{
		UserID: strings.TrimSpace(actor.UserID),
		Clock:  s.now,
	})
	rec, err := invitations.AcceptInvitation(ctx, token)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := EmitWorkspaceAudit(
		ctx, s.db, s.now, rec.WorkspaceID, actor.UserID,
		"member.joined", "member", actor.UserID,
		map[string]any{"invitationId": rec.ID, "role": rec.Role},
	); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveMember removes one member of the target workspace as the actor.
func (s *LifecycleService) RemoveMember(
	ctx context.Context,
	actor Actor,
	workspaceID string,
	targetUserID string,
) (store.RemoveMemberResult, error) {
	result, err := s.memberStore(actor).RemoveMember(ctx, workspaceID, targetUserID)
	if err != nil {
		return result, err
	}
	if result.Removed {
		if err := EmitWorkspaceAudit(
			ctx, s.db, s.now, workspaceID, actor.UserID,
			"member.removed", "member", targetUserID, nil,
		); err != nil {
			return result, err
		}
	}
	return result, nil
}

// LeaveWorkspace removes the actor from the target workspace.
func (s *LifecycleService) LeaveWorkspace(
	ctx context.Context,
	actor Actor,
	workspaceID string,
) (store.RemoveMemberResult, error) {
	result, err := s.memberStore(actor).LeaveWorkspace(ctx, workspaceID)
	if err != nil {
		return result, err
	}
	if result.Removed {
		if err := EmitWorkspaceAudit(
			ctx, s.db, s.now, workspaceID, actor.UserID,
			"member.left", "member", actor.UserID, nil,
		); err != nil {
			return result, err
		}
	}
	return result, nil
}

// DeleteWorkspace hard-deletes the actor's owned workspace after the pending
// agent-transfer guard passes.
func (s *LifecycleService) DeleteWorkspace(
	ctx context.Context,
	actor Actor,
	workspaceID string,
) (int64, error) {
	workspaces := store.NewWorkspaceStore(s.db, store.WorkspaceStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: workspaceIDOption(actor),
		Clock:       s.now,
	})
	return workspaces.Delete(ctx, workspaceID)
}
