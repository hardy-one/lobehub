package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// SharedGoalView is the redacted public view of a shared goal.
type SharedGoalView struct {
	Graph      *GoalGraphSnapshot
	IsOwner    bool
	Visibility string
	Redacted   bool
}

func generateGoalShareToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (s *GoalStore) lockShareByGoal(ctx context.Context, tx *sql.Tx, goalID string) (*GoalShareRecord, error) {
	rec, err := scanGoalShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_shares
		WHERE goal_id = $1
		LIMIT 1
		FOR UPDATE`, goalShareColumns), goalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// CreateShare creates or returns the single share row of one manageable goal.
// An explicit visibility updates an existing share, matching the baseline
// goalShare.enable router behavior.
func (s *GoalStore) CreateShare(ctx context.Context, goalID string, visibility string) (*GoalShareRecord, error) {
	if err := s.ready("create goal share"); err != nil {
		return nil, err
	}
	if err := contextError("create goal share", ctx); err != nil {
		return nil, err
	}
	if visibility == "" {
		visibility = "private"
	}
	if !core.IsGoalShareVisibility(visibility) {
		return nil, fmt.Errorf("%w: share visibility must be private or link", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create goal share transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize create goal share", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for share create", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal share", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return nil, err
	}
	existing, err := s.lockShareByGoal(ctx, tx, goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("lock existing goal share", ctx, err)
	}
	if existing != nil {
		if existing.Visibility != visibility {
			updated, err := scanGoalShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
				UPDATE goal_shares SET visibility = $1, updated_at = $2
				WHERE id = $3
				RETURNING %s`, goalShareColumns), visibility, s.now(), existing.ID))
			if err != nil {
				return nil, mapKnownGoalError("update goal share visibility", ctx, err)
			}
			existing = updated
		}
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit create goal share", ctx, err)
		}
		return existing, nil
	}
	token, err := generateGoalShareToken()
	if err != nil {
		return nil, fmt.Errorf("workspace/store: generate goal share token: %w", err)
	}
	now := s.now()
	rec, err := scanGoalShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_shares (
			id, goal_id, user_id, workspace_id, visibility, accessed_at,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $6, $6)
		RETURNING %s`, goalShareColumns),
		token,
		goal.ID,
		goal.UserID,
		nullableStringArg(goal.WorkspaceID),
		visibility,
		now,
	))
	if err != nil {
		return nil, mapKnownGoalError("create goal share", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create goal share", ctx, err)
	}
	return rec, nil
}

// GetShareByGoal returns the share row of one manageable goal, or (nil, nil)
// when the goal is not shared.
func (s *GoalStore) GetShareByGoal(ctx context.Context, goalID string) (*GoalShareRecord, error) {
	if err := s.ready("get goal share"); err != nil {
		return nil, err
	}
	if err := contextError("get goal share", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize get goal share", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	goal, err := s.findGoalInScope(ctx, s.db, goalID)
	if err != nil {
		return nil, mapKnownGoalError("find goal for share", ctx, err)
	}
	if goal == nil {
		return nil, ErrGoalNotFound
	}
	if err := mapKnownGoalError("authorize manageable goal share", ctx,
		s.requireGoalManageable(ctx, s.db, goal)); err != nil {
		return nil, err
	}
	rec, err := scanGoalShare(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_shares
		WHERE goal_id = $1
		LIMIT 1`, goalShareColumns), goal.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownGoalError("get goal share", ctx, err)
	}
	return rec, nil
}

// UpdateShareVisibility changes one existing share's visibility.
func (s *GoalStore) UpdateShareVisibility(ctx context.Context, goalID string, visibility string) (*GoalShareRecord, error) {
	if err := s.ready("update goal share visibility"); err != nil {
		return nil, err
	}
	if err := contextError("update goal share visibility", ctx); err != nil {
		return nil, err
	}
	if !core.IsGoalShareVisibility(visibility) {
		return nil, fmt.Errorf("%w: share visibility must be private or link", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update goal share visibility transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize update goal share visibility", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for share update", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal share", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return nil, err
	}
	b := &goalSQLBuilder{}
	conditions := []string{"goal_id = " + b.bind(goal.ID)}
	if s.workspaceID != "" {
		conditions = append(conditions, "workspace_id = "+b.bind(s.workspaceID))
	} else {
		conditions = append(conditions, "workspace_id IS NULL", "user_id = "+b.bind(s.userID))
	}
	visibilityExpr := b.bind(visibility)
	nowExpr := b.bind(s.now())
	rec, err := scanGoalShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goal_shares
		SET visibility = %s, updated_at = %s
		WHERE %s
		RETURNING %s`, visibilityExpr, nowExpr, strings.Join(conditions, " AND "), goalShareColumns),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalShareNotFound
	}
	if err != nil {
		return nil, mapKnownGoalError("update goal share visibility", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update goal share visibility", ctx, err)
	}
	return rec, nil
}

// DeleteShareByGoal deletes one manageable goal's share row.
func (s *GoalStore) DeleteShareByGoal(ctx context.Context, goalID string) (bool, error) {
	if err := s.ready("delete goal share"); err != nil {
		return false, err
	}
	if err := contextError("delete goal share", ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete goal share transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize delete goal share", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return false, mapKnownGoalError("lock goal for share delete", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal share", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return false, err
	}
	b := &goalSQLBuilder{}
	conditions := []string{"goal_id = " + b.bind(goal.ID)}
	if s.workspaceID != "" {
		conditions = append(conditions, "workspace_id = "+b.bind(s.workspaceID))
	} else {
		conditions = append(conditions, "workspace_id IS NULL", "user_id = "+b.bind(s.userID))
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM goal_shares WHERE %s`, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return false, mapKnownGoalError("delete goal share", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapKnownGoalError("delete goal share affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete goal share", ctx, err)
	}
	return affected > 0, nil
}

func (s *GoalStore) graphWithoutAuthorize(ctx context.Context, goalID string) (*GoalGraphSnapshot, error) {
	goal, err := s.findGoalInScope(ctx, s.db, goalID)
	if err != nil {
		return nil, err
	}
	if goal == nil {
		return nil, nil
	}
	nodes, err := s.listGoalNodes(ctx, s.db, goal.ID)
	if err != nil {
		return nil, err
	}
	edges, err := s.listGoalEdges(ctx, s.db, goal.ID)
	if err != nil {
		return nil, err
	}
	decisions, err := s.listGoalDecisions(ctx, s.db, goal.ID)
	if err != nil {
		return nil, err
	}
	events, err := s.listRecentGoalEvents(ctx, s.db, goal.ID)
	if err != nil {
		return nil, err
	}
	links, err := s.listGoalWorkVersions(ctx, s.db, goal.ID)
	if err != nil {
		return nil, err
	}
	return &GoalGraphSnapshot{
		Goal: goal, Nodes: nodes, Edges: edges, Decisions: decisions,
		Events: events, WorkVersions: links,
	}, nil
}

// GetSharedGoal resolves a share link. A link share is readable by anyone; a
// private share only by its owner. The read runs in the share owner's scope and
// a non-owner read increments page_view_count. A trashed goal reads NotFound.
func (s *GoalStore) GetSharedGoal(ctx context.Context, shareID string, callerUserID string) (*SharedGoalView, error) {
	if err := s.ready("get shared goal"); err != nil {
		return nil, err
	}
	if err := contextError("get shared goal", ctx); err != nil {
		return nil, err
	}
	shareID = strings.TrimSpace(shareID)
	if shareID == "" {
		return nil, fmt.Errorf("%w: share_id is required", ErrInvalidInput)
	}
	var (
		rec         GoalShareRecord
		workspaceID sql.NullString
		configRaw   []byte
		metadataRaw []byte
		goalID      string
	)
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s, g.id
		FROM goal_shares s
		INNER JOIN goals g ON s.goal_id = g.id AND g.is_deleted IS NOT TRUE
		WHERE s.id = $1
		LIMIT 1`, prefixColumns(goalShareColumns, "s")), shareID).Scan(
		&rec.ID,
		&rec.GoalID,
		&rec.UserID,
		&workspaceID,
		&rec.PageViewCount,
		&configRaw,
		&metadataRaw,
		&rec.Visibility,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&goalID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalShareNotFound
	}
	if err != nil {
		return nil, mapKnownGoalError("find goal share", ctx, err)
	}
	rec.WorkspaceID = nullableString(workspaceID)
	if len(configRaw) > 0 {
		config, err := decodeJSONObject(configRaw)
		if err != nil {
			return nil, mapKnownGoalError("decode share config", ctx, err)
		}
		rec.Config = config
	}
	if len(metadataRaw) > 0 {
		metadata, err := decodeJSONObject(metadataRaw)
		if err != nil {
			return nil, mapKnownGoalError("decode share metadata", ctx, err)
		}
		rec.Metadata = metadata
	}
	isOwner := callerUserID != "" && rec.UserID == callerUserID
	if !isOwner && rec.Visibility == "private" {
		return nil, ErrGoalSharePrivate
	}
	ownerStore := &GoalStore{
		db:          s.db,
		userID:      rec.UserID,
		workspaceID: normalizeTaskWorkspaceID(rec.WorkspaceID),
		now:         s.now,
	}
	graph, err := ownerStore.graphWithoutAuthorize(ctx, rec.GoalID)
	if err != nil {
		return nil, mapKnownGoalError("read shared goal graph", ctx, err)
	}
	if graph == nil {
		return nil, ErrGoalShareNotFound
	}
	if !isOwner {
		_, _ = s.db.ExecContext(ctx,
			`UPDATE goal_shares SET page_view_count = page_view_count + 1 WHERE id = $1`, rec.ID)
		graph = redactSharedGoalGraph(graph)
	}
	return &SharedGoalView{
		Graph:      graph,
		IsOwner:    isOwner,
		Visibility: rec.Visibility,
		Redacted:   !isOwner,
	}, nil
}

// redactSharedGoalGraph applies the baseline shared-goal allow-list for
// non-owner visitors: owner/run/money fields (user ids, workspace, project,
// agent, config, budgets, task/topic/operation ids, events, decisions and work
// links) never leave the server. Node, edge and goal ids are kept in place for
// the existing SharedGoal.graph comfort contract.
func redactSharedGoalGraph(graph *GoalGraphSnapshot) *GoalGraphSnapshot {
	if graph == nil {
		return nil
	}
	redacted := &GoalGraphSnapshot{}
	if graph.Goal != nil {
		goal := *graph.Goal
		goal.UserID = ""
		goal.WorkspaceID = nil
		goal.AgentID = nil
		goal.ProjectID = nil
		goal.Config = nil
		goal.MaxRounds = nil
		goal.MaxTotalCost = nil
		goal.SubjectID = nil
		goal.DeletedAt = nil
		goal.IsDeleted = nil
		goal.ArchivedAt = nil
		redacted.Goal = &goal
	}
	redacted.Nodes = make([]*GoalNodeRecord, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if node == nil {
			continue
		}
		clean := *node
		clean.Description = nil
		clean.TaskID = nil
		clean.Confidence = nil
		clean.CreatedByUserID = nil
		clean.CreatedByAgentID = nil
		clean.ResolvedAt = nil
		clean.AccessedAt = time.Time{}
		redacted.Nodes = append(redacted.Nodes, &clean)
	}
	redacted.Edges = make([]*GoalEdgeRecord, 0, len(graph.Edges))
	for _, edge := range graph.Edges {
		if edge == nil {
			continue
		}
		clean := *edge
		redacted.Edges = append(redacted.Edges, &clean)
	}
	// Decisions, events and work-version links carry owner/run identity and
	// are never part of the visitor view.
	redacted.Decisions = []*GoalDecisionRecord{}
	redacted.Events = []*GoalEventRecord{}
	redacted.WorkVersions = []*GoalWorkVersionLinkRecord{}
	return redacted
}
