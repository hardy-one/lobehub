package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ErrCanvasVersionConflict reports a stale expectedVersion on canvas update.
var ErrCanvasVersionConflict = errors.New("workspace/store: canvas version conflict")

// CanvasWorkRecord is a canvas Work with its current version metadata.
type CanvasWorkRecord struct {
	CanvasID    string
	WorkID      string
	OwnerUserID string
	Visibility  string
	Title       *string
	Description *string
	VersionID   string
	Version     int32
	Metadata    map[string]any
	UpdatedAt   time.Time
}

// CanvasWorkCreate creates a canvas Work and its first version.
type CanvasWorkCreate struct {
	CanvasID    string
	Title       string
	Description *string
	Visibility  string
	Metadata    map[string]any
	ToolName    string
	AgentID     *string
	TopicID     *string
	ThreadID    *string
	MessageID   *string
	OperationID *string
	ToolCallID  *string
}

// CanvasWorkUpdate appends a new canvas version.
type CanvasWorkUpdate struct {
	CanvasID        string
	ExpectedVersion int32
	Title           string
	Description     *string
	Metadata        map[string]any
	ToolName        string
	AgentID         *string
	TopicID         *string
	ThreadID        *string
	MessageID       *string
	OperationID     *string
	ToolCallID      *string
}

// CanvasFileRecord is one canvas file metadata row.
type CanvasFileRecord struct {
	Path        string
	Hash        string
	Size        int64
	ContentType string
	Key         string
}

// CanvasStore owns canvas work/version persistence and the canvas rows of
// public.files. Blob bytes live behind the injected object store port.
type CanvasStore struct {
	db    *sql.DB
	scope workScope
	now   func() time.Time
	work  *WorkStore
}

// CanvasStoreOptions configures a per-request CanvasStore.
type CanvasStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// NewCanvasStore creates a per-request canvas store.
func NewCanvasStore(db *sql.DB, opts CanvasStoreOptions) *CanvasStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &CanvasStore{
		db:    db,
		scope: newWorkScope(opts.UserID, opts.WorkspaceID),
		now:   now,
		work: NewWorkStore(db, WorkStoreOptions{
			UserID: opts.UserID, WorkspaceID: opts.WorkspaceID, Clock: now,
		}),
	}
}

func (s *CanvasStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if s.scope.userID == "" {
		return fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	return nil
}

const canvasWorkSelect = `
	SELECT w.id, COALESCE(w.resource_id, ''), w.user_id, w.visibility,
		w.title, w.description, v.id::text, v.version, v.metadata, w.updated_at
	FROM works w
	INNER JOIN work_versions v ON v.id = w.current_version_id`

func scanCanvasWork(row rowScanner) (*CanvasWorkRecord, error) {
	var (
		rec                CanvasWorkRecord
		title, description sql.NullString
		metadataRaw        []byte
	)
	if err := row.Scan(
		&rec.WorkID, &rec.CanvasID, &rec.OwnerUserID, &rec.Visibility,
		&title, &description, &rec.VersionID, &rec.Version, &metadataRaw,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Title = nullableString(title)
	rec.Description = nullableString(description)
	rec.Metadata, _ = decodeJSONObject(metadataRaw)
	return &rec, nil
}

// FindCanvas returns one visible canvas by its resource id.
func (s *CanvasStore) FindCanvas(
	ctx context.Context,
	canvasID string,
) (*CanvasWorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find canvas", ctx); err != nil {
		return nil, err
	}
	if err := mapWorkError("authorize find canvas", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return nil, nil
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "w", true)
	canvasArg := b.bind(canvasID)
	rec, err := scanCanvasWork(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		%s
		WHERE w.type = 'canvas' AND w.resource_type = 'canvas'
			AND w.resource_id = %s AND %s
		LIMIT 1`, canvasWorkSelect, canvasArg, where), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWorkError("find canvas", ctx, err)
	}
	return rec, nil
}

// ListCanvases returns visible canvases, optionally filtered by origin agent.
func (s *CanvasStore) ListCanvases(
	ctx context.Context,
	agentID string,
	limit int,
) ([]CanvasWorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("list canvases", ctx); err != nil {
		return nil, err
	}
	if err := mapWorkError("authorize list canvases", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "w", true)
	clauses := []string{
		where,
		"w.type = 'canvas'",
		"w.resource_type = 'canvas'",
	}
	if strings.TrimSpace(agentID) != "" {
		agentArg := b.bind(strings.TrimSpace(agentID))
		clauses = append(clauses, "w.origin_agent_id = "+agentArg)
	}
	limitArg := b.bind(limit)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		%s
		WHERE %s
		ORDER BY w.updated_at DESC, w.id DESC
		LIMIT %s`, canvasWorkSelect, strings.Join(clauses, " AND "), limitArg),
		b.args...)
	if err != nil {
		return nil, mapWorkError("list canvases", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]CanvasWorkRecord, 0)
	for rows.Next() {
		rec, scanErr := scanCanvasWork(rows)
		if scanErr != nil {
			return nil, mapWorkError("scan canvas", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWorkError("iterate canvases", ctx, err)
	}
	return records, nil
}

func (s *CanvasStore) canvasVisibility(ctx context.Context, agentID *string) (string, error) {
	if s.scope.workspaceID != "" && agentID != nil && strings.TrimSpace(*agentID) != "" {
		var visibility sql.NullString
		err := s.db.QueryRowContext(ctx, `
			SELECT visibility FROM agents
			WHERE id = $1 AND workspace_id = $2
				AND is_deleted IS NOT TRUE AND deleted_at IS NULL
			LIMIT 1`, strings.TrimSpace(*agentID), s.scope.workspaceID).Scan(&visibility)
		if err == nil && visibility.Valid && strings.TrimSpace(visibility.String) != "" {
			return visibility.String, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", mapDBError("resolve canvas agent", ctx, err)
		}
	}
	return "private", nil
}

// CreateCanvasWork creates the canvas Work and first version.
func (s *CanvasStore) CreateCanvasWork(
	ctx context.Context,
	input CanvasWorkCreate,
) (*CanvasWorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: canvas title is required", ErrInvalidInput)
	}
	visibility := strings.TrimSpace(input.Visibility)
	if visibility == "" {
		resolved, err := s.canvasVisibility(ctx, input.AgentID)
		if err != nil {
			return nil, err
		}
		visibility = resolved
	}
	toolName := strings.TrimSpace(input.ToolName)
	if toolName == "" {
		toolName = "createCanvas"
	}
	canvasID := strings.TrimSpace(input.CanvasID)
	work, err := s.work.Create(ctx, CreateWorkInput{
		Type: "canvas", ResourceType: "canvas", ResourceID: &canvasID,
		Title: &title, Description: input.Description, ToolName: toolName,
		ToolIdentifier: "lobe-canvas", OriginTopicID: input.TopicID,
		OriginAgentID: input.AgentID, Visibility: visibility,
	})
	if err != nil {
		return nil, err
	}
	metadata := map[string]any{}
	if input.Metadata != nil {
		metadata["canvas"] = input.Metadata
	}
	_, err = s.work.CreateVersion(ctx, CreateWorkVersionInput{
		WorkID: work.ID, Title: &title, Description: input.Description,
		ChangeType: "created", ToolName: toolName, ToolIdentifier: "lobe-canvas",
		TopicID: input.TopicID, ThreadID: input.ThreadID, MessageID: input.MessageID,
		RootOperationID: input.OperationID, ToolCallID: input.ToolCallID,
		AgentID: input.AgentID, Metadata: metadata,
	})
	if err != nil {
		return nil, err
	}
	return s.FindCanvas(ctx, canvasID)
}

// UpdateCanvasWork appends a version to an existing canvas the caller owns.
func (s *CanvasStore) UpdateCanvasWork(
	ctx context.Context,
	input CanvasWorkUpdate,
) (*CanvasWorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	current, err := s.FindCanvas(ctx, input.CanvasID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, ErrWorkNotFound
	}
	if current.OwnerUserID != s.scope.userID {
		return nil, fmt.Errorf("%w: only the canvas owner can update it", ErrPermissionDenied)
	}
	if input.ExpectedVersion > 0 && current.Version != input.ExpectedVersion {
		return nil, ErrCanvasVersionConflict
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		if current.Title != nil {
			title = *current.Title
		} else {
			title = "Untitled"
		}
	}
	description := input.Description
	if description == nil {
		description = current.Description
	}
	toolName := strings.TrimSpace(input.ToolName)
	if toolName == "" {
		toolName = "updateCanvas"
	}
	metadata := map[string]any{}
	if input.Metadata != nil {
		metadata["canvas"] = input.Metadata
	}
	_, err = s.work.CreateVersion(ctx, CreateWorkVersionInput{
		WorkID: current.WorkID, Title: &title, Description: description,
		ChangeType: "updated", ToolName: toolName, ToolIdentifier: "lobe-canvas",
		TopicID: input.TopicID, ThreadID: input.ThreadID, MessageID: input.MessageID,
		RootOperationID: input.OperationID, ToolCallID: input.ToolCallID,
		AgentID: input.AgentID, Metadata: metadata,
	})
	if err != nil {
		return nil, err
	}
	return s.FindCanvas(ctx, input.CanvasID)
}

// ReplaceCanvasFiles rewrites the canvas rows of public.files.
func (s *CanvasStore) ReplaceCanvasFiles(
	ctx context.Context,
	canvasID string,
	ownerUserID string,
	files []CanvasFileRecord,
) error {
	if err := s.ready(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin replace canvas files", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var deleteQuery string
	var deleteArgs []any
	if s.scope.workspaceID != "" {
		deleteQuery = `
			DELETE FROM files
			WHERE source = 'canvas' AND workspace_id = $1
				AND metadata ->> 'canvasId' = $2 AND user_id = $3`
		deleteArgs = []any{s.scope.workspaceID, canvasID, ownerUserID}
	} else {
		deleteQuery = `
			DELETE FROM files
			WHERE source = 'canvas' AND workspace_id IS NULL
				AND metadata ->> 'canvasId' = $1 AND user_id = $2`
		deleteArgs = []any{canvasID, ownerUserID}
	}
	if _, err := tx.ExecContext(ctx, deleteQuery, deleteArgs...); err != nil {
		return mapDBError("delete canvas files", ctx, err)
	}
	now := s.now()
	for _, file := range files {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceFiles)
		if err != nil {
			return err
		}
		name := file.Path
		if index := strings.LastIndex(name, "/"); index >= 0 {
			name = name[index+1:]
		}
		metadata, err := encodeJSONObject(map[string]any{
			"canvasId": canvasID,
			"path":     file.Path,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO global_files (
				hash_id, file_type, size, url, created_at, accessed_at, creator
			) VALUES ($1, $2, $3, $4, $5, $5, $6)
			ON CONFLICT (hash_id) DO NOTHING`,
			file.Hash, file.ContentType, file.Size, file.Key, now, ownerUserID,
		); err != nil {
			return mapDBError("register canvas global file", ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO files (
				id, user_id, file_type, name, size, url, metadata, file_hash,
				source, workspace_id, visibility, created_at, updated_at, accessed_at
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7::jsonb, $8, 'canvas', $9, 'public',
				$10, $10, $10
			)`,
			generated.String(), ownerUserID, file.ContentType, name, file.Size,
			file.Key, metadata, file.Hash,
			nullableWorkspaceArg(s.scope.workspaceID), now,
		); err != nil {
			return mapDBError("insert canvas file", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit canvas files", ctx, err)
	}
	return nil
}

// ListCanvasFiles returns the canvas metadata rows persisted in public.files.
func (s *CanvasStore) ListCanvasFiles(
	ctx context.Context,
	canvasID string,
	ownerUserID string,
) ([]CanvasFileRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	var query string
	var args []any
	if s.scope.workspaceID != "" {
		query = `
			SELECT COALESCE(metadata ->> 'path', ''), COALESCE(file_hash, ''),
				size, file_type, url
			FROM files
			WHERE source = 'canvas' AND workspace_id = $1 AND user_id = $2
				AND metadata ->> 'canvasId' = $3 AND is_deleted IS NOT TRUE
			ORDER BY COALESCE(metadata ->> 'path', '') ASC`
		args = []any{s.scope.workspaceID, ownerUserID, canvasID}
	} else {
		query = `
			SELECT COALESCE(metadata ->> 'path', ''), COALESCE(file_hash, ''),
				size, file_type, url
			FROM files
			WHERE source = 'canvas' AND workspace_id IS NULL AND user_id = $1
				AND metadata ->> 'canvasId' = $2 AND is_deleted IS NOT TRUE
			ORDER BY COALESCE(metadata ->> 'path', '') ASC`
		args = []any{ownerUserID, canvasID}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("list canvas files", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	files := make([]CanvasFileRecord, 0)
	for rows.Next() {
		var rec CanvasFileRecord
		var size int64
		if scanErr := rows.Scan(&rec.Path, &rec.Hash, &size, &rec.ContentType, &rec.Key); scanErr != nil {
			return nil, mapDBError("scan canvas file", ctx, scanErr)
		}
		rec.Size = size
		files = append(files, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate canvas files", ctx, err)
	}
	return files, nil
}
