package api

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type socialConfig struct {
	now      func() time.Time
	shareTTL time.Duration
}

// SocialOption customizes the document social ConnectRPC handlers.
type SocialOption func(*socialConfig)

// WithSocialClock injects the clock used for stores, comment permissions and
// share expiry evaluation.
func WithSocialClock(clock func() time.Time) SocialOption {
	return func(cfg *socialConfig) {
		if clock != nil {
			cfg.now = clock
		}
	}
}

// WithSocialShareTTL configures the share link TTL relative to created_at.
// Zero (the default) disables expiry.
func WithSocialShareTTL(ttl time.Duration) SocialOption {
	return func(cfg *socialConfig) {
		if ttl > 0 {
			cfg.shareTTL = ttl
		}
	}
}

func newSocialConfig(options ...SocialOption) socialConfig {
	cfg := socialConfig{now: time.Now}
	for _, option := range options {
		if option != nil {
			option(&cfg)
		}
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}
	return cfg
}

func mapSocialStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid input")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return newConnectError(connect.CodeNotFound, "referenced resource not found")
	default:
		return mapStoreError(err)
	}
}

func socialWorkspaceActor(ctx context.Context, handlerExists bool) (*kernel.ActorContext, error) {
	if !handlerExists {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func optionalActorUserID(ctx context.Context) string {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return ""
	}
	return actor.UserID()
}

// authorizeSocialDocumentView enforces the document view permission for
// workspace comment/like RPCs. None (missing, trashed, cross-workspace or
// agentShare provenance) returns NotFound; Denied returns PermissionDenied; an
// allowed document is re-checked through the store's ordinary visible document
// read so provenance exclusions stay consistent.
func authorizeSocialDocumentView(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	actor *kernel.ActorContext,
	documentID string,
) error {
	resolver := wiring.NewDocumentViewAccessResolver(db, wiring.WithDocumentViewAccessClock(now))
	workspaceID := strings.TrimSpace(actor.WorkspaceID())
	access, err := resolver.ResolveDocumentViewAccess(
		ctx,
		app.Actor{UserID: actor.UserID(), WorkspaceID: workspaceID},
		documentID,
	)
	if err != nil {
		return mapAppError(err)
	}
	switch access {
	case wiring.DocumentViewAccessNone:
		return documentNotFoundError()
	case wiring.DocumentViewAccessDenied:
		return permissionDenied(documentViewForbiddenMessage)
	}
	documentStore := store.NewDocumentStore(db, store.DocumentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: &workspaceID,
	})
	rec, err := documentStore.FindByID(ctx, documentID)
	if err != nil {
		return mapStoreError(err)
	}
	if rec == nil {
		return documentNotFoundError()
	}
	return nil
}

// commentPermissionMatches checks the caller's effective workspace permission
// codes for document_comment:<action>:all / :owner.
func commentPermissionMatches(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	actor *kernel.ActorContext,
	action string,
) (allScope bool, err error) {
	workspaceID := strings.TrimSpace(actor.WorkspaceID())
	if workspaceID == "" {
		return false, invalidArgument("workspace scope is required")
	}
	reader := wiring.NewWorkspacePermissionsReader(
		db,
		app.Actor{UserID: actor.UserID(), WorkspaceID: workspaceID},
		wiring.WithWorkspacePermissionsClock(now),
	)
	permissions, err := reader.GetWorkspaceUsersPermissions(
		ctx,
		app.WorkspaceUsersPermissionsParams{
			RequireMembership: true,
			UserIDs:           []string{actor.UserID()},
			WorkspaceID:       workspaceID,
		},
	)
	if err != nil {
		return false, mapStoreError(err)
	}
	codes, active := permissions[actor.UserID()]
	if !active {
		return false, permissionDenied("Insufficient document comment permission")
	}
	allCode := "document_comment:" + action + ":all"
	ownerCode := "document_comment:" + action + ":owner"
	hasAll, hasOwner := false, false
	for _, code := range codes {
		if code == allCode {
			hasAll = true
		}
		if code == ownerCode {
			hasOwner = true
		}
	}
	if !hasAll && !hasOwner {
		return false, permissionDenied("Insufficient document comment permission")
	}
	return hasAll, nil
}

func requireSocialWorkspace(actor *kernel.ActorContext) (string, error) {
	workspaceID := strings.TrimSpace(actor.WorkspaceID())
	if workspaceID == "" {
		return "", invalidArgument("workspace scope is required")
	}
	return workspaceID, nil
}
