package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// ExpertiseDomainPort is the domain/binding/insight persistence port consumed
// by ExpertiseService. *store.ExpertiseDomainStore implements it.
type ExpertiseDomainPort interface {
	FindDomain(ctx context.Context, domainID string) (*store.ExpertiseDomainRecord, error)
	ListDomainsForAgent(ctx context.Context, agentID string) ([]store.ExpertiseBoundDomain, error)
	ListDomainsForOwner(ctx context.Context) ([]store.ExpertiseBoundDomain, error)
	CreateDomain(ctx context.Context, input store.CreateExpertiseDomainInput) (*store.ExpertiseDomainRecord, error)
	CreateRuleGroup(ctx context.Context, title, gate, outOfScope string) (string, error)
	UpdateDomain(ctx context.Context, domainID string, patch store.ExpertiseDomainPatch) (bool, error)
	DeleteDomain(ctx context.Context, domainID string) (bool, error)
	ListBindings(ctx context.Context, domainID string) ([]store.ExpertiseBindingRecord, error)
	CreateBinding(ctx context.Context, input store.CreateExpertiseBindingInput) (*store.ExpertiseBindingRecord, error)
	UpdateBinding(ctx context.Context, bindingID string, patch store.ExpertiseBindingPatch) (*store.ExpertiseBindingRecord, error)
	DeleteBinding(ctx context.Context, bindingID string) (bool, error)
	ListInsights(ctx context.Context, domainIDs []string) ([]store.ExpertiseInsightRecord, error)
	DismissInsight(ctx context.Context, insightID string, reason *string) (bool, error)
}

// ExpertiseLessonPort is the lesson/rule/revision persistence port consumed
// by ExpertiseService. *store.ExpertiseLessonStore implements it.
type ExpertiseLessonPort interface {
	FindLesson(ctx context.Context, lessonID string) (*store.ExpertiseLessonRecord, error)
	ListLessons(ctx context.Context, domainID string, layer, search *string) ([]store.ExpertiseLessonWithTier, error)
	ListLessonHits(ctx context.Context, lessonID string, limit int) ([]store.ExpertiseLessonHitRecord, error)
	ListLessonsWithRecent(ctx context.Context, domainIDs []string, recentLimit int) ([]store.ExpertisePortraitLessonRecord, error)
	ListRules(ctx context.Context) ([]store.ExpertiseRuleGroupRecord, error)
	CountUndistilledRejectionRounds(ctx context.Context) (int, error)
	ListLessonSources(ctx context.Context, lessonID string, limit int) ([]store.ExpertiseLessonSourceRecord, error)
	ListLessonRevisions(ctx context.Context, lessonID string, limit int) ([]store.ExpertiseLessonRevisionView, error)
	CreateRule(ctx context.Context, input store.CreateRuleInput) (*store.CreateRuleResult, error)
	UpdateRule(ctx context.Context, lessonID string, patch core.ExpertiseRuleUpdatePatch) (*store.UpdateRuleResult, error)
	ReorderRule(ctx context.Context, domainID, lessonID string, beforeID *string) (*store.ReorderRuleResult, error)
	MoveRule(ctx context.Context, lessonID, domainID string) (*store.MoveRuleResult, error)
	MergeRules(ctx context.Context, fromID, intoID string) (*store.MergeRulesResult, error)
	RestoreLesson(ctx context.Context, lessonID string) (bool, error)
	RetireLesson(ctx context.Context, lessonID string) (bool, error)
	TeachLesson(ctx context.Context, input store.TeachLessonInput) (*store.TeachLessonResult, error)
	ReviseLesson(ctx context.Context, lessonID, feedback string) (*store.ReviseLessonResult, error)
	CommitDistilled(ctx context.Context, material store.DistilledMaterial, items []store.DistilledItem) ([]store.DistilledResult, error)
}

// ExpertiseMetricsPort is the run/hit/snapshot metrics persistence port
// consumed by ExpertiseService. *store.ExpertiseMetricsStore implements it.
type ExpertiseMetricsPort interface {
	ListSnapshots(ctx context.Context, domainID string) ([]store.ExpertiseSnapshotRecord, error)
	LatestSnapshots(ctx context.Context, domainIDs []string) ([]store.ExpertiseSnapshotRecord, error)
	SeriesForDomains(ctx context.Context, domainIDs []string) ([]store.ExpertiseSeriesRecord, error)
	ReliabilitySeries(ctx context.Context, domainIDs []string) ([]store.ExpertiseReliabilityRecord, error)
	CountRuns(ctx context.Context, domainID string) (int, error)
	RunHumanFlags(ctx context.Context, domainID string) ([]store.ExpertiseHumanFlagRecord, error)
	LessonStats(ctx context.Context, domainID string) (store.ExpertiseLessonStatsRecord, error)
	LayerCounts(ctx context.Context, domainID string) (map[string]int, error)
	CanonAnchorCounts(ctx context.Context, domainID string) (*store.ExpertiseCanonAnchorCounts, error)
	SetHitDecision(ctx context.Context, hitID string, decision *string) (*store.ExpertiseHitDecisionRecord, error)
}

var (
	_ ExpertiseDomainPort  = (*store.ExpertiseDomainStore)(nil)
	_ ExpertiseLessonPort  = (*store.ExpertiseLessonStore)(nil)
	_ ExpertiseMetricsPort = (*store.ExpertiseMetricsStore)(nil)
)
