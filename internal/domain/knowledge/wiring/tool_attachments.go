package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

// AttachmentsAdapterOption customizes an AttachmentsAdapter.
type AttachmentsAdapterOption func(*AttachmentsAdapter)

// WithAttachmentsClock overrides the clock used by the scoped store and
// restricted knowledge-base guards.
func WithAttachmentsClock(now func() time.Time) AttachmentsAdapterOption {
	return func(a *AttachmentsAdapter) {
		if a != nil && now != nil {
			a.now = now
		}
	}
}

// WithAttachmentsEmbedding injects an embedding provider used by the shared
// knowledge search service. Attachments never call the vector path, but the
// service construction accepts the same configuration so wiring stays
// consistent with KnowledgeBaseAdapter.
func WithAttachmentsEmbedding(provider EmbeddingProvider) AttachmentsAdapterOption {
	return func(a *AttachmentsAdapter) {
		if a != nil && provider != nil {
			a.embedding = provider
		}
	}
}

// AttachmentsAdapter implements tools.AttachmentsPort over the knowledge
// domain's scoped file, document-parse-cache and permission capabilities.
//
// GetFileContents mirrors apps/server/src/services/knowledgeBase/index.ts
// getFileContents: it validates the workspace membership and restricted
// knowledge-base guard, reads the caller-visible file through FileStore and
// its parsed document cache, and keeps the batch order. Missing or hidden
// files are reported as a per-file error entry so the tool maps them to the
// baseline file error without leaking another user's row existence.
type AttachmentsAdapter struct {
	db        *sql.DB
	now       func() time.Time
	embedding EmbeddingProvider
}

var _ tools.AttachmentsPort = (*AttachmentsAdapter)(nil)

// NewAttachmentsAdapter builds the real attachments tool port over db.
func NewAttachmentsAdapter(
	db *sql.DB,
	opts ...AttachmentsAdapterOption,
) *AttachmentsAdapter {
	adapter := &AttachmentsAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *AttachmentsAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: knowledge database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *AttachmentsAdapter) requireWorkspaceMember(
	ctx context.Context,
	actor app.Actor,
) error {
	if actor.WorkspaceID == "" {
		return nil
	}
	active, err := NewDocumentViewAccessResolver(
		a.db,
		WithDocumentViewAccessClock(a.now),
	).IsActiveWorkspaceMember(ctx, actor)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	if !active {
		return tools.ErrPermissionDenied
	}
	return nil
}

func (a *AttachmentsAdapter) searchService(actor app.Actor) *app.KnowledgeBaseSearchService {
	return NewKnowledgeBaseSearchService(a.db, KnowledgeSearchConfig{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
		AskerID:     actor.UserID,
		Embedding:   a.embedding,
		Now:         a.now,
	})
}

// GetFileContents resolves parsed attachment text for the caller-visible
// files in scope. The returned slice preserves the deduplicated input order.
func (a *AttachmentsAdapter) GetFileContents(
	ctx context.Context,
	scope tools.Scope,
	fileIDs []string,
) ([]tools.AttachmentContent, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return nil, err
	}
	if len(fileIDs) == 0 {
		return []tools.AttachmentContent{}, nil
	}

	ids := make([]string, 0, len(fileIDs))
	seen := make(map[string]struct{}, len(fileIDs))
	for _, raw := range fileIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, tools.ErrInvalidInput
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}

	results, err := a.searchService(actor).GetFileContents(ctx, ids)
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}

	contents := make([]tools.AttachmentContent, 0, len(results))
	for _, result := range results {
		contents = append(contents, tools.AttachmentContent{
			Content:           result.Content,
			Error:             result.Error,
			FileID:            result.FileID,
			Filename:          result.Filename,
			OriginalCharCount: attachmentOriginalCharCount(result.OriginalCharCount),
		})
	}
	return contents, nil
}

func attachmentOriginalCharCount(value *float64) *int {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
		return nil
	}
	converted := int(math.Round(*value))
	return &converted
}
