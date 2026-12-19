package app

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// ExpertiseSeriesPoint is one snapshot point projected into the L0/L1 views.
type ExpertiseSeriesPoint struct {
	RunIndex       int
	ActiveCount    int
	LearnedTotal   int
	CompiledCount  int
	HadHumanInLoop bool
}

// ExpertiseReliabilityPoint is one per-run pass/violation count in the L0
// portrait.
type ExpertiseReliabilityPoint struct {
	RunIndex  int
	Pass      int
	Violation int
}

// ExpertiseRecentOutcome is one recent hit outcome on a portrait lesson.
type ExpertiseRecentOutcome struct {
	Pass         bool
	RunIndex     int
	SubjectID    string
	SubjectTitle *string
	SubjectType  string
}

// ExpertisePortraitLesson is one active lesson in the L0 portrait.
type ExpertisePortraitLesson struct {
	ID           string
	Code         string
	Title        string
	CreatedAt    time.Time
	HitCount     int
	LastHitAt    *time.Time
	Layer        *string
	Recent       []ExpertiseRecentOutcome
	TaughtByUser bool
}

// ExpertisePortraitDomain is one bound domain in the L0 portrait.
type ExpertisePortraitDomain struct {
	Domain          *store.ExpertiseDomainRecord
	LayerCanonRef   *string
	LastPracticedAt *time.Time
	Lessons         []ExpertisePortraitLesson
	Reliability     []ExpertiseReliabilityPoint
	RunCount        int
	Series          []ExpertiseSeriesPoint
}

// ExpertisePortrait is the L0 listByAgent result.
type ExpertisePortrait struct {
	Domains []ExpertisePortraitDomain
}

// ExpertiseDomainDetail is the L1 getDomain result.
type ExpertiseDomainDetail struct {
	Domain            *store.ExpertiseDomainRecord
	Series            []ExpertiseSeriesPoint
	RunCount          int
	LessonStats       store.ExpertiseLessonStatsRecord
	LayerCounts       map[string]int
	UnanchoredCount   int
	Maturity          core.ExpertiseMaturityProjection
	TailGain          int
	CanonAnchorCounts map[string]int
}

// ExpertiseLessonDetail is the L3 getLesson result.
type ExpertiseLessonDetail struct {
	Lesson *store.ExpertiseLessonRecord
	Hits   []store.ExpertiseLessonHitRecord
}

// ExpertiseRulesResult is the listRules result including the undistilled
// rejection backlog.
type ExpertiseRulesResult struct {
	BacklogRounds int
	Groups        []store.ExpertiseRuleGroupRecord
}
