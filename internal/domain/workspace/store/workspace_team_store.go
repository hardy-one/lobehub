package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	workspaceTeamColumns = `id, workspace_id, name, identifier, description,
		avatar, created_by, created_at, updated_at`
)

// WorkspaceTeamStoreOptions configures a per-request WorkspaceTeamStore.
type WorkspaceTeamStoreOptions struct {
	// UserID is the authenticated actor. Writes require an active Admin or
	// Owner membership; reads require active membership. It is also the
	// default created_by attribution when Create omits CreatedBy.
	UserID string
	// WorkspaceID optionally pins every operation to one workspace. nil or a
	// blank value allows an explicit workspace ID per call.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// WorkspaceTeamRecord mirrors one row of public.workspace_teams. Nullable
// columns are represented with pointers.
type WorkspaceTeamRecord struct {
	ID          string
	WorkspaceID string
	Name        string
	Identifier  string
	Description *string
	Avatar      *string
	CreatedBy   *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// WorkspaceTeamWithMemberCount is a team joined with the number of rows in
// workspace_team_members, matching WorkspaceTeamModel.list.
type WorkspaceTeamWithMemberCount struct {
	WorkspaceTeamRecord
	MemberCount int64
}

// WorkspaceTeamMemberRecord mirrors one row of public.workspace_team_members.
type WorkspaceTeamMemberRecord struct {
	ID          string
	TeamID      string
	WorkspaceID string
	UserID      string
	Role        string
	CreatedAt   time.Time
}

// CreateWorkspaceTeamInput is the payload accepted by
// WorkspaceTeamStore.Create. ID is an optional native extension: an empty ID
// generates a 16-character NanoID matching the schema default. CreatedBy
// defaults to the store UserID. MemberUserIDs are filtered to active members
// of the workspace; blank, duplicate, and inactive ids are ignored.
type CreateWorkspaceTeamInput struct {
	ID            string
	WorkspaceID   string
	Name          string
	Identifier    string
	Description   *string
	Avatar        *string
	CreatedBy     string
	MemberUserIDs []string
}

// WorkspaceTeamUpdate is the partial patch accepted by
// WorkspaceTeamStore.Update. Omitted fields stay unchanged; clearing a string
// pointer (for example Description) writes SQL NULL.
type WorkspaceTeamUpdate struct {
	Avatar      Optional[*string]
	Description Optional[*string]
	Identifier  Optional[string]
	Name        Optional[string]
}

// WorkspaceTeamStore is the PostgreSQL store for public.workspace_teams and
// public.workspace_team_members. It is immutable after construction and safe
// for concurrent use.
type WorkspaceTeamStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewWorkspaceTeamStore creates a per-request team store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewWorkspaceTeamStore(db *sql.DB, opts WorkspaceTeamStoreOptions) *WorkspaceTeamStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &WorkspaceTeamStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *WorkspaceTeamStore) scopedWorkspaceID(workspaceID string) (string, error) {
	return resolveScopedWorkspace(s.workspaceID, workspaceID)
}

func scanWorkspaceTeam(row rowScanner) (*WorkspaceTeamRecord, error) {
	var (
		rec         WorkspaceTeamRecord
		description sql.NullString
		avatar      sql.NullString
		createdBy   sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.WorkspaceID,
		&rec.Name,
		&rec.Identifier,
		&description,
		&avatar,
		&createdBy,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.Avatar = nullableString(avatar)
	rec.CreatedBy = nullableString(createdBy)
	return &rec, nil
}

func scanWorkspaceTeamWithMemberCount(row rowScanner) (*WorkspaceTeamWithMemberCount, error) {
	var (
		rec         WorkspaceTeamWithMemberCount
		description sql.NullString
		avatar      sql.NullString
		createdBy   sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.WorkspaceID,
		&rec.Name,
		&rec.Identifier,
		&description,
		&avatar,
		&createdBy,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.MemberCount,
	); err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.Avatar = nullableString(avatar)
	rec.CreatedBy = nullableString(createdBy)
	return &rec, nil
}

func scanWorkspaceTeamMember(row rowScanner) (*WorkspaceTeamMemberRecord, error) {
	var rec WorkspaceTeamMemberRecord
	if err := row.Scan(
		&rec.ID,
		&rec.TeamID,
		&rec.WorkspaceID,
		&rec.UserID,
		&rec.Role,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &rec, nil
}

// List returns every team of the workspace with its member count, ordered by
// name with id as a deterministic tie-breaker.
func (s *WorkspaceTeamStore) List(
	ctx context.Context,
	workspaceID string,
) ([]WorkspaceTeamWithMemberCount, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list workspace teams", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize list workspace teams", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.workspace_id, t.name, t.identifier, t.description,
			t.avatar, t.created_by, t.created_at, t.updated_at,
			(SELECT count(*) FROM workspace_team_members m
				WHERE m.team_id = t.id AND m.workspace_id = t.workspace_id)
		FROM workspace_teams t
		WHERE t.workspace_id = $1
		ORDER BY t.name ASC, t.id ASC`,
		targetWorkspaceID,
	)
	if err != nil {
		return nil, mapDBError("list workspace teams", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	teams := make([]WorkspaceTeamWithMemberCount, 0)
	for rows.Next() {
		team, scanErr := scanWorkspaceTeamWithMemberCount(rows)
		if scanErr != nil {
			return nil, mapDBError("scan workspace team", ctx, scanErr)
		}
		teams = append(teams, *team)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace teams", ctx, err)
	}
	return teams, nil
}

// FindByID returns one team in the workspace, or (nil, nil) when the id is
// absent or belongs to another workspace.
func (s *WorkspaceTeamStore) FindByID(
	ctx context.Context,
	workspaceID string,
	teamID string,
) (*WorkspaceTeamRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find workspace team by id", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize find workspace team", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}
	if teamID == "" {
		return nil, nil
	}

	team, err := scanWorkspaceTeam(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_teams
		WHERE workspace_id = $1 AND id = $2
		LIMIT 1`, workspaceTeamColumns),
		targetWorkspaceID,
		teamID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("find workspace team by id", ctx, err)
	}
	return team, nil
}

// FindByIDs returns the teams of the workspace matching teamIDs ordered by
// id. Ids from another workspace and unknown ids are skipped.
func (s *WorkspaceTeamStore) FindByIDs(
	ctx context.Context,
	workspaceID string,
	teamIDs []string,
) ([]WorkspaceTeamRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find workspace teams by ids", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize find workspace teams", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(teamIDs))
	seen := make(map[string]struct{}, len(teamIDs))
	for _, raw := range teamIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return []WorkspaceTeamRecord{}, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, targetWorkspaceID)
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_teams
		WHERE workspace_id = $1 AND id IN (%s)
		ORDER BY id ASC`, workspaceTeamColumns, strings.Join(placeholders, ", ")),
		args...,
	)
	if err != nil {
		return nil, mapDBError("find workspace teams by ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	teams := make([]WorkspaceTeamRecord, 0, len(ids))
	for rows.Next() {
		team, scanErr := scanWorkspaceTeam(rows)
		if scanErr != nil {
			return nil, mapDBError("scan workspace team", ctx, scanErr)
		}
		teams = append(teams, *team)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace teams", ctx, err)
	}
	return teams, nil
}

// IsIdentifierTaken reports whether another team of the workspace already uses
// identifier. An empty excludeTeamID checks all teams.
func (s *WorkspaceTeamStore) IsIdentifierTaken(
	ctx context.Context,
	workspaceID string,
	identifier string,
	excludeTeamID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("check workspace team identifier", ctx); err != nil {
		return false, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return false, err
	}
	if err := authorizeError("authorize check workspace team identifier", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return false, err
	}
	if identifier == "" {
		return false, nil
	}

	var taken bool
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM workspace_teams
			WHERE workspace_id = $1 AND identifier = $2 AND id <> $3
		)`,
		targetWorkspaceID,
		identifier,
		excludeTeamID,
	).Scan(&taken); err != nil {
		return false, mapDBError("check workspace team identifier", ctx, err)
	}
	return taken, nil
}

// Create inserts a team and, in the same transaction, shares-locks and adds
// the requested active workspace members to it. It requires an active Admin
// or Owner actor.
func (s *WorkspaceTeamStore) Create(
	ctx context.Context,
	input CreateWorkspaceTeamInput,
) (*WorkspaceTeamRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create workspace team", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(input.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Name) == "" {
		return nil, fmt.Errorf("%w: team name is required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Identifier) == "" {
		return nil, fmt.Errorf("%w: team identifier is required", ErrInvalidInput)
	}

	id := input.ID
	if id == "" {
		generated, genErr := kernel.NewNanoID(16)
		if genErr != nil {
			return nil, fmt.Errorf("workspace/store: generate team id: %w", genErr)
		}
		id = generated
	}
	createdBy := input.CreatedBy
	if strings.TrimSpace(createdBy) == "" {
		createdBy = s.userID
	}
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create workspace team transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize create workspace team", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	team, err := scanWorkspaceTeam(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspace_teams (
			id, workspace_id, name, identifier, description, avatar,
			created_by, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
		RETURNING %s`, workspaceTeamColumns),
		id,
		targetWorkspaceID,
		input.Name,
		input.Identifier,
		nullableStringArg(input.Description),
		nullableStringArg(input.Avatar),
		createdBy,
		now,
	))
	if err != nil {
		return nil, mapDBError("create workspace team", ctx, err)
	}

	memberIDs, err := lockActiveWorkspaceMemberIDs(ctx, tx, targetWorkspaceID, input.MemberUserIDs)
	if err != nil {
		return nil, mapDBError("lock initial workspace team members", ctx, err)
	}
	if len(memberIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workspace_team_members (
				team_id, workspace_id, user_id, role, created_at
			)
			SELECT $1, $2, member_id, $3, $4
			FROM unnest($5::text[]) AS member_id
			ON CONFLICT (team_id, user_id) DO NOTHING`,
			id,
			targetWorkspaceID,
			core.RoleMember,
			now,
			memberIDs,
		); err != nil {
			return nil, mapDBError("create workspace team members", ctx, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create workspace team", ctx, err)
	}
	return team, nil
}

// Update patches a team in the workspace. It requires an active Admin or
// Owner actor and returns (nil, nil) when the team does not exist in the
// workspace.
func (s *WorkspaceTeamStore) Update(
	ctx context.Context,
	workspaceID string,
	teamID string,
	patch WorkspaceTeamUpdate,
) (*WorkspaceTeamRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update workspace team", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if patch.Name.Set && strings.TrimSpace(patch.Name.Value) == "" {
		return nil, fmt.Errorf("%w: team name must not be empty", ErrInvalidInput)
	}
	if patch.Identifier.Set && strings.TrimSpace(patch.Identifier.Value) == "" {
		return nil, fmt.Errorf("%w: team identifier must not be empty", ErrInvalidInput)
	}
	if teamID == "" {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update workspace team transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize update workspace team", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	now := s.now()
	sets := []string{"updated_at = $1"}
	args := []any{now}
	if patch.Avatar.Set {
		args = append(args, nullableStringArg(patch.Avatar.Value))
		sets = append(sets, fmt.Sprintf("avatar = $%d", len(args)))
	}
	if patch.Description.Set {
		args = append(args, nullableStringArg(patch.Description.Value))
		sets = append(sets, fmt.Sprintf("description = $%d", len(args)))
	}
	if patch.Identifier.Set {
		args = append(args, patch.Identifier.Value)
		sets = append(sets, fmt.Sprintf("identifier = $%d", len(args)))
	}
	if patch.Name.Set {
		args = append(args, patch.Name.Value)
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	args = append(args, targetWorkspaceID, teamID)
	query := fmt.Sprintf(
		`UPDATE workspace_teams SET %s WHERE workspace_id = $%d AND id = $%d RETURNING %s`,
		strings.Join(sets, ", "),
		len(args)-1,
		len(args),
		workspaceTeamColumns,
	)
	team, err := scanWorkspaceTeam(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update workspace team", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update workspace team", ctx, err)
	}
	return team, nil
}

// Delete removes a team of the workspace and returns the deleted row.
// workspace_team_members rows cascade with the team. It requires an active
// Admin or Owner actor and returns (nil, nil) when the team does not exist.
func (s *WorkspaceTeamStore) Delete(
	ctx context.Context,
	workspaceID string,
	teamID string,
) (*WorkspaceTeamRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("delete workspace team", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if teamID == "" {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin delete workspace team transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize delete workspace team", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	team, err := scanWorkspaceTeam(tx.QueryRowContext(ctx, fmt.Sprintf(`
		DELETE FROM workspace_teams
		WHERE workspace_id = $1 AND id = $2
		RETURNING %s`, workspaceTeamColumns),
		targetWorkspaceID,
		teamID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("delete workspace team", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit delete workspace team", ctx, err)
	}
	return team, nil
}

// ListMembers returns the members of a team in the workspace ordered by
// created_at with user_id as a deterministic tie-breaker.
func (s *WorkspaceTeamStore) ListMembers(
	ctx context.Context,
	workspaceID string,
	teamID string,
) ([]WorkspaceTeamMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list workspace team members", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize list workspace team members", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}
	if teamID == "" {
		return []WorkspaceTeamMemberRecord{}, nil
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.team_id, m.workspace_id, m.user_id, m.role, m.created_at
		FROM workspace_team_members m
		INNER JOIN workspace_teams t
			ON t.id = m.team_id AND t.workspace_id = m.workspace_id
		WHERE m.workspace_id = $1 AND m.team_id = $2
		ORDER BY m.created_at ASC, m.user_id ASC`,
		targetWorkspaceID,
		teamID,
	)
	if err != nil {
		return nil, mapDBError("list workspace team members", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	members := make([]WorkspaceTeamMemberRecord, 0)
	for rows.Next() {
		member, scanErr := scanWorkspaceTeamMember(rows)
		if scanErr != nil {
			return nil, mapDBError("scan workspace team member", ctx, scanErr)
		}
		members = append(members, *member)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace team members", ctx, err)
	}
	return members, nil
}

// ListMemberUserIDs returns the user ids of a team in the workspace in
// ListMembers order.
func (s *WorkspaceTeamStore) ListMemberUserIDs(
	ctx context.Context,
	workspaceID string,
	teamID string,
) ([]string, error) {
	members, err := s.ListMembers(ctx, workspaceID, teamID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(members))
	for _, member := range members {
		ids = append(ids, member.UserID)
	}
	return ids, nil
}

// GetMember returns one team membership, or (nil, nil) when the team is not
// in the workspace or the user is not a member of it.
func (s *WorkspaceTeamStore) GetMember(
	ctx context.Context,
	workspaceID string,
	teamID string,
	userID string,
) (*WorkspaceTeamMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace team member", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize get workspace team member", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}
	if teamID == "" || userID == "" {
		return nil, nil
	}

	member, err := scanWorkspaceTeamMember(s.db.QueryRowContext(ctx, `
		SELECT m.id, m.team_id, m.workspace_id, m.user_id, m.role, m.created_at
		FROM workspace_team_members m
		INNER JOIN workspace_teams t
			ON t.id = m.team_id AND t.workspace_id = m.workspace_id
		WHERE m.workspace_id = $1 AND m.team_id = $2 AND m.user_id = $3
		LIMIT 1`,
		targetWorkspaceID,
		teamID,
		userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get workspace team member", ctx, err)
	}
	return member, nil
}

// AddMembers idempotently adds active workspace members to a team of the
// workspace and returns the newly inserted user ids in input order. It
// requires an active Admin or Owner actor.
func (s *WorkspaceTeamStore) AddMembers(
	ctx context.Context,
	workspaceID string,
	teamID string,
	userIDs []string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add workspace team members", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add workspace team members transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize add workspace team members", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}
	if teamID == "" {
		return []string{}, nil
	}

	var existingTeamID string
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM workspace_teams WHERE workspace_id = $1 AND id = $2`,
		targetWorkspaceID,
		teamID,
	).Scan(&existingTeamID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []string{}, nil
		}
		return nil, mapDBError("read workspace team for member add", ctx, err)
	}

	activeIDs, err := lockActiveWorkspaceMemberIDs(ctx, tx, targetWorkspaceID, userIDs)
	if err != nil {
		return nil, mapDBError("lock active workspace members for team add", ctx, err)
	}
	if len(activeIDs) == 0 {
		return []string{}, nil
	}

	rows, err := tx.QueryContext(ctx, `
		INSERT INTO workspace_team_members (
			team_id, workspace_id, user_id, role, created_at
		)
		SELECT $1, $2, member_id, $3, $4
		FROM unnest($5::text[]) AS member_id
		ON CONFLICT (team_id, user_id) DO NOTHING
		RETURNING user_id`,
		teamID,
		targetWorkspaceID,
		core.RoleMember,
		s.now(),
		activeIDs,
	)
	if err != nil {
		return nil, mapDBError("add workspace team members", ctx, err)
	}
	inserted := make(map[string]struct{}, len(activeIDs))
	for rows.Next() {
		var userID string
		if scanErr := rows.Scan(&userID); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan added workspace team member", ctx, scanErr)
		}
		inserted[userID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate added workspace team members", ctx, err)
	}
	_ = rows.Close()

	added := make([]string, 0, len(inserted))
	for _, id := range activeIDs {
		if _, ok := inserted[id]; ok {
			added = append(added, id)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add workspace team members", ctx, err)
	}
	return added, nil
}

// RemoveMember removes one user from a team of the workspace and reports
// whether a membership row existed. It requires an active Admin or Owner
// actor.
func (s *WorkspaceTeamStore) RemoveMember(
	ctx context.Context,
	workspaceID string,
	teamID string,
	userID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("remove workspace team member", ctx); err != nil {
		return false, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return false, err
	}
	if userID == "" {
		return false, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}
	if teamID == "" {
		return false, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin remove workspace team member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize remove workspace team member", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return false, err
	}

	result, err := tx.ExecContext(ctx, `
		DELETE FROM workspace_team_members
		WHERE workspace_id = $1 AND team_id = $2 AND user_id = $3`,
		targetWorkspaceID,
		teamID,
		userID,
	)
	if err != nil {
		return false, mapDBError("remove workspace team member", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read removed workspace team member count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit remove workspace team member", ctx, err)
	}
	return affected > 0, nil
}

// UpdateMemberRole sets the reserved workspace_team_members.role column for
// one membership and returns the affected row count. The baseline schema
// reserves the column with everyone defaulting to "member"; this store
// accepts the assignable workspace roles. It requires an active Admin or
// Owner actor.
func (s *WorkspaceTeamStore) UpdateMemberRole(
	ctx context.Context,
	workspaceID string,
	teamID string,
	userID string,
	role string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("update workspace team member role", ctx); err != nil {
		return 0, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return 0, err
	}
	if userID == "" {
		return 0, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}
	if !core.IsAssignableMemberRole(role) {
		return 0, ErrInvalidRole
	}
	if teamID == "" {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin update workspace team member role transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize update workspace team member role", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return 0, err
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE workspace_team_members SET role = $4
		WHERE workspace_id = $1 AND team_id = $2 AND user_id = $3`,
		targetWorkspaceID,
		teamID,
		userID,
		role,
	)
	if err != nil {
		return 0, mapDBError("update workspace team member role", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("read updated workspace team member role count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit update workspace team member role", ctx, err)
	}
	return affected, nil
}

// lockActiveWorkspaceMemberIDs returns the subset of userIDs that are active
// workspace members, in first-occurrence input order, with their
// workspace_members rows share-locked so a concurrent removal cannot land
// between the check and the team membership insert.
func lockActiveWorkspaceMemberIDs(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	userIDs []string,
) ([]string, error) {
	unique := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, raw := range userIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return []string{}, nil
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT user_id FROM workspace_members
		WHERE workspace_id = $1 AND user_id = ANY($2::text[]) AND deleted_at IS NULL
		FOR SHARE`,
		workspaceID,
		unique,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	active := make(map[string]struct{}, len(unique))
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, scanErr
		}
		active[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	filtered := make([]string, 0, len(active))
	for _, id := range unique {
		if _, ok := active[id]; ok {
			filtered = append(filtered, id)
		}
	}
	return filtered, nil
}
