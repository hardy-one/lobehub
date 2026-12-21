package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// FindByResource returns one visible live Work by its resource identity, or
// ErrWorkNotFound when no matching row exists.
func (s *WorkStore) FindByResource(
	ctx context.Context,
	resourceType, resourceID string,
) (*WorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find work by resource", ctx); err != nil {
		return nil, err
	}
	resourceType = strings.TrimSpace(resourceType)
	resourceID = strings.TrimSpace(resourceID)
	if resourceType == "" || resourceID == "" {
		return nil, fmt.Errorf("%w: resource type and id are required", ErrInvalidInput)
	}
	b := &workSQLBuilder{}
	conditions := []string{
		"resource_type = " + b.bind(resourceType),
		"resource_id = " + b.bind(resourceID),
		s.scope.ownershipSQL(b, "", true),
	}
	rec, err := scanWork(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works WHERE %s LIMIT 1`,
		workColumns, strings.Join(conditions, " AND ")), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWorkNotFound
	}
	if err != nil {
		return nil, mapWorkError("find work by resource", ctx, err)
	}
	return rec, nil
}

// IsReferenced reports whether a visible Work is referenced by a project or a
// goal node work-version link. Automatically collected delivery references are
// outside this store layer.
func (s *WorkStore) IsReferenced(ctx context.Context, workID string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("check work references", ctx); err != nil {
		return false, err
	}
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return false, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	if err := mapWorkError("authorize work references", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return false, err
	}
	var referenced bool
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM project_works WHERE work_id = $1)
			OR EXISTS (
				SELECT 1 FROM goal_node_work_versions gnwv
				INNER JOIN work_versions wv ON wv.id = gnwv.work_version_id
				WHERE wv.work_id = $1
			)
			OR EXISTS (SELECT 1 FROM agent_delivery_works WHERE work_id = $1)`,
		workID).Scan(&referenced); err != nil {
		return false, mapWorkError("check work references", ctx, err)
	}
	return referenced, nil
}
