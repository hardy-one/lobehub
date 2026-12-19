package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// Constants mirroring src/const/documentHistory.ts.
const (
	// DocumentHistoryQueryListLimit mirrors DOCUMENT_HISTORY_QUERY_LIST_LIMIT.
	DocumentHistoryQueryListLimit = 50
	// DocumentHistoryAutosaveWindowMS mirrors DOCUMENT_HISTORY_AUTOSAVE_WINDOW_MS.
	DocumentHistoryAutosaveWindowMS = 10 * 60 * 1000
	// DocumentHistoryAutosaveWindow is DocumentHistoryAutosaveWindowMS as a
	// time.Duration.
	DocumentHistoryAutosaveWindow = 10 * time.Minute

	documentHistoryMaxListLimit  = 100
	documentHistoryTrimBatchSize = 100
	documentHistoryIDSize        = 18
)

// DocumentHistorySaveSource mirrors DocumentHistorySaveSource in
// apps/server/src/services/document/types.ts.
type DocumentHistorySaveSource string

const (
	DocumentHistorySaveSourceAutosave DocumentHistorySaveSource = "autosave"
	DocumentHistorySaveSourceManual   DocumentHistorySaveSource = "manual"
	DocumentHistorySaveSourceRestore  DocumentHistorySaveSource = "restore"
	DocumentHistorySaveSourceSystem   DocumentHistorySaveSource = "system"
	DocumentHistorySaveSourceLLMCall  DocumentHistorySaveSource = "llm_call"
)

// documentHistorySourceLimits mirrors DOCUMENT_HISTORY_SOURCE_LIMITS.
var documentHistorySourceLimits = map[DocumentHistorySaveSource]int{
	DocumentHistorySaveSourceAutosave: 20,
	DocumentHistorySaveSourceManual:   20,
	DocumentHistorySaveSourceRestore:  5,
	DocumentHistorySaveSourceSystem:   5,
	DocumentHistorySaveSourceLLMCall:  5,
}

// DocumentHistorySourceLimit returns the per-source retention limit. ok is
// false for sources outside the baseline saveSource enum.
func DocumentHistorySourceLimit(source DocumentHistorySaveSource) (limit int, ok bool) {
	limit, ok = documentHistorySourceLimits[source]
	return limit, ok
}

var (
	// ErrNotFound is the sentinel for missing or out-of-scope rows in this
	// store. Database failures never wrap it.
	ErrNotFound = errors.New("knowledge/store: not found")
	// ErrDocumentNotFound reports that a document does not exist, is
	// soft-deleted, or is outside the caller's visibility scope.
	ErrDocumentNotFound = fmt.Errorf("%w: document", ErrNotFound)
	// ErrHistoryNotFound reports that a history row does not exist, belongs to
	// another document, is outside the caller's scope, or is older than the
	// caller's historySince window.
	ErrHistoryNotFound = fmt.Errorf("%w: document history", ErrNotFound)
)

// DocumentHistoryStoreOptions configures a per-request DocumentHistoryStore.
type DocumentHistoryStoreOptions struct {
	// UserID is the authenticated caller. The store never accepts a caller
	// identity from operation inputs.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// CallerAgentVisibility optionally tightens the document visibility gate
	// in workspace mode, mirroring buildWorkspaceWhere. "public" excludes
	// creator-private documents; empty/"private" use the standard
	// public-plus-own-private filter. Personal mode ignores it.
	CallerAgentVisibility CallerAgentVisibility
	// Now is an optional clock used only when CreateHistoryInput.SavedAt is
	// the zero time. It defaults to time.Now.
	Now func() time.Time
}

// DocumentHistoryStore reads and writes public.document_histories for one
// caller and scope.
//
// A DocumentHistoryStore is immutable after construction and safe for
// concurrent use. Construct one per request so caller and workspace options
// never leak across requests.
type DocumentHistoryStore struct {
	db    *sql.DB
	scope readScope
	now   func() time.Time
}

// NewDocumentHistoryStore creates a per-request document history store. A nil
// db is accepted so callers can build a store unconditionally; all operations
// then return ErrNilDB.
func NewDocumentHistoryStore(db *sql.DB, opts DocumentHistoryStoreOptions) *DocumentHistoryStore {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &DocumentHistoryStore{
		db:    db,
		scope: makeReadScope(opts.UserID, opts.WorkspaceID, opts.CallerAgentVisibility),
		now:   now,
	}
}

// DocumentHistoryRecord is the full projection of a public.document_histories
// row.
//
// EditorData decodes the stored jsonb value (nil for JSON null or SQL NULL).
// EditorIDs is nil for SQL NULL and a non-nil empty slice for an empty
// PostgreSQL array, preserving the baseline `editorIds ?? [userId]` coalesce
// distinction. WorkspaceID, OperationID and AgentID are nil for SQL NULL.
type DocumentHistoryRecord struct {
	ID          string
	DocumentID  string
	UserID      string
	WorkspaceID *string
	EditorData  any
	SaveSource  DocumentHistorySaveSource
	SavedAt     time.Time
	EditorIDs   []string
	OperationID *string
	AgentID     *string
}

// DocumentHistoryItem is the snapshot returned by GetHistory and
// GetHistoryItems, mirroring DocumentHistoryItemResult in the baseline.
type DocumentHistoryItem struct {
	EditorData any
	ID         string
	IsCurrent  bool
	SaveSource DocumentHistorySaveSource
	SavedAt    time.Time
}

// DocumentHistoryListItem is one entry returned by ListHistory, mirroring
// DocumentHistoryListItem in the baseline. It intentionally omits EditorData;
// the baseline list query does not select the body column.
type DocumentHistoryListItem struct {
	AgentID    *string
	EditorIDs  []string
	ID         string
	IsCurrent  bool
	SaveSource DocumentHistorySaveSource
	SavedAt    time.Time
	UserID     string
}

// CompareDocumentHistoryItemsResult holds the two snapshots read for
// compareDocumentHistoryItems. Computing a diff is the caller's job and reuses
// core.CreateJSONPatch / core.ApplyJSONPatch.
type CompareDocumentHistoryItemsResult struct {
	From DocumentHistoryItem
	To   DocumentHistoryItem
}

// DocumentHistoryAttribution carries attribution for a saved version.
type DocumentHistoryAttribution struct {
	AgentID     *string
	EditorIDs   []string
	OperationID *string
}

// CreateDocumentHistoryInput mirrors the DocumentHistoryService.createHistory
// parameters.
type CreateDocumentHistoryInput struct {
	DocumentHistoryAttribution
	DocumentID          string
	EditorData          any
	SaveSource          DocumentHistorySaveSource
	SavedAt             time.Time
	BreakAutosaveWindow bool
}

// DocumentHistorySaveResult mirrors the { id, savedAt } result of
// createHistory.
type DocumentHistorySaveResult struct {
	ID      string
	SavedAt time.Time
}

// ListDocumentHistoryInput mirrors ListDocumentHistoryParams.
type ListDocumentHistoryInput struct {
	DocumentID     string
	BeforeID       *string
	BeforeSavedAt  *time.Time
	IncludeCurrent *bool
	Limit          *int
}

// ListDocumentHistoryResult mirrors ListDocumentHistoryResult.
type ListDocumentHistoryResult struct {
	Items             []DocumentHistoryListItem
	NextBeforeID      *string
	NextBeforeSavedAt *time.Time
}

// DocumentHistoryAccessOptions mirrors DocumentHistoryAccessOptions.
type DocumentHistoryAccessOptions struct {
	HistorySince *time.Time
}

// documentHistorySelectColumns reads text[] through array_to_json so SQL NULL
// and an empty array remain distinguishable without a custom array codec.
const documentHistorySelectColumns = `id, document_id, user_id, editor_data,
	save_source, saved_at, workspace_id, array_to_json(editor_ids)::text,
	operation_id, agent_id`

// CreateHistory creates or coalesces a history version for a visible document
// and trims the affected save_source bucket.
//
// It mirrors DocumentHistoryService.createHistory
// (apps/server/src/services/document/history.ts:55-148):
//   - the document must exist in the store's document scope and not be
//     soft-deleted, otherwise ErrDocumentNotFound is returned;
//   - llm_call versions with a non-empty operationId coalesce into the first
//     version of that agent run and merge editor ids;
//   - autosave versions coalesce into the latest autosave row only when it is
//     in the same 10-minute grid bucket and breakAutosaveWindow is false;
//   - otherwise a new row is inserted with a generated 18-character id,
//     user_id = first merged editor id (or the caller), workspace_id from the
//     store scope, and then the save_source bucket is trimmed.
//
// Database failures are wrapped with %w and never converted to not-found.
func (s *DocumentHistoryStore) CreateHistory(
	ctx context.Context,
	input CreateDocumentHistoryInput,
) (*DocumentHistorySaveResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if _, ok := DocumentHistorySourceLimit(input.SaveSource); !ok {
		return nil, fmt.Errorf(
			"knowledge/store: create document history: %w: unknown save_source %q",
			ErrInvalidInput, input.SaveSource,
		)
	}

	exists, err := s.documentExists(ctx, input.DocumentID)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: create document history: check document: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("knowledge/store: create document history: %w", ErrDocumentNotFound)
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
		savedAt = s.now()
	}
	editorIDs := mergeDocumentHistoryEditorIDs(input.EditorIDs)

	if input.SaveSource == DocumentHistorySaveSourceLLMCall &&
		input.OperationID != nil && *input.OperationID != "" {
		existing, err := s.findByOperationID(ctx, input.DocumentID, *input.OperationID)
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
				if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
					return nil, fmt.Errorf(
						"knowledge/store: create document history: merge operation editors: %w", err,
					)
				}
			}
			return &DocumentHistorySaveResult{ID: existing.id, SavedAt: existing.savedAt}, nil
		}
	}

	if input.SaveSource == DocumentHistorySaveSourceAutosave && !input.BreakAutosaveWindow {
		latest, err := s.findLatestHistoryRow(ctx, input.DocumentID)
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
			if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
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
	if _, err := s.db.ExecContext(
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

	if _, err := s.trimHistoryBySource(ctx, input.DocumentID, input.SaveSource); err != nil {
		return nil, fmt.Errorf("knowledge/store: create document history: trim: %w", err)
	}

	return &DocumentHistorySaveResult{ID: id, SavedAt: savedAt}, nil
}

// GetHistory returns one history snapshot for a visible document. It mirrors
// DocumentHistoryService.getDocumentHistoryItem
// (apps/server/src/services/document/history.ts:168-209):
//   - a missing/out-of-scope document returns ErrDocumentNotFound;
//   - historyID "head" returns the current document state with saveSource
//     "system" and EditorData only when the document carries valid editor
//     data (core.IsValidEditorData);
//   - a missing, out-of-scope, cross-document, or older-than-historySince row
//     returns ErrHistoryNotFound.
//
// Database failures are wrapped with %w and never converted to not-found.
func (s *DocumentHistoryStore) GetHistory(
	ctx context.Context,
	documentID string,
	historyID string,
	options ...DocumentHistoryAccessOptions,
) (*DocumentHistoryItem, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	head, err := s.findHeadDocument(ctx, documentID)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: get document history: find document: %w", err)
	}
	if head == nil {
		return nil, fmt.Errorf(
			"knowledge/store: get document history %s@%s: %w",
			documentID, historyID, ErrDocumentNotFound,
		)
	}

	if historyID == "head" {
		var editorData any
		if core.IsValidEditorData(head.EditorData) {
			editorData = head.EditorData
		}
		return &DocumentHistoryItem{
			EditorData: editorData,
			ID:         "head",
			IsCurrent:  true,
			SaveSource: DocumentHistorySaveSourceSystem,
			SavedAt:    head.UpdatedAt,
		}, nil
	}

	args := []any{historyID, documentID}
	conditions := []string{"id = $1", "document_id = $2"}
	scopeSQL, scopeArgs := s.historyScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	conditions = append(conditions, fmt.Sprintf("(%s)", scopeSQL))
	if len(options) > 0 && options[0].HistorySince != nil {
		args = append(args, *options[0].HistorySince)
		conditions = append(conditions, fmt.Sprintf("saved_at >= $%d", len(args)))
	}

	query := fmt.Sprintf(
		`SELECT id, editor_data, save_source, saved_at
		 FROM document_histories
		 WHERE %s
		 LIMIT 1`,
		strings.Join(conditions, " AND "),
	)
	var (
		item       DocumentHistoryItem
		editorRaw  []byte
		saveSource string
	)
	err = s.db.QueryRowContext(ctx, query, args...).Scan(
		&item.ID, &editorRaw, &saveSource, &item.SavedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf(
			"knowledge/store: get document history %s@%s: %w",
			documentID, historyID, ErrHistoryNotFound,
		)
	}
	if err != nil {
		return nil, fmt.Errorf(
			"knowledge/store: get document history %s@%s: %w", documentID, historyID, err,
		)
	}
	item.EditorData = decodeJSONValue(editorRaw)
	item.SaveSource = DocumentHistorySaveSource(saveSource)
	item.IsCurrent = false
	return &item, nil
}

// GetHistoryItems performs the two scoped history reads needed by
// compareDocumentHistoryItems (apps/server/src/services/document/history.ts:150-166).
// It does not compute a diff; callers reuse core.CreateJSONPatch.
func (s *DocumentHistoryStore) GetHistoryItems(
	ctx context.Context,
	documentID string,
	fromHistoryID string,
	toHistoryID string,
	options ...DocumentHistoryAccessOptions,
) (CompareDocumentHistoryItemsResult, error) {
	if s == nil || s.db == nil {
		return CompareDocumentHistoryItemsResult{}, ErrNilDB
	}
	from, err := s.GetHistory(ctx, documentID, fromHistoryID, options...)
	if err != nil {
		return CompareDocumentHistoryItemsResult{}, err
	}
	to, err := s.GetHistory(ctx, documentID, toHistoryID, options...)
	if err != nil {
		return CompareDocumentHistoryItemsResult{}, err
	}
	return CompareDocumentHistoryItemsResult{From: *from, To: *to}, nil
}

// ListHistory returns a reverse-chronological page of history for a visible
// document, mirroring DocumentHistoryService.listDocumentHistory
// (apps/server/src/services/document/history.ts:211-299):
//   - a missing/out-of-scope document returns an empty result (no error);
//   - includeCurrent defaults to true and prepends a synthetic "head" item
//     only when beforeSavedAt is nil;
//   - limit defaults to 50, is capped at 100, and is promoted to at least 2
//     when head consumes a slot;
//   - rows order by saved_at DESC, id DESC and use the exclusive cursor
//     (beforeSavedAt, beforeID);
//   - historySince filters history rows but never the synthetic head.
func (s *DocumentHistoryStore) ListHistory(
	ctx context.Context,
	input ListDocumentHistoryInput,
	options ...DocumentHistoryAccessOptions,
) (ListDocumentHistoryResult, error) {
	if s == nil || s.db == nil {
		return ListDocumentHistoryResult{}, ErrNilDB
	}

	limit := DocumentHistoryQueryListLimit
	if input.Limit != nil {
		limit = *input.Limit
	}
	if limit > documentHistoryMaxListLimit {
		limit = documentHistoryMaxListLimit
	}
	if limit < 0 {
		return ListDocumentHistoryResult{}, fmt.Errorf(
			"knowledge/store: list document history: %w: limit must not be negative",
			ErrInvalidInput,
		)
	}

	head, err := s.findHeadDocument(ctx, input.DocumentID)
	if err != nil {
		return ListDocumentHistoryResult{}, fmt.Errorf(
			"knowledge/store: list document history: find document: %w", err,
		)
	}
	if head == nil {
		return ListDocumentHistoryResult{Items: []DocumentHistoryListItem{}}, nil
	}

	includeCurrent := true
	if input.IncludeCurrent != nil {
		includeCurrent = *input.IncludeCurrent
	}
	shouldIncludeHead := includeCurrent && input.BeforeSavedAt == nil
	effectiveLimit := limit
	if shouldIncludeHead && effectiveLimit < 2 {
		effectiveLimit = 2
	}

	args := []any{input.DocumentID}
	conditions := []string{"document_id = $1"}
	scopeSQL, scopeArgs := s.historyScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	conditions = append(conditions, fmt.Sprintf("(%s)", scopeSQL))

	if len(options) > 0 && options[0].HistorySince != nil {
		args = append(args, *options[0].HistorySince)
		conditions = append(conditions, fmt.Sprintf("saved_at >= $%d", len(args)))
	}
	if input.BeforeSavedAt != nil {
		if input.BeforeID != nil {
			args = append(args, *input.BeforeSavedAt, *input.BeforeID)
			conditions = append(conditions, fmt.Sprintf(
				"(saved_at < $%d OR (saved_at = $%d AND id < $%d))",
				len(args)-1, len(args)-1, len(args),
			))
		} else {
			args = append(args, *input.BeforeSavedAt)
			conditions = append(conditions, fmt.Sprintf("saved_at < $%d", len(args)))
		}
	}

	args = append(args, effectiveLimit)
	query := fmt.Sprintf(
		`SELECT id, user_id, array_to_json(editor_ids)::text, save_source, saved_at, agent_id
		 FROM document_histories
		 WHERE %s
		 ORDER BY saved_at DESC, id DESC
		 LIMIT $%d`,
		strings.Join(conditions, " AND "), len(args),
	)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ListDocumentHistoryResult{}, fmt.Errorf(
			"knowledge/store: list document history: query: %w", err,
		)
	}
	defer func() { _ = rows.Close() }()

	historyRows := make([]DocumentHistoryListItem, 0, effectiveLimit)
	for rows.Next() {
		var (
			item         DocumentHistoryListItem
			editorIDsRaw sql.NullString
			saveSource   string
			agentID      sql.NullString
		)
		if scanErr := rows.Scan(
			&item.ID,
			&item.UserID,
			&editorIDsRaw,
			&saveSource,
			&item.SavedAt,
			&agentID,
		); scanErr != nil {
			return ListDocumentHistoryResult{}, fmt.Errorf(
				"knowledge/store: list document history: scan row: %w", scanErr,
			)
		}
		item.EditorIDs = decodeHistoryEditorIDs(editorIDsRaw)
		item.SaveSource = DocumentHistorySaveSource(saveSource)
		item.AgentID = ptrFromNullString(agentID)
		item.IsCurrent = false
		historyRows = append(historyRows, item)
	}
	if err := rows.Err(); err != nil {
		return ListDocumentHistoryResult{}, fmt.Errorf(
			"knowledge/store: list document history: iterate rows: %w", err,
		)
	}

	items := make([]DocumentHistoryListItem, 0, len(historyRows)+1)
	if shouldIncludeHead {
		items = append(items, DocumentHistoryListItem{
			ID:         "head",
			IsCurrent:  true,
			SaveSource: DocumentHistorySaveSourceSystem,
			SavedAt:    head.UpdatedAt,
			UserID:     head.UserID,
		})
	}
	if shouldIncludeHead && len(historyRows) == effectiveLimit {
		items = append(items, historyRows[:len(historyRows)-1]...)
	} else {
		items = append(items, historyRows...)
	}

	result := ListDocumentHistoryResult{Items: items}
	if len(historyRows) == effectiveLimit && len(historyRows) > 0 {
		var lastRow *DocumentHistoryListItem
		if shouldIncludeHead {
			lastRow = &historyRows[len(historyRows)-2]
		} else {
			lastRow = &historyRows[len(historyRows)-1]
		}
		id := lastRow.ID
		savedAt := lastRow.SavedAt
		result.NextBeforeID = &id
		result.NextBeforeSavedAt = &savedAt
	}
	return result, nil
}

// GetLatestHistory returns the most recent history row for a visible document,
// ordered by saved_at DESC, id DESC. It mirrors
// DocumentHistoryModel.findLatestByDocumentId. A missing/out-of-scope document
// or a document with no history returns (nil, nil).
func (s *DocumentHistoryStore) GetLatestHistory(
	ctx context.Context,
	documentID string,
) (*DocumentHistoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	exists, err := s.documentExists(ctx, documentID)
	if err != nil {
		return nil, fmt.Errorf(
			"knowledge/store: get latest document history: check document: %w", err,
		)
	}
	if !exists {
		return nil, nil
	}
	rec, err := s.findLatestHistoryRow(ctx, documentID)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: get latest document history: %w", err)
	}
	return rec, nil
}

// TrimHistoryBySource deletes rows beyond the retention limit for one
// save_source bucket, mirroring
// DocumentHistoryService.trimHistoryBySource
// (apps/server/src/services/document/history.ts:307-341).
//
// Each call removes at most one baseline batch of 100 rows. The document must
// exist in the caller's document scope; otherwise ErrDocumentNotFound is
// returned. It returns the number of deleted rows.
func (s *DocumentHistoryStore) TrimHistoryBySource(
	ctx context.Context,
	documentID string,
	saveSource DocumentHistorySaveSource,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if _, ok := DocumentHistorySourceLimit(saveSource); !ok {
		return 0, fmt.Errorf(
			"knowledge/store: trim document history: %w: unknown save_source %q",
			ErrInvalidInput, saveSource,
		)
	}
	exists, err := s.documentExists(ctx, documentID)
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: trim document history: check document: %w", err)
	}
	if !exists {
		return 0, fmt.Errorf(
			"knowledge/store: trim document history %s: %w", documentID, ErrDocumentNotFound,
		)
	}
	deleted, err := s.trimHistoryBySource(ctx, documentID, saveSource)
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: trim document history: %w", err)
	}
	return deleted, nil
}

func (s *DocumentHistoryStore) trimHistoryBySource(
	ctx context.Context,
	documentID string,
	saveSource DocumentHistorySaveSource,
) (int64, error) {
	limit, ok := DocumentHistorySourceLimit(saveSource)
	if !ok {
		return 0, fmt.Errorf("%w: unknown save_source %q", ErrInvalidInput, saveSource)
	}

	scopeSQL, scopeArgs := s.historyScopePredicate(3)
	offsetPlaceholder := 3 + len(scopeArgs)
	limitPlaceholder := offsetPlaceholder + 1
	selectQuery := fmt.Sprintf(
		`SELECT id FROM document_histories
		 WHERE document_id = $1 AND (%s) AND save_source = $2
		 ORDER BY saved_at DESC, id DESC
		 OFFSET $%d LIMIT $%d`,
		scopeSQL, offsetPlaceholder, limitPlaceholder,
	)
	selectArgs := make([]any, 0, 2+len(scopeArgs)+2)
	selectArgs = append(selectArgs, documentID, string(saveSource))
	selectArgs = append(selectArgs, scopeArgs...)
	selectArgs = append(selectArgs, limit, documentHistoryTrimBatchSize)

	rows, err := s.db.QueryContext(ctx, selectQuery, selectArgs...)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, documentHistoryTrimBatchSize)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return 0, scanErr
		}
		ids = append(ids, id)
	}
	rowsErr := rows.Err()
	closeErr := rows.Close()
	if rowsErr != nil {
		return 0, rowsErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if len(ids) == 0 {
		return 0, nil
	}

	placeholders := make([]string, len(ids))
	deleteArgs := make([]any, 0, 2+len(ids)+len(scopeArgs))
	deleteArgs = append(deleteArgs, documentID, string(saveSource))
	for i, id := range ids {
		deleteArgs = append(deleteArgs, id)
		placeholders[i] = fmt.Sprintf("$%d", len(deleteArgs))
	}
	deleteScopeSQL, deleteScopeArgs := s.historyScopePredicate(len(deleteArgs) + 1)
	deleteArgs = append(deleteArgs, deleteScopeArgs...)
	deleteQuery := fmt.Sprintf(
		`DELETE FROM document_histories
		 WHERE document_id = $1
			AND save_source = $2
			AND id IN (%s)
			AND (%s)`,
		strings.Join(placeholders, ", "), deleteScopeSQL,
	)
	result, err := s.db.ExecContext(ctx, deleteQuery, deleteArgs...)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return affected, nil
}

type historyOperationRow struct {
	id        string
	savedAt   time.Time
	editorIDs []string
}

func (s *DocumentHistoryStore) findByOperationID(
	ctx context.Context,
	documentID string,
	operationID string,
) (*historyOperationRow, error) {
	scopeSQL, scopeArgs := s.historyScopePredicate(3)
	query := fmt.Sprintf(
		`SELECT id, saved_at, array_to_json(editor_ids)::text
		 FROM document_histories
		 WHERE document_id = $1 AND operation_id = $2 AND (%s)
		 ORDER BY saved_at DESC, id DESC
		 LIMIT 1`,
		scopeSQL,
	)
	args := make([]any, 0, 2+len(scopeArgs))
	args = append(args, documentID, operationID)
	args = append(args, scopeArgs...)

	var (
		row          historyOperationRow
		editorIDsRaw sql.NullString
	)
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&row.id, &row.savedAt, &editorIDsRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.editorIDs = decodeHistoryEditorIDs(editorIDsRaw)
	return &row, nil
}

func (s *DocumentHistoryStore) findLatestHistoryRow(
	ctx context.Context,
	documentID string,
) (*DocumentHistoryRecord, error) {
	scopeSQL, scopeArgs := s.historyScopePredicate(2)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM document_histories
		 WHERE document_id = $1 AND (%s)
		 ORDER BY saved_at DESC, id DESC
		 LIMIT 1`,
		documentHistorySelectColumns, scopeSQL,
	)
	args := make([]any, 0, 1+len(scopeArgs))
	args = append(args, documentID)
	args = append(args, scopeArgs...)
	return scanDocumentHistory(s.db.QueryRowContext(ctx, query, args...))
}

func (s *DocumentHistoryStore) documentExists(
	ctx context.Context,
	documentID string,
) (bool, error) {
	scopeSQL, scopeArgs := s.documentScopePredicate(2)
	query := fmt.Sprintf(
		`SELECT 1 FROM documents WHERE id = $1 AND (%s) LIMIT 1`,
		scopeSQL,
	)
	args := make([]any, 0, 1+len(scopeArgs))
	args = append(args, documentID)
	args = append(args, scopeArgs...)
	var one int
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

type historyHeadDocument struct {
	UserID     string
	UpdatedAt  time.Time
	EditorData any
}

func (s *DocumentHistoryStore) findHeadDocument(
	ctx context.Context,
	documentID string,
) (*historyHeadDocument, error) {
	scopeSQL, scopeArgs := s.documentScopePredicate(2)
	query := fmt.Sprintf(
		`SELECT user_id, updated_at, editor_data
		 FROM documents
		 WHERE id = $1 AND (%s)
		 LIMIT 1`,
		scopeSQL,
	)
	args := make([]any, 0, 1+len(scopeArgs))
	args = append(args, documentID)
	args = append(args, scopeArgs...)

	var (
		head      historyHeadDocument
		editorRaw []byte
	)
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&head.UserID, &head.UpdatedAt, &editorRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	head.EditorData = decodeJSONValue(editorRaw)
	return &head, nil
}

func (s *DocumentHistoryStore) documentScopePredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scope.predicate(start)
	return fmt.Sprintf("(%s) AND is_deleted IS NOT TRUE", scopeSQL), scopeArgs
}

func (s *DocumentHistoryStore) historyScopePredicate(start int) (string, []any) {
	return s.scope.buildPredicate(start, "user_id", "workspace_id", "")
}

func scanDocumentHistory(row rowScanner) (*DocumentHistoryRecord, error) {
	var (
		rec          DocumentHistoryRecord
		editorRaw    []byte
		saveSource   string
		workspaceID  sql.NullString
		editorIDsRaw sql.NullString
		operationID  sql.NullString
		agentID      sql.NullString
	)
	err := row.Scan(
		&rec.ID,
		&rec.DocumentID,
		&rec.UserID,
		&editorRaw,
		&saveSource,
		&rec.SavedAt,
		&workspaceID,
		&editorIDsRaw,
		&operationID,
		&agentID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.EditorData = decodeJSONValue(editorRaw)
	rec.SaveSource = DocumentHistorySaveSource(saveSource)
	rec.WorkspaceID = ptrFromNullString(workspaceID)
	rec.EditorIDs = decodeHistoryEditorIDs(editorIDsRaw)
	rec.OperationID = ptrFromNullString(operationID)
	rec.AgentID = ptrFromNullString(agentID)
	return &rec, nil
}

func decodeHistoryEditorIDs(raw sql.NullString) []string {
	if !raw.Valid {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw.String), &values); err != nil {
		return nil
	}
	return values
}

func ptrFromNullString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	result := value.String
	return &result
}

func mergeDocumentHistoryEditorIDs(lists ...[]string) []string {
	var merged []string
	seen := make(map[string]struct{})
	for _, list := range lists {
		for _, id := range list {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			merged = append(merged, id)
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func encodeHistoryJSON(value any) (string, error) {
	value = normalizeJSONValue(value)
	if value == nil {
		return "null", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func floorDiv(value, divisor int64) int64 {
	quotient := value / divisor
	if value%divisor != 0 && (value < 0) != (divisor < 0) {
		quotient--
	}
	return quotient
}
