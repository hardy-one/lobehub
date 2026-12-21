package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ArtboardAdapterOption customizes an ArtboardAdapter.
type ArtboardAdapterOption func(*ArtboardAdapter)

// WithArtboardClock overrides the store clock.
func WithArtboardClock(now func() time.Time) ArtboardAdapterOption {
	return func(a *ArtboardAdapter) {
		if a != nil && now != nil {
			a.now = now
		}
	}
}

// WithArtboardBlobStore injects the object store for artboard file bytes.
func WithArtboardBlobStore(blobs ArtboardBlobStore) ArtboardAdapterOption {
	return func(a *ArtboardAdapter) {
		if a != nil {
			a.blobs = blobs
		}
	}
}

// WithArtboardFileRefResolver injects image reference resolution.
func WithArtboardFileRefResolver(resolver ArtboardFileRefResolver) ArtboardAdapterOption {
	return func(a *ArtboardAdapter) {
		if a != nil {
			a.images = resolver
		}
	}
}

// WithArtboardCanvasImporter injects Canvas page import support.
func WithArtboardCanvasImporter(importer ArtboardCanvasImporter) ArtboardAdapterOption {
	return func(a *ArtboardAdapter) {
		if a != nil {
			a.canvasImporter = importer
		}
	}
}

// ArtboardAdapter implements tools.ArtboardPort over the workspace domain's
// PostgreSQL store. Structure, revisions, comments and metadata are real PG.
// File bytes and Canvas/image imports depend on explicit injected ports; when
// they are absent, those actions fail closed as unavailable.
type ArtboardAdapter struct {
	db             *sql.DB
	now            func() time.Time
	blobs          ArtboardBlobStore
	images         ArtboardFileRefResolver
	canvasImporter ArtboardCanvasImporter
}

var _ tools.ArtboardPort = (*ArtboardAdapter)(nil)

// NewArtboardAdapter builds the real artboard tool port over db.
func NewArtboardAdapter(
	db *sql.DB,
	opts ...ArtboardAdapterOption,
) *ArtboardAdapter {
	adapter := &ArtboardAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *ArtboardAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *ArtboardAdapter) artboardStore(scope tools.Scope) (*store.ArtboardStore, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	return store.NewArtboardStore(a.db, store.ArtboardStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func mapArtboardError(err error) (*tools.ArtboardFailure, bool) {
	if err == nil {
		return nil, false
	}
	var opErr *artboardOpError
	if errors.As(err, &opErr) {
		return &tools.ArtboardFailure{Code: opErr.code, Message: opErr.message}, true
	}
	clean := func() string {
		text := err.Error()
		for _, prefix := range []string{
			"workspace/store: invalid artboard input: ",
			"workspace/store: artboard not found",
			"workspace/store: artboard revision conflict",
			"workspace/store: artboard is locked: ",
			"workspace/store: artboard comment not found",
			"workspace/store: invalid artboard comment: ",
			"workspace/store: invalid input: ",
		} {
			if strings.HasPrefix(text, prefix) {
				return strings.TrimSpace(strings.TrimPrefix(text, prefix))
			}
		}
		return text
	}()
	switch {
	case errors.Is(err, store.ErrArtboardConflict):
		return &tools.ArtboardFailure{Code: "conflict", Message: "Artboard changed; read it again before writing"}, true
	case errors.Is(err, store.ErrArtboardLocked):
		return &tools.ArtboardFailure{Code: "locked", Message: clean}, true
	case errors.Is(err, store.ErrArtboardCommentInvalid), errors.Is(err, store.ErrArtboardInvalid), errors.Is(err, store.ErrInvalidInput):
		return &tools.ArtboardFailure{Code: "invalid", Message: clean}, true
	case errors.Is(err, store.ErrArtboardNotFound), errors.Is(err, store.ErrArtboardCommentNotFound):
		return &tools.ArtboardFailure{Code: "not_found", Message: clean}, true
	default:
		return nil, false
	}
}

func (a *ArtboardAdapter) failureOutcome(err error) (tools.ArtboardWriteOutcome, bool, error) {
	if failure, ok := mapArtboardError(err); ok {
		return tools.ArtboardWriteOutcome{OK: false, Failure: failure}, true, nil
	}
	return tools.ArtboardWriteOutcome{}, false, mapWorkspaceToolError(err)
}

func (a *ArtboardAdapter) readOutcome(
	ctx context.Context,
	artboardStore *store.ArtboardStore,
	record *store.ArtboardRecord,
) (tools.ArtboardSnapshot, []tools.ArtboardFile, error) {
	snapshot, files, err := a.buildSnapshot(ctx, artboardStore, record)
	if err != nil {
		return tools.ArtboardSnapshot{}, nil, err
	}
	return snapshot, files, nil
}

func (a *ArtboardAdapter) buildSnapshot(
	ctx context.Context,
	artboardStore *store.ArtboardStore,
	record *store.ArtboardRecord,
) (tools.ArtboardSnapshot, []tools.ArtboardFile, error) {
	structure, err := artboardStore.GetStructure(ctx, record.ID)
	if err != nil {
		return tools.ArtboardSnapshot{}, nil, err
	}
	storedFiles, err := artboardStore.ListArtboardFiles(ctx, record.ID)
	if err != nil {
		return tools.ArtboardSnapshot{}, nil, err
	}
	hashes := make(map[string]string, len(storedFiles))
	files := make([]tools.ArtboardFile, 0, len(storedFiles))
	for _, file := range storedFiles {
		hashes[file.Path] = file.Hash
		files = append(files, tools.ArtboardFile{
			Path: file.Path, Hash: file.Hash, Size: file.Size,
		})
	}
	comments, err := artboardStore.ListComments(ctx, record.ID)
	if err != nil {
		return tools.ArtboardSnapshot{}, nil, err
	}
	origins := make(map[string]store.ArtboardRect, len(structure.Groups))
	for _, group := range structure.Groups {
		origins[group.ID] = group.Rect
	}
	content := tools.ArtboardContent{
		Pages:     make([]tools.ArtboardPage, 0, len(structure.Pages)),
		Rounds:    make([]tools.ArtboardRound, 0, len(structure.Rounds)),
		Groups:    make([]tools.ArtboardGroup, 0, len(structure.Groups)),
		Boards:    make([]tools.ArtboardBoard, 0, len(structure.Boards)),
		Edges:     make([]tools.ArtboardEdge, 0, len(structure.Edges)),
		Questions: []tools.ArtboardQuestion{},
	}
	for _, page := range structure.Pages {
		content.Pages = append(content.Pages, tools.ArtboardPage{ID: page.ID, Name: page.Name})
	}
	for _, round := range structure.Rounds {
		batchID := ""
		if value, ok := round.Metadata["batchId"].(string); ok {
			batchID = value
		}
		content.Rounds = append(content.Rounds, tools.ArtboardRound{
			ID: round.ID, PageID: round.PageID, Title: round.Title,
			Status: round.Status, BatchID: batchID,
			RecommendedBoardID: optionalStringValue(round.RecommendedBoardID),
			ChosenBoardID:      optionalStringValue(round.ChosenBoardID),
		})
	}
	for _, group := range structure.Groups {
		content.Groups = append(content.Groups, tools.ArtboardGroup{
			ID: group.ID, PageID: group.PageID, Kind: group.Kind,
			Title: group.Title, Desc: optionalStringValue(group.Description),
		})
	}
	for _, board := range structure.Boards {
		rect := board.Rect
		if board.GroupID != nil {
			if origin, ok := origins[*board.GroupID]; ok {
				rect.X += origin.X
				rect.Y += origin.Y
			}
		}
		var source *tools.ArtboardSource
		if board.SourcePath != nil {
			source = &tools.ArtboardSource{
				Kind: "file", Path: *board.SourcePath, Hash: hashes[*board.SourcePath],
			}
		}
		content.Boards = append(content.Boards, tools.ArtboardBoard{
			ID: board.ID, PageID: board.PageID,
			GroupID: optionalStringValue(board.GroupID),
			RoundID: optionalStringValue(board.RoundID),
			Type:    board.Type, Title: board.Title,
			Expected: optionalStringValue(board.Expected),
			Rect: tools.ArtboardRect{
				X: rect.X, Y: rect.Y, W: rect.W, H: rect.H,
			},
			Source: source,
		})
	}
	for _, edge := range structure.Edges {
		content.Edges = append(content.Edges, tools.ArtboardEdge{
			ID: edge.ID, From: edge.SourceBoardID, To: edge.TargetBoardID,
			Label: edge.Label, Condition: optionalStringValue(edge.Condition),
			IsDefault: edge.IsDefault,
		})
	}
	for _, comment := range comments {
		if comment.ParentCommentID != nil || comment.ResolvedAt != nil || comment.AuthorAgentID == nil {
			continue
		}
		content.Questions = append(content.Questions, tools.ArtboardQuestion{
			ID: comment.ID, BoardID: optionalStringValue(comment.BoardID),
			GroupID: optionalStringValue(comment.GroupID),
			PageID:  optionalStringValue(comment.PageID), Content: comment.Content,
		})
	}
	snapshot := tools.ArtboardSnapshot{
		ID: record.ID, Title: record.Title,
		Description: optionalStringValue(record.Description),
		Phase:       record.Phase, Revision: int(record.Revision),
		TaskID:    optionalStringValue(record.TaskID),
		ProjectID: optionalStringValue(record.ProjectID),
		Content:   content,
	}
	return snapshot, files, nil
}

func optionalStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringPointer(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (a *ArtboardAdapter) resolveTaskForCreate(
	ctx context.Context,
	scope tools.Scope,
	artboardStore *store.ArtboardStore,
	reference string,
) (*store.TaskRecord, *tools.ArtboardFailure, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return nil, nil, nil
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, nil, err
	}
	tasks := store.NewTaskStore(a.db, store.TaskStoreOptions{
		UserID: userID, WorkspaceID: workspaceID, Clock: a.now,
	})
	task, err := tasks.FindByReference(ctx, reference)
	if err != nil {
		return nil, nil, mapWorkspaceToolError(err)
	}
	if task == nil {
		return nil, &tools.ArtboardFailure{
			Code: "not_found", Message: fmt.Sprintf("Task %q was not found.", reference),
		}, nil
	}
	existing, err := artboardStore.ListByTaskID(ctx, task.ID)
	if err != nil {
		return nil, nil, mapWorkspaceToolError(err)
	}
	if len(existing) > 0 {
		return nil, &tools.ArtboardFailure{
			Code: "exists",
			Message: fmt.Sprintf(
				"Task %s already has artboard %q. Read and update it instead.",
				task.Identifier, existing[0].ID,
			),
		}, nil
	}
	return task, nil, nil
}

func (a *ArtboardAdapter) resolveProjectForCreate(
	ctx context.Context,
	scope tools.Scope,
	artboardStore *store.ArtboardStore,
	task *store.TaskRecord,
) (*string, *tools.ArtboardFailure, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	if projectID == "" && task != nil && task.ProjectID != nil {
		projectID = strings.TrimSpace(*task.ProjectID)
	}
	if projectID == "" && strings.TrimSpace(scope.TopicID) != "" {
		resolved, err := artboardStore.ResolveTopicProjectID(ctx, scope.TopicID)
		if err != nil {
			return nil, nil, mapWorkspaceToolError(err)
		}
		if resolved != nil {
			projectID = strings.TrimSpace(*resolved)
		}
	}
	if projectID == "" {
		return nil, nil, nil
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, nil, err
	}
	projects := store.NewProjectStore(a.db, store.ProjectStoreOptions{
		UserID: userID, WorkspaceID: workspaceID, Clock: a.now,
	})
	project, err := projects.FindByReference(ctx, projectID)
	if err != nil {
		return nil, nil, mapWorkspaceToolError(err)
	}
	if project == nil {
		return nil, &tools.ArtboardFailure{
			Code: "not_found", Message: fmt.Sprintf("Project %q was not found.", projectID),
		}, nil
	}
	value := project.ID
	return &value, nil, nil
}

// Create implements tools.ArtboardPort.
func (a *ArtboardAdapter) Create(
	ctx context.Context,
	scope tools.Scope,
	input tools.ArtboardCreateInput,
) (tools.ArtboardWriteOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return tools.ArtboardWriteOutcome{
			Failure: &tools.ArtboardFailure{Code: "invalid", Message: "artboard title is required"},
		}, nil
	}
	task, failure, err := a.resolveTaskForCreate(ctx, scope, artboardStore, input.TaskID)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, err
	}
	if failure != nil {
		return tools.ArtboardWriteOutcome{Failure: failure}, nil
	}
	projectID, failure, err := a.resolveProjectForCreate(ctx, scope, artboardStore, task)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, err
	}
	if failure != nil {
		return tools.ArtboardWriteOutcome{Failure: failure}, nil
	}
	if err := a.requireFileRuntime(input.Files); err != nil {
		return tools.ArtboardWriteOutcome{}, err
	}

	var (
		created *store.ArtboardRecord
		plan    *artboardFilePlan
		changed []string
		taskID  *string
		topicID = stringPointer(scope.TopicID)
		desc    *string
	)
	if task != nil {
		taskID = stringCopy(task.ID)
	}
	if value := strings.TrimSpace(input.Description); value != "" {
		desc = &value
	}
	err = artboardStore.InTx(ctx, func(tx *store.ArtboardStore) error {
		rec, createErr := tx.Create(ctx, store.ArtboardCreateRecord{
			Title: title, Description: desc, TaskID: taskID,
			ProjectID: projectID, TopicID: topicID,
		})
		if createErr != nil {
			return createErr
		}
		created = rec
		plan, createErr = a.prepareArtboardFilePlan(ctx, scope, rec.ID, input.Files, nil)
		if createErr != nil {
			return createErr
		}
		changed, createErr = applyArtboardOps(
			ctx, tx, rec, input.Ops, artboardOpsOptions{adoptPlaceholderPage: true},
		)
		return createErr
	})
	if err != nil {
		outcome, ok, mapErr := a.failureOutcome(err)
		if ok {
			return outcome, nil
		}
		return tools.ArtboardWriteOutcome{}, mapErr
	}
	if plan != nil && !plan.empty() {
		if err := a.applyArtboardFilePlan(ctx, scope, created.ID, plan); err != nil {
			return tools.ArtboardWriteOutcome{}, err
		}
	}
	record, err := artboardStore.FindByID(ctx, created.ID)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardWriteOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	snapshot, _, err := a.buildSnapshot(ctx, artboardStore, record)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, mapWorkspaceToolError(err)
	}
	outcome := tools.ArtboardWriteOutcome{
		OK: true, Artboard: snapshot, ChangedIDs: changed,
	}
	if task != nil {
		outcome.Task = &tools.ArtboardTaskRef{Identifier: task.Identifier}
	}
	return outcome, nil
}

// Update implements tools.ArtboardPort.
func (a *ArtboardAdapter) Update(
	ctx context.Context,
	scope tools.Scope,
	input tools.ArtboardUpdateInput,
) (tools.ArtboardWriteOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, err
	}
	record, err := artboardStore.FindByID(ctx, input.ID)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardWriteOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	if int(record.Revision) != input.Revision {
		return tools.ArtboardWriteOutcome{
			Failure: &tools.ArtboardFailure{
				Code: "conflict", Message: "Artboard changed; read it again before writing",
			},
		}, nil
	}
	if err := a.requireFileRuntime(input.Files); err != nil {
		return tools.ArtboardWriteOutcome{}, err
	}
	var (
		plan    *artboardFilePlan
		changed []string
	)
	err = artboardStore.InTx(ctx, func(tx *store.ArtboardStore) error {
		if _, err := tx.UpdateRevision(ctx, input.ID, input.Revision); err != nil {
			return err
		}
		current, err := tx.ListArtboardFiles(ctx, input.ID)
		if err != nil {
			return err
		}
		plan, err = a.prepareArtboardFilePlan(ctx, scope, input.ID, input.Files, current)
		if err != nil {
			return err
		}
		if err := assertJourneyFilesKept(ctx, tx, record, plan); err != nil {
			return err
		}
		changed, err = applyArtboardOps(ctx, tx, record, input.Ops, artboardOpsOptions{})
		return err
	})
	if err != nil {
		outcome, ok, mapErr := a.failureOutcome(err)
		if ok {
			return outcome, nil
		}
		return tools.ArtboardWriteOutcome{}, mapErr
	}
	if plan != nil && !plan.empty() {
		if err := a.applyArtboardFilePlan(ctx, scope, input.ID, plan); err != nil {
			return tools.ArtboardWriteOutcome{}, err
		}
	}
	updated, err := artboardStore.FindByID(ctx, input.ID)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, mapWorkspaceToolError(err)
	}
	snapshot, _, err := a.buildSnapshot(ctx, artboardStore, updated)
	if err != nil {
		return tools.ArtboardWriteOutcome{}, mapWorkspaceToolError(err)
	}
	return tools.ArtboardWriteOutcome{
		OK: true, Artboard: snapshot, ChangedIDs: changed,
	}, nil
}

func assertJourneyFilesKept(
	ctx context.Context,
	artboardStore *store.ArtboardStore,
	record *store.ArtboardRecord,
	plan *artboardFilePlan,
) error {
	if record.Phase != "finalized" || plan == nil || len(plan.touched) == 0 {
		return nil
	}
	structure, err := artboardStore.GetStructure(ctx, record.ID)
	if err != nil {
		return err
	}
	journeyGroups := map[string]bool{}
	for _, group := range structure.Groups {
		if group.Kind == "journey" {
			journeyGroups[group.ID] = true
		}
	}
	shown := map[string]string{}
	for _, board := range structure.Boards {
		if board.SourcePath != nil && board.GroupID != nil && journeyGroups[*board.GroupID] {
			shown[*board.SourcePath] = board.Title
		}
	}
	for _, touched := range plan.touched {
		if title, ok := shown[touched]; ok {
			return artboardOpFail(
				"locked",
				fmt.Sprintf(
					"The journey is finalized; %q (shown by journey board %q) can no longer change. Write the change to a new file instead.",
					touched, title,
				),
			)
		}
	}
	return nil
}

// Read implements tools.ArtboardPort.
func (a *ArtboardAdapter) Read(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (tools.ArtboardReadOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardReadOutcome{}, err
	}
	record, err := artboardStore.FindByID(ctx, id)
	if err != nil {
		return tools.ArtboardReadOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardReadOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	snapshot, files, err := a.readOutcome(ctx, artboardStore, record)
	if err != nil {
		return tools.ArtboardReadOutcome{}, mapWorkspaceToolError(err)
	}
	return tools.ArtboardReadOutcome{OK: true, Artboard: snapshot, Files: files}, nil
}

// WriteFiles implements tools.ArtboardPort.
func (a *ArtboardAdapter) WriteFiles(
	ctx context.Context,
	scope tools.Scope,
	input tools.ArtboardWriteFilesInput,
) (tools.ArtboardFilesOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardFilesOutcome{}, err
	}
	record, err := artboardStore.FindByID(ctx, input.ID)
	if err != nil {
		return tools.ArtboardFilesOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardFilesOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	if err := a.requireFileRuntime(input.Files); err != nil {
		return tools.ArtboardFilesOutcome{}, err
	}
	var plan *artboardFilePlan
	err = artboardStore.InTx(ctx, func(tx *store.ArtboardStore) error {
		current, listErr := tx.ListArtboardFiles(ctx, input.ID)
		if listErr != nil {
			return listErr
		}
		plan, listErr = a.prepareArtboardFilePlan(ctx, scope, input.ID, input.Files, current)
		if listErr != nil {
			return listErr
		}
		return assertJourneyFilesKept(ctx, tx, record, plan)
	})
	if err != nil {
		if failure, ok := mapArtboardError(err); ok {
			return tools.ArtboardFilesOutcome{Failure: failure}, nil
		}
		if errors.Is(err, tools.ErrUnavailable) {
			return tools.ArtboardFilesOutcome{}, err
		}
		return tools.ArtboardFilesOutcome{}, mapWorkspaceToolError(err)
	}
	if plan != nil && !plan.empty() {
		if err := a.applyArtboardFilePlan(ctx, scope, input.ID, plan); err != nil {
			return tools.ArtboardFilesOutcome{}, err
		}
	} else if err := artboardStore.Touch(ctx, input.ID); err != nil {
		return tools.ArtboardFilesOutcome{}, mapWorkspaceToolError(err)
	}
	return tools.ArtboardFilesOutcome{
		OK: true, Paths: artboardTouchedFiles(plan),
	}, nil
}

// ReadFile implements tools.ArtboardPort.
func (a *ArtboardAdapter) ReadFile(
	ctx context.Context,
	scope tools.Scope,
	id, filePath string,
) (tools.ArtboardFileOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardFileOutcome{}, err
	}
	record, err := artboardStore.FindByID(ctx, id)
	if err != nil {
		return tools.ArtboardFileOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardFileOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	normalized, ok := normalizeArtboardPath(filePath)
	if !ok {
		return tools.ArtboardFileOutcome{
			Failure: &tools.ArtboardFailure{
				Code: "invalid", Message: fmt.Sprintf("%q is not a valid artboard file path", filePath),
			},
		}, nil
	}
	files, err := artboardStore.ListArtboardFiles(ctx, id)
	if err != nil {
		return tools.ArtboardFileOutcome{}, mapWorkspaceToolError(err)
	}
	var found *store.ArtboardFileRecord
	for index := range files {
		if files[index].Path == normalized {
			found = &files[index]
			break
		}
	}
	if found == nil {
		return tools.ArtboardFileOutcome{
			Failure: &tools.ArtboardFailure{
				Code: "not_found", Message: fmt.Sprintf("Artboard %q has no file %q.", id, normalized),
			},
		}, nil
	}
	if a.blobs == nil {
		return tools.ArtboardFileOutcome{}, fmt.Errorf(
			"%w: artboard blob storage is not configured", tools.ErrUnavailable,
		)
	}
	data, err := a.blobs.Get(ctx, found.Key)
	if err != nil {
		return tools.ArtboardFileOutcome{
			Failure: &tools.ArtboardFailure{
				Code: "not_found", Message: fmt.Sprintf("Artboard %q has no file %q.", id, normalized),
			},
		}, nil
	}
	var content *string
	if artboardIsTextPath(normalized) {
		text := string(data)
		content = &text
	}
	return tools.ArtboardFileOutcome{
		OK: true, Path: normalized, Content: content,
	}, nil
}

// List implements tools.ArtboardPort.
func (a *ArtboardAdapter) List(
	ctx context.Context,
	scope tools.Scope,
) (tools.ArtboardListOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardListOutcome{}, err
	}
	var records []store.ArtboardRecord
	switch {
	case strings.TrimSpace(scope.ProjectID) != "":
		records, err = artboardStore.ListByProject(ctx, scope.ProjectID)
	case strings.TrimSpace(scope.TopicID) != "":
		records, err = artboardStore.ListByTopic(ctx, scope.TopicID)
	default:
		records, err = artboardStore.ListRecent(ctx, 200)
	}
	if err != nil {
		return tools.ArtboardListOutcome{}, mapWorkspaceToolError(err)
	}
	entries := make([]tools.ArtboardListEntry, 0, len(records))
	for _, record := range records {
		entries = append(entries, tools.ArtboardListEntry{
			ID: record.ID, Title: record.Title, Phase: record.Phase,
			Revision: int(record.Revision),
			TaskID:   optionalStringValue(record.TaskID),
		})
	}
	return tools.ArtboardListOutcome{OK: true, Artboards: entries}, nil
}

// ListComments implements tools.ArtboardPort.
func (a *ArtboardAdapter) ListComments(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (tools.ArtboardCommentsOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardCommentsOutcome{}, err
	}
	record, err := artboardStore.FindByID(ctx, id)
	if err != nil {
		return tools.ArtboardCommentsOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardCommentsOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	comments, err := artboardStore.ListComments(ctx, id)
	if err != nil {
		return tools.ArtboardCommentsOutcome{}, mapWorkspaceToolError(err)
	}
	threads := map[string]*tools.ArtboardCommentThread{}
	order := make([]string, 0)
	delivered := make([]string, 0)
	for _, comment := range comments {
		if comment.ParentCommentID == nil {
			if comment.ResolvedAt != nil {
				continue
			}
			threads[comment.ID] = &tools.ArtboardCommentThread{
				ID:            comment.ID,
				BoardID:       optionalStringValue(comment.BoardID),
				GroupID:       optionalStringValue(comment.GroupID),
				PageID:        optionalStringValue(comment.PageID),
				AuthorAgentID: optionalStringValue(comment.AuthorAgentID),
				Content:       comment.Content,
				Replies:       []tools.ArtboardComment{},
			}
			order = append(order, comment.ID)
			if comment.DeliveredAt == nil {
				delivered = append(delivered, comment.ID)
			}
		}
	}
	for _, comment := range comments {
		if comment.ParentCommentID == nil {
			continue
		}
		thread, ok := threads[*comment.ParentCommentID]
		if !ok {
			continue
		}
		thread.Replies = append(thread.Replies, tools.ArtboardComment{
			ID: comment.ID, AuthorAgentID: optionalStringValue(comment.AuthorAgentID),
			Content: comment.Content,
		})
		if comment.DeliveredAt == nil {
			delivered = append(delivered, comment.ID)
		}
	}
	result := make([]tools.ArtboardCommentThread, 0, len(order))
	for _, key := range order {
		result = append(result, *threads[key])
	}
	if len(delivered) > 0 {
		if err := artboardStore.InTx(ctx, func(tx *store.ArtboardStore) error {
			return tx.MarkDelivered(ctx, delivered)
		}); err != nil {
			return tools.ArtboardCommentsOutcome{}, mapWorkspaceToolError(err)
		}
	}
	return tools.ArtboardCommentsOutcome{OK: true, Threads: result}, nil
}

// ReplyComment implements tools.ArtboardPort.
func (a *ArtboardAdapter) ReplyComment(
	ctx context.Context,
	scope tools.Scope,
	commentID, content string,
) (tools.ArtboardCommentOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardCommentOutcome{}, err
	}
	var authorAgentID *string
	if agentID := strings.TrimSpace(scope.AgentID); agentID != "" {
		authorAgentID = &agentID
	}
	comment, err := artboardStore.ReplyComment(ctx, commentID, content, authorAgentID)
	if err != nil {
		if failure, ok := mapArtboardError(err); ok {
			return tools.ArtboardCommentOutcome{Failure: failure}, nil
		}
		return tools.ArtboardCommentOutcome{}, mapWorkspaceToolError(err)
	}
	return tools.ArtboardCommentOutcome{OK: true, CommentID: comment.ID}, nil
}

// ResolveComment implements tools.ArtboardPort.
func (a *ArtboardAdapter) ResolveComment(
	ctx context.Context,
	scope tools.Scope,
	commentID string,
) (tools.ArtboardCommentOutcome, error) {
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardCommentOutcome{}, err
	}
	comment, err := artboardStore.ResolveComment(ctx, commentID)
	if err != nil {
		if failure, ok := mapArtboardError(err); ok {
			return tools.ArtboardCommentOutcome{Failure: failure}, nil
		}
		return tools.ArtboardCommentOutcome{}, mapWorkspaceToolError(err)
	}
	return tools.ArtboardCommentOutcome{OK: true, CommentID: comment.ID}, nil
}

// AskQuestion implements tools.ArtboardPort.
func (a *ArtboardAdapter) AskQuestion(
	ctx context.Context,
	scope tools.Scope,
	input tools.ArtboardAskQuestionInput,
) (tools.ArtboardCommentOutcome, error) {
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return tools.ArtboardCommentOutcome{
			Failure: &tools.ArtboardFailure{
				Code: "invalid", Message: "Only an agent run can open a question thread.",
			},
		}, nil
	}
	artboardStore, err := a.artboardStore(scope)
	if err != nil {
		return tools.ArtboardCommentOutcome{}, err
	}
	record, err := artboardStore.FindByID(ctx, input.ID)
	if err != nil {
		return tools.ArtboardCommentOutcome{}, mapWorkspaceToolError(err)
	}
	if record == nil {
		return tools.ArtboardCommentOutcome{
			Failure: &tools.ArtboardFailure{Code: "not_found", Message: "artboard not found"},
		}, nil
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return tools.ArtboardCommentOutcome{
			Failure: &tools.ArtboardFailure{Code: "invalid", Message: "comment content is required"},
		}, nil
	}
	if value := strings.TrimSpace(input.BoardID); value != "" {
		if _, parseErr := uuid.Parse(value); parseErr != nil {
			return tools.ArtboardCommentOutcome{
				Failure: &tools.ArtboardFailure{Code: "invalid", Message: "boardId must be a valid uuid"},
			}, nil
		}
	}
	structure, err := artboardStore.GetStructure(ctx, input.ID)
	if err != nil {
		return tools.ArtboardCommentOutcome{}, mapWorkspaceToolError(err)
	}
	var pageID string
	pageID = strings.TrimSpace(input.PageID)
	if value := strings.TrimSpace(input.BoardID); value != "" {
		found := false
		for _, board := range structure.Boards {
			if board.ID != value {
				continue
			}
			found = true
			if pageID == "" {
				pageID = board.PageID
			}
			break
		}
		if !found {
			return tools.ArtboardCommentOutcome{
				Failure: &tools.ArtboardFailure{
					Code: "not_found", Message: "The comment anchor is not on this artboard",
				},
			}, nil
		}
	}
	if value := strings.TrimSpace(input.GroupID); value != "" {
		found := false
		for _, group := range structure.Groups {
			if group.ID != value {
				continue
			}
			found = true
			if pageID == "" {
				pageID = group.PageID
			}
			break
		}
		if !found {
			return tools.ArtboardCommentOutcome{
				Failure: &tools.ArtboardFailure{
					Code: "not_found", Message: "The comment anchor is not on this artboard",
				},
			}, nil
		}
	}
	if pageID != "" {
		found := false
		for _, page := range structure.Pages {
			if page.ID == pageID {
				found = true
				break
			}
		}
		if !found {
			return tools.ArtboardCommentOutcome{
				Failure: &tools.ArtboardFailure{
					Code: "not_found", Message: "The comment anchor is not on this artboard",
				},
			}, nil
		}
	} else if len(structure.Pages) > 0 {
		pageID = structure.Pages[0].ID
	}
	anchorSpace := "page"
	if strings.TrimSpace(input.BoardID) != "" {
		anchorSpace = "board"
	} else if strings.TrimSpace(input.GroupID) != "" {
		anchorSpace = "group"
	}
	comment, err := artboardStore.CreateComment(ctx, store.ArtboardCommentCreate{
		ArtboardID:    input.ID,
		AuthorUserID:  scope.UserID,
		AuthorAgentID: &agentID,
		PageID:        stringPointer(pageID),
		GroupID:       stringPointer(input.GroupID),
		BoardID:       stringPointer(input.BoardID),
		Content:       content,
		ClientID:      uuid.NewString(),
		Metadata:      map[string]any{"anchorSpace": anchorSpace},
	})
	if err != nil {
		if failure, ok := mapArtboardError(err); ok {
			return tools.ArtboardCommentOutcome{Failure: failure}, nil
		}
		return tools.ArtboardCommentOutcome{}, mapWorkspaceToolError(err)
	}
	return tools.ArtboardCommentOutcome{OK: true, CommentID: comment.ID}, nil
}
