package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// GoalHandler adapts the workspace GoalService RPCs to the app GoalService
// and PostgreSQL GoalStore. Actor and workspace scope come exclusively from
// the verified kernel.ActorContext injected by the edge authn layer; request
// messages never carry a caller identity.
type GoalHandler struct {
	db *sql.DB
}

var _ workspacev1connect.GoalServiceHandler = (*GoalHandler)(nil)

// NewGoalHandler builds a goal handler over the PostgreSQL pool.
func NewGoalHandler(db *sql.DB) *GoalHandler {
	return &GoalHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *GoalHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return workspacev1connect.NewGoalServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *GoalHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *GoalHandler) goalService() *workspaceapp.GoalService {
	return workspaceapp.NewGoalService(h.db)
}

func resolveGoalActor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func goalActor(actor *kernel.ActorContext) workspaceapp.Actor {
	if actor == nil {
		return workspaceapp.Actor{}
	}
	return workspaceapp.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

func optionalGoalActor(ctx context.Context) workspaceapp.Actor {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return workspaceapp.Actor{}
	}
	return goalActor(actor)
}

func requiredGoalID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", invalidArgument("goalId is required")
	}
	return id, nil
}

func encodeGoalEventCursor(cursor *store.GoalEventCursor) *string {
	if cursor == nil {
		return nil
	}
	encoded := cursor.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + cursor.ID
	return &encoded
}

func decodeGoalEventCursor(raw string) (*store.GoalEventCursor, error) {
	separator := strings.LastIndex(raw, "|")
	if separator <= 0 {
		return nil, invalidArgument("invalid events cursor")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, raw[:separator])
	if err != nil {
		return nil, invalidArgument("invalid events cursor")
	}
	id := raw[separator+1:]
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("invalid events cursor")
	}
	return &store.GoalEventCursor{CreatedAt: createdAt, ID: id}, nil
}

// CreateGoal creates a goal and seeds its root problem node.
func (h *GoalHandler) CreateGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateGoalRequest],
) (*connect.Response[workspacev1.CreateGoalResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := store.CreateGoalInput{
		AgentID:            copyString(msg.AgentId),
		ProjectID:          copyString(msg.ProjectId),
		Title:              msg.Title,
		Requirement:        copyString(msg.Requirement),
		ProblemDescription: copyString(msg.ProblemDescription),
		MaxRounds:          copyInt32(msg.MaxRounds),
		Config:             structFromProto(msg.Config),
		SubjectID:          copyString(msg.SubjectId),
	}
	if msg.MaxTotalCost != "" {
		cost := msg.MaxTotalCost
		input.MaxTotalCost = &cost
	}
	if msg.Status != nil {
		status, statusErr := goalStatusFromProto(*msg.Status, false)
		if statusErr != nil {
			return nil, statusErr
		}
		input.Status = status
	}
	if msg.Visibility != nil {
		visibility, visErr := goalVisibilityFromProto(*msg.Visibility, false)
		if visErr != nil {
			return nil, visErr
		}
		input.Visibility = visibility
	}
	if msg.SubjectType != nil {
		subjectType, subErr := goalSubjectTypeFromProto(*msg.SubjectType)
		if subErr != nil {
			return nil, subErr
		}
		input.SubjectType = &subjectType
	}
	rec, err := h.goalService().CreateGoal(ctx, goalActor(actor), input)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	goal, err := goalRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateGoalResponse{Goal: goal}), nil
}

// GetGoal returns one visible goal by id.
func (h *GoalHandler) GetGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.GetGoalRequest],
) (*connect.Response[workspacev1.GetGoalResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredGoalID(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().GetGoal(ctx, goalActor(actor), id)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("goal not found")
	}
	goal, err := goalRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetGoalResponse{Goal: goal}), nil
}

// ListGoals lists visible goals with filters and pagination.
func (h *GoalHandler) ListGoals(
	ctx context.Context,
	req *connect.Request[workspacev1.ListGoalsRequest],
) (*connect.Response[workspacev1.ListGoalsResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := store.GoalListParams{
		AgentID:   copyString(msg.AgentId),
		ProjectID: copyString(msg.ProjectId),
		TopicID:   copyString(msg.TopicId),
		Archived:  msg.Archived,
		Limit:     int(msg.Limit),
		Offset:    int(msg.Offset),
	}
	for _, status := range msg.Statuses {
		converted, statusErr := goalStatusFromProto(status, false)
		if statusErr != nil {
			return nil, statusErr
		}
		params.Statuses = append(params.Statuses, converted)
	}
	result, err := h.goalService().ListGoals(ctx, goalActor(actor), params)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	items := make([]*workspacev1.GoalListSummary, 0, len(result.Items))
	for _, item := range result.Items {
		converted, convErr := goalListSummaryToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&workspacev1.ListGoalsResponse{Items: items, Total: result.Total}), nil
}

// UpdateGoal patches one visible manageable goal.
func (h *GoalHandler) UpdateGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateGoalRequest],
) (*connect.Response[workspacev1.UpdateGoalResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id, err := requiredGoalID(msg.Id)
	if err != nil {
		return nil, err
	}
	patch := store.GoalUpdate{
		Requirement:  goalNullableStringPatch(msg.Requirement),
		AgentID:      goalNullableStringPatch(msg.AgentId),
		ProjectID:    goalNullableStringPatch(msg.ProjectId),
		MaxRounds:    goalNullableInt32Patch(msg.MaxRounds),
		MaxTotalCost: goalNullableStringPatch(msg.MaxTotalCost),
		Config:       goalNullableStructPatch(msg.Config),
		SubjectID:    goalNullableStringPatch(msg.SubjectId),
	}
	if msg.Title != nil {
		value := ""
		if msg.Title.Value != nil {
			value = *msg.Title.Value
		}
		patch.Title = store.SetOptional(value)
	}
	if msg.Visibility != nil {
		visibility, visErr := goalVisibilityFromProto(*msg.Visibility, false)
		if visErr != nil {
			return nil, visErr
		}
		patch.Visibility = store.SetOptional(visibility)
	}
	if msg.SubjectType != nil {
		subjectType, subErr := goalSubjectTypeFromProto(*msg.SubjectType)
		if subErr != nil {
			return nil, subErr
		}
		patch.SubjectType = store.SetOptional(&subjectType)
	}
	rec, err := h.goalService().UpdateGoal(ctx, goalActor(actor), id, patch)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	goal, err := goalRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateGoalResponse{Goal: goal}), nil
}

// UpdateGoalStatus applies a lifecycle status transition.
func (h *GoalHandler) UpdateGoalStatus(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateGoalStatusRequest],
) (*connect.Response[workspacev1.UpdateGoalStatusResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredGoalID(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	status, err := goalStatusFromProto(req.Msg.Status, false)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().UpdateGoalStatus(ctx, goalActor(actor), id, status, copyString(req.Msg.Reason))
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	goal, err := goalRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateGoalStatusResponse{Goal: goal}), nil
}

// DeleteGoal hard-deletes one manageable goal.
func (h *GoalHandler) DeleteGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteGoalRequest],
) (*connect.Response[workspacev1.DeleteGoalResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredGoalID(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	deleted, err := h.goalService().DeleteGoal(ctx, goalActor(actor), id)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteGoalResponse{Deleted: deleted}), nil
}

// ArchiveGoal archives a completed or canceled goal.
func (h *GoalHandler) ArchiveGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.ArchiveGoalRequest],
) (*connect.Response[workspacev1.ArchiveGoalResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredGoalID(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().ArchiveGoal(ctx, goalActor(actor), id)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	goal, err := goalRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ArchiveGoalResponse{Goal: goal}), nil
}

// RestoreGoal clears archived_at on one visible manageable goal.
func (h *GoalHandler) RestoreGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.RestoreGoalRequest],
) (*connect.Response[workspacev1.RestoreGoalResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredGoalID(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().RestoreGoal(ctx, goalActor(actor), id)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	goal, err := goalRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RestoreGoalResponse{Goal: goal}), nil
}

// GetGoalGraph returns the graph snapshot of one visible goal.
func (h *GoalHandler) GetGoalGraph(
	ctx context.Context,
	req *connect.Request[workspacev1.GetGoalGraphRequest],
) (*connect.Response[workspacev1.GetGoalGraphResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	graph, err := h.goalService().GetGraph(ctx, goalActor(actor), goalID)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	if graph == nil {
		return nil, notFoundError("goal not found")
	}
	converted, err := goalGraphToProto(graph)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetGoalGraphResponse{Graph: converted}), nil
}

// CreateGoalNode creates one graph node.
func (h *GoalHandler) CreateGoalNode(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateGoalNodeRequest],
) (*connect.Response[workspacev1.CreateGoalNodeResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	kind, err := goalNodeKindFromProto(msg.Kind)
	if err != nil {
		return nil, err
	}
	input := store.CreateGoalNodeInput{
		Kind:             kind,
		Title:            msg.Title,
		Description:      copyString(msg.Description),
		Priority:         copyInt32(msg.Priority),
		CreatedByAgentID: copyString(msg.CreatedByAgentId),
		ScopeID:          copyString(msg.ScopeId),
		QuestionID:       copyString(msg.QuestionId),
		Reason:           copyString(msg.Reason),
	}
	if msg.Status != nil {
		status, statusErr := goalNodeStatusFromProto(*msg.Status)
		if statusErr != nil {
			return nil, statusErr
		}
		input.Status = &status
	}
	if msg.Confidence != nil {
		formatted, confErr := core.FormatGoalConfidence(*msg.Confidence)
		if confErr != nil {
			return nil, invalidArgument(confErr.Error())
		}
		input.Confidence = &formatted
	}
	rec, err := h.goalService().CreateNode(ctx, goalActor(actor), goalID, input)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	node, err := goalNodeRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateGoalNodeResponse{Node: node}), nil
}

// UpdateGoalNode patches one graph node.
func (h *GoalHandler) UpdateGoalNode(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateGoalNodeRequest],
) (*connect.Response[workspacev1.UpdateGoalNodeResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	nodeID := strings.TrimSpace(msg.NodeId)
	if nodeID == "" {
		return nil, invalidArgument("nodeId is required")
	}
	patch := store.GoalNodeUpdate{
		Title:       goalNullableStringPatch(msg.Title),
		Description: goalNullableStringPatch(msg.Description),
		Priority:    goalNullableInt32Patch(msg.Priority),
		Confidence:  goalNullableStringPatch(msg.Confidence),
		TaskID:      goalNullableStringPatch(msg.TaskId),
		Reason:      copyString(msg.Reason),
	}
	if msg.Status != nil {
		status, statusErr := goalNodeStatusFromProto(*msg.Status)
		if statusErr != nil {
			return nil, statusErr
		}
		patch.Status = store.SetOptional(status)
	}
	rec, err := h.goalService().UpdateNode(ctx, goalActor(actor), goalID, nodeID, patch)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	node, err := goalNodeRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateGoalNodeResponse{Node: node}), nil
}

// DeleteGoalNode removes unbound nodes from a draft goal.
func (h *GoalHandler) DeleteGoalNode(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteGoalNodeRequest],
) (*connect.Response[workspacev1.DeleteGoalNodeResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	if len(req.Msg.NodeIds) == 0 {
		return nil, invalidArgument("nodeIds is required")
	}
	deleted, err := h.goalService().DeleteNodes(
		ctx, goalActor(actor), goalID, req.Msg.NodeIds, copyString(req.Msg.Reason))
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteGoalNodeResponse{Deleted: deleted}), nil
}

// CreateGoalEdge creates one directed edge.
func (h *GoalHandler) CreateGoalEdge(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateGoalEdgeRequest],
) (*connect.Response[workspacev1.CreateGoalEdgeResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.SourceNodeId) == "" || strings.TrimSpace(msg.TargetNodeId) == "" {
		return nil, invalidArgument("sourceNodeId and targetNodeId are required")
	}
	kind, err := goalEdgeKindFromProto(msg.Kind)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().CreateEdge(
		ctx, goalActor(actor), goalID, msg.SourceNodeId, msg.TargetNodeId, kind)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	edge, err := goalEdgeRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateGoalEdgeResponse{Edge: edge}), nil
}

// DeleteGoalEdge removes draft-only edges.
func (h *GoalHandler) DeleteGoalEdge(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteGoalEdgeRequest],
) (*connect.Response[workspacev1.DeleteGoalEdgeResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.SourceNodeId) == "" || strings.TrimSpace(msg.TargetNodeId) == "" {
		return nil, invalidArgument("sourceNodeId and targetNodeId are required")
	}
	var kind *string
	if msg.Kind != nil {
		converted, kindErr := goalEdgeKindFromProto(*msg.Kind)
		if kindErr != nil {
			return nil, kindErr
		}
		kind = &converted
	}
	ids, err := h.goalService().DeleteEdges(
		ctx, goalActor(actor), goalID, msg.SourceNodeId, msg.TargetNodeId, kind, copyString(msg.Reason))
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteGoalEdgeResponse{EdgeIds: ids}), nil
}

// AttachGoalNodeWorkVersion pins an immutable Work version to a node.
func (h *GoalHandler) AttachGoalNodeWorkVersion(
	ctx context.Context,
	req *connect.Request[workspacev1.AttachGoalNodeWorkVersionRequest],
) (*connect.Response[workspacev1.AttachGoalNodeWorkVersionResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.NodeId) == "" || strings.TrimSpace(msg.WorkVersionId) == "" {
		return nil, invalidArgument("nodeId and workVersionId are required")
	}
	relation, err := goalWorkVersionRelationFromProto(msg.Relation)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().AttachWorkVersion(
		ctx, goalActor(actor), goalID, msg.NodeId, msg.WorkVersionId, relation)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	link, err := goalWorkVersionLinkToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AttachGoalNodeWorkVersionResponse{Link: link}), nil
}

// CreateGoalDecision creates the decision of a decision node.
func (h *GoalHandler) CreateGoalDecision(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateGoalDecisionRequest],
) (*connect.Response[workspacev1.CreateGoalDecisionResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.NodeId) == "" {
		return nil, invalidArgument("nodeId is required")
	}
	authority, err := goalDecisionAuthorityFromProto(msg.Authority)
	if err != nil {
		return nil, err
	}
	input := store.CreateDecisionInput{
		Authority:            authority,
		Question:             msg.Question,
		Options:              jsonValueFromProto(msg.Options),
		RecommendedOptionID:  copyString(msg.RecommendedOptionId),
		RequestedUserID:      copyString(msg.RequestedUserId),
		RequestedProjectRole: copyString(msg.RequestedProjectRole),
	}
	rec, err := h.goalService().CreateDecision(ctx, goalActor(actor), goalID, msg.NodeId, input)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	decision, err := goalDecisionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateGoalDecisionResponse{Decision: decision}), nil
}

// ResolveGoalDecision resolves a pending decision.
func (h *GoalHandler) ResolveGoalDecision(
	ctx context.Context,
	req *connect.Request[workspacev1.ResolveGoalDecisionRequest],
) (*connect.Response[workspacev1.ResolveGoalDecisionResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.DecisionId) == "" || strings.TrimSpace(msg.OptionId) == "" {
		return nil, invalidArgument("decisionId and optionId are required")
	}
	rec, err := h.goalService().ResolveDecision(
		ctx, goalActor(actor), goalID, msg.DecisionId, msg.OptionId, copyString(msg.Resolution))
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	decision, err := goalDecisionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ResolveGoalDecisionResponse{Decision: decision}), nil
}

// CancelGoalDecision cancels a pending decision.
func (h *GoalHandler) CancelGoalDecision(
	ctx context.Context,
	req *connect.Request[workspacev1.CancelGoalDecisionRequest],
) (*connect.Response[workspacev1.CancelGoalDecisionResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.DecisionId) == "" {
		return nil, invalidArgument("decisionId is required")
	}
	rec, err := h.goalService().CancelDecision(
		ctx, goalActor(actor), goalID, msg.DecisionId, copyString(msg.Reason))
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	decision, err := goalDecisionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CancelGoalDecisionResponse{Decision: decision}), nil
}

// ListGoalEvents pages one visible goal's audit trail.
func (h *GoalHandler) ListGoalEvents(
	ctx context.Context,
	req *connect.Request[workspacev1.ListGoalEventsRequest],
) (*connect.Response[workspacev1.ListGoalEventsResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	options := store.GoalEventListOptions{Limit: msg.Limit}
	if msg.Cursor != nil {
		cursor, cursorErr := decodeGoalEventCursor(*msg.Cursor)
		if cursorErr != nil {
			return nil, cursorErr
		}
		options.Cursor = cursor
	}
	if msg.EntityType != nil {
		entityType, entityErr := goalEventEntityTypeFromProto(*msg.EntityType)
		if entityErr != nil {
			return nil, entityErr
		}
		options.EntityType = &entityType
	}
	if msg.EventType != nil {
		eventType, eventErr := goalEventTypeFromProto(*msg.EventType)
		if eventErr != nil {
			return nil, eventErr
		}
		options.EventType = &eventType
	}
	page, err := h.goalService().ListEvents(ctx, goalActor(actor), goalID, options)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	events := make([]*workspacev1.GoalEvent, 0, len(page.Events))
	for _, event := range page.Events {
		converted, convErr := goalEventRecordToProto(event)
		if convErr != nil {
			return nil, internalError()
		}
		events = append(events, converted)
	}
	return connect.NewResponse(&workspacev1.ListGoalEventsResponse{
		Events:     events,
		NextCursor: encodeGoalEventCursor(page.NextCursor),
	}), nil
}

// CreateGoalShare creates or returns a goal share.
func (h *GoalHandler) CreateGoalShare(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateGoalShareRequest],
) (*connect.Response[workspacev1.CreateGoalShareResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	visibility := ""
	if req.Msg.Visibility != nil {
		converted, visErr := goalShareVisibilityFromProto(*req.Msg.Visibility, false)
		if visErr != nil {
			return nil, visErr
		}
		visibility = converted
	}
	rec, err := h.goalService().CreateShare(ctx, goalActor(actor), goalID, visibility)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	share, err := goalShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateGoalShareResponse{Share: share}), nil
}

// GetGoalShare returns the share row of one manageable goal.
func (h *GoalHandler) GetGoalShare(
	ctx context.Context,
	req *connect.Request[workspacev1.GetGoalShareRequest],
) (*connect.Response[workspacev1.GetGoalShareResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().GetShare(ctx, goalActor(actor), goalID)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("goal share not found")
	}
	share, err := goalShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetGoalShareResponse{Share: share}), nil
}

// UpdateGoalShareVisibility changes a share's visibility.
func (h *GoalHandler) UpdateGoalShareVisibility(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateGoalShareVisibilityRequest],
) (*connect.Response[workspacev1.UpdateGoalShareVisibilityResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	visibility, err := goalShareVisibilityFromProto(req.Msg.Visibility, false)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().UpdateShareVisibility(ctx, goalActor(actor), goalID, visibility)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	share, err := goalShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateGoalShareVisibilityResponse{Share: share}), nil
}

// DeleteGoalShare deletes a manageable goal's share row.
func (h *GoalHandler) DeleteGoalShare(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteGoalShareRequest],
) (*connect.Response[workspacev1.DeleteGoalShareResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	deleted, err := h.goalService().DeleteShare(ctx, goalActor(actor), goalID)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteGoalShareResponse{Deleted: deleted}), nil
}

// GetSharedGoal resolves a share link for an optional authenticated caller.
func (h *GoalHandler) GetSharedGoal(
	ctx context.Context,
	req *connect.Request[workspacev1.GetSharedGoalRequest],
) (*connect.Response[workspacev1.GetSharedGoalResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	shareID := strings.TrimSpace(req.Msg.ShareId)
	if shareID == "" {
		return nil, invalidArgument("shareId is required")
	}
	view, err := h.goalService().GetSharedGoal(ctx, optionalGoalActor(ctx), shareID)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	if view == nil || view.Graph == nil {
		return nil, notFoundError("goal share not found")
	}
	graph, err := goalGraphToProto(view.Graph)
	if err != nil {
		return nil, internalError()
	}
	visibility, err := goalShareVisibilityToProto(view.Visibility)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetSharedGoalResponse{
		Shared: &workspacev1.SharedGoal{
			Graph:      graph,
			IsOwner:    view.IsOwner,
			Visibility: visibility,
			Redacted:   view.Redacted,
		},
	}), nil
}

// ListGoalSubscriptions lists one visible goal's subscriptions.
func (h *GoalHandler) ListGoalSubscriptions(
	ctx context.Context,
	req *connect.Request[workspacev1.ListGoalSubscriptionsRequest],
) (*connect.Response[workspacev1.ListGoalSubscriptionsResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	records, err := h.goalService().ListSubscriptions(ctx, goalActor(actor), goalID)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	items := make([]*workspacev1.GoalSubscription, 0, len(records))
	for _, record := range records {
		converted, convErr := goalSubscriptionRecordToProto(record)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&workspacev1.ListGoalSubscriptionsResponse{Items: items}), nil
}

// BindGoalSubscription creates one goal subscription.
func (h *GoalHandler) BindGoalSubscription(
	ctx context.Context,
	req *connect.Request[workspacev1.BindGoalSubscriptionRequest],
) (*connect.Response[workspacev1.BindGoalSubscriptionResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	goalID, err := requiredGoalID(msg.GoalId)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.WidgetId) == "" || strings.TrimSpace(msg.ConfirmedVersionId) == "" {
		return nil, invalidArgument("widgetId and confirmedVersionId are required")
	}
	rec, err := h.goalService().BindSubscription(ctx, goalActor(actor), store.BindGoalSubscriptionInput{
		GoalID:             goalID,
		WidgetID:           msg.WidgetId,
		MetricID:           copyString(msg.MetricId),
		ConfirmedVersionID: msg.ConfirmedVersionId,
		Binding:            structFromProto(msg.Binding),
		WakeCondition:      structFromProto(msg.WakeCondition),
		FreshnessPolicy:    structFromProto(msg.FreshnessPolicy),
	})
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	subscription, err := goalSubscriptionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.BindGoalSubscriptionResponse{Subscription: subscription}), nil
}

// UpdateGoalSubscription updates one subscription under its revision fence.
func (h *GoalHandler) UpdateGoalSubscription(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateGoalSubscriptionRequest],
) (*connect.Response[workspacev1.UpdateGoalSubscriptionResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.Id) == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.goalService().UpdateSubscription(ctx, goalActor(actor), store.UpdateGoalSubscriptionInput{
		ID:              msg.Id,
		BindingRevision: msg.BindingRevision,
		Enabled:         msg.Enabled,
		WakeCondition:   structFromProto(msg.WakeCondition),
		FreshnessPolicy: structFromProto(msg.FreshnessPolicy),
	})
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	subscription, err := goalSubscriptionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateGoalSubscriptionResponse{Subscription: subscription}), nil
}

// GetGoalTrace returns one visible goal's trace row.
func (h *GoalHandler) GetGoalTrace(
	ctx context.Context,
	req *connect.Request[workspacev1.GetGoalTraceRequest],
) (*connect.Response[workspacev1.GetGoalTraceResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	goalID, err := requiredGoalID(req.Msg.GoalId)
	if err != nil {
		return nil, err
	}
	rec, err := h.goalService().GetTrace(ctx, goalActor(actor), goalID)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("goal trace not found")
	}
	trace, err := goalTraceRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetGoalTraceResponse{Trace: trace}), nil
}

// ListGoalTraces lists visible goals' trace rows.
func (h *GoalHandler) ListGoalTraces(
	ctx context.Context,
	req *connect.Request[workspacev1.ListGoalTracesRequest],
) (*connect.Response[workspacev1.ListGoalTracesResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.goalService().ListTraces(ctx, goalActor(actor), req.Msg.Limit)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	items := make([]*workspacev1.GoalTrace, 0, len(records))
	for _, record := range records {
		converted, convErr := goalTraceRecordToProto(record)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&workspacev1.ListGoalTracesResponse{Items: items}), nil
}

// UpsertGoalTrace upserts one visible manageable goal's trace row.
func (h *GoalHandler) UpsertGoalTrace(
	ctx context.Context,
	req *connect.Request[workspacev1.UpsertGoalTraceRequest],
) (*connect.Response[workspacev1.UpsertGoalTraceResponse], error) {
	actor, err := resolveGoalActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil || req.Msg.Trace == nil {
		return nil, invalidArgument("trace is required")
	}
	trace := req.Msg.Trace
	goalID, err := requiredGoalID(trace.GoalId)
	if err != nil {
		return nil, err
	}
	startedAt, err := timestampFromProto(trace.StartedAt)
	if err != nil {
		return nil, invalidArgument("invalid started_at")
	}
	completedAt, err := timestampFromProto(trace.CompletedAt)
	if err != nil {
		return nil, invalidArgument("invalid completed_at")
	}
	input := store.UpsertGoalTraceInput{
		GoalID:            goalID,
		TraceS3Key:        copyString(trace.TraceS3Key),
		StartedAt:         startedAt,
		CompletedAt:       completedAt,
		FinalStatus:       copyString(trace.FinalStatus),
		AdvancesTotal:     copyInt32(trace.AdvancesTotal),
		TicksTotal:        copyInt32(trace.TicksTotal),
		AdvancesByTrigger: structFromProto(trace.AdvancesByTrigger),
		AdvancesByOutcome: structFromProto(trace.AdvancesByOutcome),
		TicksByBranch:     structFromProto(trace.TicksByBranch),
		TotalCost:         copyString(trace.TotalCost),
		WorkOperations:    copyInt32(trace.WorkOperations),
		NodesTotal:        copyInt32(trace.NodesTotal),
		WorkResolved:      copyInt32(trace.WorkResolved),
		WorkRetired:       copyInt32(trace.WorkRetired),
		FindingsTotal:     copyInt32(trace.FindingsTotal),
		GatesOpened:       copyInt32(trace.GatesOpened),
		GatesResolved:     copyInt32(trace.GatesResolved),
		HumanWaitingMs:    copyInt32(trace.HumanWaitingMs),
	}
	rec, err := h.goalService().UpsertTrace(ctx, goalActor(actor), input)
	if err != nil {
		return nil, mapGoalStoreError(err)
	}
	converted, err := goalTraceRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpsertGoalTraceResponse{Trace: converted}), nil
}
