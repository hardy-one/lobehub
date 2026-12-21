package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type activeMembership struct {
	RawRole        string
	Role           string
	PrimaryOwner   string
	IsPrimaryOwner bool
}

// lookupActiveMembership mirrors getActiveWorkspaceMembershipRole: it joins
// workspaces so the returned role is normalized against primary_owner_id.
// The boolean is false when no active membership row exists.
func lookupActiveMembership(
	ctx context.Context,
	q queryRower,
	workspaceID string,
	userID string,
) (activeMembership, bool, error) {
	if userID == "" {
		return activeMembership{}, false, nil
	}
	var (
		rawRole      string
		primaryOwner string
	)
	err := q.QueryRowContext(ctx, `
		SELECT wm.role, w.primary_owner_id
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1
			AND wm.user_id = $2
			AND wm.deleted_at IS NULL
		LIMIT 1`,
		workspaceID,
		userID,
	).Scan(&rawRole, &primaryOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return activeMembership{}, false, nil
	}
	if err != nil {
		return activeMembership{}, false, err
	}
	isPrimaryOwner := primaryOwner == userID
	return activeMembership{
		RawRole:        rawRole,
		Role:           core.NormalizeActiveRole(rawRole, isPrimaryOwner),
		PrimaryOwner:   primaryOwner,
		IsPrimaryOwner: isPrimaryOwner,
	}, true, nil
}

func requireActiveMember(
	ctx context.Context,
	q queryRower,
	workspaceID string,
	actorID string,
) error {
	_, found, err := lookupActiveMembership(ctx, q, workspaceID, actorID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
	}
	return nil
}

func requireActiveManager(
	ctx context.Context,
	q queryRower,
	workspaceID string,
	actorID string,
) error {
	membership, found, err := lookupActiveMembership(ctx, q, workspaceID, actorID)
	if err != nil {
		return err
	}
	if !found || !core.IsManagerRole(membership.Role) {
		return fmt.Errorf("%w: actor is not a workspace admin or owner", ErrPermissionDenied)
	}
	return nil
}

// requireActiveEditor admits owner/admin/member actors and rejects viewers:
// task and label writes mirror the baseline agent:update permission gate.
func requireActiveEditor(
	ctx context.Context,
	q queryRower,
	workspaceID string,
	actorID string,
) error {
	membership, found, err := lookupActiveMembership(ctx, q, workspaceID, actorID)
	if err != nil {
		return err
	}
	if !found || !core.IsEditorRole(membership.Role) {
		return fmt.Errorf("%w: actor is not an active workspace editor", ErrPermissionDenied)
	}
	return nil
}
