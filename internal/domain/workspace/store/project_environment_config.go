package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// ProjectEnvironmentConfig is the configuration of the single environment
// attached to one project. It mirrors the baseline one-environment-per-project
// rule while keeping the project_environments link intact.
type ProjectEnvironmentConfig struct {
	EnvironmentID string
	Name          string
	Description   *string
	Configuration map[string]any
}

func (s *ProjectStore) loadProjectForConfig(
	ctx context.Context,
	projectID string,
	lock bool,
) (*ProjectRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("load project environment", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	project, _, err := s.scope.loadProjectForActor(ctx, s.db, projectID, lock)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, ErrProjectNotFound
	}
	return project, nil
}

func decodeEnvironmentConfiguration(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var configuration map[string]any
	if err := json.Unmarshal(raw, &configuration); err != nil {
		return nil, err
	}
	if configuration == nil {
		configuration = map[string]any{}
	}
	return configuration, nil
}

func (s *ProjectStore) findProjectEnvironment(
	ctx context.Context,
	q queryRower,
	projectID string,
) (*ProjectEnvironmentConfig, error) {
	args := []any{projectID}
	where := "pe.project_id = $1"
	if s.scope.workspaceID != "" {
		args = append(args, s.scope.workspaceID)
		where += " AND pe.workspace_id = $2"
	} else {
		where += " AND pe.workspace_id IS NULL"
	}
	row := q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT e.id::text, e.name, e.description, e.configuration
		FROM project_environments pe
		INNER JOIN environments e ON e.id = pe.environment_id
		WHERE %s
		ORDER BY pe.is_default DESC, pe.sort_order ASC, pe.created_at ASC, pe.id ASC
		LIMIT 1`, where), args...)
	var (
		rec           ProjectEnvironmentConfig
		description   sql.NullString
		configuration []byte
	)
	if err := row.Scan(&rec.EnvironmentID, &rec.Name, &description, &configuration); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("find project environment", ctx, err)
	}
	rec.Description = nullableString(description)
	decoded, err := decodeEnvironmentConfiguration(configuration)
	if err != nil {
		return nil, mapDBError("decode project environment configuration", ctx, err)
	}
	rec.Configuration = decoded
	return &rec, nil
}

// GetEnvironmentConfig returns the project's environment configuration. A
// project without a linked environment returns an empty configuration without
// writing a row.
func (s *ProjectStore) GetEnvironmentConfig(
	ctx context.Context,
	projectID string,
) (*ProjectEnvironmentConfig, error) {
	project, err := s.loadProjectForConfig(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.findProjectEnvironment(ctx, s.db, project.ID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return &ProjectEnvironmentConfig{Name: project.Name, Configuration: map[string]any{}}, nil
	}
	return rec, nil
}

// UpdateEnvironmentConfig replaces the project's environment configuration,
// creating the single environment and its link when the project has none yet.
// Writers must be an active workspace editor (non-viewer) or the personal
// project owner.
func (s *ProjectStore) UpdateEnvironmentConfig(
	ctx context.Context,
	projectID string,
	configuration map[string]any,
) (*ProjectEnvironmentConfig, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update project environment", ctx); err != nil {
		return nil, err
	}
	if configuration == nil {
		configuration = map[string]any{}
	}
	project, err := s.loadProjectForConfig(ctx, projectID, true)
	if err != nil {
		return nil, err
	}
	if s.scope.workspaceID != "" {
		if _, err := s.scope.requireEditor(ctx, s.db); err != nil {
			return nil, err
		}
	}
	encoded, err := json.Marshal(configuration)
	if err != nil {
		return nil, fmt.Errorf("%w: environment configuration must be an object", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update project environment", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	now := s.now()
	existing, err := s.findProjectEnvironment(ctx, tx, project.ID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		envID := uuid.NewString()
		visibility := core.ProjectVisibilityPrivate
		if project.Visibility == core.ProjectVisibilityPublic {
			visibility = core.ProjectVisibilityPublic
		}
		var workspaceArg any
		if s.scope.workspaceID != "" {
			workspaceArg = s.scope.workspaceID
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO environments (
				id, user_id, workspace_id, name, description, configuration,
				visibility, project_id, accessed_at, created_at, updated_at
			) VALUES ($1::uuid, $2, $3, $4, NULL, $5::jsonb, $6, $7, $8, $8, $8)`,
			envID, s.scope.userID, workspaceArg, project.Name, string(encoded),
			visibility, project.ID, now,
		); err != nil {
			return nil, mapDBError("create project environment", ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO project_environments (
				project_id, environment_id, workspace_id, added_by_user_id,
				enabled, is_default, sort_order, accessed_at, created_at, updated_at
			) VALUES ($1, $2::uuid, $3, $4, true, true, 0, $5, $5, $5)`,
			project.ID, envID, workspaceArg, s.scope.userID, now,
		); err != nil {
			return nil, mapDBError("link project environment", ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit project environment", ctx, err)
		}
		return &ProjectEnvironmentConfig{
			EnvironmentID: envID,
			Name:          project.Name,
			Configuration: configuration,
		}, nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE environments
		SET configuration = $1::jsonb, updated_at = $2
		WHERE id = $3::uuid`,
		string(encoded), now, existing.EnvironmentID,
	); err != nil {
		return nil, mapDBError("update project environment", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE project_environments
		SET updated_at = $1
		WHERE project_id = $2 AND environment_id = $3::uuid`,
		now, project.ID, existing.EnvironmentID,
	); err != nil {
		return nil, mapDBError("touch project environment link", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit project environment", ctx, err)
	}
	existing.Configuration = configuration
	return existing, nil
}
