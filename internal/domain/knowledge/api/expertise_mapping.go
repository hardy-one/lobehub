package api

import (
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func expertiseJSONValue(label string, value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("knowledge/api: encode %s: %w", label, err)
	}
	var generic any
	if err := json.Unmarshal(encoded, &generic); err != nil {
		return nil, fmt.Errorf("knowledge/api: decode %s: %w", label, err)
	}
	message, err := structpb.NewValue(generic)
	if err != nil {
		return nil, fmt.Errorf("knowledge/api: map %s: %w", label, err)
	}
	return message, nil
}

func expertiseProtoValue(value *structpb.Value) any {
	if value == nil {
		return nil
	}
	return value.AsInterface()
}

func expertiseTimestampPtr(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamppb.New(*value)
}

func expertiseOptionalInt32(value *int) *int32 {
	if value == nil {
		return nil
	}
	converted := int32(*value)
	return &converted
}

func expertiseOptionalFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func mapExpertiseDomainValue(rec *store.ExpertiseDomainRecord) (*knowledgev1.ExpertiseDomain, error) {
	layers, err := expertiseJSONValue("layers", rec.Layers)
	if err != nil {
		return nil, err
	}
	canonEntries, err := expertiseJSONValue("canon_entries", rec.CanonEntries)
	if err != nil {
		return nil, err
	}
	flow, err := expertiseJSONValue("flow", rec.Flow)
	if err != nil {
		return nil, err
	}
	evidenceSpec, err := expertiseJSONValue("evidence_spec", rec.EvidenceSpec)
	if err != nil {
		return nil, err
	}
	anchorCandidates, err := expertiseJSONValue("anchor_candidates", rec.AnchorCandidates)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.ExpertiseDomain{
		Id:                   rec.ID,
		Slug:                 rec.Slug,
		Title:                rec.Title,
		Description:          optionalStringPtr(rec.Description),
		UserId:               rec.UserID,
		WorkspaceId:          optionalStringPtr(rec.WorkspaceID),
		Visibility:           rec.Visibility,
		Source:               rec.Source,
		ParentDomainId:       optionalStringPtr(rec.ParentDomainID),
		DomainFilter:         rec.DomainFilter,
		OutOfScope:           optionalStringPtr(rec.OutOfScope),
		Layers:               layers,
		LayerSource:          rec.LayerSource,
		CanonEntries:         canonEntries,
		CanonDocumentId:      optionalStringPtr(rec.CanonDocumentID),
		Flow:                 flow,
		EvidenceSpec:         evidenceSpec,
		LessonBaseDocumentId: optionalStringPtr(rec.LessonBaseDocumentID),
		AnchorCandidates:     anchorCandidates,
		AnchorChosenAt:       expertiseTimestampPtr(rec.AnchorChosenAt),
		AnchorChosenByUserId: optionalStringPtr(rec.AnchorChosenByUserID),
		SeedState:            rec.SeedState,
		SeedRunId:            optionalStringPtr(rec.SeedRunID),
		AccessedAt:           timestamppb.New(rec.AccessedAt),
		CreatedAt:            timestamppb.New(rec.CreatedAt),
		UpdatedAt:            timestamppb.New(rec.UpdatedAt),
	}, nil
}

func mapExpertiseBindingValue(rec *store.ExpertiseBindingRecord) *knowledgev1.ExpertiseBinding {
	return &knowledgev1.ExpertiseBinding{
		Id:               rec.ID,
		DomainId:         rec.DomainID,
		AgentId:          optionalStringPtr(rec.AgentID),
		ProjectId:        optionalStringPtr(rec.ProjectID),
		BoundWorkspaceId: optionalStringPtr(rec.BoundWorkspaceID),
		BoundUserId:      optionalStringPtr(rec.BoundUserID),
		ContributionMode: rec.ContributionMode,
		AddedByUserId:    optionalStringPtr(rec.AddedByUserID),
		WorkspaceId:      optionalStringPtr(rec.WorkspaceID),
		Enabled:          rec.Enabled,
		SortOrder:        int32(rec.SortOrder),
		AccessedAt:       timestamppb.New(rec.AccessedAt),
		CreatedAt:        timestamppb.New(rec.CreatedAt),
		UpdatedAt:        timestamppb.New(rec.UpdatedAt),
	}
}

func mapExpertiseLessonValue(rec *store.ExpertiseLessonRecord) (*knowledgev1.ExpertiseLesson, error) {
	sections, err := expertiseJSONValue("sections", rec.Sections)
	if err != nil {
		return nil, err
	}
	var generalized *structpb.Value
	if rec.GeneralizedFromIDs != nil {
		generalized, err = expertiseJSONValue("generalized_from_ids", rec.GeneralizedFromIDs)
		if err != nil {
			return nil, err
		}
	}
	backtest, err := expertiseJSONValue("backtest", rec.Backtest)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.ExpertiseLesson{
		Id:                  rec.ID,
		DomainId:            rec.DomainID,
		CreatedByUserId:     optionalStringPtr(rec.CreatedByUserID),
		Code:                rec.Code,
		Polarity:            rec.Polarity,
		Title:               rec.Title,
		Sections:            sections,
		Layer:               optionalStringPtr(rec.Layer),
		Tags:                rec.Tags,
		CanonAnchor:         optionalStringPtr(rec.CanonAnchor),
		OriginRunId:         optionalStringPtr(rec.OriginRunID),
		OriginHitId:         optionalStringPtr(rec.OriginHitID),
		Status:              rec.Status,
		RejectedReason:      optionalStringPtr(rec.RejectedReason),
		SalvagedFromId:      optionalStringPtr(rec.SalvagedFromID),
		RetiredAt:           expertiseTimestampPtr(rec.RetiredAt),
		Compilability:       rec.Compilability,
		CompiledCriterionId: optionalStringPtr(rec.CompiledCriterionID),
		HitCount:            int32(rec.HitCount),
		HitRunCount:         int32(rec.HitRunCount),
		FalsePositiveCount:  int32(rec.FalsePositiveCount),
		LastHitAt:           expertiseTimestampPtr(rec.LastHitAt),
		LastHitRunId:        optionalStringPtr(rec.LastHitRunID),
		GeneralizedFromIds:  generalized,
		Specificity:         optionalStringPtr(rec.Specificity),
		ExampleCount:        int32(rec.ExampleCount),
		CurrentRevision:     int32(rec.CurrentRevision),
		AccessedAt:          timestamppb.New(rec.AccessedAt),
		CreatedAt:           timestamppb.New(rec.CreatedAt),
		UpdatedAt:           timestamppb.New(rec.UpdatedAt),
		ReasonKind:          optionalStringPtr(rec.ReasonKind),
		ReasonSource:        optionalStringPtr(rec.ReasonSource),
		Backtest:            backtest,
		SortOrder:           expertiseOptionalInt32(rec.SortOrder),
		Enforcement:         optionalStringPtr(rec.Enforcement),
		Direction:           optionalStringPtr(rec.Direction),
	}, nil
}

func mapExpertiseRunValue(rec *store.ExpertiseRunRecord) *knowledgev1.ExpertiseRun {
	return &knowledgev1.ExpertiseRun{
		Id:             rec.ID,
		DomainId:       rec.DomainID,
		RunIndex:       int32(rec.RunIndex),
		IsSeedRun:      rec.IsSeedRun,
		ActorType:      rec.ActorType,
		ActorId:        rec.ActorID,
		SubjectType:    rec.SubjectType,
		SubjectId:      rec.SubjectID,
		WindowStart:    expertiseTimestampPtr(rec.WindowStart),
		WindowEnd:      expertiseTimestampPtr(rec.WindowEnd),
		ReflectionKey:  optionalStringPtr(rec.ReflectionKey),
		HadHumanInLoop: rec.HadHumanInLoop,
		UserId:         optionalStringPtr(rec.UserID),
		WorkspaceId:    optionalStringPtr(rec.WorkspaceID),
		InstanceCount:  int32(rec.InstanceCount),
		RefineCount:    int32(rec.RefineCount),
		NewCount:       int32(rec.NewCount),
		StartedAt:      timestamppb.New(rec.StartedAt),
		CompletedAt:    expertiseTimestampPtr(rec.CompletedAt),
		AccessedAt:     timestamppb.New(rec.AccessedAt),
		CreatedAt:      timestamppb.New(rec.CreatedAt),
		UpdatedAt:      timestamppb.New(rec.UpdatedAt),
	}
}

func mapExpertiseHitValue(rec *store.ExpertiseHitRecord) *knowledgev1.ExpertiseHit {
	return &knowledgev1.ExpertiseHit{
		Id:                  rec.ID,
		RunId:               rec.RunID,
		LessonId:            rec.LessonID,
		DomainId:            rec.DomainID,
		Outcome:             rec.Outcome,
		Where:               optionalStringPtr(rec.Where),
		Note:                optionalStringPtr(rec.Note),
		Example:             optionalStringPtr(rec.Example),
		Severity:            optionalStringPtr(rec.Severity),
		EvidenceId:          optionalStringPtr(rec.EvidenceID),
		OperationId:         optionalStringPtr(rec.OperationID),
		SourceCheckResultId: optionalStringPtr(rec.SourceCheckResultID),
		SourceMessageId:     optionalStringPtr(rec.SourceMessageID),
		UserDecision:        optionalStringPtr(rec.UserDecision),
		UserDecisionAt:      expertiseTimestampPtr(rec.UserDecisionAt),
		CreatedAt:           timestamppb.New(rec.CreatedAt),
	}
}

func mapExpertiseSnapshotValue(rec *store.ExpertiseSnapshotRecord) (*knowledgev1.ExpertiseDomainSnapshot, error) {
	layerCounts, err := expertiseJSONValue("layer_counts", rec.LayerCounts)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.ExpertiseDomainSnapshot{
		Id:            rec.ID,
		DomainId:      rec.DomainID,
		RunId:         optionalStringPtr(rec.RunID),
		RunIndex:      int32(rec.RunIndex),
		LearnedTotal:  int32(rec.LearnedTotal),
		RetiredTotal:  int32(rec.RetiredTotal),
		ActiveCount:   int32(rec.ActiveCount),
		CompiledCount: int32(rec.CompiledCount),
		LayerCounts:   layerCounts,
		PInf:          expertiseOptionalFloat(rec.PInf),
		Tau:           expertiseOptionalFloat(rec.Tau),
		Maturity:      expertiseOptionalFloat(rec.Maturity),
		FitSampleSize: expertiseOptionalInt32(rec.FitSampleSize),
		FitR2:         expertiseOptionalFloat(rec.FitR2),
		FitConfidence: optionalStringPtr(rec.FitConfidence),
		FitComputedAt: expertiseTimestampPtr(rec.FitComputedAt),
		TauPinned:     rec.TauPinned,
		ObservedSpan:  expertiseOptionalFloat(rec.ObservedSpan),
		PlateauKind:   optionalStringPtr(rec.PlateauKind),
		LayerCoverage: expertiseOptionalFloat(rec.LayerCoverage),
		CanonCoverage: expertiseOptionalFloat(rec.CanonCoverage),
		ActiveRate:    expertiseOptionalFloat(rec.ActiveRate),
		CapturedAt:    timestamppb.New(rec.CapturedAt),
	}, nil
}

func mapExpertiseInsightValue(rec *store.ExpertiseInsightRecord) (*knowledgev1.ExpertiseInsight, error) {
	actionTarget, err := expertiseJSONValue("action_target", rec.ActionTarget)
	if err != nil {
		return nil, err
	}
	evidence, err := expertiseJSONValue("evidence", rec.Evidence)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.ExpertiseInsight{
		Id:                     rec.ID,
		DomainId:               optionalStringPtr(rec.DomainID),
		UserId:                 optionalStringPtr(rec.UserID),
		WorkspaceId:            optionalStringPtr(rec.WorkspaceID),
		Kind:                   rec.Kind,
		Headline:               rec.Headline,
		Body:                   rec.Body,
		ActionLabel:            optionalStringPtr(rec.ActionLabel),
		ActionTarget:           actionTarget,
		Evidence:               evidence,
		Confidence:             expertiseOptionalFloat(rec.Confidence),
		Status:                 rec.Status,
		DismissReason:          optionalStringPtr(rec.DismissReason),
		StaleAfterRunIndex:     expertiseOptionalInt32(rec.StaleAfterRunIndex),
		GeneratedByOperationId: optionalStringPtr(rec.GeneratedByOperationID),
		CreatedAt:              timestamppb.New(rec.CreatedAt),
		UpdatedAt:              timestamppb.New(rec.UpdatedAt),
	}, nil
}

func mapExpertiseLessonRevisionView(rec store.ExpertiseLessonRevisionView) *knowledgev1.ExpertiseLessonRevisionView {
	return &knowledgev1.ExpertiseLessonRevisionView{
		Id:        rec.ID,
		Revision:  int32(rec.Revision),
		Feedback:  optionalStringPtr(rec.Feedback),
		ChangedBy: rec.ChangedBy,
		Kind:      rec.Kind,
		PrevTitle: optionalStringPtr(rec.PrevTitle),
		CreatedAt: timestamppb.New(rec.CreatedAt),
		ByViewer:  rec.ByViewer,
	}
}

func mapExpertiseLessonSource(rec store.ExpertiseLessonSourceRecord) *knowledgev1.ExpertiseLessonSource {
	return &knowledgev1.ExpertiseLessonSource{
		AcceptanceId:    optionalStringPtr(rec.AcceptanceID),
		CheckTitle:      optionalStringPtr(rec.CheckTitle),
		CreatedAt:       timestamppb.New(rec.CreatedAt),
		Example:         optionalStringPtr(rec.Example),
		DocumentFileId:  optionalStringPtr(rec.DocumentFileID),
		DocumentId:      optionalStringPtr(rec.DocumentID),
		FromAcceptance:  rec.FromAcceptance,
		MaterialType:    optionalStringPtr(rec.MaterialType),
		Id:              rec.ID,
		MessageId:       optionalStringPtr(rec.MessageID),
		ReviewerComment: optionalStringPtr(rec.ReviewerComment),
		RoundIndex:      expertiseOptionalInt32(rec.RoundIndex),
		Severity:        optionalStringPtr(rec.Severity),
		TopicAgentId:    optionalStringPtr(rec.TopicAgentID),
		TopicId:         optionalStringPtr(rec.TopicID),
		UserDecision:    optionalStringPtr(rec.UserDecision),
		Where:           optionalStringPtr(rec.Where),
	}
}

func mapExpertiseLessonHit(rec store.ExpertiseLessonHitRecord) *knowledgev1.ExpertiseLessonHit {
	return &knowledgev1.ExpertiseLessonHit{
		CreatedAt:   timestamppb.New(rec.CreatedAt),
		Example:     optionalStringPtr(rec.Example),
		Note:        optionalStringPtr(rec.Note),
		Outcome:     rec.Outcome,
		RunIndex:    int32(rec.RunIndex),
		RunTitle:    rec.RunTitle,
		Severity:    optionalStringPtr(rec.Severity),
		SubjectId:   rec.SubjectID,
		SubjectType: rec.SubjectType,
		Where:       optionalStringPtr(rec.Where),
	}
}

func mapExpertiseSeriesPoint(point app.ExpertiseSeriesPoint) *knowledgev1.ExpertiseSeriesPoint {
	return &knowledgev1.ExpertiseSeriesPoint{
		RunIndex:       int32(point.RunIndex),
		ActiveCount:    int32(point.ActiveCount),
		LearnedTotal:   int32(point.LearnedTotal),
		CompiledCount:  int32(point.CompiledCount),
		HadHumanInLoop: point.HadHumanInLoop,
	}
}

func mapExpertiseIntMap(values map[string]int) map[string]int32 {
	result := make(map[string]int32, len(values))
	for key, value := range values {
		result[key] = int32(value)
	}
	return result
}

func mapExpertisePortrait(portrait *app.ExpertisePortrait) (*knowledgev1.ListByAgentResponse, error) {
	response := &knowledgev1.ListByAgentResponse{
		Domains: make([]*knowledgev1.ExpertisePortraitDomain, 0, len(portrait.Domains)),
	}
	for _, entry := range portrait.Domains {
		domain, err := mapExpertiseDomainValue(entry.Domain)
		if err != nil {
			return nil, err
		}
		lessons := make([]*knowledgev1.ExpertisePortraitLesson, 0, len(entry.Lessons))
		for _, lesson := range entry.Lessons {
			recent := make([]*knowledgev1.ExpertiseRecentOutcome, 0, len(lesson.Recent))
			for _, outcome := range lesson.Recent {
				recent = append(recent, &knowledgev1.ExpertiseRecentOutcome{
					Pass:         outcome.Pass,
					RunIndex:     int32(outcome.RunIndex),
					SubjectId:    outcome.SubjectID,
					SubjectTitle: optionalStringPtr(outcome.SubjectTitle),
					SubjectType:  outcome.SubjectType,
				})
			}
			lessons = append(lessons, &knowledgev1.ExpertisePortraitLesson{
				Code:         lesson.Code,
				CreatedAt:    timestamppb.New(lesson.CreatedAt),
				HitCount:     int32(lesson.HitCount),
				Id:           lesson.ID,
				LastHitAt:    expertiseTimestampPtr(lesson.LastHitAt),
				Layer:        optionalStringPtr(lesson.Layer),
				Recent:       recent,
				TaughtByUser: lesson.TaughtByUser,
				Title:        lesson.Title,
			})
		}
		reliability := make([]*knowledgev1.ExpertiseReliabilityPoint, 0, len(entry.Reliability))
		for _, point := range entry.Reliability {
			reliability = append(reliability, &knowledgev1.ExpertiseReliabilityPoint{
				RunIndex:  int32(point.RunIndex),
				Pass:      int32(point.Pass),
				Violation: int32(point.Violation),
			})
		}
		series := make([]*knowledgev1.ExpertiseSeriesPoint, 0, len(entry.Series))
		for _, point := range entry.Series {
			series = append(series, mapExpertiseSeriesPoint(point))
		}
		response.Domains = append(response.Domains, &knowledgev1.ExpertisePortraitDomain{
			Domain:          domain,
			LayerCanonRef:   optionalStringPtr(entry.LayerCanonRef),
			LastPracticedAt: expertiseTimestampPtr(entry.LastPracticedAt),
			Lessons:         lessons,
			Reliability:     reliability,
			RunCount:        int32(entry.RunCount),
			Series:          series,
		})
	}
	return response, nil
}

func mapExpertiseMaturity(maturity core.ExpertiseMaturityProjection) *knowledgev1.ExpertiseMaturity {
	return &knowledgev1.ExpertiseMaturity{
		Usable:        maturity.Usable,
		Reason:        maturity.Reason,
		Maturity:      expertiseOptionalFloat(maturity.Maturity),
		Tau:           expertiseOptionalFloat(maturity.Tau),
		PInf:          expertiseOptionalFloat(maturity.PInf),
		FitR2:         expertiseOptionalFloat(maturity.FitR2),
		FitSampleSize: expertiseOptionalInt32(maturity.FitSampleSize),
		ObservedSpan:  expertiseOptionalFloat(maturity.ObservedSpan),
		PlateauKind:   optionalStringPtr(maturity.PlateauKind),
		Speculative:   maturity.Speculative,
	}
}

func mapExpertiseDomainDetail(detail *app.ExpertiseDomainDetail) (*knowledgev1.GetDomainResponse, error) {
	domain, err := mapExpertiseDomainValue(detail.Domain)
	if err != nil {
		return nil, err
	}
	series := make([]*knowledgev1.ExpertiseSeriesPoint, 0, len(detail.Series))
	for _, point := range detail.Series {
		series = append(series, mapExpertiseSeriesPoint(point))
	}
	return &knowledgev1.GetDomainResponse{
		Domain:   domain,
		Series:   series,
		RunCount: int32(detail.RunCount),
		LessonStats: &knowledgev1.ExpertiseLessonStats{
			Total:  int32(detail.LessonStats.Total),
			Hits:   int32(detail.LessonStats.Hits),
			Unused: int32(detail.LessonStats.Unused),
		},
		LayerCounts:       mapExpertiseIntMap(detail.LayerCounts),
		UnanchoredCount:   int32(detail.UnanchoredCount),
		Maturity:          mapExpertiseMaturity(detail.Maturity),
		TailGain:          int32(detail.TailGain),
		CanonAnchorCounts: mapExpertiseIntMap(detail.CanonAnchorCounts),
	}, nil
}

func mapExpertiseLessonWithTier(item store.ExpertiseLessonWithTier) (*knowledgev1.ExpertiseLessonWithTier, error) {
	lesson, err := mapExpertiseLessonValue(item.Lesson)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.ExpertiseLessonWithTier{Lesson: lesson, Tier: item.Tier}, nil
}

func mapExpertiseRules(result *app.ExpertiseRulesResult) (*knowledgev1.ListRulesResponse, error) {
	response := &knowledgev1.ListRulesResponse{
		BacklogRounds: int32(result.BacklogRounds),
		Groups:        make([]*knowledgev1.ExpertiseRuleGroup, 0, len(result.Groups)),
	}
	for _, group := range result.Groups {
		owner := &knowledgev1.ExpertiseGroupOwner{Kind: group.Owner.Kind}
		if group.Owner.Agent != nil {
			owner.Agent = &knowledgev1.ExpertiseGroupAgent{
				Avatar:          optionalStringPtr(group.Owner.Agent.Avatar),
				BackgroundColor: optionalStringPtr(group.Owner.Agent.BackgroundColor),
				Id:              group.Owner.Agent.ID,
				Title:           optionalStringPtr(group.Owner.Agent.Title),
			}
		}
		rules := make([]*knowledgev1.ExpertiseRuleView, 0, len(group.Rules))
		for _, rule := range group.Rules {
			lesson, err := mapExpertiseLessonValue(rule.Lesson)
			if err != nil {
				return nil, err
			}
			rules = append(rules, &knowledgev1.ExpertiseRuleView{
				Lesson:               lesson,
				ConversationHitCount: int32(rule.ConversationHitCount),
				MaterialHitCount:     int32(rule.MaterialHitCount),
				RejectionHitCount:    int32(rule.RejectionHitCount),
				Authored:             rule.Authored,
			})
		}
		scopes := make([]*knowledgev1.ExpertiseRuleScope, 0, len(group.Scopes))
		for _, scope := range group.Scopes {
			scopes = append(scopes, &knowledgev1.ExpertiseRuleScope{
				Id:    scope.ID,
				Kind:  scope.Kind,
				Title: optionalStringPtr(scope.Title),
			})
		}
		response.Groups = append(response.Groups, &knowledgev1.ExpertiseRuleGroup{
			Owner: owner,
			Domain: &knowledgev1.ExpertiseRuleDomain{
				Id:           group.DomainID,
				Title:        group.DomainTitle,
				DomainFilter: group.DomainFilter,
				OutOfScope:   optionalStringPtr(group.OutOfScope),
			},
			Rules:  rules,
			Scopes: scopes,
		})
	}
	return response, nil
}
