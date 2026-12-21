package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// createHistoryWith runs the baseline createHistory semantics on q. When
// checkDocument is false the caller already locked and verified the document
// in the same transaction (atomic document update).
func (s *DocumentHistoryStore) createHistoryWith(
	ctx context.Context,
	q historyQueryer,
	input CreateDocumentHistoryInput,
	checkDocument bool,
) (*DocumentHistorySaveResult, error) {
	if s == nil {
		return nil, ErrNilDB
	}
	if _, ok := DocumentHistorySourceLimit(input.SaveSource); !ok {
		return nil, fmt.Errorf(
			"knowledge/store: create document history: %w: unknown save_source %q",
			ErrInvalidInput, input.SaveSource,
		)
	}

	if checkDocument {
		exists, err := s.documentExists(ctx, q, input.DocumentID)
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: create document history: check document: %w", err)
		}
		if !exists {
			return nil, fmt.Errorf("knowledge/store: create document history: %w", ErrDocumentNotFound)
		}
	}

	editorDataArg, err := encodeHistoryJSON(input.EditorData)
	if err != nil {
		return nil, fmt.Errorf(
			"knowledge/store: create document history: %w: encode editor_data: %w",
			ErrInvalidInput, err,
		)
	}

	savedAt := input.SavedAt
	if savedAt.IsZero() {
		if s.now != nil {
			savedAt = s.now()
		} else {
			savedAt = time.Now()
		}
	}
	editorIDs := mergeDocumentHistoryEditorIDs(input.EditorIDs)

	if input.SaveSource == DocumentHistorySaveSourceLLMCall &&
		input.OperationID != nil && *input.OperationID != "" {
		existing, err := s.findByOperationID(ctx, q, input.DocumentID, *input.OperationID)
		if err != nil {
			return nil, fmt.Errorf(
				"knowledge/store: create document history: find operation version: %w", err,
			)
		}
		if existing != nil {
			if len(editorIDs) > 0 {
				merged := mergeDocumentHistoryEditorIDs(existing.editorIDs, editorIDs)
				scopeSQL, scopeArgs := s.historyScopePredicate(3)
				query := fmt.Sprintf(
					`UPDATE document_histories SET editor_ids = $1::text[]
					 WHERE id = $2 AND (%s)`,
					scopeSQL,
				)
				args := append([]any{merged, existing.id}, scopeArgs...)
				if _, err := q.ExecContext(ctx, query, args...); err != nil {
					return nil, fmt.Errorf(
						"knowledge/store: create document history: merge operation editors: %w", err,
					)
				}
			}
			return &DocumentHistorySaveResult{ID: existing.id, SavedAt: existing.savedAt}, nil
		}
	}

	if input.SaveSource == DocumentHistorySaveSourceAutosave && !input.BreakAutosaveWindow {
		latest, err := s.findLatestHistoryRow(ctx, q, input.DocumentID)
		if err != nil {
			return nil, fmt.Errorf(
				"knowledge/store: create document history: find latest version: %w", err,
			)
		}
		if latest != nil && latest.SaveSource == DocumentHistorySaveSourceAutosave &&
			floorDiv(latest.SavedAt.UnixMilli(), DocumentHistoryAutosaveWindowMS) ==
				floorDiv(savedAt.UnixMilli(), DocumentHistoryAutosaveWindowMS) {
			sets := []string{"editor_data = $1::jsonb", "saved_at = $2"}
			args := []any{editorDataArg, savedAt}
			if len(editorIDs) > 0 {
				base := latest.EditorIDs
				if base == nil {
					base = []string{latest.UserID}
				}
				merged := mergeDocumentHistoryEditorIDs(base, editorIDs)
				args = append(args, merged)
				sets = append(sets, fmt.Sprintf("editor_ids = $%d::text[]", len(args)))
			}
			idPlaceholder := len(args) + 1
			scopeSQL, scopeArgs := s.historyScopePredicate(idPlaceholder + 1)
			args = append(args, latest.ID)
			args = append(args, scopeArgs...)
			query := fmt.Sprintf(
				`UPDATE document_histories SET %s WHERE id = $%d AND (%s)`,
				strings.Join(sets, ", "), idPlaceholder, scopeSQL,
			)
			if _, err := q.ExecContext(ctx, query, args...); err != nil {
				return nil, fmt.Errorf(
					"knowledge/store: create document history: coalesce autosave: %w", err,
				)
			}
			return &DocumentHistorySaveResult{ID: latest.ID, SavedAt: savedAt}, nil
		}
	}

	id, err := kernel.NewNanoID(documentHistoryIDSize)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: create document history: generate id: %w", err)
	}

	userID := s.scope.userID
	if len(editorIDs) > 0 {
		userID = editorIDs[0]
	}
	var workspaceID any
	if s.scope.kind != scopePersonal {
		workspaceID = s.scope.workspaceID
	}
	var editorIDsArg any
	if len(editorIDs) > 0 {
		editorIDsArg = editorIDs
	}

	insertQuery := `INSERT INTO document_histories
		(id, document_id, user_id, editor_data, save_source, saved_at,
		 workspace_id, editor_ids, operation_id, agent_id)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8::text[], $9, $10)`
	if _, err := q.ExecContext(
		ctx,
		insertQuery,
		id,
		input.DocumentID,
		userID,
		editorDataArg,
		string(input.SaveSource),
		savedAt,
		workspaceID,
		editorIDsArg,
		nullableString(input.OperationID),
		nullableString(input.AgentID),
	); err != nil {
		return nil, fmt.Errorf("knowledge/store: create document history: insert: %w", err)
	}

	if _, err := s.trimHistoryBySource(ctx, q, input.DocumentID, input.SaveSource); err != nil {
		return nil, fmt.Errorf("knowledge/store: create document history: trim: %w", err)
	}

	return &DocumentHistorySaveResult{ID: id, SavedAt: savedAt}, nil
}
