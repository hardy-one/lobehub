package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// ShareService implements agent share, grant and access-decision application
// rules over the PostgreSQL store.
type ShareService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewShareService creates the agent share application service.
func NewShareService(db *sql.DB, opts ...ResourceServiceOption) *ShareService {
	cfg := newResourceServiceConfig(opts)
	return &ShareService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

// UpdateShareInput carries the optional fields of UpdateAgentShare.
type UpdateShareInput struct {
	Visibility     *string
	ConfigPatch    map[string]any
	HasConfigPatch bool
}

// ShareAccessResult is the caller-safe decision returned by CheckAccess.
type ShareAccessResult struct {
	Allowed bool
	Reason  string
	Share   *store.AgentShareRecord
}

func (s *ShareService) shareStore(actor Actor) *store.AgentShareStore {
	return store.NewAgentShareStore(s.db, store.AgentShareStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *ShareService) agentStore(actor Actor) *store.AgentStore {
	return store.NewAgentStore(s.db, store.AgentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func shareTargetError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return notFound("agent share not found")
	}
	return mapStoreError("resolve agent share", err)
}

func (s *ShareService) resolveShare(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
	requireEdit bool,
	role string,
) (*store.AgentShareRecord, error) {
	shares := s.shareStore(actor)
	var (
		rec *store.AgentShareRecord
		err error
	)
	switch {
	case shareID != nil:
		value := strings.TrimSpace(*shareID)
		if value == "" {
			return nil, badRequest("share id must not be blank")
		}
		rec, err = shares.GetShareByID(ctx, value)
	case agentID != nil:
		value := strings.TrimSpace(*agentID)
		if value == "" {
			return nil, badRequest("agent id must not be blank")
		}
		rec, err = shares.GetShareByAgentID(ctx, value)
	default:
		return nil, badRequest("share_id or agent_id is required")
	}
	if err != nil {
		return nil, shareTargetError(err)
	}
	if requireEdit {
		agent, agentErr := s.agentStore(actor).GetByID(ctx, rec.AgentID)
		if errors.Is(agentErr, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		if agentErr != nil {
			return nil, mapStoreError("get agent", agentErr)
		}
		if !core.CanEditAgent(role, actor.UserID, agent.UserID) {
			return nil, forbidden("only the agent creator or a workspace owner/admin can manage this share")
		}
	}
	return rec, nil
}

// CreateShare creates one share per agent idempotently.
func (s *ShareService) CreateShare(
	ctx context.Context,
	actor Actor,
	agentID, visibility string,
) (*store.AgentShareRecord, bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, false, badRequest("agent id is required")
	}
	if visibility == "" {
		visibility = core.AgentShareVisibilityPrivate
	}
	if err := core.ValidateAgentShareVisibility(visibility); err != nil {
		return nil, false, validationError(err)
	}
	agent, err := s.agentStore(normalized).GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, notFound("agent not found")
	}
	if err != nil {
		return nil, false, mapStoreError("get agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, agent.UserID) {
		return nil, false, forbidden("only the agent creator or a workspace owner/admin can create a share")
	}
	rec, created, err := s.shareStore(normalized).CreateShare(ctx, agentID, visibility)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, notFound("agent not found")
	}
	if err != nil {
		return nil, false, mapStoreError("create agent share", err)
	}
	return rec, created, nil
}

// GetShare returns one scoped share by share id or agent id.
func (s *ShareService) GetShare(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
) (*store.AgentShareRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	return s.resolveShare(ctx, normalized, shareID, agentID, false, "")
}

// UpdateShare updates visibility and/or merges a share config patch.
func (s *ShareService) UpdateShare(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
	input UpdateShareInput,
) (*store.AgentShareRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if input.Visibility == nil && !input.HasConfigPatch {
		return nil, badRequest("at least one updatable field is required")
	}
	var visibility string
	if input.Visibility != nil {
		visibility = strings.TrimSpace(*input.Visibility)
		if err := core.ValidateAgentShareVisibility(visibility); err != nil {
			return nil, validationError(err)
		}
	}
	if input.HasConfigPatch {
		if err := core.ValidateShareConfigPatch(input.ConfigPatch); err != nil {
			return nil, validationError(err)
		}
	}
	share, err := s.resolveShare(ctx, normalized, shareID, agentID, true, access.role)
	if err != nil {
		return nil, err
	}
	shares := s.shareStore(normalized)
	updated := share
	if input.Visibility != nil {
		updated, err = shares.SetShareVisibility(ctx, share.ID, visibility)
		if err != nil {
			return nil, shareTargetError(err)
		}
	}
	if input.HasConfigPatch {
		updated, err = shares.UpdateShareConfig(ctx, share.ID, input.ConfigPatch)
		if err != nil {
			return nil, shareTargetError(err)
		}
	}
	return updated, nil
}

// UpdateShareSlug sets or clears the share's custom slug.
func (s *ShareService) UpdateShareSlug(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
	slug store.Optional[*string],
) (*store.AgentShareRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !slug.Set {
		return nil, badRequest("slug is required")
	}
	var target *string
	if slug.Value != nil {
		value := strings.TrimSpace(*slug.Value)
		if err := core.ValidateAgentShareSlug(value); err != nil {
			return nil, validationError(err)
		}
		target = &value
	}
	share, err := s.resolveShare(ctx, normalized, shareID, agentID, true, access.role)
	if err != nil {
		return nil, err
	}
	updated, err := s.shareStore(normalized).SetShareSlug(ctx, share.ID, target)
	if err != nil {
		return nil, shareTargetError(err)
	}
	return updated, nil
}

// DeleteShare hard-deletes one scoped share.
func (s *ShareService) DeleteShare(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
) (string, bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", false, err
	}
	share, err := s.resolveShare(ctx, normalized, shareID, agentID, true, access.role)
	if err != nil {
		return "", false, err
	}
	deleted, err := s.shareStore(normalized).DeleteShare(ctx, share.ID)
	if err != nil {
		return "", false, mapStoreError("delete agent share", err)
	}
	return share.ID, deleted, nil
}

// GrantShare admits user ids directly to one scoped share.
func (s *ShareService) GrantShare(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
	userIDs []string,
) (string, []string, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", nil, err
	}
	if len(userIDs) == 0 {
		return "", nil, badRequest("user_ids is required")
	}
	share, err := s.resolveShare(ctx, normalized, shareID, agentID, true, access.role)
	if err != nil {
		return "", nil, err
	}
	granted, err := s.shareStore(normalized).GrantDirect(ctx, share.ID, userIDs, normalized.UserID)
	if err != nil {
		return "", nil, mapStoreError("grant agent share", err)
	}
	return share.ID, granted, nil
}

// ListGrants lists grants of one scoped share.
func (s *ShareService) ListGrants(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
	includeRevoked bool,
	limit, offset int,
) ([]*store.AgentShareGrantRecord, int, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, 0, err
	}
	limit, offset, err = normalizeResourceListLimit(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	share, err := s.resolveShare(ctx, normalized, shareID, agentID, true, access.role)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.shareStore(normalized).ListGrants(
		ctx, share.ID, includeRevoked, limit, offset)
	if err != nil {
		return nil, 0, shareTargetError(err)
	}
	return items, total, nil
}

// RevokeGrant withdraws one live grant.
func (s *ShareService) RevokeGrant(
	ctx context.Context,
	actor Actor,
	shareID, agentID *string,
	userID string,
) (string, string, bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", "", false, err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", "", false, badRequest("user id is required")
	}
	share, err := s.resolveShare(ctx, normalized, shareID, agentID, true, access.role)
	if err != nil {
		return "", "", false, err
	}
	revoked, err := s.shareStore(normalized).RevokeGrant(ctx, share.ID, userID)
	if err != nil {
		return "", "", false, shareTargetError(err)
	}
	return share.ID, userID, revoked, nil
}

// CheckAccess decides whether the authenticated caller may access a share by
// share id or slug/id. Private shares are hidden from non-owners.
func (s *ShareService) CheckAccess(
	ctx context.Context,
	actor Actor,
	shareID, slugOrID *string,
) (ShareAccessResult, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return ShareAccessResult{}, err
	}
	shares := s.shareStore(normalized)
	var (
		access *store.AgentShareAccessRecord
	)
	switch {
	case shareID != nil:
		value := strings.TrimSpace(*shareID)
		if value == "" {
			return ShareAccessResult{}, badRequest("share id must not be blank")
		}
		access, err = shares.GetShareForAccessByID(ctx, value)
	case slugOrID != nil:
		value := strings.TrimSpace(*slugOrID)
		if value == "" {
			return ShareAccessResult{}, badRequest("slug or id must not be blank")
		}
		access, err = shares.GetShareForAccessBySlugOrID(ctx, value)
	default:
		return ShareAccessResult{}, badRequest("share_id or slug_or_id is required")
	}
	if errors.Is(err, store.ErrNotFound) {
		return ShareAccessResult{}, notFound("share not found")
	}
	if err != nil {
		return ShareAccessResult{}, mapStoreError("resolve agent share", err)
	}
	share := access.Share
	if access.AgentUserID == normalized.UserID {
		return ShareAccessResult{Allowed: true, Reason: "owner", Share: share}, nil
	}
	switch share.Visibility {
	case core.AgentShareVisibilityLink:
		return ShareAccessResult{Allowed: true, Reason: "link", Share: share}, nil
	case core.AgentShareVisibilityCard:
		live, grantErr := shares.HasLiveGrant(ctx, share.ID, normalized.UserID)
		if grantErr != nil {
			return ShareAccessResult{}, mapStoreError("check agent share grant", grantErr)
		}
		if live {
			return ShareAccessResult{Allowed: true, Reason: "card_grant", Share: share}, nil
		}
		return ShareAccessResult{Allowed: false, Reason: "card_denied"}, nil
	default:
		// Private shares are indistinguishable from a share that never existed
		// when the caller is not the owner (baseline assertShareAccess).
		return ShareAccessResult{}, notFound("share not found")
	}
}
