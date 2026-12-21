package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.KnowledgeBaseAccess = (*KnowledgeBaseAccess)(nil)

const (
	messageResourceNotFound            = "Resource not found"
	messageKnowledgeBaseForbidden      = "You do not have permission to view this resource"
	messageRestrictedKnowledgeBaseFile = "Only knowledge base managers can view this file"
	messageRestrictedKnowledgeBaseDoc  = "Only knowledge base managers can view this document"
	messageScopedPermissionForbidden   = "You do not have permission to perform this action"

	// knowledgeBaseUpdateAllPermissionCode is the workspace-scoped permission
	// code checked by getWorkspaceScopedPermissionMatches(KNOWLEDGE_BASE_UPDATE)
	// in apps/server/src/services/knowledgeBaseAccess/index.ts:116-121.
	knowledgeBaseUpdateAllPermissionCode = "knowledge_base:update:all"
)

// useLevelKnowledgeBaseIDsSQL mirrors getUseLevelKnowledgeBaseIds in
// apps/server/src/services/knowledgeBaseAccess/index.ts:54-80: every public
// knowledge base in the workspace carrying a workspace-wide (user_id IS NULL)
// `use` resource-permission row. Caller-independent.
const useLevelKnowledgeBaseIDsSQL = `
SELECT DISTINCT rp.resource_id
FROM resource_permissions AS rp
INNER JOIN knowledge_bases AS kb ON kb.id = rp.resource_id
WHERE rp.workspace_id = $1
  AND rp.resource_type = 'knowledgeBase'
  AND rp.user_id IS NULL
  AND rp.access_level = 'use'
  AND kb.visibility = 'public'
`

// restrictedKnowledgeBaseIDsSQL mirrors getRestrictedKnowledgeBaseIds in
// apps/server/src/services/knowledgeBaseAccess/index.ts:95-146. Workspace-wide
// (user_id IS NULL) `use` rows staged on a still-private knowledge base are
// inert; creators are excluded; collaborator grants are subtracted separately.
const restrictedKnowledgeBaseIDsSQL = `
SELECT DISTINCT rp.resource_id
FROM resource_permissions AS rp
INNER JOIN knowledge_bases AS kb ON kb.id = rp.resource_id
WHERE rp.workspace_id = $1
  AND rp.resource_type = 'knowledgeBase'
  AND rp.user_id IS NULL
  AND rp.access_level = 'use'
  AND kb.visibility = 'public'
  AND kb.user_id <> $2
`

const collaboratorEditKnowledgeBaseIDsSQL = `
SELECT resource_id
FROM resource_permissions
WHERE workspace_id = $1
  AND resource_type = 'knowledgeBase'
  AND user_id = $2
  AND access_level = 'edit'
`

// KnowledgeBaseAccess adapts assertKnowledgeBaseBrowsable and
// assertContentsNotInRestrictedKnowledgeBase to app.KnowledgeBaseAccess using
// PostgreSQL reads and the identity PermissionEvaluator.
//
// The adapter is immutable after construction and safe for concurrent use.
type KnowledgeBaseAccess struct {
	db        *sql.DB
	evaluator identity.PermissionEvaluator
	now       func() time.Time
}

// KnowledgeBaseAccessOption customizes a KnowledgeBaseAccess.
type KnowledgeBaseAccessOption func(*KnowledgeBaseAccess)

// WithKnowledgeBaseAccessClock overrides the clock used to evaluate RBAC
// assignment expiry (default time.Now). A nil clock keeps the default.
func WithKnowledgeBaseAccessClock(now func() time.Time) KnowledgeBaseAccessOption {
	return func(a *KnowledgeBaseAccess) {
		if now != nil {
			a.now = now
		}
	}
}

// NewKnowledgeBaseAccess builds a knowledge-base access adapter over db. The
// actor (user and workspace scope) is supplied per port call.
func NewKnowledgeBaseAccess(
	db *sql.DB,
	opts ...KnowledgeBaseAccessOption,
) *KnowledgeBaseAccess {
	access := &KnowledgeBaseAccess{
		db:        db,
		evaluator: identity.NewPermissionEvaluator(),
		now:       time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(access)
		}
	}
	return access
}

// AssertKnowledgeBaseBrowsable mirrors assertKnowledgeBaseBrowsable with
// action `view`: personal scope passes through; workspace scope requires the
// live knowledge base to belong to the workspace, then evaluates the identity
// permission rules. Missing or cross-workspace rows return NOT_FOUND "Resource
// not found"; denied browses return FORBIDDEN matching assertCanPerformResourceAction.
func (a *KnowledgeBaseAccess) AssertKnowledgeBaseBrowsable(
	ctx context.Context,
	actor app.Actor,
	knowledgeBaseID string,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || a.db == nil {
		return store.ErrNilDB
	}

	workspaceID := strings.TrimSpace(actor.WorkspaceID)
	if workspaceID == "" {
		return nil
	}

	meta, err := loadKnowledgeBaseResourceMeta(ctx, a.db, knowledgeBaseID)
	if err != nil {
		return err
	}
	if meta == nil || meta.WorkspaceID != workspaceID {
		return app.NewNotFoundError(messageResourceNotFound)
	}

	codes, active, err := loadActiveWorkspacePermissionCodes(
		ctx, a.db, workspaceID, actor.UserID, a.now,
	)
	if err != nil {
		return err
	}
	general, err := loadGeneralAccessLevel(
		ctx, a.db, workspaceID, app.ResourceTypeKnowledgeBase, knowledgeBaseID,
	)
	if err != nil {
		return err
	}
	grant, err := loadCollaboratorGrant(
		ctx, a.db, workspaceID, app.ResourceTypeKnowledgeBase, knowledgeBaseID, actor.UserID,
	)
	if err != nil {
		return err
	}

	membership := identity.MembershipStateNonMember
	if active {
		membership = identity.MembershipStateActive
	}
	decision := a.evaluator.Evaluate(identity.PermissionRequest{
		Actor: identity.Actor{
			UserID:          actor.UserID,
			PermissionCodes: codes,
		},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: workspaceID,
			Membership:  identity.WorkspaceMembership{State: membership},
		},
		Resource: identity.ResourceMeta{
			Type:        identity.ResourceKnowledgeBase,
			ID:          knowledgeBaseID,
			OwnerID:     meta.UserID,
			WorkspaceID: meta.WorkspaceID,
			Visibility:  identity.ResourceVisibility(meta.Visibility),
		},
		Action:            identity.ActionView,
		GeneralAccess:     general,
		CollaboratorGrant: grant,
	})
	if !decision.Allowed {
		return app.NewForbiddenError(messageKnowledgeBaseForbidden)
	}
	return nil
}

// AssertContentsNotInRestrictedKnowledgeBase mirrors
// assertContentsNotInRestrictedKnowledgeBase in
// apps/server/src/services/knowledgeBaseAccess/index.ts:298-374. Ids prefixed
// `docs_` check documents.knowledge_base_id and documents.file_id ->
// knowledge_base_files; all other ids check knowledge_base_files.file_id.
func (a *KnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBase(
	ctx context.Context,
	actor app.Actor,
	ids []string,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || a.db == nil {
		return store.ErrNilDB
	}
	return assertContentsNotInRestrictedKB(ctx, a.db, a.now, actor, ids)
}

// AssertContentsNotInRestrictedKnowledgeBaseForScope is the primitive-argument
// bridge used by other bounded contexts (which may only import this wiring
// package, not knowledge/app) to reuse the restricted knowledge-base guard.
func (a *KnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBaseForScope(
	ctx context.Context,
	userID string,
	workspaceID string,
	ids []string,
) error {
	return a.AssertContentsNotInRestrictedKnowledgeBase(
		ctx, app.Actor{UserID: userID, WorkspaceID: workspaceID}, ids,
	)
}

// IsForbiddenError reports whether err is the knowledge app FORBIDDEN refusal
// returned by the restricted knowledge-base guard.
func IsForbiddenError(err error) bool {
	return app.IsForbidden(err)
}

// RestrictedKnowledgeBaseIDs mirrors getRestrictedKnowledgeBaseIds: it returns
// the workspace's public knowledge bases carrying a workspace-wide `use` row
// that the caller may not browse, minus the caller's own libraries,
// knowledge_base:update:all curators and collaborator `edit` grants. Personal
// scope and empty ids return an empty slice. The result is used by document
// listings to drop restricted-KB documents inside the query so pagination and
// totals stay correct.
func (a *KnowledgeBaseAccess) RestrictedKnowledgeBaseIDs(
	ctx context.Context,
	actor app.Actor,
) ([]string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a == nil || a.db == nil {
		return nil, store.ErrNilDB
	}
	workspaceID := strings.TrimSpace(actor.WorkspaceID)
	if workspaceID == "" {
		return nil, nil
	}
	return restrictedKnowledgeBaseIDs(ctx, a.db, a.now, workspaceID, actor.UserID)
}

// WorkspaceScopedPermissionMatches mirrors getWorkspaceScopedPermissionMatches
// for a workspace-scoped action base code (for example
// "knowledge_base:update"): it resolves the caller's effective workspace
// permission codes (built-in role matrix plus active, unexpired global grants)
// and reports whether the `:all` / `:owner` scopes are held. Personal scope and
// inactive memberships report (false, false, nil).
func (a *KnowledgeBaseAccess) WorkspaceScopedPermissionMatches(
	ctx context.Context,
	actor app.Actor,
	action string,
) (bool, bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	if a == nil || a.db == nil {
		return false, false, store.ErrNilDB
	}
	workspaceID := strings.TrimSpace(actor.WorkspaceID)
	if workspaceID == "" || strings.TrimSpace(action) == "" {
		return false, false, nil
	}
	codes, active, err := loadActiveWorkspacePermissionCodes(
		ctx, a.db, workspaceID, actor.UserID, a.now,
	)
	if err != nil {
		return false, false, err
	}
	if !active {
		return false, false, nil
	}
	return containsPermissionCode(codes, action+":all"),
		containsPermissionCode(codes, action+":owner"), nil
}

// AssertWorkspaceScopedPermission mirrors the `withScopedPermission(action)`
// tRPC middleware: in workspace scope the active caller must hold either the
// `:all` or `:owner` scope of the action's permission code. Personal scope
// passes through, matching the baseline middleware behavior.
func (a *KnowledgeBaseAccess) AssertWorkspaceScopedPermission(
	ctx context.Context,
	actor app.Actor,
	action string,
) error {
	hasAll, hasOwner, err := a.WorkspaceScopedPermissionMatches(ctx, actor, action)
	if err != nil {
		return err
	}
	if strings.TrimSpace(actor.WorkspaceID) == "" {
		return nil
	}
	if !hasAll && !hasOwner {
		return app.NewForbiddenError(messageScopedPermissionForbidden)
	}
	return nil
}

// HasWorkspaceScopedPermission mirrors hasWorkspaceScopedPermission for an
// arbitrary target workspace (used when transferring or copying a knowledge
// base into a workspace other than the actor's current one). It resolves the
// target membership and that workspace's effective permission codes without
// requiring the caller to be scoped to the target workspace.
func (a *KnowledgeBaseAccess) HasWorkspaceScopedPermission(
	ctx context.Context,
	userID string,
	workspaceID string,
	action string,
) (bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if a == nil || a.db == nil {
		return false, store.ErrNilDB
	}
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" || strings.TrimSpace(action) == "" {
		return false, nil
	}
	codes, active, err := loadWorkspacePermissionCodesForUser(
		ctx, a.db, workspaceID, userID, a.now,
	)
	if err != nil {
		return false, err
	}
	if !active {
		return false, nil
	}
	return containsPermissionCode(codes, action+":all") ||
		containsPermissionCode(codes, action+":owner"), nil
}

// WorkspaceExists reports whether workspaceID names a row in workspaces. The
// knowledge-base transfer/copy APIs use it to map a missing target workspace
// to NotFound before authorization or writes (instead of surfacing a foreign
// key failure). A blank workspace id is never a workspace destination.
func (a *KnowledgeBaseAccess) WorkspaceExists(
	ctx context.Context,
	workspaceID string,
) (bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if a == nil || a.db == nil {
		return false, store.ErrNilDB
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return false, nil
	}
	var exists bool
	if err := a.db.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM workspaces WHERE id = $1)`,
		workspaceID,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("knowledge/wiring: check workspace exists: %w", err)
	}
	return exists, nil
}

// IsWorkspaceOwner reports whether userID is an active owner of workspaceID.
// It mirrors the baseline ctx.workspaceRole === 'owner' check used by
// assertWorkspaceRowManageable/isWorkspaceNonOwner.
func (a *KnowledgeBaseAccess) IsWorkspaceOwner(
	ctx context.Context,
	userID string,
	workspaceID string,
) (bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if a == nil || a.db == nil {
		return false, store.ErrNilDB
	}
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return false, nil
	}
	var (
		rawRole        string
		primaryOwnerID string
	)
	err := a.db.QueryRowContext(ctx, activeMembershipSQL, workspaceID, userID).
		Scan(&rawRole, &primaryOwnerID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("knowledge/wiring: load workspace owner role: %w", err)
	}
	role := identity.NormalizeWorkspaceRole(rawRole, primaryOwnerID == userID)
	return role == identity.WorkspaceRoleOwner, nil
}

// UseLevelKnowledgeBaseIDs mirrors getUseLevelKnowledgeBaseIds: all public
// knowledge bases in workspaceID that carry a workspace-wide `use` row. The
// result is caller-independent; listings use it to flag memberRestricted
// libraries for managers.
func (a *KnowledgeBaseAccess) UseLevelKnowledgeBaseIDs(
	ctx context.Context,
	workspaceID string,
) ([]string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a == nil || a.db == nil {
		return nil, store.ErrNilDB
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, nil
	}
	rows, err := a.db.QueryContext(ctx, useLevelKnowledgeBaseIDsSQL, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: list use-level knowledge bases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, fmt.Errorf("knowledge/wiring: scan use-level knowledge base: %w", scanErr)
		}
		result = append(result, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/wiring: iterate use-level knowledge bases: %w", err)
	}
	return result, nil
}

func containsPermissionCode(codes []string, code string) bool {
	for _, value := range codes {
		if value == code {
			return true
		}
	}
	return false
}

// loadWorkspacePermissionCodesForUser resolves one user's effective permission
// codes in an arbitrary workspace (membership role matrix unioned with active,
// unexpired global RBAC grants) and reports whether the user is an active
// member. It mirrors workspacePermission.resolveWorkspaceGrantedPermissions.
func loadWorkspacePermissionCodesForUser(
	ctx context.Context,
	db *sql.DB,
	workspaceID string,
	userID string,
	now func() time.Time,
) ([]string, bool, error) {
	var (
		rawRole        string
		primaryOwnerID string
	)
	err := db.QueryRowContext(ctx, activeMembershipSQL, workspaceID, userID).
		Scan(&rawRole, &primaryOwnerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf(
			"knowledge/wiring: load workspace membership for %q: %w", userID, err,
		)
	}
	at := time.Now()
	if now != nil {
		at = now()
	}
	rows, err := db.QueryContext(ctx, globalPermissionCodesSQL, userID, at)
	if err != nil {
		return nil, false, fmt.Errorf(
			"knowledge/wiring: load effective permission codes for %q: %w", userID, err,
		)
	}
	defer func() { _ = rows.Close() }()
	var grants []identity.PermissionGrant
	for rows.Next() {
		var code string
		if scanErr := rows.Scan(&code); scanErr != nil {
			return nil, false, fmt.Errorf(
				"knowledge/wiring: scan effective permission code for %q: %w", userID, scanErr,
			)
		}
		grants = append(grants, identity.PermissionGrant{
			Code:             code,
			RoleActive:       true,
			PermissionActive: true,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf(
			"knowledge/wiring: iterate effective permission codes for %q: %w", userID, err,
		)
	}
	return identity.ResolveWorkspacePermissionCodes(
		rawRole, primaryOwnerID == userID, grants, at,
	), true, nil
}

func assertContentsNotInRestrictedKB(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	actor app.Actor,
	ids []string,
) error {
	return assertContentsNotInRestrictedKBResolved(ctx, db, now, actor, ids, nil)
}

func assertContentsNotInRestrictedKBResolved(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	actor app.Actor,
	ids []string,
	resolveUsable app.UsableKnowledgeBaseResolver,
) error {
	workspaceID := strings.TrimSpace(actor.WorkspaceID)
	if workspaceID == "" || len(ids) == 0 {
		return nil
	}

	restricted, err := restrictedKnowledgeBaseIDs(ctx, db, now, workspaceID, actor.UserID)
	if err != nil {
		return err
	}
	if len(restricted) > 0 && resolveUsable != nil {
		usableIDs, resolveErr := resolveUsable(ctx, append([]string(nil), restricted...))
		if resolveErr != nil {
			return resolveErr
		}
		usable := make(map[string]struct{}, len(usableIDs))
		for _, id := range usableIDs {
			usable[id] = struct{}{}
		}
		filtered := make([]string, 0, len(restricted))
		for _, id := range restricted {
			if _, ok := usable[id]; ok {
				continue
			}
			filtered = append(filtered, id)
		}
		restricted = filtered
	}
	if len(restricted) == 0 {
		return nil
	}

	documentIDs := make([]string, 0, len(ids))
	fileIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.HasPrefix(id, "docs_") {
			documentIDs = append(documentIDs, id)
			continue
		}
		fileIDs = append(fileIDs, id)
	}

	if len(fileIDs) > 0 {
		blocked, err := fileLinkedToRestrictedKnowledgeBase(ctx, db, fileIDs, restricted)
		if err != nil {
			return err
		}
		if blocked {
			return app.NewForbiddenError(messageRestrictedKnowledgeBaseFile)
		}
	}
	if len(documentIDs) > 0 {
		blocked, err := documentLinkedToRestrictedKnowledgeBase(
			ctx, db, documentIDs, restricted,
		)
		if err != nil {
			return err
		}
		if blocked {
			return app.NewForbiddenError(messageRestrictedKnowledgeBaseDoc)
		}
	}
	return nil
}

func restrictedKnowledgeBaseIDs(
	ctx context.Context,
	db *sql.DB,
	now func() time.Time,
	workspaceID string,
	userID string,
) ([]string, error) {
	rows, err := db.QueryContext(
		ctx, restrictedKnowledgeBaseIDsSQL, workspaceID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: list restricted knowledge bases: %w", err)
	}
	var restricted []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf(
				"knowledge/wiring: scan restricted knowledge base: %w", scanErr,
			)
		}
		restricted = append(restricted, id)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		_ = rows.Close()
		return nil, fmt.Errorf(
			"knowledge/wiring: iterate restricted knowledge bases: %w", rowsErr,
		)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return nil, fmt.Errorf(
			"knowledge/wiring: close restricted knowledge bases: %w", closeErr,
		)
	}
	if len(restricted) == 0 {
		return nil, nil
	}

	codes, active, err := loadActiveWorkspacePermissionCodes(ctx, db, workspaceID, userID, now)
	if err != nil {
		return nil, err
	}
	if active {
		for _, code := range codes {
			if code == knowledgeBaseUpdateAllPermissionCode {
				return nil, nil
			}
		}
	}

	grantedRows, err := db.QueryContext(
		ctx, collaboratorEditKnowledgeBaseIDsSQL, workspaceID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"knowledge/wiring: list collaborator knowledge base grants: %w", err,
		)
	}
	granted := make(map[string]struct{})
	for grantedRows.Next() {
		var id string
		if scanErr := grantedRows.Scan(&id); scanErr != nil {
			_ = grantedRows.Close()
			return nil, fmt.Errorf(
				"knowledge/wiring: scan collaborator knowledge base grant: %w", scanErr,
			)
		}
		granted[id] = struct{}{}
	}
	if rowsErr := grantedRows.Err(); rowsErr != nil {
		_ = grantedRows.Close()
		return nil, fmt.Errorf(
			"knowledge/wiring: iterate collaborator knowledge base grants: %w", rowsErr,
		)
	}
	if closeErr := grantedRows.Close(); closeErr != nil {
		return nil, fmt.Errorf(
			"knowledge/wiring: close collaborator knowledge base grants: %w", closeErr,
		)
	}

	filtered := make([]string, 0, len(restricted))
	for _, id := range restricted {
		if _, ok := granted[id]; ok {
			continue
		}
		filtered = append(filtered, id)
	}
	return filtered, nil
}

func fileLinkedToRestrictedKnowledgeBase(
	ctx context.Context,
	db *sql.DB,
	fileIDs []string,
	restricted []string,
) (bool, error) {
	query := fmt.Sprintf(
		`SELECT 1
		 FROM knowledge_base_files
		 WHERE file_id IN (%s)
		   AND knowledge_base_id IN (%s)
		 LIMIT 1`,
		inClause(1, len(fileIDs)),
		inClause(1+len(fileIDs), len(restricted)),
	)
	args := make([]any, 0, len(fileIDs)+len(restricted))
	for _, id := range fileIDs {
		args = append(args, id)
	}
	for _, id := range restricted {
		args = append(args, id)
	}
	return existsRow(ctx, db, "check restricted knowledge base files", query, args...)
}

func documentLinkedToRestrictedKnowledgeBase(
	ctx context.Context,
	db *sql.DB,
	documentIDs []string,
	restricted []string,
) (bool, error) {
	query := fmt.Sprintf(
		`SELECT 1
		 FROM documents AS d
		 LEFT JOIN knowledge_base_files AS kbf ON d.file_id = kbf.file_id
		 WHERE d.id IN (%s)
		   AND (
		       d.knowledge_base_id IN (%s)
		       OR kbf.knowledge_base_id IN (%s)
		   )
		 LIMIT 1`,
		inClause(1, len(documentIDs)),
		inClause(1+len(documentIDs), len(restricted)),
		inClause(1+len(documentIDs)+len(restricted), len(restricted)),
	)
	args := make([]any, 0, len(documentIDs)+2*len(restricted))
	for _, id := range documentIDs {
		args = append(args, id)
	}
	for i := 0; i < 2; i++ {
		for _, id := range restricted {
			args = append(args, id)
		}
	}
	return existsRow(
		ctx, db, "check restricted knowledge base documents", query, args...,
	)
}

func existsRow(
	ctx context.Context,
	db *sql.DB,
	operation string,
	query string,
	args ...any,
) (bool, error) {
	var one int
	err := db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("knowledge/wiring: %s: %w", operation, err)
	}
	return true, nil
}
