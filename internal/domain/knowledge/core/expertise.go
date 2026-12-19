package core

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Expertise enums mirrored from packages/database/src/schemas/expertise.ts and
// packages/types/src/expertise.ts. They are plain strings in PostgreSQL; the
// core validates values before any store write.
const (
	ExpertiseEnforcementRemind = "remind"
	ExpertiseEnforcementBlock  = "block"

	ExpertiseDirectionPositive = "positive"
	ExpertiseDirectionNegative = "negative"

	ExpertiseCompilabilityCompiled      = "compiled"
	ExpertiseCompilabilityCompilable    = "compilable"
	ExpertiseCompilabilityNotCompilable = "not-compilable"

	ExpertiseReasonKindMechanism = "mechanism"
	ExpertiseReasonKindTaste     = "taste"

	ExpertiseReasonSourceReviewer = "reviewer"
	ExpertiseReasonSourceInferred = "inferred"

	ExpertisePolarityBad  = "bad"
	ExpertisePolarityGood = "good"
	ExpertisePolarityRule = "rule"

	ExpertiseLessonStatusActive   = "active"
	ExpertiseLessonStatusRejected = "rejected"
	ExpertiseLessonStatusRetired  = "retired"

	ExpertiseContributionModeReadOnly   = "read-only"
	ExpertiseContributionModeContribute = "contribute"
	ExpertiseContributionModeDerive     = "derive"
	ExpertiseHitDecisionAgree           = "agree"
	ExpertiseHitDecisionReject          = "reject"
	ExpertiseHitDecisionIncident        = "incident"
	ExpertiseLayerSourceCanonical       = "canonical"
	ExpertiseLayerSourceInvented        = "invented"
	ExpertiseTierCore                   = "core"
	ExpertiseTierNiche                  = "niche"
	ExpertiseTierUnused                 = "unused"
	expertiseCoreCutRatio               = 0.4
	expertiseCoreCutMin                 = 2
	expertiseLessonTitleMaxRunes        = 80
	expertiseLessonTitleTruncatedRunes  = 79
	expertiseDomainSlugTitleMaxRunes    = 40
	expertiseDomainSlugIDSuffixRunes    = 6
)

// ExpertiseLessonSection mirrors ExpertiseLessonSection in
// packages/types/src/expertise.ts: a keyed body part stored in the sections
// jsonb array.
type ExpertiseLessonSection struct {
	Key  string `json:"key"`
	Body string `json:"body"`
}

// IsValidExpertiseEnforcement reports whether value is a known enforcement.
func IsValidExpertiseEnforcement(value string) bool {
	return value == ExpertiseEnforcementRemind || value == ExpertiseEnforcementBlock
}

// IsValidExpertiseDirection reports whether value is a known rule direction.
func IsValidExpertiseDirection(value string) bool {
	return value == ExpertiseDirectionPositive || value == ExpertiseDirectionNegative
}

// IsValidExpertiseCompilability reports whether value is a known compilability.
func IsValidExpertiseCompilability(value string) bool {
	switch value {
	case ExpertiseCompilabilityCompiled,
		ExpertiseCompilabilityCompilable,
		ExpertiseCompilabilityNotCompilable:
		return true
	default:
		return false
	}
}

// IsValidExpertiseReasonKind reports whether value is a known reason kind.
func IsValidExpertiseReasonKind(value string) bool {
	return value == ExpertiseReasonKindMechanism || value == ExpertiseReasonKindTaste
}

// IsValidExpertiseContributionMode reports whether value is a known binding
// contribution mode.
func IsValidExpertiseContributionMode(value string) bool {
	switch value {
	case ExpertiseContributionModeReadOnly,
		ExpertiseContributionModeContribute,
		ExpertiseContributionModeDerive:
		return true
	default:
		return false
	}
}

// IsValidExpertiseHitDecision reports whether value is a known hit decision.
func IsValidExpertiseHitDecision(value string) bool {
	switch value {
	case ExpertiseHitDecisionAgree, ExpertiseHitDecisionReject, ExpertiseHitDecisionIncident:
		return true
	default:
		return false
	}
}

// IsValidExpertiseLayerSource reports whether value is canonical or invented.
func IsValidExpertiseLayerSource(value string) bool {
	return value == ExpertiseLayerSourceCanonical || value == ExpertiseLayerSourceInvented
}

var (
	expertiseWhitespaceRun = regexp.MustCompile(`\s+`)
	expertiseLessonCodeRe  = regexp.MustCompile(`^P-(\d+)$`)
)

// NormalizeExpertiseDomainSlug mirrors the slug derivation in
// packages/database/src/models/expertise/domains.ts:52-53:
//
//	`${title.slice(0, 40).replaceAll(/\s+/g, '-').toLowerCase()}-${id.slice(-6)}`
//
// JavaScript slices UTF-16 code units; Go slices runes, an intentional
// difference documented in the store README.
func NormalizeExpertiseDomainSlug(title, id string) string {
	runes := []rune(title)
	if len(runes) > expertiseDomainSlugTitleMaxRunes {
		runes = runes[:expertiseDomainSlugTitleMaxRunes]
	}
	prefix := strings.ToLower(expertiseWhitespaceRun.ReplaceAllString(string(runes), "-"))
	idRunes := []rune(id)
	if len(idRunes) > expertiseDomainSlugIDSuffixRunes {
		idRunes = idRunes[len(idRunes)-expertiseDomainSlugIDSuffixRunes:]
	}
	return prefix + "-" + string(idRunes)
}

// ExpertiseAnchorCandidateInput is the baseline createDomain candidate input.
type ExpertiseAnchorCandidateInput struct {
	Title         string
	DomainFilter  string
	OutOfScope    string
	LayerCanonRef string
	Rationale     string
	LayerSource   string
	Layers        any
	CanonEntries  any
}

// BuildExpertiseAnchorCandidate builds the chosen anchor candidate jsonb value
// mirroring createDomain in
// packages/database/src/models/expertise/domains.ts:55-66: absent optional
// strings are omitted, layers/canonEntries default to empty arrays and the
// candidate key is "chosen".
func BuildExpertiseAnchorCandidate(in ExpertiseAnchorCandidateInput) map[string]any {
	layers := in.Layers
	if layers == nil {
		layers = []any{}
	}
	canonEntries := in.CanonEntries
	if canonEntries == nil {
		canonEntries = []any{}
	}
	layerSource := in.LayerSource
	if layerSource == "" {
		layerSource = ExpertiseLayerSourceInvented
	}
	candidate := map[string]any{
		"canonEntries": canonEntries,
		"domainFilter": in.DomainFilter,
		"key":          "chosen",
		"layers":       layers,
		"layerSource":  layerSource,
		"title":        in.Title,
	}
	if layerCanonRef := strings.TrimSpace(in.LayerCanonRef); layerCanonRef != "" {
		candidate["layerCanonRef"] = layerCanonRef
	}
	if outOfScope := strings.TrimSpace(in.OutOfScope); outOfScope != "" {
		candidate["outOfScope"] = outOfScope
	}
	if rationale := strings.TrimSpace(in.Rationale); rationale != "" {
		candidate["rationale"] = rationale
	}
	return candidate
}

// NextExpertiseLessonCode returns the next domain-local P-nn code, mirroring
// nextLessonCode in packages/database/src/models/expertise/filing.ts:24-38 and
// teachLesson in lessons.ts:25-47. Non-matching codes are ignored.
func NextExpertiseLessonCode(existingCodes []string) string {
	max := 0
	for _, code := range existingCodes {
		match := expertiseLessonCodeRe.FindStringSubmatch(code)
		if match == nil {
			continue
		}
		n, err := strconv.Atoi(match[1])
		if err != nil || n <= max {
			continue
		}
		max = n
	}
	return fmt.Sprintf("P-%02d", max+1)
}

// ExpertiseLessonSectionsForRule builds the initial sections of a hand-written
// rule (filing.ts createRule:97-102): the rule body is the title, followed by
// non-empty why/how/limits.
func ExpertiseLessonSectionsForRule(title, why, how, limits string) []ExpertiseLessonSection {
	title = strings.TrimSpace(title)
	sections := []ExpertiseLessonSection{{Key: "rule", Body: title}}
	for _, entry := range []struct {
		key  string
		body string
	}{
		{"why", why},
		{"how", how},
		{"limits", limits},
	} {
		if body := strings.TrimSpace(entry.body); body != "" {
			sections = append(sections, ExpertiseLessonSection{Key: entry.key, Body: body})
		}
	}
	return sections
}

// ExpertiseLessonTitleFromText mirrors teachLesson's title derivation
// (lessons.ts:29-30): >80 code units becomes the first 79 plus an ellipsis.
func ExpertiseLessonTitleFromText(text string) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > expertiseLessonTitleMaxRunes {
		runes := []rune(text)
		return string(runes[:expertiseLessonTitleTruncatedRunes]) + "…"
	}
	return text
}

// ReviseExpertiseLessonSections mirrors reviseLesson (lessons.ts:64-67): drop
// any previous limits section and append the trimmed feedback as limits.
func ReviseExpertiseLessonSections(
	sections []ExpertiseLessonSection,
	feedback string,
) []ExpertiseLessonSection {
	next := make([]ExpertiseLessonSection, 0, len(sections)+1)
	for _, section := range sections {
		if section.Key == "limits" {
			continue
		}
		next = append(next, section)
	}
	return append(next, ExpertiseLessonSection{Key: "limits", Body: strings.TrimSpace(feedback)})
}

// ExpertiseRuleUpdateState is the subset of a lesson row needed to plan an
// edit from the rule document.
type ExpertiseRuleUpdateState struct {
	Title           string
	Sections        []ExpertiseLessonSection
	CurrentRevision int
}

// ExpertiseRuleSectionPatch mirrors RuleSectionPatch in
// packages/database/src/repositories/expertiseRules/index.ts:10. A present key
// replaces (or, when empty/blank, removes) that section; nil leaves it alone.
type ExpertiseRuleSectionPatch struct {
	Rule   *string
	Why    *string
	How    *string
	Limits *string
}

// HasAny reports whether any section key was provided in the patch.
func (p *ExpertiseRuleSectionPatch) HasAny() bool {
	return p != nil && (p.Rule != nil || p.Why != nil || p.How != nil || p.Limits != nil)
}

// ExpertiseRuleUpdatePatch mirrors UpdateRulePatch in
// packages/database/src/repositories/expertiseRules/index.ts:43-51.
type ExpertiseRuleUpdatePatch struct {
	Title         *string
	Enforcement   *string
	Direction     *string
	Compilability *string
	ReasonKind    *string
	Sections      *ExpertiseRuleSectionPatch
}

// ExpertiseRuleUpdatePlan is the pure result of ApplyExpertiseRuleUpdate.
type ExpertiseRuleUpdatePlan struct {
	Title           string
	TitleChanged    bool
	Sections        []ExpertiseLessonSection
	SectionsChanged bool
	Revision        int
	Versioned       bool
	Feedback        *string
	PrevTitle       *string
	Enforcement     *string
	Direction       *string
	Compilability   *string
	ReasonKind      *string
}

// ApplyExpertiseRuleUpdate mirrors ExpertiseRuleRepository.updateRule
// (packages/database/src/repositories/expertiseRules/index.ts:69-131) without
// touching storage: title/section wording edits bump the revision and produce
// revision metadata, while switches are not versioned. A blank title is
// ignored (baseline Boolean(title)); a present but blank section removes it
// (baseline body?.trim() then if (text) push).
func ApplyExpertiseRuleUpdate(
	state ExpertiseRuleUpdateState,
	patch ExpertiseRuleUpdatePatch,
) (ExpertiseRuleUpdatePlan, error) {
	if patch.Enforcement != nil && !IsValidExpertiseEnforcement(*patch.Enforcement) {
		return ExpertiseRuleUpdatePlan{}, fmt.Errorf("invalid enforcement")
	}
	if patch.Direction != nil && !IsValidExpertiseDirection(*patch.Direction) {
		return ExpertiseRuleUpdatePlan{}, fmt.Errorf("invalid direction")
	}
	if patch.Compilability != nil && !IsValidExpertiseCompilability(*patch.Compilability) {
		return ExpertiseRuleUpdatePlan{}, fmt.Errorf("invalid compilability")
	}
	if patch.ReasonKind != nil && !IsValidExpertiseReasonKind(*patch.ReasonKind) {
		return ExpertiseRuleUpdatePlan{}, fmt.Errorf("invalid reason kind")
	}

	title := state.Title
	titleChanged := false
	if patch.Title != nil {
		trimmed := strings.TrimSpace(*patch.Title)
		if trimmed != "" && trimmed != state.Title {
			title = trimmed
			titleChanged = true
		}
	}

	sections := append([]ExpertiseLessonSection(nil), state.Sections...)
	sectionsChanged := false
	if patch.Sections != nil {
		present := map[string]*string{}
		if patch.Sections.Rule != nil {
			present["rule"] = patch.Sections.Rule
		}
		if patch.Sections.Why != nil {
			present["why"] = patch.Sections.Why
		}
		if patch.Sections.How != nil {
			present["how"] = patch.Sections.How
		}
		if patch.Sections.Limits != nil {
			present["limits"] = patch.Sections.Limits
		}
		filtered := make([]ExpertiseLessonSection, 0, len(sections)+len(present))
		for _, section := range sections {
			if _, removed := present[section.Key]; removed {
				continue
			}
			filtered = append(filtered, section)
		}
		order := []struct {
			key   string
			value *string
		}{
			{"rule", patch.Sections.Rule},
			{"why", patch.Sections.Why},
			{"how", patch.Sections.How},
			{"limits", patch.Sections.Limits},
		}
		for _, entry := range order {
			if entry.value == nil {
				continue
			}
			if body := strings.TrimSpace(*entry.value); body != "" {
				filtered = append(filtered, ExpertiseLessonSection{Key: entry.key, Body: body})
			}
		}
		sections = filtered
		sectionsChanged = true
	}

	// The rule sentence and the title are the same words seen from two places.
	if titleChanged && (patch.Sections == nil || patch.Sections.Rule == nil || *patch.Sections.Rule == "") {
		replaced := []ExpertiseLessonSection{{Key: "rule", Body: title}}
		for _, section := range sections {
			if section.Key == "rule" {
				continue
			}
			replaced = append(replaced, section)
		}
		sections = replaced
		sectionsChanged = true
	}

	versioned := titleChanged || sectionsChanged
	revision := state.CurrentRevision
	if versioned {
		revision++
	}
	plan := ExpertiseRuleUpdatePlan{
		Title:           title,
		TitleChanged:    titleChanged,
		Sections:        sections,
		SectionsChanged: sectionsChanged,
		Revision:        revision,
		Versioned:       versioned,
		Enforcement:     patch.Enforcement,
		Direction:       patch.Direction,
		Compilability:   patch.Compilability,
		ReasonKind:      patch.ReasonKind,
	}
	if !versioned {
		return plan, nil
	}
	if titleChanged {
		feedback := title
		plan.Feedback = &feedback
		prevTitle := state.Title
		plan.PrevTitle = &prevTitle
		return plan, nil
	}
	// Baseline picks Object.values(patch.sections ?? {}).find(Boolean)?.trim().
	// Object key order for the patch shape is rule, why, how, limits.
	if patch.Sections != nil {
		for _, value := range []*string{
			patch.Sections.Rule,
			patch.Sections.Why,
			patch.Sections.How,
			patch.Sections.Limits,
		} {
			if value == nil || *value == "" {
				continue
			}
			feedback := strings.TrimSpace(*value)
			plan.Feedback = &feedback
			break
		}
	}
	return plan, nil
}

// ExpertiseCoreCutThreshold mirrors the tier cut in
// packages/database/src/models/expertise/index.ts:28-29 and :315-316:
// max(2, round(maxHit * 0.4)).
func ExpertiseCoreCutThreshold(maxHit int) int {
	cut := int(math.Floor(float64(maxHit)*expertiseCoreCutRatio + 0.5))
	if cut < expertiseCoreCutMin {
		return expertiseCoreCutMin
	}
	return cut
}

// ExpertiseLessonTier returns core / niche / unused for a lesson hit count
// given the domain's maximum hit count.
func ExpertiseLessonTier(hitCount, maxHit int) string {
	if hitCount >= ExpertiseCoreCutThreshold(maxHit) {
		return ExpertiseTierCore
	}
	if hitCount > 0 {
		return ExpertiseTierNiche
	}
	return ExpertiseTierUnused
}

// ExpertiseReachKey mirrors reachOf in
// packages/database/src/models/expertise/domains.ts:99-107: any enabled
// non-agent binding makes the reach "mine"; otherwise the sorted unique agent
// ids form "agent:a,b" or "unbound".
func ExpertiseReachKey(agentIDs []string, hasNonAgentBinding bool) string {
	if hasNonAgentBinding {
		return "mine"
	}
	unique := make([]string, 0, len(agentIDs))
	seen := make(map[string]struct{}, len(agentIDs))
	for _, id := range agentIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	sort.Strings(unique)
	if len(unique) == 0 {
		return "unbound"
	}
	return "agent:" + strings.Join(unique, ",")
}

// ResolveExpertiseLineage returns the scoped lineage for root, mirroring
// resolveLineages in packages/database/src/models/expertise/lineage.ts:152-194.
// parents maps each visible lesson id to its generalizedFromIds plus
// salvagedFromId. A root absent from parents (out of scope) yields an empty
// lineage; otherwise the result starts with root and includes every reachable
// ancestor without duplicates, bounded against cycles.
func ResolveExpertiseLineage(root string, parents map[string][]string) []string {
	if _, ok := parents[root]; !ok {
		return nil
	}
	seen := map[string]struct{}{root: {}}
	order := []string{root}
	stack := []string{root}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, parent := range parents[current] {
			if parent == "" {
				continue
			}
			if _, ok := seen[parent]; ok {
				continue
			}
			seen[parent] = struct{}{}
			order = append(order, parent)
			stack = append(stack, parent)
		}
	}
	return order
}

// ExpertiseMaturityInput is the snapshot subset consumed by toMaturity in
// apps/server/src/routers/lambda/expertise.ts:71-95.
type ExpertiseMaturityInput struct {
	HasSnapshot   bool
	FitComputedAt *time.Time
	TauPinned     bool
	FitConfidence *string
	FitR2         *float64
	FitSampleSize *int
	Maturity      *float64
	ObservedSpan  *float64
	PInf          *float64
	PlateauKind   *string
	Tau           *float64
}

// ExpertiseMaturityProjection mirrors the router's toMaturity return value:
// fitted maturity is exposed only when the model has enough trustworthy
// evidence. Speculative is true when observedSpan < 1.
type ExpertiseMaturityProjection struct {
	Usable        bool
	Reason        string
	Maturity      *float64
	Tau           *float64
	PInf          *float64
	FitR2         *float64
	FitSampleSize *int
	ObservedSpan  *float64
	PlateauKind   *string
	Speculative   bool
}

// ProjectExpertiseMaturity mirrors toMaturity in the baseline expertise
// router. Note that the low-confidence branch keeps plateauKind; the
// no-data/pending/tau-pinned branches do not.
func ProjectExpertiseMaturity(in ExpertiseMaturityInput) ExpertiseMaturityProjection {
	if !in.HasSnapshot {
		return ExpertiseMaturityProjection{Reason: "no-data"}
	}
	if in.FitComputedAt == nil {
		return ExpertiseMaturityProjection{Reason: "pending"}
	}
	if in.TauPinned {
		return ExpertiseMaturityProjection{Reason: "tau-pinned"}
	}
	if in.FitConfidence == nil || *in.FitConfidence != "ok" {
		return ExpertiseMaturityProjection{
			Reason:      "low-confidence",
			PlateauKind: in.PlateauKind,
		}
	}
	speculative := in.ObservedSpan == nil || *in.ObservedSpan < 1
	return ExpertiseMaturityProjection{
		Usable:        true,
		Maturity:      in.Maturity,
		Tau:           in.Tau,
		PInf:          in.PInf,
		FitR2:         in.FitR2,
		FitSampleSize: in.FitSampleSize,
		ObservedSpan:  in.ObservedSpan,
		PlateauKind:   in.PlateauKind,
		Speculative:   speculative,
	}
}
