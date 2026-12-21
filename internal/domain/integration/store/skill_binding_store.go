package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func skillBindingColumns(alias string) string {
	col := func(name string) string { return agentColumn(alias, name) }
	return strings.Join([]string{
		col("id") + "::text",
		col("agent_id"),
		col("skill_id"),
		col("user_id"),
		col("workspace_id"),
		col("version_policy"),
		col("pinned_version"),
		col("accessed_at"),
		col("created_at"),
		col("updated_at"),
	}, ", ")
}

func scanSkillBinding(row rowScanner) (*SkillBindingRecord, error) {
	var (
		rec         SkillBindingRecord
		workspaceID sql.NullString
		pinned      sql.NullInt64
	)
	if err := row.Scan(
		&rec.ID,
		&rec.AgentID,
		&rec.SkillID,
		&rec.UserID,
		&workspaceID,
		&rec.VersionPolicy,
		&pinned,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	if pinned.Valid {
		value := int(pinned.Int64)
		rec.PinnedVersion = &value
	}
	return &rec, nil
}

func (s *SkillStore) bindingOwnershipConditions(b *queryBuilder, alias string) []string {
	col := func(name string) string { return agentColumn(alias, name) }
	if s.workspaceID == "" {
		return []string{
			col("user_id") + " = " + b.add(s.userID),
			col("workspace_id") + " IS NULL",
		}
	}
	return []string{col("workspace_id") + " = " + b.add(s.workspaceID)}
}

func bindingConflictError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{ErrConflict, ErrSkillBindingConflict},
		cause:     errors.New(detail),
	}
}

// BindAgentSkill binds a visible library skill to an agent usable in the
// caller's scope. An existing binding in the same ownership scope is updated
// in place; a pinned binding requires an existing version of the skill and an
// existing binding outside the caller's scope maps to ErrSkillBindingConflict
// without revealing its owner.
func (s *SkillStore) BindAgentSkill(
	ctx context.Context,
	input SkillBindingInput,
) (*SkillBindingRecord, error) {
	op := "bind agent skill"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	skillID := strings.TrimSpace(input.SkillID)
	if agentID == "" || skillID == "" {
		return nil, invalidInputError(op, "agent id and skill id are required")
	}
	policy := strings.TrimSpace(input.VersionPolicy)
	if policy == "" {
		policy = "latest"
	}
	switch policy {
	case "latest", "pinned":
	default:
		return nil, invalidInputError(op, "version policy must be latest or pinned")
	}
	var pinnedArg any
	var pinnedVersion *int
	if policy == "pinned" {
		if input.PinnedVersion == nil || *input.PinnedVersion <= 0 {
			return nil, invalidInputError(op, "pinned version is required for a pinned binding")
		}
		value := *input.PinnedVersion
		pinnedVersion = &value
		pinnedArg = value
	}

	if err := validateAgentUsable(ctx, s.db, op, s.userID, s.workspaceID, agentID); err != nil {
		return nil, err
	}

	skillBuilder := &queryBuilder{}
	skillConditions := append(
		[]string{"id = " + skillBuilder.add(skillID), "owner_agent_id IS NULL"},
		s.skillScopeConditions(skillBuilder, "")...,
	)
	var skillFound int
	err := s.db.QueryRowContext(ctx,
		"SELECT 1 FROM agent_skills WHERE "+strings.Join(skillConditions, " AND "),
		skillBuilder.args...,
	).Scan(&skillFound)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, referenceError(op, "library skill is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError(op+" validate skill", ctx, err)
	}

	if pinnedVersion != nil {
		var versionFound int
		err := s.db.QueryRowContext(ctx,
			`SELECT 1 FROM agent_skill_versions WHERE skill_id = $1 AND version = $2`,
			skillID, *pinnedVersion,
		).Scan(&versionFound)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, referenceError(op, "skill version is missing")
		}
		if err != nil {
			return nil, mapDBError(op+" validate version", ctx, err)
		}
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	b := &queryBuilder{}
	values := []string{
		b.add(agentID),
		b.add(skillID),
		b.add(s.userID),
		b.add(s.workspaceArg()),
		b.add(policy),
		b.add(pinnedArg),
		b.add(now),
	}
	ownership := strings.Join(s.bindingOwnershipConditions(b, "agent_skill_bindings"), " AND ")
	rec, err := scanSkillBinding(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_skill_bindings (
			agent_id, skill_id, user_id, workspace_id, version_policy,
			pinned_version, accessed_at, created_at, updated_at
		) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT (agent_id, skill_id) DO UPDATE SET
			version_policy = EXCLUDED.version_policy,
			pinned_version = EXCLUDED.pinned_version,
			updated_at = EXCLUDED.updated_at
		WHERE %s
		RETURNING %s`,
		values[0], values[1], values[2], values[3], values[4], values[5],
		values[6], values[6], values[6],
		ownership, skillBindingColumns("")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, bindingConflictError(op, "binding exists outside caller scope")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}

// UnbindAgentSkill removes the binding between an agent usable in the caller's
// scope and a skill.
func (s *SkillStore) UnbindAgentSkill(
	ctx context.Context,
	agentID, skillID string,
) (bool, error) {
	op := "unbind agent skill"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	agentID = strings.TrimSpace(agentID)
	skillID = strings.TrimSpace(skillID)
	if agentID == "" || skillID == "" {
		return false, invalidInputError(op, "agent id and skill id are required")
	}
	if err := validateAgentUsable(ctx, s.db, op, s.userID, s.workspaceID, agentID); err != nil {
		return false, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"agent_id = " + b.add(agentID),
		"skill_id = " + b.add(skillID),
	}
	conditions = append(conditions, s.bindingOwnershipConditions(b, "")...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_skill_bindings WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return affected > 0, nil
}

// ListAgentSkillBindings returns every binding of an agent usable in the
// caller's scope, oldest first.
func (s *SkillStore) ListAgentSkillBindings(
	ctx context.Context,
	agentID string,
) ([]*SkillBindingRecord, error) {
	op := "list agent skill bindings"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	if err := validateAgentUsable(ctx, s.db, op, s.userID, s.workspaceID, agentID); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{"agent_id = " + b.add(agentID)}
	conditions = append(conditions, s.bindingOwnershipConditions(b, "")...)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skill_bindings
		WHERE %s
		ORDER BY created_at ASC, id ASC`,
		skillBindingColumns(""), strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*SkillBindingRecord, 0)
	for rows.Next() {
		rec, err := scanSkillBinding(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}
