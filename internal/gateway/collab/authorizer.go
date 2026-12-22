package collab

import (
	"context"
	"database/sql"
	"strings"
	"time"

	knowledgeapp "github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

// DocumentAuthorizer resolves room access through the existing
// knowledge/wiring PageAccessResolver (baseline resolvePageAccess). It is
// fail-closed when the database is unavailable.
type DocumentAuthorizer struct {
	resolver *knowledgewiring.PageAccessResolver
}

// NewDocumentAuthorizer builds the document-backed room authorizer.
func NewDocumentAuthorizer(db *sql.DB, clock func() time.Time) *DocumentAuthorizer {
	if clock == nil {
		clock = time.Now
	}
	if db == nil {
		return &DocumentAuthorizer{}
	}
	return &DocumentAuthorizer{
		resolver: knowledgewiring.NewPageAccessResolver(db,
			knowledgewiring.WithPageAccessClock(clock)),
	}
}

// Authorize implements Authorizer.
func (a *DocumentAuthorizer) Authorize(ctx context.Context, actor Actor, documentID string) (Access, error) {
	if a == nil || a.resolver == nil || strings.TrimSpace(actor.UserID) == "" ||
		strings.TrimSpace(documentID) == "" {
		return AccessNone, nil
	}
	access, err := a.resolver.ResolvePageAccess(ctx, knowledgeapp.Actor{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
	}, documentID)
	if err != nil {
		return AccessNone, err
	}
	switch access {
	case knowledgewiring.PageAccessEdit:
		return AccessEdit, nil
	case knowledgewiring.PageAccessView:
		return AccessView, nil
	default:
		return AccessNone, nil
	}
}
