package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// ErrExpertisePortsRequired reports a misconfigured ExpertiseService whose
// persistence ports were not supplied.
var ErrExpertisePortsRequired = errors.New("knowledge/app: expertise ports are required")

// ExpertiseService orchestrates the expertise use cases over the domain,
// lesson and metrics ports. It contains no SQL and no transport code; pure
// rules live in core. All methods are safe for concurrent use when the ports
// are.
type ExpertiseService struct {
	domains ExpertiseDomainPort
	lessons ExpertiseLessonPort
	metrics ExpertiseMetricsPort
}

// NewExpertiseService builds the expertise orchestration service from the
// three persistence ports. Ports may be nil only when tests exercise a method
// that does not need them; production wiring supplies all three.
func NewExpertiseService(
	domains ExpertiseDomainPort,
	lessons ExpertiseLessonPort,
	metrics ExpertiseMetricsPort,
) *ExpertiseService {
	return &ExpertiseService{domains: domains, lessons: lessons, metrics: metrics}
}

func (s *ExpertiseService) requireAll() error {
	if s == nil || s.domains == nil || s.lessons == nil || s.metrics == nil {
		return NewInternalError(ErrExpertisePortsRequired)
	}
	return nil
}

func expertiseBadRequest(message string) error {
	return NewBadRequestError(message)
}

func expertiseLayerCanonRef(value any) *string {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return nil
	}
	first, ok := list[0].(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := first["layerCanonRef"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	ref := strings.TrimSpace(raw)
	return &ref
}

// ListByAgent returns the L0 portrait for one agent: bound domains with
// latest snapshot, snapshot series, reliability and active lessons with their
// recent outcomes (baseline listByAgent).
func (s *ExpertiseService) ListByAgent(ctx context.Context, agentID string) (*ExpertisePortrait, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	bound, err := s.domains.ListDomainsForAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}
	portrait := &ExpertisePortrait{Domains: []ExpertisePortraitDomain{}}
	if len(bound) == 0 {
		return portrait, nil
	}
	domainIDs := make([]string, 0, len(bound))
	for _, entry := range bound {
		domainIDs = append(domainIDs, entry.Domain.ID)
	}
	latest, err := s.metrics.LatestSnapshots(ctx, domainIDs)
	if err != nil {
		return nil, err
	}
	series, err := s.metrics.SeriesForDomains(ctx, domainIDs)
	if err != nil {
		return nil, err
	}
	reliability, err := s.metrics.ReliabilitySeries(ctx, domainIDs)
	if err != nil {
		return nil, err
	}
	lessons, err := s.lessons.ListLessonsWithRecent(ctx, domainIDs, 6)
	if err != nil {
		return nil, err
	}
	latestByDomain := make(map[string]*store.ExpertiseSnapshotRecord, len(latest))
	for i := range latest {
		latestByDomain[latest[i].DomainID] = &latest[i]
	}
	seriesByDomain := make(map[string][]ExpertiseSeriesPoint)
	for _, point := range series {
		seriesByDomain[point.DomainID] = append(seriesByDomain[point.DomainID], ExpertiseSeriesPoint{
			RunIndex:      point.RunIndex,
			ActiveCount:   point.ActiveCount,
			LearnedTotal:  point.LearnedTotal,
			CompiledCount: point.CompiledCount,
		})
	}
	reliabilityByDomain := make(map[string][]ExpertiseReliabilityPoint)
	for _, point := range reliability {
		reliabilityByDomain[point.DomainID] = append(
			reliabilityByDomain[point.DomainID],
			ExpertiseReliabilityPoint{
				RunIndex:  point.RunIndex,
				Pass:      point.Pass,
				Violation: point.Violation,
			},
		)
	}
	lessonsByDomain := make(map[string][]ExpertisePortraitLesson)
	for _, lesson := range lessons {
		recent := make([]ExpertiseRecentOutcome, 0, len(lesson.Recent))
		for _, outcome := range lesson.Recent {
			recent = append(recent, ExpertiseRecentOutcome{
				Pass:         outcome.Pass,
				RunIndex:     outcome.RunIndex,
				SubjectID:    outcome.SubjectID,
				SubjectTitle: outcome.SubjectTitle,
				SubjectType:  outcome.SubjectType,
			})
		}
		lessonsByDomain[lesson.DomainID] = append(lessonsByDomain[lesson.DomainID], ExpertisePortraitLesson{
			ID:           lesson.ID,
			Code:         lesson.Code,
			Title:        lesson.Title,
			CreatedAt:    lesson.CreatedAt,
			HitCount:     lesson.HitCount,
			LastHitAt:    lesson.LastHitAt,
			Layer:        lesson.Layer,
			Recent:       recent,
			TaughtByUser: lesson.TaughtByUser,
		})
	}
	for _, entry := range bound {
		domain := entry.Domain
		var lastPracticedAt *time.Time
		runCount := 0
		if snapshot := latestByDomain[domain.ID]; snapshot != nil {
			captured := snapshot.CapturedAt
			lastPracticedAt = &captured
			runCount = snapshot.RunIndex
		}
		portrait.Domains = append(portrait.Domains, ExpertisePortraitDomain{
			Domain:          domain,
			LayerCanonRef:   expertiseLayerCanonRef(domain.AnchorCandidates),
			LastPracticedAt: lastPracticedAt,
			Lessons:         lessonsByDomain[domain.ID],
			Reliability:     reliabilityByDomain[domain.ID],
			RunCount:        runCount,
			Series:          seriesByDomain[domain.ID],
		})
	}
	return portrait, nil
}

// GetDomain returns the L1 detail of one visible anchored domain.
func (s *ExpertiseService) GetDomain(ctx context.Context, domainID string) (*ExpertiseDomainDetail, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	domain, err := s.domains.FindDomain(ctx, domainID)
	if err != nil {
		return nil, err
	}
	if domain == nil {
		return nil, NewNotFoundError("domain not found")
	}
	snapshots, err := s.metrics.ListSnapshots(ctx, domainID)
	if err != nil {
		return nil, err
	}
	runCount, err := s.metrics.CountRuns(ctx, domainID)
	if err != nil {
		return nil, err
	}
	flags, err := s.metrics.RunHumanFlags(ctx, domainID)
	if err != nil {
		return nil, err
	}
	lessonStats, err := s.metrics.LessonStats(ctx, domainID)
	if err != nil {
		return nil, err
	}
	layerCounts, err := s.metrics.LayerCounts(ctx, domainID)
	if err != nil {
		return nil, err
	}
	canon, err := s.metrics.CanonAnchorCounts(ctx, domainID)
	if err != nil {
		return nil, err
	}
	humanByRun := make(map[int]bool, len(flags))
	for _, flag := range flags {
		humanByRun[flag.RunIndex] = flag.HadHumanInLoop
	}
	series := make([]ExpertiseSeriesPoint, 0, len(snapshots))
	for _, snapshot := range snapshots {
		series = append(series, ExpertiseSeriesPoint{
			RunIndex:       snapshot.RunIndex,
			ActiveCount:    snapshot.ActiveCount,
			LearnedTotal:   snapshot.LearnedTotal,
			CompiledCount:  snapshot.CompiledCount,
			HadHumanInLoop: humanByRun[snapshot.RunIndex],
		})
	}
	var maturityInput core.ExpertiseMaturityInput
	if len(snapshots) > 0 {
		latest := snapshots[len(snapshots)-1]
		maturityInput = core.ExpertiseMaturityInput{
			HasSnapshot:   true,
			FitComputedAt: latest.FitComputedAt,
			TauPinned:     latest.TauPinned,
			FitConfidence: latest.FitConfidence,
			FitR2:         latest.FitR2,
			FitSampleSize: latest.FitSampleSize,
			Maturity:      latest.Maturity,
			ObservedSpan:  latest.ObservedSpan,
			PInf:          latest.PInf,
			PlateauKind:   latest.PlateauKind,
			Tau:           latest.Tau,
		}
	}
	maturity := core.ProjectExpertiseMaturity(maturityInput)
	tailGain := 0
	if len(snapshots) > 1 {
		tail := snapshots
		if len(tail) > 6 {
			tail = tail[len(tail)-6:]
		}
		tailGain = tail[len(tail)-1].ActiveCount - tail[0].ActiveCount
	}
	canonByKey := map[string]int{}
	unanchored := 0
	if canon != nil {
		for key, count := range canon.ByKey {
			canonByKey[key] = count
		}
		unanchored = canon.Unanchored
	}
	return &ExpertiseDomainDetail{
		Domain:            domain,
		Series:            series,
		RunCount:          runCount,
		LessonStats:       lessonStats,
		LayerCounts:       layerCounts,
		UnanchoredCount:   unanchored,
		Maturity:          maturity,
		TailGain:          tailGain,
		CanonAnchorCounts: canonByKey,
	}, nil
}

// ListLessons lists active lessons for one visible domain. A missing or
// out-of-scope domain yields an empty list (baseline listLessons route).
func (s *ExpertiseService) ListLessons(
	ctx context.Context,
	domainID string,
	layer, search *string,
) ([]store.ExpertiseLessonWithTier, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	domain, err := s.domains.FindDomain(ctx, domainID)
	if err != nil {
		return nil, err
	}
	if domain == nil {
		return []store.ExpertiseLessonWithTier{}, nil
	}
	lessons, err := s.lessons.ListLessons(ctx, domainID, layer, search)
	if err != nil {
		return nil, err
	}
	if lessons == nil {
		lessons = []store.ExpertiseLessonWithTier{}
	}
	return lessons, nil
}

// GetLesson returns one visible lesson with its recent hits.
func (s *ExpertiseService) GetLesson(ctx context.Context, lessonID string) (*ExpertiseLessonDetail, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	lesson, err := s.lessons.FindLesson(ctx, lessonID)
	if err != nil {
		return nil, err
	}
	if lesson == nil {
		return nil, NewNotFoundError("lesson not found")
	}
	hits, err := s.lessons.ListLessonHits(ctx, lessonID, 20)
	if err != nil {
		return nil, err
	}
	return &ExpertiseLessonDetail{Lesson: lesson, Hits: hits}, nil
}

// ListRules returns rule groups together with the undistilled rejection
// backlog.
func (s *ExpertiseService) ListRules(ctx context.Context) (*ExpertiseRulesResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	groups, err := s.lessons.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	backlog, err := s.lessons.CountUndistilledRejectionRounds(ctx)
	if err != nil {
		return nil, err
	}
	if groups == nil {
		groups = []store.ExpertiseRuleGroupRecord{}
	}
	return &ExpertiseRulesResult{BacklogRounds: backlog, Groups: groups}, nil
}

// RuleSources returns lineage hits backing one lesson.
func (s *ExpertiseService) RuleSources(
	ctx context.Context,
	lessonID string,
	limit int,
) ([]store.ExpertiseLessonSourceRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	sources, err := s.lessons.ListLessonSources(ctx, lessonID, limit)
	if err != nil {
		return nil, err
	}
	if sources == nil {
		sources = []store.ExpertiseLessonSourceRecord{}
	}
	return sources, nil
}

// RuleRevisions returns the edit history of one lesson.
func (s *ExpertiseService) RuleRevisions(
	ctx context.Context,
	lessonID string,
	limit int,
) ([]store.ExpertiseLessonRevisionView, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	revisions, err := s.lessons.ListLessonRevisions(ctx, lessonID, limit)
	if err != nil {
		return nil, err
	}
	if revisions == nil {
		revisions = []store.ExpertiseLessonRevisionView{}
	}
	return revisions, nil
}

// CreateRule creates one hand-written rule.
func (s *ExpertiseService) CreateRule(
	ctx context.Context,
	input store.CreateRuleInput,
) (*store.CreateRuleResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.CreateRule(ctx, input)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("domain not found")
	}
	return result, nil
}

// UpdateRule applies a field-level rule edit.
func (s *ExpertiseService) UpdateRule(
	ctx context.Context,
	lessonID string,
	patch core.ExpertiseRuleUpdatePatch,
) (*store.UpdateRuleResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.UpdateRule(ctx, lessonID, patch)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("lesson not found")
	}
	return result, nil
}

// ReorderRule reorders one active rule inside its group.
func (s *ExpertiseService) ReorderRule(
	ctx context.Context,
	domainID, lessonID string,
	beforeID *string,
) (*store.ReorderRuleResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.ReorderRule(ctx, domainID, lessonID, beforeID)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("domain or rule not found")
	}
	return result, nil
}

// MoveRule files one rule under another group.
func (s *ExpertiseService) MoveRule(
	ctx context.Context,
	lessonID, domainID string,
) (*store.MoveRuleResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.MoveRule(ctx, lessonID, domainID)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("rule or target group not found")
	}
	return result, nil
}

// MergeRules folds one active rule into another of the same reach.
func (s *ExpertiseService) MergeRules(
	ctx context.Context,
	fromID, intoID string,
) (*store.MergeRulesResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.MergeRules(ctx, fromID, intoID)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("rule not mergeable")
	}
	return result, nil
}

// RestoreLesson restores one retired rule; merged-into rules are not
// restorable.
func (s *ExpertiseService) RestoreLesson(ctx context.Context, lessonID string) error {
	if err := s.requireAll(); err != nil {
		return err
	}
	found, err := s.lessons.RestoreLesson(ctx, lessonID)
	if err != nil {
		return err
	}
	if !found {
		return NewNotFoundError("lesson not found or not restorable")
	}
	return nil
}

// RetireLesson retires one visible lesson.
func (s *ExpertiseService) RetireLesson(ctx context.Context, lessonID string) error {
	if err := s.requireAll(); err != nil {
		return err
	}
	found, err := s.lessons.RetireLesson(ctx, lessonID)
	if err != nil {
		return err
	}
	if !found {
		return NewNotFoundError("lesson not found")
	}
	return nil
}

// TeachLesson stores a directly taught lesson.
func (s *ExpertiseService) TeachLesson(
	ctx context.Context,
	input store.TeachLessonInput,
) (*store.TeachLessonResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.TeachLesson(ctx, input)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("domain not found")
	}
	return result, nil
}

// ReviseLesson records a conversational correction as a new revision.
func (s *ExpertiseService) ReviseLesson(
	ctx context.Context,
	lessonID, feedback string,
) (*store.ReviseLessonResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.lessons.ReviseLesson(ctx, lessonID, feedback)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("lesson not found")
	}
	return result, nil
}

// SetHitDecision sets or clears a person's verdict on one hit.
func (s *ExpertiseService) SetHitDecision(
	ctx context.Context,
	hitID string,
	decision *string,
) (*store.ExpertiseHitDecisionRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.metrics.SetHitDecision(ctx, hitID, decision)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("hit not found")
	}
	return result, nil
}

// CreateRuleGroup opens a reviewer rule group mounted on the caller.
func (s *ExpertiseService) CreateRuleGroup(
	ctx context.Context,
	title, gate, outOfScope string,
) (string, error) {
	if err := s.requireAll(); err != nil {
		return "", err
	}
	return s.domains.CreateRuleGroup(ctx, title, gate, outOfScope)
}

// UpdateRuleGroup renames a group or rewrites its gate/exclusion.
func (s *ExpertiseService) UpdateRuleGroup(
	ctx context.Context,
	domainID string,
	patch store.ExpertiseDomainPatch,
) error {
	if err := s.requireAll(); err != nil {
		return err
	}
	updated, err := s.domains.UpdateDomain(ctx, domainID, patch)
	if err != nil {
		return err
	}
	if !updated {
		return NewNotFoundError("domain not found")
	}
	return nil
}

// CreateDomain persists a reviewed domain anchor and its agent binding.
func (s *ExpertiseService) CreateDomain(
	ctx context.Context,
	input store.CreateExpertiseDomainInput,
) (*store.ExpertiseDomainRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Carrier.ID) == "" && input.Carrier.Type == "agent" {
		return nil, expertiseBadRequest("agent id is required")
	}
	result, err := s.domains.CreateDomain(ctx, input)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewInternalError(errors.New("expertise domain insert returned no row"))
	}
	return result, nil
}

// DeleteDomain deletes one visible domain and all cascaded rows.
func (s *ExpertiseService) DeleteDomain(ctx context.Context, domainID string) error {
	if err := s.requireAll(); err != nil {
		return err
	}
	deleted, err := s.domains.DeleteDomain(ctx, domainID)
	if err != nil {
		return err
	}
	if !deleted {
		return NewNotFoundError("domain not found")
	}
	return nil
}

// CommitDistilledRules persists reviewer-kept distilled candidates. The LLM
// drafting/distillation call itself is out of scope; this app method validates
// the candidate payload before the store transaction.
func (s *ExpertiseService) CommitDistilledRules(
	ctx context.Context,
	material store.DistilledMaterial,
	items []store.DistilledItem,
) ([]store.DistilledResult, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	if err := validateDistilledInput(material, items); err != nil {
		return nil, err
	}
	results, err := s.lessons.CommitDistilled(ctx, material, items)
	if err != nil {
		return nil, err
	}
	if results == nil {
		results = []store.DistilledResult{}
	}
	return results, nil
}

func validateDistilledInput(material store.DistilledMaterial, items []store.DistilledItem) error {
	switch strings.TrimSpace(material.Type) {
	case "document", "file", "text", "topic":
	default:
		return expertiseBadRequest("material type must be document, file, text or topic")
	}
	switch strings.TrimSpace(material.SubjectType) {
	case "document", "standalone", "topic":
	default:
		return expertiseBadRequest("material subject type must be document, standalone or topic")
	}
	for _, item := range items {
		switch item.Kind {
		case "merge":
			if item.IntoID == nil || strings.TrimSpace(*item.IntoID) == "" {
				return expertiseBadRequest("merge item requires into_id")
			}
		case "create":
			if item.Rule == nil || strings.TrimSpace(item.Rule.Title) == "" {
				return expertiseBadRequest("create item requires a rule title")
			}
			hasDomain := item.DomainID != nil && strings.TrimSpace(*item.DomainID) != ""
			if !hasDomain {
				if item.NewGroup == nil ||
					strings.TrimSpace(item.NewGroup.Title) == "" ||
					strings.TrimSpace(item.NewGroup.Gate) == "" {
					return expertiseBadRequest("create item requires domain_id or a new group with title and gate")
				}
			}
			if item.Rule.Enforcement != nil && !core.IsValidExpertiseEnforcement(*item.Rule.Enforcement) {
				return expertiseBadRequest("enforcement must be block or remind")
			}
			if item.Rule.Compilability != nil && !core.IsValidExpertiseCompilability(*item.Rule.Compilability) {
				return expertiseBadRequest("compilability must be compiled, compilable or not-compilable")
			}
		default:
			return expertiseBadRequest("distilled item kind must be create or merge")
		}
	}
	return nil
}

// ListInsights lists active insights for the requested domains.
func (s *ExpertiseService) ListInsights(
	ctx context.Context,
	domainIDs []string,
) ([]store.ExpertiseInsightRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	insights, err := s.domains.ListInsights(ctx, domainIDs)
	if err != nil {
		return nil, err
	}
	if insights == nil {
		insights = []store.ExpertiseInsightRecord{}
	}
	return insights, nil
}

// DismissInsight dismisses one visible insight.
func (s *ExpertiseService) DismissInsight(ctx context.Context, insightID string, reason *string) error {
	if err := s.requireAll(); err != nil {
		return err
	}
	dismissed, err := s.domains.DismissInsight(ctx, insightID, reason)
	if err != nil {
		return err
	}
	if !dismissed {
		return NewNotFoundError("insight not found")
	}
	return nil
}

// ListBindings lists bindings of one visible domain.
func (s *ExpertiseService) ListBindings(
	ctx context.Context,
	domainID string,
) ([]store.ExpertiseBindingRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	domain, err := s.domains.FindDomain(ctx, domainID)
	if err != nil {
		return nil, err
	}
	if domain == nil {
		return nil, NewNotFoundError("domain not found")
	}
	bindings, err := s.domains.ListBindings(ctx, domainID)
	if err != nil {
		return nil, err
	}
	if bindings == nil {
		bindings = []store.ExpertiseBindingRecord{}
	}
	return bindings, nil
}

// CreateBinding creates one binding on a visible domain.
func (s *ExpertiseService) CreateBinding(
	ctx context.Context,
	input store.CreateExpertiseBindingInput,
) (*store.ExpertiseBindingRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.domains.CreateBinding(ctx, input)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("domain not found")
	}
	return result, nil
}

// UpdateBinding patches one visible binding.
func (s *ExpertiseService) UpdateBinding(
	ctx context.Context,
	bindingID string,
	patch store.ExpertiseBindingPatch,
) (*store.ExpertiseBindingRecord, error) {
	if err := s.requireAll(); err != nil {
		return nil, err
	}
	result, err := s.domains.UpdateBinding(ctx, bindingID, patch)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, NewNotFoundError("binding not found")
	}
	return result, nil
}

// DeleteBinding deletes one visible binding.
func (s *ExpertiseService) DeleteBinding(ctx context.Context, bindingID string) error {
	if err := s.requireAll(); err != nil {
		return err
	}
	deleted, err := s.domains.DeleteBinding(ctx, bindingID)
	if err != nil {
		return err
	}
	if !deleted {
		return NewNotFoundError("binding not found")
	}
	return nil
}
