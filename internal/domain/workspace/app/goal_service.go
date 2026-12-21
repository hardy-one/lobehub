package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// GoalServiceOption customizes a GoalService.
type GoalServiceOption func(*GoalService)

// WithGoalClock overrides the clock used by goal store writes.
func WithGoalClock(now func() time.Time) GoalServiceOption {
	return func(s *GoalService) {
		if now != nil {
			s.now = now
		}
	}
}

// GoalService orchestrates the workspace goal aggregate over the PostgreSQL
// GoalStore. Actor and workspace scope come from verified
// kernel.ActorContext through the API adapter; request payloads never carry a
// caller identity. The store owns transaction boundaries and row-level
// ownership/visibility checks.
type GoalService struct {
	db  *sql.DB
	now func() time.Time
}

// NewGoalService builds the goal service over db.
func NewGoalService(db *sql.DB, opts ...GoalServiceOption) *GoalService {
	s := &GoalService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *GoalService) goalStore(actor Actor) *store.GoalStore {
	return store.NewGoalStore(s.db, store.GoalStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: taskWorkspaceOption(actor),
		Clock:       s.now,
	})
}

func validateGoalActor(actor Actor) error {
	if strings.TrimSpace(actor.UserID) == "" {
		return fmt.Errorf("%w: user id is required", store.ErrInvalidInput)
	}
	return nil
}

// CreateGoal creates a goal and seeds its root problem node.
func (s *GoalService) CreateGoal(
	ctx context.Context,
	actor Actor,
	input store.CreateGoalInput,
) (*store.GoalRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).Create(ctx, input)
}

// GetGoal returns one visible goal by id.
func (s *GoalService) GetGoal(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.GoalRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).FindByID(ctx, id)
}

// ListGoals lists visible goals with filters and pagination.
func (s *GoalService) ListGoals(
	ctx context.Context,
	actor Actor,
	params store.GoalListParams,
) (*store.GoalListResult, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	limit, offset, err := core.NormalizeGoalPage(int32(params.Limit), int32(params.Offset))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", store.ErrInvalidInput, err)
	}
	params.Limit = limit
	params.Offset = offset
	for _, status := range params.Statuses {
		if !core.IsGoalStatus(strings.TrimSpace(status)) {
			return nil, fmt.Errorf("%w: unsupported goal status %q", store.ErrInvalidInput, status)
		}
	}
	return s.goalStore(actor).List(ctx, params)
}

// UpdateGoal patches one visible manageable goal.
func (s *GoalService) UpdateGoal(
	ctx context.Context,
	actor Actor,
	id string,
	patch store.GoalUpdate,
) (*store.GoalRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).Update(ctx, id, patch)
}

// UpdateGoalStatus applies a lifecycle status transition.
func (s *GoalService) UpdateGoalStatus(
	ctx context.Context,
	actor Actor,
	id string,
	status string,
	reason *string,
) (*store.GoalRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).UpdateStatus(ctx, id, status, reason)
}

// DeleteGoal hard-deletes one manageable goal.
func (s *GoalService) DeleteGoal(ctx context.Context, actor Actor, id string) (bool, error) {
	if err := validateGoalActor(actor); err != nil {
		return false, err
	}
	return s.goalStore(actor).Delete(ctx, id)
}

// ArchiveGoal archives a completed or canceled goal.
func (s *GoalService) ArchiveGoal(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.GoalRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).Archive(ctx, id)
}

// RestoreGoal clears archived_at on one visible manageable goal.
func (s *GoalService) RestoreGoal(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.GoalRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).Restore(ctx, id)
}

// GetGraph returns one visible goal's graph snapshot.
func (s *GoalService) GetGraph(
	ctx context.Context,
	actor Actor,
	goalID string,
) (*store.GoalGraphSnapshot, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).GetGraph(ctx, goalID)
}

// CreateNode creates one graph node (with optional seeded edges).
func (s *GoalService) CreateNode(
	ctx context.Context,
	actor Actor,
	goalID string,
	input store.CreateGoalNodeInput,
) (*store.GoalNodeRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).CreateNode(ctx, goalID, input)
}

// UpdateNode patches one graph node.
func (s *GoalService) UpdateNode(
	ctx context.Context,
	actor Actor,
	goalID string,
	nodeID string,
	patch store.GoalNodeUpdate,
) (*store.GoalNodeRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).UpdateNode(ctx, goalID, nodeID, patch)
}

// DeleteNodes removes unbound nodes from a draft goal.
func (s *GoalService) DeleteNodes(
	ctx context.Context,
	actor Actor,
	goalID string,
	nodeIDs []string,
	reason *string,
) (int64, error) {
	if err := validateGoalActor(actor); err != nil {
		return 0, err
	}
	return s.goalStore(actor).DeleteNodes(ctx, goalID, nodeIDs, reason)
}

// CreateEdge creates one directed edge between two graph nodes.
func (s *GoalService) CreateEdge(
	ctx context.Context,
	actor Actor,
	goalID string,
	sourceNodeID string,
	targetNodeID string,
	kind string,
) (*store.GoalEdgeRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).CreateEdge(ctx, goalID, sourceNodeID, targetNodeID, kind)
}

// DeleteEdges removes draft-only edges.
func (s *GoalService) DeleteEdges(
	ctx context.Context,
	actor Actor,
	goalID string,
	sourceNodeID string,
	targetNodeID string,
	kind *string,
	reason *string,
) ([]string, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).DeleteEdges(ctx, goalID, sourceNodeID, targetNodeID, kind, reason)
}

// AttachWorkVersion pins an immutable Work version to a node.
func (s *GoalService) AttachWorkVersion(
	ctx context.Context,
	actor Actor,
	goalID string,
	nodeID string,
	workVersionID string,
	relation string,
) (*store.GoalWorkVersionLinkRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).AttachWorkVersion(ctx, goalID, nodeID, workVersionID, relation)
}

// CreateDecision creates the decision row of a decision node.
func (s *GoalService) CreateDecision(
	ctx context.Context,
	actor Actor,
	goalID string,
	nodeID string,
	input store.CreateDecisionInput,
) (*store.GoalDecisionRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).CreateDecision(ctx, goalID, nodeID, input)
}

// ResolveDecision resolves a pending decision.
func (s *GoalService) ResolveDecision(
	ctx context.Context,
	actor Actor,
	goalID string,
	decisionID string,
	optionID string,
	resolution *string,
) (*store.GoalDecisionRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).ResolveDecision(ctx, goalID, decisionID, optionID, resolution)
}

// CancelDecision cancels a pending decision and retires its node.
func (s *GoalService) CancelDecision(
	ctx context.Context,
	actor Actor,
	goalID string,
	decisionID string,
	reason *string,
) (*store.GoalDecisionRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).CancelDecision(ctx, goalID, decisionID, reason)
}

// ListEvents lists one visible goal's audit trail page.
func (s *GoalService) ListEvents(
	ctx context.Context,
	actor Actor,
	goalID string,
	options store.GoalEventListOptions,
) (*store.GoalEventPage, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).ListEvents(ctx, goalID, options)
}

// CreateShare creates or returns a goal share with the requested visibility.
func (s *GoalService) CreateShare(
	ctx context.Context,
	actor Actor,
	goalID string,
	visibility string,
) (*store.GoalShareRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).CreateShare(ctx, goalID, visibility)
}

// GetShare returns the share row of one manageable goal.
func (s *GoalService) GetShare(
	ctx context.Context,
	actor Actor,
	goalID string,
) (*store.GoalShareRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).GetShareByGoal(ctx, goalID)
}

// UpdateShareVisibility changes a share's visibility.
func (s *GoalService) UpdateShareVisibility(
	ctx context.Context,
	actor Actor,
	goalID string,
	visibility string,
) (*store.GoalShareRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).UpdateShareVisibility(ctx, goalID, visibility)
}

// DeleteShare deletes a manageable goal's share row.
func (s *GoalService) DeleteShare(
	ctx context.Context,
	actor Actor,
	goalID string,
) (bool, error) {
	if err := validateGoalActor(actor); err != nil {
		return false, err
	}
	return s.goalStore(actor).DeleteShareByGoal(ctx, goalID)
}

// GetSharedGoal resolves a share link for an optional authenticated caller.
func (s *GoalService) GetSharedGoal(
	ctx context.Context,
	actor Actor,
	shareID string,
) (*store.SharedGoalView, error) {
	storeActor := actor
	storeActor.WorkspaceID = ""
	return s.goalStore(storeActor).GetSharedGoal(ctx, shareID, strings.TrimSpace(actor.UserID))
}

// ListSubscriptions lists one visible goal's subscriptions.
func (s *GoalService) ListSubscriptions(
	ctx context.Context,
	actor Actor,
	goalID string,
) ([]*store.GoalSubscriptionRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).ListSubscriptions(ctx, goalID)
}

// BindSubscription creates one goal subscription.
func (s *GoalService) BindSubscription(
	ctx context.Context,
	actor Actor,
	input store.BindGoalSubscriptionInput,
) (*store.GoalSubscriptionRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).BindSubscription(ctx, input)
}

// UpdateSubscription updates one subscription under its revision fence.
func (s *GoalService) UpdateSubscription(
	ctx context.Context,
	actor Actor,
	input store.UpdateGoalSubscriptionInput,
) (*store.GoalSubscriptionRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).UpdateSubscription(ctx, input)
}

// GetTrace returns one visible goal's trace row.
func (s *GoalService) GetTrace(
	ctx context.Context,
	actor Actor,
	goalID string,
) (*store.GoalTraceRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).GetTrace(ctx, goalID)
}

// ListTraces lists visible goals' trace rows.
func (s *GoalService) ListTraces(
	ctx context.Context,
	actor Actor,
	limit int32,
) ([]*store.GoalTraceRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).ListTraces(ctx, limit)
}

// UpsertTrace writes one visible manageable goal's trace row.
func (s *GoalService) UpsertTrace(
	ctx context.Context,
	actor Actor,
	input store.UpsertGoalTraceInput,
) (*store.GoalTraceRecord, error) {
	if err := validateGoalActor(actor); err != nil {
		return nil, err
	}
	return s.goalStore(actor).UpsertTrace(ctx, input)
}
