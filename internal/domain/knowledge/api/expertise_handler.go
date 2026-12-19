package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ExpertiseHandler adapts the knowledge ExpertiseService RPCs to the
// PostgreSQL expertise stores through the app orchestration service. Actor and
// workspace scope come exclusively from the verified kernel.ActorContext
// injected by the edge authn layer; request messages never carry identity. A
// new scoped set of stores is constructed for every request.
type ExpertiseHandler struct {
	db  *sql.DB
	now func() time.Time
}

var _ knowledgev1connect.ExpertiseServiceHandler = (*ExpertiseHandler)(nil)

// NewExpertiseHandler builds a handler over the PostgreSQL pool.
func NewExpertiseHandler(db *sql.DB) *ExpertiseHandler {
	return &ExpertiseHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for the service.
func (h *ExpertiseHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewExpertiseServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ExpertiseHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ExpertiseHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *ExpertiseHandler) requestService(actor *kernel.ActorContext) *app.ExpertiseService {
	opts := store.ExpertiseStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
		Clock:       h.now,
	}
	return app.NewExpertiseService(
		store.NewExpertiseDomainStore(h.db, opts),
		store.NewExpertiseLessonStore(h.db, opts),
		store.NewExpertiseMetricsStore(h.db, opts),
	)
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func requireExpertiseID(message, value string) error {
	if strings.TrimSpace(value) == "" {
		return invalidArgument(message + " is required")
	}
	return nil
}

// ListByAgent returns the L0 growth portrait for one authorized agent.
func (h *ExpertiseHandler) ListByAgent(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListByAgentRequest],
) (*connect.Response[knowledgev1.ListByAgentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("agent_id", req.Msg.GetAgentId()); err != nil {
		return nil, err
	}
	portrait, err := h.requestService(actor).ListByAgent(ctx, req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	response, mapErr := mapExpertisePortrait(portrait)
	if mapErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(response), nil
}

// GetDomain returns the L1 detail of one visible anchored domain.
func (h *ExpertiseHandler) GetDomain(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetDomainRequest],
) (*connect.Response[knowledgev1.GetDomainResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("domain_id", req.Msg.GetDomainId()); err != nil {
		return nil, err
	}
	detail, err := h.requestService(actor).GetDomain(ctx, req.Msg.GetDomainId())
	if err != nil {
		return nil, mapAppError(err)
	}
	response, mapErr := mapExpertiseDomainDetail(detail)
	if mapErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(response), nil
}

// ListLessons lists active lessons of a visible domain.
func (h *ExpertiseHandler) ListLessons(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListLessonsRequest],
) (*connect.Response[knowledgev1.ListLessonsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("domain_id", req.Msg.GetDomainId()); err != nil {
		return nil, err
	}
	lessons, err := h.requestService(actor).ListLessons(
		ctx, req.Msg.GetDomainId(), cloneStringPtr(req.Msg.Layer), cloneStringPtr(req.Msg.Search),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.ExpertiseLessonWithTier, 0, len(lessons))
	for _, lesson := range lessons {
		mapped, mapErr := mapExpertiseLessonWithTier(lesson)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.ListLessonsResponse{Lessons: items}), nil
}

// GetLesson returns one visible lesson with its recent hits.
func (h *ExpertiseHandler) GetLesson(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetLessonRequest],
) (*connect.Response[knowledgev1.GetLessonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("lesson_id", req.Msg.GetLessonId()); err != nil {
		return nil, err
	}
	detail, err := h.requestService(actor).GetLesson(ctx, req.Msg.GetLessonId())
	if err != nil {
		return nil, mapAppError(err)
	}
	lesson, mapErr := mapExpertiseLessonValue(detail.Lesson)
	if mapErr != nil {
		return nil, internalError()
	}
	hits := make([]*knowledgev1.ExpertiseLessonHit, 0, len(detail.Hits))
	for _, hit := range detail.Hits {
		hits = append(hits, mapExpertiseLessonHit(hit))
	}
	return connect.NewResponse(&knowledgev1.GetLessonResponse{Lesson: lesson, Hits: hits}), nil
}

// ListRules lists rule groups and the undistilled rejection backlog.
func (h *ExpertiseHandler) ListRules(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListRulesRequest],
) (*connect.Response[knowledgev1.ListRulesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	result, err := h.requestService(actor).ListRules(ctx)
	if err != nil {
		return nil, mapAppError(err)
	}
	response, mapErr := mapExpertiseRules(result)
	if mapErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(response), nil
}

// RuleSources returns lineage hits backing one lesson.
func (h *ExpertiseHandler) RuleSources(
	ctx context.Context,
	req *connect.Request[knowledgev1.RuleSourcesRequest],
) (*connect.Response[knowledgev1.RuleSourcesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("lesson_id", req.Msg.GetLessonId()); err != nil {
		return nil, err
	}
	limit := 0
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 0 {
			return nil, invalidArgument("limit must be non-negative")
		}
		limit = int(*req.Msg.Limit)
	}
	sources, err := h.requestService(actor).RuleSources(ctx, req.Msg.GetLessonId(), limit)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.ExpertiseLessonSource, 0, len(sources))
	for _, source := range sources {
		items = append(items, mapExpertiseLessonSource(source))
	}
	return connect.NewResponse(&knowledgev1.RuleSourcesResponse{Sources: items}), nil
}

// RuleRevisions returns the edit history of one lesson.
func (h *ExpertiseHandler) RuleRevisions(
	ctx context.Context,
	req *connect.Request[knowledgev1.RuleRevisionsRequest],
) (*connect.Response[knowledgev1.RuleRevisionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("lesson_id", req.Msg.GetLessonId()); err != nil {
		return nil, err
	}
	limit := 0
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 0 {
			return nil, invalidArgument("limit must be non-negative")
		}
		limit = int(*req.Msg.Limit)
	}
	revisions, err := h.requestService(actor).RuleRevisions(ctx, req.Msg.GetLessonId(), limit)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.ExpertiseLessonRevisionView, 0, len(revisions))
	for _, revision := range revisions {
		items = append(items, mapExpertiseLessonRevisionView(revision))
	}
	return connect.NewResponse(&knowledgev1.RuleRevisionsResponse{Revisions: items}), nil
}

// CreateRule creates one hand-written rule.
func (h *ExpertiseHandler) CreateRule(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateRuleRequest],
) (*connect.Response[knowledgev1.CreateRuleResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("domain_id", msg.GetDomainId()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.GetTitle()) == "" {
		return nil, invalidArgument("title is required")
	}
	result, err := h.requestService(actor).CreateRule(ctx, store.CreateRuleInput{
		DomainID:      msg.GetDomainId(),
		Title:         msg.GetTitle(),
		Why:           msg.GetWhy(),
		How:           msg.GetHow(),
		Limits:        msg.GetLimits(),
		Enforcement:   cloneStringPtr(msg.Enforcement),
		Direction:     cloneStringPtr(msg.Direction),
		Compilability: cloneStringPtr(msg.Compilability),
		OriginRunID:   cloneStringPtr(msg.OriginRunId),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.CreateRuleResponse{Id: result.ID, Code: result.Code}), nil
}

// UpdateRule applies field-level rule edits.
func (h *ExpertiseHandler) UpdateRule(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateRuleRequest],
) (*connect.Response[knowledgev1.UpdateRuleResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("lesson_id", msg.GetLessonId()); err != nil {
		return nil, err
	}
	patch := core.ExpertiseRuleUpdatePatch{
		Title:         cloneStringPtr(msg.Title),
		Enforcement:   cloneStringPtr(msg.Enforcement),
		Direction:     cloneStringPtr(msg.Direction),
		Compilability: cloneStringPtr(msg.Compilability),
		ReasonKind:    cloneStringPtr(msg.ReasonKind),
	}
	if msg.Sections != nil {
		patch.Sections = &core.ExpertiseRuleSectionPatch{
			Rule:   cloneStringPtr(msg.Sections.Rule),
			Why:    cloneStringPtr(msg.Sections.Why),
			How:    cloneStringPtr(msg.Sections.How),
			Limits: cloneStringPtr(msg.Sections.Limits),
		}
	}
	result, err := h.requestService(actor).UpdateRule(ctx, msg.GetLessonId(), patch)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateRuleResponse{
		Id:       result.ID,
		Revision: int32(result.Revision),
	}), nil
}

// ReorderRule reorders one active rule inside its group.
func (h *ExpertiseHandler) ReorderRule(
	ctx context.Context,
	req *connect.Request[knowledgev1.ReorderRuleRequest],
) (*connect.Response[knowledgev1.ReorderRuleResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("domain_id", msg.GetDomainId()); err != nil {
		return nil, err
	}
	if err := requireExpertiseID("lesson_id", msg.GetLessonId()); err != nil {
		return nil, err
	}
	result, err := h.requestService(actor).ReorderRule(
		ctx, msg.GetDomainId(), msg.GetLessonId(), cloneStringPtr(msg.BeforeId),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.ReorderRuleResponse{
		DomainId: result.DomainID,
		Order:    result.Order,
	}), nil
}

// MoveRule files one rule under another group of the same reach.
func (h *ExpertiseHandler) MoveRule(
	ctx context.Context,
	req *connect.Request[knowledgev1.MoveRuleRequest],
) (*connect.Response[knowledgev1.MoveRuleResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("lesson_id", msg.GetLessonId()); err != nil {
		return nil, err
	}
	if err := requireExpertiseID("domain_id", msg.GetDomainId()); err != nil {
		return nil, err
	}
	result, err := h.requestService(actor).MoveRule(ctx, msg.GetLessonId(), msg.GetDomainId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.MoveRuleResponse{
		Id:       result.ID,
		DomainId: result.DomainID,
	}), nil
}

// MergeRules folds one active rule into another of the same reach.
func (h *ExpertiseHandler) MergeRules(
	ctx context.Context,
	req *connect.Request[knowledgev1.MergeRulesRequest],
) (*connect.Response[knowledgev1.MergeRulesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("from_id", msg.GetFromId()); err != nil {
		return nil, err
	}
	if err := requireExpertiseID("into_id", msg.GetIntoId()); err != nil {
		return nil, err
	}
	result, err := h.requestService(actor).MergeRules(ctx, msg.GetFromId(), msg.GetIntoId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.MergeRulesResponse{
		FromId:   result.FromID,
		IntoId:   result.IntoID,
		Revision: int32(result.Revision),
	}), nil
}

// RestoreLesson restores one retired rule.
func (h *ExpertiseHandler) RestoreLesson(
	ctx context.Context,
	req *connect.Request[knowledgev1.RestoreLessonRequest],
) (*connect.Response[knowledgev1.RestoreLessonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("lesson_id", req.Msg.GetLessonId()); err != nil {
		return nil, err
	}
	if err := h.requestService(actor).RestoreLesson(ctx, req.Msg.GetLessonId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.RestoreLessonResponse{Id: req.Msg.GetLessonId()}), nil
}

// RetireLesson retires one visible lesson.
func (h *ExpertiseHandler) RetireLesson(
	ctx context.Context,
	req *connect.Request[knowledgev1.RetireLessonRequest],
) (*connect.Response[knowledgev1.RetireLessonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("lesson_id", req.Msg.GetLessonId()); err != nil {
		return nil, err
	}
	if err := h.requestService(actor).RetireLesson(ctx, req.Msg.GetLessonId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.RetireLessonResponse{Id: req.Msg.GetLessonId()}), nil
}

// TeachLesson stores a directly taught lesson.
func (h *ExpertiseHandler) TeachLesson(
	ctx context.Context,
	req *connect.Request[knowledgev1.TeachLessonRequest],
) (*connect.Response[knowledgev1.TeachLessonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("domain_id", msg.GetDomainId()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.GetText()) == "" {
		return nil, invalidArgument("text is required")
	}
	result, err := h.requestService(actor).TeachLesson(ctx, store.TeachLessonInput{
		DomainID: msg.GetDomainId(),
		Text:     msg.GetText(),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.TeachLessonResponse{Id: result.ID, Code: result.Code}), nil
}

// ReviseLesson records a conversational correction as a new revision.
func (h *ExpertiseHandler) ReviseLesson(
	ctx context.Context,
	req *connect.Request[knowledgev1.ReviseLessonRequest],
) (*connect.Response[knowledgev1.ReviseLessonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("lesson_id", msg.GetLessonId()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.GetText()) == "" {
		return nil, invalidArgument("text is required")
	}
	result, err := h.requestService(actor).ReviseLesson(ctx, msg.GetLessonId(), msg.GetText())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.ReviseLessonResponse{
		Id:       result.ID,
		Revision: int32(result.Revision),
	}), nil
}

// SetHitDecision sets or clears a person's verdict on one hit.
func (h *ExpertiseHandler) SetHitDecision(
	ctx context.Context,
	req *connect.Request[knowledgev1.SetHitDecisionRequest],
) (*connect.Response[knowledgev1.SetHitDecisionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("hit_id", msg.GetHitId()); err != nil {
		return nil, err
	}
	var decision *string
	if msg.Clear {
		if msg.Decision != nil {
			return nil, invalidArgument("decision and clear are mutually exclusive")
		}
	} else {
		if msg.Decision == nil {
			return nil, invalidArgument("decision is required unless clear is set")
		}
		var value string
		switch *msg.Decision {
		case knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_AGREE:
			value = "agree"
		case knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_REJECT:
			value = "reject"
		case knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_INCIDENT:
			value = "incident"
		default:
			return nil, invalidArgument("decision must be agree, reject or incident")
		}
		decision = &value
	}
	result, err := h.requestService(actor).SetHitDecision(ctx, msg.GetHitId(), decision)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.SetHitDecisionResponse{
		Id:             result.ID,
		UserDecision:   optionalStringPtr(result.UserDecision),
		UserDecisionAt: expertiseTimestampPtr(result.UserDecisionAt),
	}), nil
}

// CreateRuleGroup opens a reviewer rule group mounted on the caller.
func (h *ExpertiseHandler) CreateRuleGroup(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateRuleGroupRequest],
) (*connect.Response[knowledgev1.CreateRuleGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetTitle()) == "" {
		return nil, invalidArgument("title is required")
	}
	if strings.TrimSpace(msg.GetGate()) == "" {
		return nil, invalidArgument("gate is required")
	}
	id, err := h.requestService(actor).CreateRuleGroup(
		ctx, msg.GetTitle(), msg.GetGate(), msg.GetOutOfScope(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.CreateRuleGroupResponse{Id: id}), nil
}

// UpdateRuleGroup renames a group or rewrites its gate/exclusion.
func (h *ExpertiseHandler) UpdateRuleGroup(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateRuleGroupRequest],
) (*connect.Response[knowledgev1.UpdateRuleGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("domain_id", msg.GetDomainId()); err != nil {
		return nil, err
	}
	patch := store.ExpertiseDomainPatch{
		Title: cloneStringPtr(msg.Title),
		Gate:  cloneStringPtr(msg.Gate),
	}
	if msg.OutOfScope != nil {
		patch.OutOfScope = store.SetOptional(msg.OutOfScope)
	}
	if err := h.requestService(actor).UpdateRuleGroup(ctx, msg.GetDomainId(), patch); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateRuleGroupResponse{Id: msg.GetDomainId()}), nil
}

// CreateDomain persists a reviewed domain anchor and mounts it on an agent.
func (h *ExpertiseHandler) CreateDomain(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateDomainRequest],
) (*connect.Response[knowledgev1.CreateDomainResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("agent_id", msg.GetAgentId()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.GetBrief()) == "" {
		return nil, invalidArgument("brief is required")
	}
	if strings.TrimSpace(msg.GetTitle()) == "" {
		return nil, invalidArgument("title is required")
	}
	if strings.TrimSpace(msg.GetDomainFilter()) == "" {
		return nil, invalidArgument("domain_filter is required")
	}
	rec, err := h.requestService(actor).CreateDomain(ctx, store.CreateExpertiseDomainInput{
		Brief:         msg.GetBrief(),
		Title:         msg.GetTitle(),
		DomainFilter:  msg.GetDomainFilter(),
		OutOfScope:    msg.GetOutOfScope(),
		Layers:        expertiseProtoValue(msg.Layers),
		CanonEntries:  expertiseProtoValue(msg.CanonEntries),
		Flow:          expertiseProtoValue(msg.Flow),
		EvidenceSpec:  expertiseProtoValue(msg.EvidenceSpec),
		LayerSource:   msg.GetLayerSource(),
		LayerCanonRef: msg.GetLayerCanonRef(),
		Rationale:     msg.GetRationale(),
		Carrier:       store.ExpertiseDomainCarrier{Type: "agent", ID: msg.GetAgentId()},
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.CreateDomainResponse{Id: rec.ID, Slug: rec.Slug}), nil
}

// DeleteDomain deletes one visible domain and all cascaded rows.
func (h *ExpertiseHandler) DeleteDomain(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteDomainRequest],
) (*connect.Response[knowledgev1.DeleteDomainResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("domain_id", req.Msg.GetDomainId()); err != nil {
		return nil, err
	}
	if err := h.requestService(actor).DeleteDomain(ctx, req.Msg.GetDomainId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteDomainResponse{Id: req.Msg.GetDomainId()}), nil
}

// CommitDistilledRules persists reviewer-kept distilled candidates.
func (h *ExpertiseHandler) CommitDistilledRules(
	ctx context.Context,
	req *connect.Request[knowledgev1.CommitDistilledRulesRequest],
) (*connect.Response[knowledgev1.CommitDistilledRulesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.Material == nil {
		return nil, invalidArgument("material is required")
	}
	material := store.DistilledMaterial{
		SubjectID:   cloneStringPtr(msg.Material.SubjectId),
		SubjectType: msg.Material.GetSubjectType(),
		Title:       msg.Material.GetTitle(),
		Type:        msg.Material.GetType(),
	}
	items := make([]store.DistilledItem, 0, len(msg.Items))
	for _, item := range msg.Items {
		if item == nil {
			return nil, invalidArgument("item is required")
		}
		converted := store.DistilledItem{
			Kind:     item.GetKind(),
			DomainID: cloneStringPtr(item.DomainId),
			Quote:    item.GetQuote(),
			IntoID:   cloneStringPtr(item.IntoId),
		}
		if item.NewGroup != nil {
			converted.NewGroup = &store.DistilledNewGroup{
				Gate:  item.NewGroup.GetGate(),
				Title: item.NewGroup.GetTitle(),
			}
		}
		if item.Rule != nil {
			converted.Rule = &store.DistilledRule{
				Title:         item.Rule.GetTitle(),
				Why:           cloneStringPtr(item.Rule.Why),
				How:           cloneStringPtr(item.Rule.How),
				Limits:        cloneStringPtr(item.Rule.Limits),
				Enforcement:   cloneStringPtr(item.Rule.Enforcement),
				Compilability: cloneStringPtr(item.Rule.Compilability),
			}
		}
		items = append(items, converted)
	}
	results, err := h.requestService(actor).CommitDistilledRules(ctx, material, items)
	if err != nil {
		return nil, mapAppError(err)
	}
	response := &knowledgev1.CommitDistilledRulesResponse{
		Results: make([]*knowledgev1.ExpertiseDistilledResult, 0, len(results)),
	}
	for _, result := range results {
		response.Results = append(response.Results, &knowledgev1.ExpertiseDistilledResult{
			Id:   result.ID,
			Kind: result.Kind,
		})
	}
	return connect.NewResponse(response), nil
}

// ListInsights lists active insights for the requested domains.
func (h *ExpertiseHandler) ListInsights(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListInsightsRequest],
) (*connect.Response[knowledgev1.ListInsightsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	domainIDs := append([]string{}, req.Msg.GetDomainIds()...)
	insights, err := h.requestService(actor).ListInsights(ctx, domainIDs)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.ExpertiseInsight, 0, len(insights))
	for i := range insights {
		mapped, mapErr := mapExpertiseInsightValue(&insights[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.ListInsightsResponse{Insights: items}), nil
}

// DismissInsight dismisses one visible insight.
func (h *ExpertiseHandler) DismissInsight(
	ctx context.Context,
	req *connect.Request[knowledgev1.DismissInsightRequest],
) (*connect.Response[knowledgev1.DismissInsightResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("insight_id", req.Msg.GetInsightId()); err != nil {
		return nil, err
	}
	if err := h.requestService(actor).DismissInsight(
		ctx, req.Msg.GetInsightId(), cloneStringPtr(req.Msg.Reason),
	); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DismissInsightResponse{}), nil
}

// ListBindings lists bindings of one visible domain.
func (h *ExpertiseHandler) ListBindings(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListBindingsRequest],
) (*connect.Response[knowledgev1.ListBindingsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("domain_id", req.Msg.GetDomainId()); err != nil {
		return nil, err
	}
	bindings, err := h.requestService(actor).ListBindings(ctx, req.Msg.GetDomainId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.ExpertiseBinding, 0, len(bindings))
	for i := range bindings {
		items = append(items, mapExpertiseBindingValue(&bindings[i]))
	}
	return connect.NewResponse(&knowledgev1.ListBindingsResponse{Bindings: items}), nil
}

// CreateBinding creates one binding on a visible domain.
func (h *ExpertiseHandler) CreateBinding(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateBindingRequest],
) (*connect.Response[knowledgev1.CreateBindingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("domain_id", msg.GetDomainId()); err != nil {
		return nil, err
	}
	if err := requireExpertiseID("carrier_type", msg.GetCarrierType()); err != nil {
		return nil, err
	}
	if err := requireExpertiseID("carrier_id", msg.GetCarrierId()); err != nil {
		return nil, err
	}
	var sortOrder *int
	if msg.SortOrder != nil {
		value := int(*msg.SortOrder)
		sortOrder = &value
	}
	rec, err := h.requestService(actor).CreateBinding(ctx, store.CreateExpertiseBindingInput{
		DomainID:         msg.GetDomainId(),
		CarrierType:      msg.GetCarrierType(),
		CarrierID:        msg.GetCarrierId(),
		ContributionMode: cloneStringPtr(msg.ContributionMode),
		Enabled:          msg.Enabled,
		SortOrder:        sortOrder,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.CreateBindingResponse{
		Binding: mapExpertiseBindingValue(rec),
	}), nil
}

// UpdateBinding patches one visible binding.
func (h *ExpertiseHandler) UpdateBinding(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateBindingRequest],
) (*connect.Response[knowledgev1.UpdateBindingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := requireExpertiseID("binding_id", msg.GetBindingId()); err != nil {
		return nil, err
	}
	patch := store.ExpertiseBindingPatch{}
	if msg.ContributionMode != nil {
		patch.ContributionMode = store.SetOptional(*msg.ContributionMode)
	}
	if msg.Enabled != nil {
		patch.Enabled = store.SetOptional(*msg.Enabled)
	}
	if msg.SortOrder != nil {
		patch.SortOrder = store.SetOptional(int(*msg.SortOrder))
	}
	rec, err := h.requestService(actor).UpdateBinding(ctx, msg.GetBindingId(), patch)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateBindingResponse{
		Binding: mapExpertiseBindingValue(rec),
	}), nil
}

// DeleteBinding deletes one visible binding.
func (h *ExpertiseHandler) DeleteBinding(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteBindingRequest],
) (*connect.Response[knowledgev1.DeleteBindingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := requireExpertiseID("binding_id", req.Msg.GetBindingId()); err != nil {
		return nil, err
	}
	if err := h.requestService(actor).DeleteBinding(ctx, req.Msg.GetBindingId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteBindingResponse{Deleted: true}), nil
}
