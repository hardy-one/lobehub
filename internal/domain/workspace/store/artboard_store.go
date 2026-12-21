package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	ArtboardDefaultPageName = "Page 1"
	ArtboardPhaseDiscuss    = "discuss"
)

// Artboard store sentinels.
var (
	ErrArtboardNotFound        = errors.New("workspace/store: artboard not found")
	ErrArtboardConflict        = errors.New("workspace/store: artboard revision conflict")
	ErrArtboardInvalid         = errors.New("workspace/store: invalid artboard input")
	ErrArtboardLocked          = errors.New("workspace/store: artboard is locked")
	ErrArtboardCommentNotFound = errors.New("workspace/store: artboard comment not found")
	ErrArtboardCommentInvalid  = errors.New("workspace/store: invalid artboard comment")
)

// ArtboardRect mirrors an artboard board/page rectangle.
type ArtboardRect struct {
	H float64 `json:"h"`
	W float64 `json:"w"`
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ArtboardRecord mirrors one public.artboards row.
type ArtboardRecord struct {
	ID           string
	UserID       string
	WorkspaceID  *string
	TopicID      *string
	TaskID       *string
	ProjectID    *string
	AcceptanceID *string
	Title        string
	Description  *string
	Phase        string
	Revision     int32
	Metadata     map[string]any
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ArtboardCreateRecord is the store input for creating an artboard.
type ArtboardCreateRecord struct {
	ID          string
	Title       string
	Description *string
	TaskID      *string
	ProjectID   *string
	TopicID     *string
}

// ArtboardPageRecord mirrors one public.artboard_pages row.
type ArtboardPageRecord struct {
	ID         string
	ArtboardID string
	Name       string
	SortOrder  int32
}

// ArtboardRoundRecord mirrors one public.artboard_rounds row.
type ArtboardRoundRecord struct {
	ID                 string
	ArtboardID         string
	PageID             string
	Title              string
	Status             string
	RecommendedBoardID *string
	ChosenBoardID      *string
	Metadata           map[string]any
}

// ArtboardGroupRecord mirrors one public.artboard_groups row.
type ArtboardGroupRecord struct {
	ID          string
	ArtboardID  string
	PageID      string
	Kind        string
	Title       string
	Description *string
	Rect        ArtboardRect
	Metadata    map[string]any
}

// ArtboardBoardRecord mirrors one public.artboard_boards row.
type ArtboardBoardRecord struct {
	ID          string
	ArtboardID  string
	PageID      string
	GroupID     *string
	RoundID     *string
	ProjectID   *string
	Type        string
	Title       string
	Description *string
	Expected    *string
	Rect        ArtboardRect
	SourcePath  *string
	Metadata    map[string]any
}

// ArtboardEdgeRecord mirrors one public.artboard_edges row.
type ArtboardEdgeRecord struct {
	ID            string
	ArtboardID    string
	SourceBoardID string
	TargetBoardID string
	Label         string
	Condition     *string
	IsDefault     bool
	SortOrder     int32
}

// ArtboardStructureRecord is the loaded structure of one artboard.
type ArtboardStructureRecord struct {
	Pages  []ArtboardPageRecord
	Rounds []ArtboardRoundRecord
	Groups []ArtboardGroupRecord
	Boards []ArtboardBoardRecord
	Edges  []ArtboardEdgeRecord
}

type artboardQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ArtboardStore is the PostgreSQL store for public.artboards and its pages,
// rounds, groups, boards, edges, comments and artboard-sourced files.
type ArtboardStore struct {
	db    *sql.DB
	q     artboardQuerier
	scope workScope
	now   func() time.Time
}

// ArtboardStoreOptions configures a per-request ArtboardStore.
type ArtboardStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// NewArtboardStore creates a per-request artboard store.
func NewArtboardStore(db *sql.DB, opts ArtboardStoreOptions) *ArtboardStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ArtboardStore{
		db:    db,
		q:     db,
		scope: newWorkScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ArtboardStore) ready() error {
	if s == nil || s.db == nil || s.q == nil {
		return ErrNilDB
	}
	if s.scope.userID == "" {
		return fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	return nil
}

func (s *ArtboardStore) authorize(ctx context.Context, write bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.scope.authorize(ctx, s.q, write)
}

// InTx runs fn inside one SQL transaction so file/op writes stay atomic.
func (s *ArtboardStore) InTx(
	ctx context.Context,
	fn func(tx *ArtboardStore) error,
) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := contextError("artboard transaction", ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin artboard transaction", ctx, err)
	}
	txStore := *s
	txStore.q = tx
	if err := fn(&txStore); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit artboard transaction", ctx, err)
	}
	return nil
}

func (s *ArtboardStore) artboardAccessSQL(b *workSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	var ownership string
	if s.scope.workspaceID != "" {
		wsArg := b.bind(s.scope.workspaceID)
		userArg := b.bind(s.scope.userID)
		ownership = fmt.Sprintf(
			"%sworkspace_id = %s AND (task_id IS NULL OR EXISTS ("+
				"SELECT 1 FROM tasks t WHERE t.id = %stask_id AND t.workspace_id = %s "+
				"AND (t.visibility IS NULL OR t.visibility = 'public' OR t.created_by_user_id = %s) "+
				"AND t.is_deleted IS NOT TRUE))",
			prefix, wsArg, prefix, wsArg, userArg,
		)
		return ownership
	}
	userArg := b.bind(s.scope.userID)
	return fmt.Sprintf(
		"%sworkspace_id IS NULL AND %suser_id = %s AND (task_id IS NULL OR EXISTS ("+
			"SELECT 1 FROM tasks t WHERE t.id = %stask_id AND t.workspace_id IS NULL "+
			"AND t.created_by_user_id = %s AND t.is_deleted IS NOT TRUE))",
		prefix, prefix, userArg, prefix, userArg,
	)
}

const artboardColumns = `a.id, a.user_id, a.workspace_id, a.topic_id,
	a.task_id, a.project_id, a.acceptance_id::text, a.title, a.description,
	a.phase, a.revision, a.metadata, a.created_at, a.updated_at`

func scanArtboard(row rowScanner) (*ArtboardRecord, error) {
	var (
		rec                       ArtboardRecord
		workspaceID, topicID      sql.NullString
		taskID, projectID         sql.NullString
		acceptanceID, description sql.NullString
		metadata                  []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &topicID, &taskID, &projectID,
		&acceptanceID, &rec.Title, &description, &rec.Phase, &rec.Revision,
		&metadata, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.TopicID = nullableString(topicID)
	rec.TaskID = nullableString(taskID)
	rec.ProjectID = nullableString(projectID)
	rec.AcceptanceID = nullableString(acceptanceID)
	rec.Description = nullableString(description)
	decoded, err := decodeJSONObject(metadata)
	if err != nil {
		return nil, err
	}
	rec.Metadata = decoded
	return &rec, nil
}

// FindByID returns an artboard visible in the caller's scope.
func (s *ArtboardStore) FindByID(
	ctx context.Context,
	id string,
) (*ArtboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	idArg := b.bind(id)
	rec, err := scanArtboard(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM artboards a
		WHERE a.id = %s AND %s
		LIMIT 1`, artboardColumns, idArg, where), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find artboard", ctx, err)
	}
	return rec, nil
}

// Create inserts the artboard and its initial default page.
func (s *ArtboardStore) Create(
	ctx context.Context,
	input ArtboardCreateRecord,
) (*ArtboardRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: artboard title is required", ErrArtboardInvalid)
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceArtboards)
		if err != nil {
			return nil, fmt.Errorf("workspace/store: generate artboard id: %w", err)
		}
		id = generated.String()
	}
	now := s.now()
	_, err := s.q.ExecContext(ctx, `
		INSERT INTO artboards (
			id, user_id, workspace_id, topic_id, task_id, project_id,
			title, description, phase, revision, created_at, updated_at,
			accessed_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, 1, $10, $10, $10
		)`,
		id, s.scope.userID, nullableWorkspaceArg(s.scope.workspaceID),
		nullableStringArg(input.TopicID), nullableStringArg(input.TaskID),
		nullableStringArg(input.ProjectID), title,
		nullableStringArg(input.Description), ArtboardPhaseDiscuss, now,
	)
	if err != nil {
		return nil, mapDBError("create artboard", ctx, err)
	}
	if _, err := s.CreatePageWithID(ctx, id, "", ArtboardDefaultPageName, 0); err != nil {
		return nil, err
	}
	return s.FindByID(ctx, id)
}

// ListByTaskID returns artboards linked to one task in caller scope.
func (s *ArtboardStore) ListByTaskID(
	ctx context.Context,
	taskID string,
) ([]ArtboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	taskArg := b.bind(strings.TrimSpace(taskID))
	return s.queryArtboards(ctx, fmt.Sprintf(`
		SELECT %s FROM artboards a
		WHERE a.task_id = %s AND %s
		ORDER BY a.updated_at DESC, a.id DESC`, artboardColumns, taskArg, where),
		b.args...)
}

// ListByProject returns artboards of one project visible to the caller.
func (s *ArtboardStore) ListByProject(
	ctx context.Context,
	projectID string,
) ([]ArtboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	projectArg := b.bind(strings.TrimSpace(projectID))
	return s.queryArtboards(ctx, fmt.Sprintf(`
		SELECT %s FROM artboards a
		WHERE a.project_id = %s AND %s
		ORDER BY a.updated_at DESC, a.id DESC`, artboardColumns, projectArg, where),
		b.args...)
}

// ListByTopic returns artboards of one conversation visible to the caller.
func (s *ArtboardStore) ListByTopic(
	ctx context.Context,
	topicID string,
) ([]ArtboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	topicArg := b.bind(strings.TrimSpace(topicID))
	return s.queryArtboards(ctx, fmt.Sprintf(`
		SELECT %s FROM artboards a
		WHERE a.topic_id = %s AND %s
		ORDER BY a.updated_at DESC, a.id DESC`, artboardColumns, topicArg, where),
		b.args...)
}

// ListRecent returns the caller's reachable artboards, newest first.
func (s *ArtboardStore) ListRecent(
	ctx context.Context,
	limit int,
) ([]ArtboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	limitArg := b.bind(limit)
	return s.queryArtboards(ctx, fmt.Sprintf(`
		SELECT %s FROM artboards a
		WHERE %s
		ORDER BY a.updated_at DESC, a.id DESC
		LIMIT %s`, artboardColumns, where, limitArg), b.args...)
}

func (s *ArtboardStore) queryArtboards(
	ctx context.Context,
	query string,
	args ...any,
) ([]ArtboardRecord, error) {
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("list artboards", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]ArtboardRecord, 0)
	for rows.Next() {
		rec, scanErr := scanArtboard(rows)
		if scanErr != nil {
			return nil, mapDBError("scan artboard", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate artboards", ctx, err)
	}
	return records, nil
}

// UpdateRevision atomically checks the expected revision and bumps it.
// A stale revision reports ErrArtboardConflict and writes nothing.
func (s *ArtboardStore) UpdateRevision(
	ctx context.Context,
	id string,
	expected int,
) (int32, error) {
	if err := s.authorize(ctx, true); err != nil {
		return 0, err
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	idArg := b.bind(id)
	expectedArg := b.bind(expected)
	nowArg := b.bind(s.now())
	var revision int32
	err := s.q.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE artboards a
		SET revision = a.revision + 1, updated_at = %s, accessed_at = %s
		WHERE a.id = %s AND a.revision = %s AND %s
		RETURNING a.revision`,
		nowArg, nowArg, idArg, expectedArg, where), b.args...,
	).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		existing, findErr := s.FindByID(ctx, id)
		if findErr != nil {
			return 0, findErr
		}
		if existing != nil {
			return 0, ErrArtboardConflict
		}
		return 0, ErrArtboardNotFound
	}
	if err != nil {
		return 0, mapDBError("update artboard revision", ctx, err)
	}
	return revision, nil
}

// Touch records an accessed/updated timestamp without bumping the revision.
func (s *ArtboardStore) Touch(ctx context.Context, id string) error {
	if err := s.authorize(ctx, true); err != nil {
		return err
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	idArg := b.bind(id)
	nowArg := b.bind(s.now())
	if _, err := s.q.ExecContext(ctx, fmt.Sprintf(`
		UPDATE artboards a SET updated_at = %s, accessed_at = %s
		WHERE a.id = %s AND %s`, nowArg, nowArg, idArg, where), b.args...,
	); err != nil {
		return mapDBError("touch artboard", ctx, err)
	}
	return nil
}

// ResolveTopicProjectID returns the project of a visible topic.
func (s *ArtboardStore) ResolveTopicProjectID(
	ctx context.Context,
	topicID string,
) (*string, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return nil, nil
	}
	var visibility sql.NullString
	var workspace sql.NullString
	var projectID sql.NullString
	var err error
	if s.scope.workspaceID != "" {
		err = s.q.QueryRowContext(ctx, `
			SELECT visibility, workspace_id, project_id
			FROM topics
			WHERE id = $1 AND workspace_id = $2
				AND (visibility IS NULL OR visibility = 'public' OR user_id = $3)
				AND is_deleted IS NOT TRUE
			LIMIT 1`, topicID, s.scope.workspaceID, s.scope.userID,
		).Scan(&visibility, &workspace, &projectID)
	} else {
		err = s.q.QueryRowContext(ctx, `
			SELECT visibility, workspace_id, project_id
			FROM topics
			WHERE id = $1 AND workspace_id IS NULL AND user_id = $2
				AND is_deleted IS NOT TRUE
			LIMIT 1`, topicID, s.scope.userID,
		).Scan(&visibility, &workspace, &projectID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("resolve topic project", ctx, err)
	}
	return nullableString(projectID), nil
}

// CreatePageWithID inserts one page. When id is empty an id is generated.
func (s *ArtboardStore) CreatePageWithID(
	ctx context.Context,
	artboardID string,
	id string,
	name string,
	sortOrder int,
) (*ArtboardPageRecord, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: page name is required", ErrArtboardInvalid)
	}
	if strings.TrimSpace(id) == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceArtboardPages)
		if err != nil {
			return nil, err
		}
		id = generated.String()
	}
	now := s.now()
	_, err := s.q.ExecContext(ctx, `
		INSERT INTO artboard_pages (
			id, artboard_id, user_id, workspace_id, name, sort_order,
			created_at, updated_at, accessed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7)`,
		id, artboardID, s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID), name, sortOrder, now,
	)
	if err != nil {
		return nil, mapDBError("create artboard page", ctx, err)
	}
	return &ArtboardPageRecord{
		ID: id, ArtboardID: artboardID, Name: name, SortOrder: int32(sortOrder),
	}, nil
}

// CreatePage appends a page with the next sort order.
func (s *ArtboardStore) CreatePage(
	ctx context.Context,
	artboardID, name string,
) (*ArtboardPageRecord, error) {
	var maxOrder sql.NullInt64
	if err := s.q.QueryRowContext(ctx, `
		SELECT MAX(sort_order) FROM artboard_pages WHERE artboard_id = $1`,
		artboardID,
	).Scan(&maxOrder); err != nil {
		return nil, mapDBError("read artboard page sort", ctx, err)
	}
	next := 0
	if maxOrder.Valid {
		next = int(maxOrder.Int64) + 1
	}
	return s.CreatePageWithID(ctx, artboardID, "", name, next)
}

// UpdatePage patches one page name.
func (s *ArtboardStore) UpdatePage(
	ctx context.Context,
	artboardID, id, name string,
) (*ArtboardPageRecord, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("%w: page name is required", ErrArtboardInvalid)
	}
	now := s.now()
	var rec ArtboardPageRecord
	err := s.q.QueryRowContext(ctx, `
		UPDATE artboard_pages
		SET name = $1, updated_at = $2, accessed_at = $2
		WHERE id = $3 AND artboard_id = $4
		RETURNING id, artboard_id, name, sort_order`,
		strings.TrimSpace(name), now, id, artboardID,
	).Scan(&rec.ID, &rec.ArtboardID, &rec.Name, &rec.SortOrder)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArtboardNotFound
	}
	if err != nil {
		return nil, mapDBError("update artboard page", ctx, err)
	}
	return &rec, nil
}

// DeletePage removes an empty page; the last page cannot be removed.
func (s *ArtboardStore) DeletePage(
	ctx context.Context,
	artboardID, id string,
) error {
	var total int
	if err := s.q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM artboard_pages WHERE artboard_id = $1`, artboardID,
	).Scan(&total); err != nil {
		return mapDBError("count artboard pages", ctx, err)
	}
	if total <= 1 {
		return fmt.Errorf("%w: an artboard keeps at least one page", ErrArtboardInvalid)
	}
	var references int
	if err := s.q.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM artboard_groups WHERE artboard_id = $1 AND page_id = $2) +
			(SELECT COUNT(*) FROM artboard_rounds WHERE artboard_id = $1 AND page_id = $2) +
			(SELECT COUNT(*) FROM artboard_boards WHERE artboard_id = $1 AND page_id = $2)`,
		artboardID, id,
	).Scan(&references); err != nil {
		return mapDBError("check artboard page references", ctx, err)
	}
	if references > 0 {
		return fmt.Errorf("%w: page still has boards, groups or rounds", ErrArtboardInvalid)
	}
	if _, err := s.q.ExecContext(ctx, `
		DELETE FROM artboard_pages WHERE id = $1 AND artboard_id = $2`,
		id, artboardID,
	); err != nil {
		return mapDBError("delete artboard page", ctx, err)
	}
	return nil
}

// CreateRound inserts a choice round.
func (s *ArtboardStore) CreateRound(
	ctx context.Context,
	artboardID, pageID, title string,
	metadata map[string]any,
) (*ArtboardRoundRecord, error) {
	id := uuid.NewString()
	now := s.now()
	var encoded any
	if len(metadata) > 0 {
		raw, err := encodeJSONObject(metadata)
		if err != nil {
			return nil, err
		}
		encoded = raw
	}
	if _, err := s.q.ExecContext(ctx, `
		INSERT INTO artboard_rounds (
			id, artboard_id, page_id, user_id, workspace_id, title, status,
			metadata, created_at, updated_at, accessed_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, 'open', $7::jsonb, $8, $8, $8)`,
		id, artboardID, pageID, s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID), title, encoded, now,
	); err != nil {
		return nil, mapDBError("create artboard round", ctx, err)
	}
	return &ArtboardRoundRecord{
		ID: id, ArtboardID: artboardID, PageID: pageID, Title: title,
		Status: "open", Metadata: metadata,
	}, nil
}

// UpdateRound patches the title, batch metadata or recommended board.
type ArtboardRoundPatch struct {
	Title              *string
	Metadata           map[string]any
	RecommendedBoardID *string
	ClearRecommended   bool
}

func (s *ArtboardStore) UpdateRound(
	ctx context.Context,
	id string,
	patch ArtboardRoundPatch,
) (*ArtboardRoundRecord, error) {
	now := s.now()
	var (
		title       *string
		metadata    any
		recommended *string
	)
	if patch.Title != nil {
		title = patch.Title
	}
	if patch.Metadata != nil {
		raw, err := encodeJSONObject(patch.Metadata)
		if err != nil {
			return nil, err
		}
		metadata = raw
	}
	if patch.RecommendedBoardID != nil {
		recommended = patch.RecommendedBoardID
	}
	var rec ArtboardRoundRecord
	var encoded []byte
	var recommendedRaw, chosenRaw sql.NullString
	err := s.q.QueryRowContext(ctx, `
		UPDATE artboard_rounds
		SET title = COALESCE($1, title),
			metadata = COALESCE($2::jsonb, metadata),
			recommended_board_id = CASE
				WHEN $3::boolean THEN NULL
				WHEN $4::boolean THEN $5::uuid
				ELSE recommended_board_id END,
			updated_at = $6, accessed_at = $6
		WHERE id = $7::uuid
		RETURNING id::text, artboard_id, page_id, title, status,
			recommended_board_id::text, chosen_board_id::text, metadata`,
		title, metadata, patch.ClearRecommended, patch.RecommendedBoardID != nil,
		recommended, now, id,
	).Scan(
		&rec.ID, &rec.ArtboardID, &rec.PageID, &rec.Title, &rec.Status,
		&recommendedRaw, &chosenRaw, &encoded,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArtboardNotFound
	}
	if err != nil {
		return nil, mapDBError("update artboard round", ctx, err)
	}
	rec.RecommendedBoardID = nullableString(recommendedRaw)
	rec.ChosenBoardID = nullableString(chosenRaw)
	decoded, err := decodeJSONObject(encoded)
	if err != nil {
		return nil, err
	}
	rec.Metadata = decoded
	return &rec, nil
}

// CreateGroup inserts one board group with its page-relative rect.
func (s *ArtboardStore) CreateGroup(
	ctx context.Context,
	artboardID, pageID, kind, title string,
	description *string,
	rect ArtboardRect,
) (*ArtboardGroupRecord, error) {
	generated, err := kernel.NewPrefixedID(kernel.NamespaceArtboardGroups)
	if err != nil {
		return nil, err
	}
	id := generated.String()
	rectJSON, err := json.Marshal(rect)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if _, err := s.q.ExecContext(ctx, `
		INSERT INTO artboard_groups (
			id, artboard_id, page_id, user_id, workspace_id, kind, title,
			description, rect, created_at, updated_at, accessed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $10, $10)`,
		id, artboardID, pageID, s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID), kind, title,
		nullableStringArg(description), string(rectJSON), now,
	); err != nil {
		return nil, mapDBError("create artboard group", ctx, err)
	}
	return &ArtboardGroupRecord{
		ID: id, ArtboardID: artboardID, PageID: pageID, Kind: kind,
		Title: title, Description: description, Rect: rect,
	}, nil
}

// ArtboardGroupPatch patches group fields. Rect nil keeps the stored rect.
type ArtboardGroupPatch struct {
	Title       *string
	Kind        *string
	Description *string
	ClearDesc   bool
	Rect        *ArtboardRect
}

func (s *ArtboardStore) UpdateGroup(
	ctx context.Context,
	id string,
	patch ArtboardGroupPatch,
) (*ArtboardGroupRecord, error) {
	now := s.now()
	var rectJSON any
	if patch.Rect != nil {
		raw, err := json.Marshal(*patch.Rect)
		if err != nil {
			return nil, err
		}
		rectJSON = string(raw)
	}
	var rec ArtboardGroupRecord
	var rectRaw []byte
	var descriptionRaw sql.NullString
	err := s.q.QueryRowContext(ctx, `
		UPDATE artboard_groups
		SET title = COALESCE($1, title),
			kind = COALESCE($2, kind),
			description = CASE WHEN $3::boolean THEN $4 ELSE COALESCE($5, description) END,
			rect = COALESCE($6::jsonb, rect),
			updated_at = $7, accessed_at = $7
		WHERE id = $8
		RETURNING id, artboard_id, page_id, kind, title, description, rect`,
		patch.Title, patch.Kind, patch.ClearDesc, patch.Description,
		patch.Description, rectJSON, now, id,
	).Scan(
		&rec.ID, &rec.ArtboardID, &rec.PageID, &rec.Kind, &rec.Title,
		&descriptionRaw, &rectRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArtboardNotFound
	}
	if err != nil {
		return nil, mapDBError("update artboard group", ctx, err)
	}
	rec.Description = nullableString(descriptionRaw)
	if err := json.Unmarshal(rectRaw, &rec.Rect); err != nil {
		return nil, err
	}
	return &rec, nil
}

// DeleteGroup removes one empty group.
func (s *ArtboardStore) DeleteGroup(ctx context.Context, id string) error {
	var boards int
	if err := s.q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM artboard_boards WHERE group_id = $1`, id,
	).Scan(&boards); err != nil {
		return mapDBError("count group boards", ctx, err)
	}
	if boards > 0 {
		return fmt.Errorf("%w: group still has boards", ErrArtboardInvalid)
	}
	if _, err := s.q.ExecContext(ctx, `
		DELETE FROM artboard_groups WHERE id = $1`, id); err != nil {
		return mapDBError("delete artboard group", ctx, err)
	}
	return nil
}

// ArtboardBoardInput is the store payload for creating one board.
type ArtboardBoardInput struct {
	ArtboardID  string
	PageID      string
	GroupID     *string
	RoundID     *string
	ProjectID   *string
	Type        string
	Title       string
	Description *string
	Expected    *string
	Rect        ArtboardRect
	SourcePath  *string
	Metadata    map[string]any
}

// CreateBoard inserts one board.
func (s *ArtboardStore) CreateBoard(
	ctx context.Context,
	input ArtboardBoardInput,
) (*ArtboardBoardRecord, error) {
	id := uuid.NewString()
	rectJSON, err := json.Marshal(input.Rect)
	if err != nil {
		return nil, err
	}
	var metadata any
	if len(input.Metadata) > 0 {
		raw, err := encodeJSONObject(input.Metadata)
		if err != nil {
			return nil, err
		}
		metadata = raw
	}
	now := s.now()
	if _, err := s.q.ExecContext(ctx, `
		INSERT INTO artboard_boards (
			id, artboard_id, page_id, group_id, round_id, user_id, workspace_id,
			project_id, type, title, description, expected, rect, source_path,
			metadata, created_at, updated_at, accessed_at
		) VALUES (
			$1::uuid, $2, $3, $4, $5::uuid, $6, $7, $8, $9, $10, $11, $12,
			$13::jsonb, $14, $15::jsonb, $16, $16, $16
		)`,
		id, input.ArtboardID, input.PageID, nullableStringArg(input.GroupID),
		nullableStringArg(input.RoundID), s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID),
		nullableStringArg(input.ProjectID), input.Type, input.Title,
		nullableStringArg(input.Description), nullableStringArg(input.Expected),
		string(rectJSON), nullableStringArg(input.SourcePath), metadata, now,
	); err != nil {
		return nil, mapDBError("create artboard board", ctx, err)
	}
	return &ArtboardBoardRecord{
		ID: id, ArtboardID: input.ArtboardID, PageID: input.PageID,
		GroupID: input.GroupID, RoundID: input.RoundID,
		ProjectID: input.ProjectID, Type: input.Type, Title: input.Title,
		Description: input.Description, Expected: input.Expected,
		Rect: input.Rect, SourcePath: input.SourcePath, Metadata: input.Metadata,
	}, nil
}

// ArtboardBoardPatch patches one board. Nil fields keep the stored value.
type ArtboardBoardPatch struct {
	PageID        *string
	GroupID       *string
	ClearGroup    bool
	RoundID       *string
	ClearRound    bool
	Type          *string
	Title         *string
	Description   *string
	Expected      *string
	ClearExpected bool
	Rect          *ArtboardRect
	SourcePath    *string
	ClearSource   bool
}

func (s *ArtboardStore) UpdateBoard(
	ctx context.Context,
	id string,
	patch ArtboardBoardPatch,
) (*ArtboardBoardRecord, error) {
	var rectJSON any
	if patch.Rect != nil {
		raw, err := json.Marshal(*patch.Rect)
		if err != nil {
			return nil, err
		}
		rectJSON = string(raw)
	}
	now := s.now()
	var rec ArtboardBoardRecord
	var (
		groupRaw, roundRaw          sql.NullString
		descriptionRaw, expectedRaw sql.NullString
		sourceRaw                   sql.NullString
		rectRaw                     []byte
		projectRaw                  sql.NullString
	)
	err := s.q.QueryRowContext(ctx, `
		UPDATE artboard_boards
		SET page_id = COALESCE($1, page_id),
			group_id = CASE WHEN $2::boolean THEN NULL
				ELSE COALESCE($3, group_id) END,
			round_id = CASE WHEN $4::boolean THEN NULL
				ELSE COALESCE($5::uuid, round_id) END,
			type = COALESCE($6, type),
			title = COALESCE($7, title),
			description = COALESCE($8, description),
			expected = CASE WHEN $9::boolean THEN NULL
				ELSE COALESCE($10, expected) END,
			rect = COALESCE($11::jsonb, rect),
			source_path = CASE WHEN $12::boolean THEN NULL
				ELSE COALESCE($13, source_path) END,
			updated_at = $14, accessed_at = $14
		WHERE id = $15::uuid
		RETURNING id::text, artboard_id, page_id, group_id, round_id::text,
			project_id, type, title, description, expected, rect, source_path`,
		patch.PageID, patch.ClearGroup, patch.GroupID, patch.ClearRound,
		patch.RoundID, patch.Type, patch.Title, patch.Description,
		patch.ClearExpected, patch.Expected, rectJSON, patch.ClearSource,
		patch.SourcePath, now, id,
	).Scan(
		&rec.ID, &rec.ArtboardID, &rec.PageID, &groupRaw, &roundRaw,
		&projectRaw, &rec.Type, &rec.Title, &descriptionRaw, &expectedRaw,
		&rectRaw, &sourceRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArtboardNotFound
	}
	if err != nil {
		return nil, mapDBError("update artboard board", ctx, err)
	}
	rec.GroupID = nullableString(groupRaw)
	rec.RoundID = nullableString(roundRaw)
	rec.ProjectID = nullableString(projectRaw)
	rec.Description = nullableString(descriptionRaw)
	rec.Expected = nullableString(expectedRaw)
	rec.SourcePath = nullableString(sourceRaw)
	if err := json.Unmarshal(rectRaw, &rec.Rect); err != nil {
		return nil, err
	}
	return &rec, nil
}

// DeleteBoard removes one board and its edges.
func (s *ArtboardStore) DeleteBoard(ctx context.Context, id string) error {
	if _, err := s.q.ExecContext(ctx, `
		DELETE FROM artboard_boards WHERE id = $1::uuid`, id); err != nil {
		return mapDBError("delete artboard board", ctx, err)
	}
	if _, err := s.q.ExecContext(ctx, `
		DELETE FROM artboard_edges
		WHERE source_board_id = $1::uuid OR target_board_id = $1::uuid`, id,
	); err != nil {
		return mapDBError("delete artboard board edges", ctx, err)
	}
	return nil
}

// CreateEdge inserts one directed board edge.
func (s *ArtboardStore) CreateEdge(
	ctx context.Context,
	artboardID, sourceBoardID, targetBoardID, label string,
	condition *string,
	isDefault bool,
	sortOrder int,
) (*ArtboardEdgeRecord, error) {
	id := uuid.NewString()
	now := s.now()
	if _, err := s.q.ExecContext(ctx, `
		INSERT INTO artboard_edges (
			id, artboard_id, source_board_id, target_board_id, user_id,
			workspace_id, label, condition, is_default, sort_order,
			created_at, updated_at, accessed_at
		) VALUES (
			$1::uuid, $2, $3::uuid, $4::uuid, $5, $6, $7, $8, $9, $10,
			$11, $11, $11
		)`,
		id, artboardID, sourceBoardID, targetBoardID, s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID), label,
		nullableStringArg(condition), isDefault, sortOrder, now,
	); err != nil {
		return nil, mapDBError("create artboard edge", ctx, err)
	}
	return &ArtboardEdgeRecord{
		ID: id, ArtboardID: artboardID, SourceBoardID: sourceBoardID,
		TargetBoardID: targetBoardID, Label: label, Condition: condition,
		IsDefault: isDefault, SortOrder: int32(sortOrder),
	}, nil
}

// DeleteEdge removes one edge.
func (s *ArtboardStore) DeleteEdge(ctx context.Context, id string) error {
	if _, err := s.q.ExecContext(ctx, `
		DELETE FROM artboard_edges WHERE id = $1::uuid`, id); err != nil {
		return mapDBError("delete artboard edge", ctx, err)
	}
	return nil
}
