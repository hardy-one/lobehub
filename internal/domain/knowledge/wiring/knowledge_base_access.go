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

	// knowledgeBaseUpdateAllPermissionCode is the workspace-scoped permission
	// code checked by getWorkspaceScopedPermissionMatches(KNOWLEDGE_BASE_UPDATE)
	// in apps/server/src/services/knowledgeBaseAccess/index.ts:116-121.
	knowledgeBaseUpdateAllPermissionCode = "knowledge_base:update:all"
)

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
