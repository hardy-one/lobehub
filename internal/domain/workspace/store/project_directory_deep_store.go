package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ProjectWorkingDirectoryTopic is one conversation bound to a directory.
type ProjectWorkingDirectoryTopic struct {
	ID          string
	Title       *string
	AgentID     *string
	AgentTitle  *string
	AgentName   *string
	AgentAvatar *string
	Status      *string
	UpdatedAt   time.Time
}

// Resolve returns one visible working directory whose project is live.
func (s *ProjectWorkingDirectoryStore) Resolve(
	ctx context.Context,
	id string,
) (*ProjectWorkingDirectoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("resolve project working directory", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	record, err := scanProjectWorkingDirectory(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_working_directories
		WHERE id = $1::uuid
		LIMIT 1`, projectWorkingDirectoryColumns), id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("resolve project working directory", ctx, err)
	}
	project, _, err := s.scope.loadProjectForActor(ctx, s.db, record.ProjectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	return record, nil
}

// ListTopics lists the visible conversations bound to one visible directory.
func (s *ProjectWorkingDirectoryStore) ListTopics(
	ctx context.Context,
	id string,
) ([]ProjectWorkingDirectoryTopic, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list project directory topics", ctx); err != nil {
		return nil, err
	}
	directory, err := s.Resolve(ctx, id)
	if err != nil || directory == nil {
		return nil, err
	}
	args := []any{directory.ID}
	scope := ""
	userArg := 0
	if s.scope.workspaceID != "" {
		scope = "AND t.workspace_id = $2 AND (t.visibility = 'public' OR t.user_id = $3) AND t.deleted_at IS NULL AND t.is_deleted IS NOT TRUE"
		userArg = 3
		args = append(args, s.scope.workspaceID, s.scope.userID)
	} else {
		scope = "AND t.workspace_id IS NULL AND t.user_id = $2 AND t.deleted_at IS NULL AND t.is_deleted IS NOT TRUE"
		userArg = 2
		args = append(args, s.scope.userID)
	}
	agentVisibility := fmt.Sprintf(
		"(t.agent_id IS NULL OR (a.id IS NOT NULL AND a.is_deleted IS NOT TRUE AND "+
			"(a.visibility IS NULL OR a.visibility = 'public' OR a.user_id = $%d)))", userArg,
	)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.title, t.agent_id, a.title, a.name, a.avatar, t.status, t.updated_at
		FROM topics t
		LEFT JOIN agents a ON a.id = t.agent_id
		WHERE t.project_working_directory_id = $1 %s AND %s
		ORDER BY t.updated_at ASC, t.id ASC`, scope, agentVisibility), args...)
	if err != nil {
		return nil, mapDBError("list project directory topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]ProjectWorkingDirectoryTopic, 0)
	for rows.Next() {
		var (
			item                                   ProjectWorkingDirectoryTopic
			title, agentID, aTitle, aName, aAvatar sql.NullString
			status                                 sql.NullString
		)
		if err := rows.Scan(
			&item.ID, &title, &agentID, &aTitle, &aName, &aAvatar, &status, &item.UpdatedAt,
		); err != nil {
			return nil, mapDBError("scan project directory topic", ctx, err)
		}
		item.Title = nullableString(title)
		item.AgentID = nullableString(agentID)
		item.AgentTitle = nullableString(aTitle)
		item.AgentName = nullableString(aName)
		item.AgentAvatar = nullableString(aAvatar)
		item.Status = nullableString(status)
		items = append(items, item)
	}
	return items, rows.Err()
}

// AssociateTopic files one visible topic into a project and optional working
// directory (baseline ProjectDirectoryRepository.associateTopic without the
// device-gateway path probe).
func (s *ProjectWorkingDirectoryStore) AssociateTopic(
	ctx context.Context,
	projectID string,
	topicID string,
	directoryID *string,
) (*ProjectWorkingDirectoryRecord, bool, error) {
	if s == nil || s.db == nil {
		return nil, false, ErrNilDB
	}
	if err := contextError("associate project topic", ctx); err != nil {
		return nil, false, err
	}
	projectID = strings.TrimSpace(projectID)
	topicID = strings.TrimSpace(topicID)
	if projectID == "" || topicID == "" {
		return nil, false, fmt.Errorf("%w: project_id and topic_id are required", ErrInvalidInput)
	}
	directoryID = trimOptionalString(directoryID)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError("begin associate project topic", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return nil, false, err
	}
	if project == nil {
		return nil, false, ErrProjectNotFound
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return nil, false, err
	}

	var directory *ProjectWorkingDirectoryRecord
	if directoryID != nil {
		rec, dirErr := scanProjectWorkingDirectory(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM project_working_directories
			WHERE id = $1::uuid AND project_id = $2
			LIMIT 1
			FOR UPDATE`, projectWorkingDirectoryColumns), *directoryID, project.ID))
		if dirErr != nil {
			if errors.Is(dirErr, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, mapDBError("load project working directory", ctx, dirErr)
		}
		directory = rec
	}

	topicArgs := []any{topicID}
	topicScope := ""
	if s.scope.workspaceID != "" {
		topicScope = "AND workspace_id = $2 AND (visibility = 'public' OR user_id = $3)"
		topicArgs = append(topicArgs, s.scope.workspaceID, s.scope.userID)
	} else {
		topicScope = "AND workspace_id IS NULL AND user_id = $2"
		topicArgs = append(topicArgs, s.scope.userID)
	}
	var (
		existingProject sql.NullString
		existingDir     sql.NullString
		status          sql.NullString
		senderID        sql.NullString
		metadataRaw     []byte
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT project_id, project_working_directory_id::text, status, sender_id, metadata
		FROM topics
		WHERE id = $1 %s AND deleted_at IS NULL AND is_deleted IS NOT TRUE
		LIMIT 1
		FOR UPDATE`, topicScope), topicArgs...).Scan(
		&existingProject, &existingDir, &status, &senderID, &metadataRaw,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNotFound
		}
		return nil, false, mapDBError("load topic for project association", ctx, err)
	}
	if senderID.Valid && strings.TrimSpace(senderID.String) != "" {
		return nil, false, ErrNotFound
	}
	if status.Valid && strings.TrimSpace(status.String) == "running" {
		return nil, false, fmt.Errorf("%w: wait for the running topic to finish", ErrConflict)
	}
	if existingProject.Valid && strings.TrimSpace(existingProject.String) != "" &&
		strings.TrimSpace(existingProject.String) != project.ID {
		return nil, false, fmt.Errorf("%w: topic already belongs to another project", ErrConflict)
	}
	metadata := map[string]any{}
	if len(metadataRaw) > 0 {
		_ = json.Unmarshal(metadataRaw, &metadata)
	}
	sourcePath, sourceDevice := topicWorkingDirMetadata(metadata)
	if directory == nil && (sourcePath != "" || sourceDevice != "") {
		return nil, false, fmt.Errorf("%w: select the existing working directory", ErrInvalidInput)
	}
	if directory != nil {
		if existingDir.Valid && strings.TrimSpace(existingDir.String) != "" &&
			existingDir.String != directory.ID {
			return nil, false, fmt.Errorf("%w: keep the existing project directory binding", ErrConflict)
		}
		if sourcePath != "" && sourcePath != directory.Path {
			return nil, false, fmt.Errorf("%w: keep the existing device and working directory", ErrInvalidInput)
		}
		if sourceDevice != "" && directory.DeviceID != nil && sourceDevice != *directory.DeviceID {
			return nil, false, fmt.Errorf("%w: keep the existing device and working directory", ErrInvalidInput)
		}
		metadata["workingDirectory"] = directory.Path
		metadata["workingDirectoryConfig"] = map[string]any{"path": directory.Path}
		if directory.DeviceID != nil {
			metadata["boundDeviceId"] = *directory.DeviceID
		}
	}
	encodedMetadata, err := json.Marshal(metadata)
	if err != nil {
		return nil, false, fmt.Errorf("%w: invalid topic metadata", ErrInvalidInput)
	}
	now := s.now()
	var dirArg any
	if directory != nil {
		dirArg = directory.ID
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE topics
		SET project_id = $1, project_working_directory_id = $2, metadata = $3::jsonb, updated_at = $4
		WHERE id = $5`, project.ID, dirArg, string(encodedMetadata), now, topicID); err != nil {
		return nil, false, mapDBError("associate project topic", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError("commit associate project topic", ctx, err)
	}
	return directory, true, nil
}

func topicWorkingDirMetadata(metadata map[string]any) (string, string) {
	path := ""
	if cfg, ok := metadata["workingDirectoryConfig"].(map[string]any); ok {
		if value, ok := cfg["path"].(string); ok {
			path = strings.TrimSpace(value)
		}
	}
	if path == "" {
		if value, ok := metadata["workingDirectory"].(string); ok {
			path = strings.TrimSpace(value)
		}
	}
	device := ""
	if value, ok := metadata["boundDeviceId"].(string); ok {
		device = strings.TrimSpace(value)
	}
	return path, device
}

// GetExecutionOrder returns the ordered runner ids (directory ids and the
// sentinel "sandbox") for one visible project.
func (s *ProjectWorkingDirectoryStore) GetExecutionOrder(
	ctx context.Context,
	projectID string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get project execution order", ctx); err != nil {
		return nil, err
	}
	project, _, err := s.scope.loadProjectForActor(ctx, s.db, projectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, ErrProjectNotFound
	}
	dirs, err := s.List(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	sandboxOrder, err := s.sandboxSortOrder(ctx, project.ID, len(dirs))
	if err != nil {
		return nil, err
	}
	return orderProjectRunners(dirs, sandboxOrder), nil
}

type projectRunnerEntry struct {
	id    string
	order int32
	isDir bool
}

func orderProjectRunners(dirs []ProjectWorkingDirectoryRecord, sandboxOrder int32) []string {
	entries := make([]projectRunnerEntry, 0, len(dirs)+1)
	for _, dir := range dirs {
		entries = append(entries, projectRunnerEntry{id: dir.ID, order: dir.SortOrder, isDir: true})
	}
	entries = append(entries, projectRunnerEntry{id: "sandbox", order: sandboxOrder})
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].order != entries[j].order {
			return entries[i].order < entries[j].order
		}
		if entries[i].isDir != entries[j].isDir {
			return entries[i].isDir
		}
		return entries[i].id < entries[j].id
	})
	order := make([]string, 0, len(entries))
	for _, entry := range entries {
		order = append(order, entry.id)
	}
	return order
}

func (s *ProjectWorkingDirectoryStore) sandboxSortOrder(
	ctx context.Context,
	projectID string,
	fallback int,
) (int32, error) {
	var sortOrder int32
	err := s.db.QueryRowContext(ctx, `
		SELECT pe.sort_order
		FROM project_environments pe
		INNER JOIN environments e ON e.id = pe.environment_id
		WHERE pe.project_id = $1 AND e.project_id = $1
		ORDER BY pe.created_at ASC, pe.id ASC
		LIMIT 1`, projectID).Scan(&sortOrder)
	if errors.Is(err, sql.ErrNoRows) {
		return int32(fallback), nil
	}
	if err != nil {
		return 0, mapDBError("read project sandbox order", ctx, err)
	}
	return sortOrder, nil
}

// ReorderExecutionEnvironments rewrites the project runner order atomically.
// The order must name every directory and "sandbox" exactly once.
func (s *ProjectWorkingDirectoryStore) ReorderExecutionEnvironments(
	ctx context.Context,
	projectID string,
	order []string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("reorder project execution environments", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin reorder project execution environments", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, ErrProjectNotFound
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text FROM project_working_directories WHERE project_id = $1`,
		project.ID)
	if err != nil {
		return nil, mapDBError("load project directories for reorder", ctx, err)
	}
	dirIDs := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, mapDBError("scan project directory id", ctx, err)
		}
		dirIDs[id] = true
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close project directory rows", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project directory ids", ctx, err)
	}
	seen := make(map[string]bool, len(order))
	sandboxIndex := -1
	for index, runnerID := range order {
		runnerID = strings.TrimSpace(runnerID)
		if runnerID == "" || seen[runnerID] {
			return nil, fmt.Errorf("%w: order must list every runner exactly once", ErrInvalidInput)
		}
		seen[runnerID] = true
		if runnerID == "sandbox" {
			sandboxIndex = index
			continue
		}
		if !dirIDs[runnerID] {
			return nil, fmt.Errorf("%w: unknown project directory in order", ErrInvalidInput)
		}
	}
	if sandboxIndex < 0 || len(order) != len(dirIDs)+1 {
		return nil, fmt.Errorf("%w: order must list every runner including sandbox", ErrInvalidInput)
	}
	for index, runnerID := range order {
		runnerID = strings.TrimSpace(runnerID)
		if runnerID == "sandbox" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_working_directories SET sort_order = $1
			WHERE id = $2::uuid AND project_id = $3`,
			index, runnerID, project.ID); err != nil {
			return nil, mapDBError("update project directory order", ctx, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE project_environments pe
		SET sort_order = $1
		FROM environments e
		WHERE pe.environment_id = e.id
			AND pe.project_id = $2 AND e.project_id = $2`,
		sandboxIndex, project.ID); err != nil {
		return nil, mapDBError("update project sandbox order", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit reorder project execution environments", ctx, err)
	}
	normalized := make([]string, len(order))
	for i, id := range order {
		normalized[i] = strings.TrimSpace(id)
	}
	return normalized, nil
}
