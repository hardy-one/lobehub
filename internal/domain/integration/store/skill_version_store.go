package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

func skillVersionColumns(alias string) string {
	col := func(name string) string { return agentColumn(alias, name) }
	return strings.Join([]string{
		col("id") + "::text",
		col("skill_id"),
		col("user_id"),
		col("workspace_id"),
		col("version"),
		col("content"),
		col("manifest"),
		col("resources"),
		col("zip_file_hash"),
		col("note"),
		col("origin"),
		col("created_at"),
	}, ", ")
}

func scanSkillVersion(row rowScanner) (*SkillVersionRecord, error) {
	var (
		rec          SkillVersionRecord
		workspaceID  sql.NullString
		manifestRaw  []byte
		resourcesRaw []byte
		zipHash      sql.NullString
		note         sql.NullString
		originRaw    []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.SkillID,
		&rec.UserID,
		&workspaceID,
		&rec.Version,
		&rec.Content,
		&manifestRaw,
		&resourcesRaw,
		&zipHash,
		&note,
		&originRaw,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ZipFileHash = nullableString(zipHash)
	rec.Note = nullableString(note)
	var err error
	if rec.Manifest, err = decodeJSONObject(manifestRaw); err != nil {
		return nil, err
	}
	if rec.Resources, err = decodeJSONObject(resourcesRaw); err != nil {
		return nil, err
	}
	if rec.Origin, err = decodeJSONObject(originRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func staleSkillVersionError(op string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{ErrSkillVersionStale},
		cause:     errors.New("skill version is stale"),
	}
}

func insertSkillVersionRow(
	ctx context.Context,
	tx dbTX,
	op, skillID, userID string,
	workspaceArg any,
	version int,
	input *SkillVersionInput,
	now time.Time,
) (*SkillVersionRecord, error) {
	manifestArg, err := encodeJSONObjectArg(orEmptyObject(input.Manifest))
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	resourcesArg, err := encodeJSONObjectArg(orEmptyObject(input.Resources))
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	originArg, err := encodeJSONObjectArg(input.Origin)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	rec, err := scanSkillVersion(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_skill_versions (
			skill_id, user_id, workspace_id, version, content, manifest,
			resources, zip_file_hash, note, origin, created_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $10::jsonb, $11)
		RETURNING %s`, skillVersionColumns("")),
		skillID, userID, workspaceArg, version, input.Content, manifestArg,
		resourcesArg, nullableStringArg(input.ZipFileHash), nullableStringArg(input.Note),
		originArg, now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// PublishVersion publishes the next immutable version of a visible skill,
// rejecting a stale base version and mirroring the package onto the skill row's
// current-content columns and latest_version in one transaction.
func (s *SkillStore) PublishVersion(
	ctx context.Context,
	skillID string,
	input PublishSkillVersionInput,
) (*SkillRecord, *SkillVersionRecord, error) {
	op := "publish skill version"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(skillID) == "" {
		return nil, nil, invalidInputError(op, "skill id is required")
	}
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockConditions := append([]string{"id = " + lockBuilder.add(skillID)}, s.skillScopeConditions(lockBuilder, "")...)
	var latest sql.NullInt64
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT latest_version FROM agent_skills
		WHERE %s
		FOR UPDATE`, strings.Join(lockConditions, " AND ")),
		lockBuilder.args...,
	).Scan(&latest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	current := 0
	if latest.Valid {
		current = int(latest.Int64)
	}
	base := current
	if input.BaseVersion != nil {
		base = *input.BaseVersion
	}
	if base != current {
		return nil, nil, staleSkillVersionError(op)
	}
	nextVersion := base + 1
	version, err := insertSkillVersionRow(
		ctx, tx, op+" insert version", skillID, s.userID, s.workspaceArg(),
		nextVersion, &SkillVersionInput{
			Content:     input.Content,
			Manifest:    input.Manifest,
			Resources:   input.Resources,
			ZipFileHash: input.ZipFileHash,
			Note:        input.Note,
			Origin:      input.Origin,
		}, now,
	)
	if err != nil {
		return nil, nil, err
	}

	updateBuilder := &queryBuilder{}
	sets := []string{"content = " + updateBuilder.add(input.Content)}
	if input.Description != nil && strings.TrimSpace(*input.Description) != "" {
		sets = append(sets, "description = "+updateBuilder.add(*input.Description))
	}
	manifestArg, err := encodeJSONObjectArg(orEmptyObject(input.Manifest))
	if err != nil {
		return nil, nil, invalidInputError(op, err.Error())
	}
	resourcesArg, err := encodeJSONObjectArg(orEmptyObject(input.Resources))
	if err != nil {
		return nil, nil, invalidInputError(op, err.Error())
	}
	sets = append(sets,
		"manifest = "+updateBuilder.add(manifestArg)+"::jsonb",
		"resources = "+updateBuilder.add(resourcesArg)+"::jsonb",
		"zip_file_hash = "+updateBuilder.add(nullableStringArg(input.ZipFileHash)),
		"latest_version = "+updateBuilder.add(nextVersion),
		"updated_at = "+updateBuilder.add(now),
	)
	where := append([]string{"id = " + updateBuilder.add(skillID)}, s.skillScopeConditions(updateBuilder, "")...)
	rec, err := scanSkill(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_skills SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(where, " AND "), skillColumns),
		updateBuilder.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	return rec, version, nil
}

// ListVersions returns every version of a visible skill, newest first.
func (s *SkillStore) ListVersions(ctx context.Context, skillID string) ([]*SkillVersionRecord, error) {
	op := "list skill versions"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(skillID) == "" {
		return nil, invalidInputError(op, "skill id is required")
	}
	b := &queryBuilder{}
	conditions := append([]string{"v.skill_id = " + b.add(skillID)}, s.skillScopeConditions(b, "s")...)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skill_versions v
		JOIN agent_skills s ON s.id = v.skill_id
		WHERE %s
		ORDER BY v.version DESC`, skillVersionColumns("v"), strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*SkillVersionRecord, 0)
	for rows.Next() {
		rec, err := scanSkillVersion(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if len(items) == 0 {
		if _, err := s.GetByID(ctx, skillID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// GetVersion returns one version package of a visible skill.
func (s *SkillStore) GetVersion(
	ctx context.Context,
	skillID string,
	version int,
) (*SkillVersionRecord, error) {
	op := "get skill version"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(skillID) == "" {
		return nil, invalidInputError(op, "skill id is required")
	}
	if version <= 0 {
		return nil, invalidInputError(op, "version must be positive")
	}
	b := &queryBuilder{}
	conditions := append([]string{
		"v.skill_id = " + b.add(skillID),
		"v.version = " + b.add(version),
	}, s.skillScopeConditions(b, "s")...)
	rec, err := scanSkillVersion(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_skill_versions v
		JOIN agent_skills s ON s.id = v.skill_id
		WHERE %s
		LIMIT 1`, skillVersionColumns("v"), strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}
