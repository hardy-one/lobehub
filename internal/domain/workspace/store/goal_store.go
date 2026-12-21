package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// CreateGoalInput is the create payload accepted by GoalStore.Create. An empty
// ID generates goal_<12>; the caller becomes goals.user_id.
type CreateGoalInput struct {
	ID                 string
	AgentID            *string
	ProjectID          *string
	Title              string
	Requirement        *string
	ProblemDescription *string
	MaxRounds          *int32
	MaxTotalCost       *string
	Config             map[string]any
	Status             string
	Visibility         string
	SubjectType        *string
	SubjectID          *string
}

// GoalUpdate is the partial patch accepted by GoalStore.Update.
type GoalUpdate struct {
	Title        Optional[string]
	Requirement  Optional[*string]
	AgentID      Optional[*string]
	ProjectID    Optional[*string]
	MaxRounds    Optional[*int32]
	MaxTotalCost Optional[*string]
	Config       Optional[map[string]any]
	Visibility   Optional[string]
	SubjectID    Optional[*string]
	SubjectType  Optional[*string]
}

// GoalListParams carries the ownership-scoped filters and pagination accepted
// by GoalStore.List.
type GoalListParams struct {
	AgentID   *string
	ProjectID *string
	TopicID   *string
	Statuses  []string
	Archived  bool
	Limit     int
	Offset    int
}

// GoalListResult is one goal page plus the filtered total.
type GoalListResult struct {
	Items []*GoalListSummary
	Total int64
}

type goalEventInput struct {
	EventType   string
	EntityType  string
	EntityID    string
	ActorType   string
	ActorID     *string
	TaskID      *string
	OperationID *string
	Reason      *string
}

func insertGoalEvent(
	ctx context.Context,
	tx *sql.Tx,
	goalID string,
	input goalEventInput,
) (*GoalEventRecord, error) {
	actorType := input.ActorType
	if actorType == "" {
		actorType = "user"
	}
	if !core.IsGoalEventActorType(actorType) {
		return nil, fmt.Errorf("%w: invalid actor type %q", ErrInvalidInput, actorType)
	}
	if !core.IsGoalEventType(input.EventType) {
		return nil, fmt.Errorf("%w: invalid event type %q", ErrInvalidInput, input.EventType)
	}
	if !core.IsGoalEventEntityType(input.EntityType) {
		return nil, fmt.Errorf("%w: invalid entity type %q", ErrInvalidInput, input.EntityType)
	}
	rec, err := scanGoalEvent(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_events (
			goal_id, event_type, entity_type, entity_id, actor_type,
			actor_id, task_id, operation_id, reason
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING %s`, goalEventColumns),
		goalID,
		input.EventType,
		input.EntityType,
		input.EntityID,
		actorType,
		nullableStringArg(input.ActorID),
		nullableStringArg(input.TaskID),
		nullableStringArg(input.OperationID),
		nullableStringArg(input.Reason),
	))
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func validateGoalCreateInput(input *CreateGoalInput) error {
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" {
		return fmt.Errorf("%w: goal title is required", ErrInvalidInput)
	}
	if len([]rune(input.Title)) > core.GoalTitleMaxLength {
		return fmt.Errorf("%w: goal title must be at most %d characters", ErrInvalidInput, core.GoalTitleMaxLength)
	}
	input.AgentID = trimOptionalString(input.AgentID)
	input.ProjectID = trimOptionalString(input.ProjectID)
	input.Requirement = trimOptionalString(input.Requirement)
	input.ProblemDescription = trimOptionalString(input.ProblemDescription)
	input.SubjectID = trimOptionalString(input.SubjectID)
	input.MaxTotalCost = trimOptionalString(input.MaxTotalCost)
	if input.Status == "" {
		input.Status = "planning"
	}
	if !core.IsGoalStatus(input.Status) {
		return fmt.Errorf("%w: unsupported goal status %q", ErrInvalidInput, input.Status)
	}
	if input.Visibility == "" {
		input.Visibility = "public"
	}
	if !core.IsGoalVisibility(input.Visibility) {
		return fmt.Errorf("%w: goal visibility must be private or public", ErrInvalidInput)
	}
	if input.SubjectType == nil {
		standalone := "standalone"
		input.SubjectType = &standalone
	}
	if !core.IsGoalSubjectType(*input.SubjectType) {
		return fmt.Errorf("%w: unsupported goal subject type %q", ErrInvalidInput, *input.SubjectType)
	}
	if input.MaxRounds != nil && *input.MaxRounds <= 0 {
		return fmt.Errorf("%w: max_rounds must be positive", ErrInvalidInput)
	}
	if input.MaxTotalCost != nil {
		value, err := strconv.ParseFloat(*input.MaxTotalCost, 64)
		if err != nil || value < 0 {
			return fmt.Errorf("%w: max_total_cost must be a non-negative number", ErrInvalidInput)
		}
	}
	return nil
}

// Create inserts one goal and seeds its root problem node plus created event
// in a single transaction (baseline GoalService.create).
func (s *GoalStore) Create(ctx context.Context, input CreateGoalInput) (*GoalRecord, error) {
	if err := s.ready("create goal"); err != nil {
		return nil, err
	}
	if err := contextError("create goal", ctx); err != nil {
		return nil, err
	}
	if err := validateGoalCreateInput(&input); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create goal transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownGoalError("authorize create goal", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if input.ProjectID != nil {
		if _, err := s.goalProjectAccess(ctx, tx, *input.ProjectID, true); err != nil {
			return nil, mapKnownGoalError("authorize goal project", ctx, err)
		}
	}

	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, genErr := kernel.NewPrefixedID(kernel.NamespaceGoals)
		if genErr != nil {
			return nil, fmt.Errorf("workspace/store: generate goal id: %w", genErr)
		}
		id = generated.String()
	}

	var configArg any
	if input.Config != nil {
		encoded, encErr := encodeJSONObject(input.Config)
		if encErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, encErr)
		}
		configArg = encoded
	}
	now := s.now()
	rec, err := scanGoal(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goals (
			id, user_id, workspace_id, agent_id, project_id, title,
			requirement, max_rounds, max_total_cost, status, subject_type,
			subject_id, config, visibility, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb,
			$14, $15, $15
		)
		RETURNING %s`, goalColumns),
		id,
		s.userID,
		nullableStringArg(goalWorkspaceArg(s.workspaceID)),
		nullableStringArg(input.AgentID),
		nullableStringArg(input.ProjectID),
		input.Title,
		nullableStringArg(input.Requirement),
		nullableInt32Arg(input.MaxRounds),
		nullableStringArg(input.MaxTotalCost),
		input.Status,
		nullableStringArg(input.SubjectType),
		nullableStringArg(input.SubjectID),
		configArg,
		input.Visibility,
		now,
	))
	if err != nil {
		return nil, mapKnownGoalError("create goal", ctx, err)
	}

	problemDescription := input.ProblemDescription
	if problemDescription == nil {
		problemDescription = input.Requirement
	}
	createdByUser := s.userID
	problem, err := scanGoalNode(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_nodes (
			goal_id, kind, status, title, description, created_by_user_id,
			accessed_at, created_at, updated_at
		) VALUES ($1, 'problem', 'active', $2, $3, $4, $5, $5, $5)
		RETURNING %s`, goalNodeColumns),
		rec.ID,
		input.Title,
		nullableStringArg(problemDescription),
		createdByUser,
		now,
	))
	if err != nil {
		return nil, mapKnownGoalError("seed goal problem node", ctx, err)
	}
	actorID := s.userID
	if _, err := insertGoalEvent(ctx, tx, rec.ID, goalEventInput{
		EventType:  "created",
		EntityType: "node",
		EntityID:   problem.ID,
		ActorType:  "user",
		ActorID:    &actorID,
	}); err != nil {
		return nil, mapKnownGoalError("append goal node created event", ctx, err)
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create goal", ctx, err)
	}
	return rec, nil
}

// FindByID returns one visible live goal, or (nil, nil) when absent, trashed,
// hidden by visibility, or outside caller scope.
func (s *GoalStore) FindByID(ctx context.Context, id string) (*GoalRecord, error) {
	if err := s.ready("find goal"); err != nil {
		return nil, err
	}
	if err := contextError("find goal", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize find goal", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	rec, err := s.findGoalInScope(ctx, s.db, id)
	if err != nil {
		return nil, mapKnownGoalError("find goal", ctx, err)
	}
	return rec, nil
}

func (s *GoalStore) hasGoalUpdates(patch GoalUpdate) bool {
	return patch.Title.Set || patch.Requirement.Set || patch.AgentID.Set ||
		patch.ProjectID.Set || patch.MaxRounds.Set || patch.MaxTotalCost.Set ||
		patch.Config.Set || patch.Visibility.Set || patch.SubjectID.Set ||
		patch.SubjectType.Set
}

func (s *GoalStore) validateGoalUpdate(id string, patch *GoalUpdate) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: goal id is required", ErrInvalidInput)
	}
	if patch.Title.Set {
		title := strings.TrimSpace(patch.Title.Value)
		if title == "" {
			return fmt.Errorf("%w: goal title must not be empty", ErrInvalidInput)
		}
		if len([]rune(title)) > core.GoalTitleMaxLength {
			return fmt.Errorf("%w: goal title must be at most %d characters", ErrInvalidInput, core.GoalTitleMaxLength)
		}
		patch.Title = SetOptional(title)
	}
	if patch.Requirement.Set {
		patch.Requirement = SetOptional(trimOptionalString(patch.Requirement.Value))
	}
	if patch.AgentID.Set {
		patch.AgentID = SetOptional(trimOptionalString(patch.AgentID.Value))
	}
	if patch.ProjectID.Set {
		patch.ProjectID = SetOptional(trimOptionalString(patch.ProjectID.Value))
	}
	if patch.MaxRounds.Set && patch.MaxRounds.Value != nil && *patch.MaxRounds.Value <= 0 {
		return fmt.Errorf("%w: max_rounds must be positive", ErrInvalidInput)
	}
	if patch.MaxTotalCost.Set {
		patch.MaxTotalCost = SetOptional(trimOptionalString(patch.MaxTotalCost.Value))
		if patch.MaxTotalCost.Value != nil {
			value, err := strconv.ParseFloat(*patch.MaxTotalCost.Value, 64)
			if err != nil || value < 0 {
				return fmt.Errorf("%w: max_total_cost must be a non-negative number", ErrInvalidInput)
			}
		}
	}
	if patch.Visibility.Set && !core.IsGoalVisibility(patch.Visibility.Value) {
		return fmt.Errorf("%w: goal visibility must be private or public", ErrInvalidInput)
	}
	if patch.SubjectID.Set {
		patch.SubjectID = SetOptional(trimOptionalString(patch.SubjectID.Value))
	}
	if patch.SubjectType.Set && patch.SubjectType.Value != nil &&
		!core.IsGoalSubjectType(*patch.SubjectType.Value) {
		return fmt.Errorf("%w: unsupported goal subject type %q", ErrInvalidInput, *patch.SubjectType.Value)
	}
	return nil
}

// Update patches one visible manageable goal and mirrors the baseline title
// rename of the root problem node.
func (s *GoalStore) Update(ctx context.Context, id string, patch GoalUpdate) (*GoalRecord, error) {
	if err := s.ready("update goal"); err != nil {
		return nil, err
	}
	if err := contextError("update goal", ctx); err != nil {
		return nil, err
	}
	if err := s.validateGoalUpdate(id, &patch); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update goal transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownGoalError("authorize update goal", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	current, err := s.lockGoalInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for update", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal", ctx, s.requireGoalManageable(ctx, tx, current)); err != nil {
		return nil, err
	}
	if !s.hasGoalUpdates(patch) {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit update goal", ctx, err)
		}
		return current, nil
	}
	if patch.ProjectID.Set && patch.ProjectID.Value != nil {
		if _, err := s.goalProjectAccess(ctx, tx, *patch.ProjectID.Value, true); err != nil {
			return nil, mapKnownGoalError("authorize updated goal project", ctx, err)
		}
	}
	if patch.ProjectID.Set && patch.ProjectID.Value == nil && current.ProjectID != nil {
		// Clearing the project requires write access on the old project too.
		if _, err := s.goalProjectAccess(ctx, tx, *current.ProjectID, true); err != nil {
			return nil, mapKnownGoalError("authorize prior goal project", ctx, err)
		}
	}

	now := s.now()
	b := &goalSQLBuilder{}
	sets := []string{fmt.Sprintf("updated_at = %s", b.bind(now))}
	addTime := func(column string, value *time.Time) {
		if value == nil {
			sets = append(sets, column+" = NULL")
			return
		}
		sets = append(sets, fmt.Sprintf("%s = %s", column, b.bind(*value)))
	}
	if patch.Title.Set {
		sets = append(sets, fmt.Sprintf("title = %s", b.bind(patch.Title.Value)))
	}
	if patch.Requirement.Set {
		sets = append(sets, fmt.Sprintf("requirement = %s", b.bind(nullableStringArg(patch.Requirement.Value))))
	}
	if patch.AgentID.Set {
		sets = append(sets, fmt.Sprintf("agent_id = %s", b.bind(nullableStringArg(patch.AgentID.Value))))
	}
	if patch.ProjectID.Set {
		sets = append(sets, fmt.Sprintf("project_id = %s", b.bind(nullableStringArg(patch.ProjectID.Value))))
	}
	if patch.MaxRounds.Set {
		sets = append(sets, fmt.Sprintf("max_rounds = %s", b.bind(nullableInt32Arg(patch.MaxRounds.Value))))
	}
	if patch.MaxTotalCost.Set {
		sets = append(sets, fmt.Sprintf("max_total_cost = %s", b.bind(nullableStringArg(patch.MaxTotalCost.Value))))
	}
	if patch.Config.Set {
		if patch.Config.Value == nil {
			sets = append(sets, "config = NULL")
		} else {
			merged := core.MergeGoalConfig(current.Config, patch.Config.Value)
			encoded, encErr := encodeJSONObject(merged)
			if encErr != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidInput, encErr)
			}
			sets = append(sets, fmt.Sprintf("config = %s::jsonb", b.bind(encoded)))
		}
	}
	if patch.Visibility.Set {
		sets = append(sets, fmt.Sprintf("visibility = %s", b.bind(patch.Visibility.Value)))
	}
	if patch.SubjectID.Set {
		sets = append(sets, fmt.Sprintf("subject_id = %s", b.bind(nullableStringArg(patch.SubjectID.Value))))
	}
	if patch.SubjectType.Set {
		sets = append(sets, fmt.Sprintf("subject_type = %s", b.bind(nullableStringArg(patch.SubjectType.Value))))
	}
	_ = addTime
	idExpr := b.bind(id)
	rec, err := scanGoal(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goals SET %s
		WHERE id = %s
		RETURNING %s`, strings.Join(sets, ", "), idExpr, goalColumns),
		b.args...,
	))
	if err != nil {
		return nil, mapKnownGoalError("update goal", ctx, err)
	}
	actorID := s.userID
	if _, err := insertGoalEvent(ctx, tx, rec.ID, goalEventInput{
		EventType:  "updated",
		EntityType: "goal",
		EntityID:   rec.ID,
		ActorType:  "user",
		ActorID:    &actorID,
		Reason:     stringPtr("Goal updated"),
	}); err != nil {
		return nil, mapKnownGoalError("append goal updated event", ctx, err)
	}
	if patch.Title.Set && patch.Title.Value != current.Title {
		renamed, err := scanGoalNode(tx.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE goal_nodes SET title = $1, updated_at = $2
			WHERE goal_id = $3 AND kind = 'problem' AND title = $4
			RETURNING %s`, goalNodeColumns),
			patch.Title.Value, now, rec.ID, current.Title,
		))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, mapKnownGoalError("rename goal problem node", ctx, err)
		}
		if renamed != nil {
			if _, err := insertGoalEvent(ctx, tx, rec.ID, goalEventInput{
				EventType:  "updated",
				EntityType: "node",
				EntityID:   renamed.ID,
				ActorType:  "user",
				ActorID:    &actorID,
				Reason:     stringPtr("Goal renamed"),
			}); err != nil {
				return nil, mapKnownGoalError("append renamed node event", ctx, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update goal", ctx, err)
	}
	return rec, nil
}

// UpdateStatus applies a goal lifecycle transition (baseline
// GoalModel.updateStatus + GoalGraphModel.recordGoalStatus).
func (s *GoalStore) UpdateStatus(
	ctx context.Context,
	id string,
	status string,
	reason *string,
) (*GoalRecord, error) {
	if err := s.ready("update goal status"); err != nil {
		return nil, err
	}
	if err := contextError("update goal status", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: goal id is required", ErrInvalidInput)
	}
	if !core.IsGoalStatus(status) {
		return nil, fmt.Errorf("%w: unsupported goal status %q", ErrInvalidInput, status)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update goal status transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownGoalError("authorize update goal status", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	current, err := s.lockGoalInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for status update", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal status", ctx,
		s.requireGoalManageable(ctx, tx, current)); err != nil {
		return nil, err
	}
	if current.Status == status {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit update goal status", ctx, err)
		}
		return current, nil
	}
	if current.ArchivedAt != nil {
		return nil, fmt.Errorf("%w: %s", ErrGoalArchived, current.ID)
	}
	now := s.now()
	startedAt := current.StartedAt
	if status == "running" && startedAt == nil {
		startedAt = &now
	}
	var completedAt *time.Time
	if core.IsGoalTerminalStatus(status) {
		if current.CompletedAt != nil {
			completedAt = current.CompletedAt
		} else {
			completedAt = &now
		}
	}
	rec, err := scanGoal(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goals
		SET status = $1, started_at = $2, completed_at = $3, updated_at = $4
		WHERE id = $5
		RETURNING %s`, goalColumns),
		status,
		nullableTimeArg(startedAt),
		nullableTimeArg(completedAt),
		now,
		id,
	))
	if err != nil {
		return nil, mapKnownGoalError("update goal status", ctx, err)
	}
	actorID := s.userID
	eventReason := reason
	if eventReason == nil {
		eventReason = stringPtr(fmt.Sprintf("status %s → %s", current.Status, status))
	}
	if _, err := insertGoalEvent(ctx, tx, rec.ID, goalEventInput{
		EventType:  core.GoalEventTypeForStatus(current.Status, status),
		EntityType: "goal",
		EntityID:   rec.ID,
		ActorType:  "user",
		ActorID:    &actorID,
		Reason:     eventReason,
	}); err != nil {
		return nil, mapKnownGoalError("append goal status event", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update goal status", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one manageable goal; foreign keys cascade its graph,
// events, shares, subscriptions and trace.
func (s *GoalStore) Delete(ctx context.Context, id string) (bool, error) {
	if err := s.ready("delete goal"); err != nil {
		return false, err
	}
	if err := contextError("delete goal", ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete goal transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize delete goal", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	current, err := s.lockGoalInScope(ctx, tx, id)
	if err != nil {
		return false, mapKnownGoalError("lock goal for delete", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal delete", ctx,
		s.requireGoalManageable(ctx, tx, current)); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM goals WHERE id = $1`, current.ID); err != nil {
		return false, mapKnownGoalError("delete goal", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete goal", ctx, err)
	}
	return true, nil
}

// Archive stamps archived_at on a completed or canceled goal while preserving
// status (baseline GoalArchiveModel.archive).
func (s *GoalStore) Archive(ctx context.Context, id string) (*GoalRecord, error) {
	if err := s.ready("archive goal"); err != nil {
		return nil, err
	}
	if err := contextError("archive goal", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin archive goal transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize archive goal", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	current, err := s.lockGoalInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for archive", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal archive", ctx,
		s.requireGoalManageable(ctx, tx, current)); err != nil {
		return nil, err
	}
	if !core.IsGoalArchivableStatus(current.Status) {
		return nil, ErrGoalArchiveBlocked
	}
	now := s.now()
	rec, err := scanGoal(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goals
		SET archived_at = COALESCE(archived_at, $1), updated_at = $1
		WHERE id = $2
		RETURNING %s`, goalColumns),
		now, current.ID,
	))
	if err != nil {
		return nil, mapKnownGoalError("archive goal", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit archive goal", ctx, err)
	}
	return rec, nil
}

// Restore clears archived_at on one visible manageable goal.
func (s *GoalStore) Restore(ctx context.Context, id string) (*GoalRecord, error) {
	if err := s.ready("restore goal"); err != nil {
		return nil, err
	}
	if err := contextError("restore goal", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin restore goal transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize restore goal", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	current, err := s.lockGoalInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for restore", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal restore", ctx,
		s.requireGoalManageable(ctx, tx, current)); err != nil {
		return nil, err
	}
	now := s.now()
	rec, err := scanGoal(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goals
		SET archived_at = NULL, updated_at = $1
		WHERE id = $2
		RETURNING %s`, goalColumns),
		now, current.ID,
	))
	if err != nil {
		return nil, mapKnownGoalError("restore goal", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit restore goal", ctx, err)
	}
	return rec, nil
}

// List returns visible live goals that have a graph, with the baseline
// roll-up counts and newest-first paging.
func (s *GoalStore) List(ctx context.Context, params GoalListParams) (*GoalListResult, error) {
	if err := s.ready("list goals"); err != nil {
		return nil, err
	}
	if err := contextError("list goals", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize list goals", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	b := &goalSQLBuilder{}
	conditions := []string{
		s.goalOwnershipSQL(b, "g"),
		`EXISTS (SELECT 1 FROM goal_nodes gn WHERE gn.goal_id = g.id)`,
	}
	if params.Archived {
		conditions = append(conditions, "g.archived_at IS NOT NULL")
	} else {
		conditions = append(conditions, "g.archived_at IS NULL")
	}
	if agentID := trimOptionalString(params.AgentID); agentID != nil {
		conditions = append(conditions, "g.agent_id = "+b.bind(*agentID))
	}
	if projectID := trimOptionalString(params.ProjectID); projectID != nil {
		conditions = append(conditions, "g.project_id = "+b.bind(*projectID))
	}
	if topicID := trimOptionalString(params.TopicID); topicID != nil {
		conditions = append(conditions, "g.subject_type = 'topic' AND g.subject_id = "+b.bind(*topicID))
	}
	if len(params.Statuses) > 0 {
		placeholders := make([]string, 0, len(params.Statuses))
		for _, status := range params.Statuses {
			trimmed := strings.TrimSpace(status)
			if !core.IsGoalStatus(trimmed) {
				return nil, fmt.Errorf("%w: unsupported goal status %q", ErrInvalidInput, status)
			}
			placeholders = append(placeholders, b.bind(trimmed))
		}
		conditions = append(conditions, "g.status IN ("+strings.Join(placeholders, ", ")+")")
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM goals g WHERE "+where, b.args...,
	).Scan(&total); err != nil {
		return nil, mapKnownGoalError("count goals", ctx, err)
	}
	result := &GoalListResult{Items: make([]*GoalListSummary, 0), Total: total}
	if total == 0 {
		return result, nil
	}
	limit := params.Limit
	if limit == 0 {
		limit = core.GoalDefaultPageLimit
	}
	if limit < 0 || limit > core.GoalMaxPageLimit {
		return nil, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalidInput, core.GoalMaxPageLimit)
	}
	if params.Offset < 0 {
		return nil, fmt.Errorf("%w: offset must be non-negative", ErrInvalidInput)
	}
	orderBy := "g.created_at DESC, g.id DESC"
	if params.Archived {
		orderBy = "g.archived_at DESC, g.id DESC"
	}
	limitExpr := b.bind(limit)
	offsetExpr := b.bind(params.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goals g
		WHERE %s
		ORDER BY %s
		LIMIT %s OFFSET %s`,
		prefixColumns(goalColumns, "g"), where, orderBy, limitExpr, offsetExpr),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownGoalError("list goals", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	goals := make([]*GoalRecord, 0)
	ids := make([]string, 0)
	for rows.Next() {
		rec, scanErr := scanGoal(rows)
		if scanErr != nil {
			return nil, mapKnownGoalError("scan goal", ctx, scanErr)
		}
		goals = append(goals, rec)
		ids = append(ids, rec.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownGoalError("iterate goals", ctx, err)
	}
	stats, decisions, signedOff, err := s.goalListRollups(ctx, ids)
	if err != nil {
		return nil, mapKnownGoalError("load goal rollups", ctx, err)
	}
	runStats, err := s.goalListRunStats(ctx, ids)
	if err != nil {
		return nil, mapKnownGoalError("load goal run stats", ctx, err)
	}
	for _, goal := range goals {
		st := stats[goal.ID]
		runs := runStats[goal.ID]
		result.Items = append(result.Items, &GoalListSummary{
			Goal:             goal,
			FindingCount:     st.findingCount,
			PendingDecisions: decisions[goal.ID],
			SignedOff:        signedOff[goal.ID],
			TaskDone:         st.taskDone,
			TaskTotal:        st.taskTotal,
			TotalRunCost:     runs.cost,
			TotalRunDuration: runs.duration,
		})
	}
	return result, nil
}

type goalListStats struct {
	findingCount int64
	taskDone     int64
	taskTotal    int64
}

type goalRunStats struct {
	cost     float64
	duration float64
}

// goalTaskOwnershipSQL mirrors the workspace/user visibility ownership
// predicate used by the task aggregate, scoped to this goal store's actor.
func (s *GoalStore) goalTaskOwnershipSQL(b *goalSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	userArg := b.bind(s.userID)
	if s.workspaceID != "" {
		wsArg := b.bind(s.workspaceID)
		return fmt.Sprintf(
			"(%sworkspace_id = %s AND %sis_deleted IS NOT TRUE AND (%svisibility = 'public' OR %screated_by_user_id = %s))",
			prefix, wsArg, prefix, prefix, prefix, userArg,
		)
	}
	return fmt.Sprintf(
		"(%sworkspace_id IS NULL AND %sis_deleted IS NOT TRUE AND %screated_by_user_id = %s)",
		prefix, prefix, prefix, userArg,
	)
}

// goalListRunStats mirrors GoalModel.graphTaskRunStats: cost and run duration
// across every task dispatched by the graph's task nodes, including tasks
// those graph tasks spawned (recursive parent_task_id subtree), scoped by the
// task ownership predicate.
func (s *GoalStore) goalListRunStats(
	ctx context.Context,
	ids []string,
) (map[string]goalRunStats, error) {
	stats := make(map[string]goalRunStats)
	if len(ids) == 0 {
		return stats, nil
	}
	b := &goalSQLBuilder{}
	idsArg := b.bind(ids)
	rootOwnership := s.goalTaskOwnershipSQL(b, "tasks")
	childOwnership := s.goalTaskOwnershipSQL(b, "child")
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		WITH RECURSIVE task_tree AS (
			SELECT gn.goal_id AS goal_id, tasks.id AS task_id
			FROM goal_nodes gn
			JOIN tasks ON tasks.id = gn.task_id
			WHERE gn.goal_id = ANY(%s)
				AND gn.kind = 'task'
				AND %s
			UNION ALL
			SELECT task_tree.goal_id, child.id
			FROM tasks child
			JOIN task_tree ON child.parent_task_id = task_tree.task_id
			WHERE %s
		)
		SELECT
			task_tree.goal_id,
			COALESCE(SUM(topics.total_cost), 0)::float8,
			COALESCE(
				SUM(EXTRACT(EPOCH FROM (topics.completed_at - task_topics.created_at)) * 1000)
					FILTER (WHERE topics.completed_at IS NOT NULL),
				0)::float8
		FROM task_tree
		LEFT JOIN task_topics ON task_topics.task_id = task_tree.task_id
		LEFT JOIN topics ON topics.id = task_topics.topic_id
		GROUP BY task_tree.goal_id`, idsArg, rootOwnership, childOwnership), b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			goalID   string
			cost     float64
			duration float64
		)
		if err := rows.Scan(&goalID, &cost, &duration); err != nil {
			return nil, err
		}
		stats[goalID] = goalRunStats{cost: cost, duration: duration}
	}
	return stats, rows.Err()
}

func prefixColumns(columns, alias string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = alias + "." + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

func (s *GoalStore) goalListRollups(
	ctx context.Context,
	ids []string,
) (map[string]goalListStats, map[string]int64, map[string]bool, error) {
	stats := make(map[string]goalListStats)
	decisions := make(map[string]int64)
	signedOff := make(map[string]bool)
	if len(ids) == 0 {
		return stats, decisions, signedOff, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	inClause := strings.Join(placeholders, ", ")

	nodeRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT goal_id, kind, status, count(*)
		FROM goal_nodes
		WHERE goal_id IN (%s)
		GROUP BY goal_id, kind, status`, inClause), args...)
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { _ = nodeRows.Close() }()
	for nodeRows.Next() {
		var (
			goalID, kind, status string
			count                int64
		)
		if err := nodeRows.Scan(&goalID, &kind, &status, &count); err != nil {
			return nil, nil, nil, err
		}
		st := stats[goalID]
		if kind == "finding" {
			st.findingCount += count
		}
		if kind == "task" {
			st.taskTotal += count
			if core.IsGoalNodeTerminalStatus(status) {
				st.taskDone += count
			}
		}
		stats[goalID] = st
	}
	if err := nodeRows.Err(); err != nil {
		return nil, nil, nil, err
	}

	decisionRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT gn.goal_id, count(*)
		FROM goal_node_decisions d
		INNER JOIN goal_nodes gn ON d.node_id = gn.id
		WHERE gn.goal_id IN (%s) AND d.status = 'pending'
		GROUP BY gn.goal_id`, inClause), args...)
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { _ = decisionRows.Close() }()
	for decisionRows.Next() {
		var goalID string
		var count int64
		if err := decisionRows.Scan(&goalID, &count); err != nil {
			return nil, nil, nil, err
		}
		decisions[goalID] = count
	}
	if err := decisionRows.Err(); err != nil {
		return nil, nil, nil, err
	}

	signArgs := append([]any{core.GoalAcceptanceTaskTitle}, args...)
	signPlaceholders := make([]string, len(ids))
	for i := range ids {
		signPlaceholders[i] = fmt.Sprintf("$%d", i+2)
	}
	signRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT g.id FROM goals g
		WHERE g.id IN (%s) AND g.status = 'achieved'
			AND EXISTS (
				SELECT 1 FROM goal_nodes gn
				JOIN acceptances a
					ON a.subject_type = 'task' AND a.subject_id = gn.task_id
				WHERE gn.goal_id = g.id AND gn.kind = 'task'
					AND gn.title = $1 AND a.status = 'accepted'
			)`, strings.Join(signPlaceholders, ", ")), signArgs...)
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { _ = signRows.Close() }()
	for signRows.Next() {
		var goalID string
		if err := signRows.Scan(&goalID); err != nil {
			return nil, nil, nil, err
		}
		signedOff[goalID] = true
	}
	if err := signRows.Err(); err != nil {
		return nil, nil, nil, err
	}
	return stats, decisions, signedOff, nil
}

func stringPtr(value string) *string { return &value }
