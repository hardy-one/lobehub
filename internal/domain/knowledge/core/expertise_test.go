package core

import (
	"reflect"
	"testing"
	"time"
)

func TestNormalizeExpertiseDomainSlug(t *testing.T) {
	cases := []struct {
		title string
		id    string
		want  string
	}{
		{"My  Great Title", "epd_123456abcdef", "my-great-title-abcdef"},
		{"Leading and trailing", "epd_abcdef12", "leading-and-trailing-cdef12"},
		{"0123456789012345678901234567890123456789EXTRA", "epd_xx987654", "0123456789012345678901234567890123456789-987654"},
		{"", "epd_abcd", "-d_abcd"},
	}
	for _, tc := range cases {
		if got := NormalizeExpertiseDomainSlug(tc.title, tc.id); got != tc.want {
			t.Errorf("NormalizeExpertiseDomainSlug(%q, %q) = %q, want %q", tc.title, tc.id, got, tc.want)
		}
	}
}

func TestNextExpertiseLessonCode(t *testing.T) {
	cases := []struct {
		codes []string
		want  string
	}{
		{nil, "P-01"},
		{[]string{"P-01", "P-09"}, "P-10"},
		{[]string{"P-09", "P-10"}, "P-11"},
		{[]string{"C-05", "P-99", "P-100"}, "P-101"},
		{[]string{"garbage", "P-x"}, "P-01"},
	}
	for _, tc := range cases {
		if got := NextExpertiseLessonCode(tc.codes); got != tc.want {
			t.Errorf("NextExpertiseLessonCode(%v) = %q, want %q", tc.codes, got, tc.want)
		}
	}
}

func TestBuildExpertiseAnchorCandidate(t *testing.T) {
	candidate := BuildExpertiseAnchorCandidate(ExpertiseAnchorCandidateInput{
		Title:         "Design",
		DomainFilter:  "Is it a product insight?",
		OutOfScope:    "  ",
		LayerCanonRef: " canon ",
		Rationale:     " why ",
	})
	if candidate["key"] != "chosen" || candidate["title"] != "Design" ||
		candidate["domainFilter"] != "Is it a product insight?" ||
		candidate["layerSource"] != ExpertiseLayerSourceInvented ||
		candidate["layerCanonRef"] != "canon" || candidate["rationale"] != "why" {
		t.Fatalf("candidate = %#v", candidate)
	}
	if _, ok := candidate["outOfScope"]; ok {
		t.Fatal("blank outOfScope should be omitted")
	}
	if layers, ok := candidate["layers"].([]any); !ok || len(layers) != 0 {
		t.Fatalf("layers default = %#v", candidate["layers"])
	}
	if entries, ok := candidate["canonEntries"].([]any); !ok || len(entries) != 0 {
		t.Fatalf("canonEntries default = %#v", candidate["canonEntries"])
	}
}

func TestExpertiseLessonSectionsAndTitle(t *testing.T) {
	sections := ExpertiseLessonSectionsForRule(" Rule ", " why ", "", " limits ")
	want := []ExpertiseLessonSection{
		{Key: "rule", Body: "Rule"},
		{Key: "why", Body: "why"},
		{Key: "limits", Body: "limits"},
	}
	if !reflect.DeepEqual(sections, want) {
		t.Fatalf("sections = %#v, want %#v", sections, want)
	}

	revised := ReviseExpertiseLessonSections(sections, "  new boundary  ")
	want = []ExpertiseLessonSection{
		{Key: "rule", Body: "Rule"},
		{Key: "why", Body: "why"},
		{Key: "limits", Body: "new boundary"},
	}
	if !reflect.DeepEqual(revised, want) {
		t.Fatalf("revised = %#v, want %#v", revised, want)
	}

	long := ""
	for i := 0; i < 90; i++ {
		long += "a"
	}
	title := ExpertiseLessonTitleFromText(long)
	if len([]rune(title)) != 80 || title[len(title)-len("…"):] != "…" {
		t.Fatalf("truncated title len = %d, title=%q", len([]rune(title)), title)
	}
	if got := ExpertiseLessonTitleFromText("  short  "); got != "short" {
		t.Fatalf("short title = %q", got)
	}
}

func TestApplyExpertiseRuleUpdate(t *testing.T) {
	state := ExpertiseRuleUpdateState{
		Title: "Original",
		Sections: []ExpertiseLessonSection{
			{Key: "rule", Body: "Original"},
			{Key: "why", Body: "because"},
		},
		CurrentRevision: 1,
	}

	t.Run("title change updates rule section and is versioned", func(t *testing.T) {
		newTitle := "  Better  "
		plan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{Title: &newTitle})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate: %v", err)
		}
		if !plan.TitleChanged || !plan.Versioned || plan.Revision != 2 || plan.Title != "Better" {
			t.Fatalf("plan = %#v", plan)
		}
		if plan.Feedback == nil || *plan.Feedback != "Better" {
			t.Fatalf("feedback = %v", plan.Feedback)
		}
		if plan.PrevTitle == nil || *plan.PrevTitle != "Original" {
			t.Fatalf("prevTitle = %v", plan.PrevTitle)
		}
		want := []ExpertiseLessonSection{
			{Key: "rule", Body: "Better"},
			{Key: "why", Body: "because"},
		}
		if !reflect.DeepEqual(plan.Sections, want) {
			t.Fatalf("sections = %#v, want %#v", plan.Sections, want)
		}
	})

	t.Run("blank title is ignored", func(t *testing.T) {
		blank := "   "
		plan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{Title: &blank})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate: %v", err)
		}
		if plan.TitleChanged || plan.Versioned || plan.Revision != 1 || plan.Title != "Original" {
			t.Fatalf("plan = %#v", plan)
		}
	})

	t.Run("sections patch replaces removes and adds", func(t *testing.T) {
		how := "  apply it  "
		limits := "   "
		plan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{
			Sections: &ExpertiseRuleSectionPatch{Why: nil, How: &how, Limits: &limits},
		})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate: %v", err)
		}
		if !plan.SectionsChanged || !plan.Versioned || plan.Revision != 2 || plan.TitleChanged {
			t.Fatalf("plan = %#v", plan)
		}
		// Why absent from the patch stays; only present keys are replaced.
		want := []ExpertiseLessonSection{
			{Key: "rule", Body: "Original"},
			{Key: "why", Body: "because"},
			{Key: "how", Body: "apply it"},
		}
		if !reflect.DeepEqual(plan.Sections, want) {
			t.Fatalf("sections = %#v, want %#v", plan.Sections, want)
		}
		if plan.Feedback == nil || *plan.Feedback != "apply it" {
			t.Fatalf("feedback = %v", plan.Feedback)
		}
	})

	t.Run("clearing all sections and empty patch still versioned", func(t *testing.T) {
		empty := ""
		plan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{
			Sections: &ExpertiseRuleSectionPatch{Why: &empty},
		})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate: %v", err)
		}
		want := []ExpertiseLessonSection{{Key: "rule", Body: "Original"}}
		if !reflect.DeepEqual(plan.Sections, want) || !plan.Versioned || plan.Revision != 2 {
			t.Fatalf("plan = %#v", plan)
		}
		if plan.Feedback != nil {
			t.Fatalf("feedback = %v, want nil", plan.Feedback)
		}
		emptyPlan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{
			Sections: &ExpertiseRuleSectionPatch{},
		})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate empty: %v", err)
		}
		if !emptyPlan.Versioned || emptyPlan.Revision != 2 || emptyPlan.Feedback != nil {
			t.Fatalf("empty plan = %#v", emptyPlan)
		}
	})

	t.Run("title change with explicit rule patch keeps patched rule", func(t *testing.T) {
		newTitle := "New"
		rule := "explicit rule"
		plan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{
			Title:    &newTitle,
			Sections: &ExpertiseRuleSectionPatch{Rule: &rule},
		})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate: %v", err)
		}
		if plan.Sections[0].Key != "why" || plan.Sections[1].Key != "rule" || plan.Sections[1].Body != "explicit rule" {
			t.Fatalf("sections = %#v", plan.Sections)
		}
		if plan.Feedback == nil || *plan.Feedback != "New" {
			t.Fatalf("feedback = %v", plan.Feedback)
		}
	})

	t.Run("switches only are not versioned", func(t *testing.T) {
		enforcement := ExpertiseEnforcementBlock
		direction := ExpertiseDirectionNegative
		plan, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{
			Enforcement: &enforcement,
			Direction:   &direction,
		})
		if err != nil {
			t.Fatalf("ApplyExpertiseRuleUpdate: %v", err)
		}
		if plan.Versioned || plan.Revision != 1 || plan.Feedback != nil || plan.PrevTitle != nil {
			t.Fatalf("plan = %#v", plan)
		}
		if *plan.Enforcement != ExpertiseEnforcementBlock || *plan.Direction != ExpertiseDirectionNegative {
			t.Fatalf("switches = %#v", plan)
		}
	})

	t.Run("invalid enum rejected", func(t *testing.T) {
		bad := "nope"
		if _, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{Enforcement: &bad}); err == nil {
			t.Fatal("expected invalid enforcement error")
		}
		if _, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{Direction: &bad}); err == nil {
			t.Fatal("expected invalid direction error")
		}
		if _, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{Compilability: &bad}); err == nil {
			t.Fatal("expected invalid compilability error")
		}
		if _, err := ApplyExpertiseRuleUpdate(state, ExpertiseRuleUpdatePatch{ReasonKind: &bad}); err == nil {
			t.Fatal("expected invalid reason kind error")
		}
	})
}

func TestExpertiseLessonTierAndReachAndLineage(t *testing.T) {
	if got := ExpertiseCoreCutThreshold(10); got != 4 {
		t.Fatalf("threshold(10) = %d, want 4", got)
	}
	if got := ExpertiseCoreCutThreshold(1); got != 2 {
		t.Fatalf("threshold(1) = %d, want 2", got)
	}
	if got := ExpertiseLessonTier(4, 10); got != ExpertiseTierCore {
		t.Fatalf("tier(4,10) = %q", got)
	}
	if got := ExpertiseLessonTier(2, 10); got != ExpertiseTierNiche {
		t.Fatalf("tier(2,10) = %q", got)
	}
	if got := ExpertiseLessonTier(0, 10); got != ExpertiseTierUnused {
		t.Fatalf("tier(0,10) = %q", got)
	}
	if got := ExpertiseLessonTier(2, 2); got != ExpertiseTierCore {
		t.Fatalf("tier(2,2) = %q", got)
	}

	if got := ExpertiseReachKey(nil, true); got != "mine" {
		t.Fatalf("reach mine = %q", got)
	}
	if got := ExpertiseReachKey([]string{"b", "a", "b"}, false); got != "agent:a,b" {
		t.Fatalf("reach agents = %q", got)
	}
	if got := ExpertiseReachKey(nil, false); got != "unbound" {
		t.Fatalf("reach unbound = %q", got)
	}

	parents := map[string][]string{
		"root":   {"merged", "salvaged"},
		"merged": {"older"},
		"older":  {"root"}, // cycle must not spin
	}
	lineage := ResolveExpertiseLineage("root", parents)
	want := map[string]bool{"root": true, "merged": true, "salvaged": true, "older": true}
	if len(lineage) != len(want) {
		t.Fatalf("lineage = %v", lineage)
	}
	for _, id := range lineage {
		if !want[id] {
			t.Fatalf("unexpected lineage id %q in %v", id, lineage)
		}
	}
	if got := ResolveExpertiseLineage("missing", parents); got != nil {
		t.Fatalf("out-of-scope lineage = %v, want nil", got)
	}
}

func TestProjectExpertiseMaturity(t *testing.T) {
	now := time.Now()
	ok := "ok"
	low := "low"
	plateau := "growing"
	observed := 0.5
	full := 1.5

	if got := ProjectExpertiseMaturity(ExpertiseMaturityInput{}); got.Usable || got.Reason != "no-data" {
		t.Fatalf("no-data projection = %#v", got)
	}
	if got := ProjectExpertiseMaturity(ExpertiseMaturityInput{HasSnapshot: true}); got.Usable || got.Reason != "pending" {
		t.Fatalf("pending projection = %#v", got)
	}
	if got := ProjectExpertiseMaturity(ExpertiseMaturityInput{
		HasSnapshot: true, FitComputedAt: &now, TauPinned: true,
	}); got.Usable || got.Reason != "tau-pinned" {
		t.Fatalf("tau-pinned projection = %#v", got)
	}
	lowProjection := ProjectExpertiseMaturity(ExpertiseMaturityInput{
		HasSnapshot: true, FitComputedAt: &now, FitConfidence: &low, PlateauKind: &plateau,
	})
	if lowProjection.Usable || lowProjection.Reason != "low-confidence" ||
		lowProjection.PlateauKind == nil || *lowProjection.PlateauKind != "growing" {
		t.Fatalf("low-confidence projection = %#v", lowProjection)
	}
	usable := ProjectExpertiseMaturity(ExpertiseMaturityInput{
		HasSnapshot: true, FitComputedAt: &now, FitConfidence: &ok, PlateauKind: &plateau,
		ObservedSpan: &observed,
	})
	if !usable.Usable || !usable.Speculative || usable.Reason != "" {
		t.Fatalf("usable speculative projection = %#v", usable)
	}
	usableFull := ProjectExpertiseMaturity(ExpertiseMaturityInput{
		HasSnapshot: true, FitComputedAt: &now, FitConfidence: &ok, PlateauKind: &plateau,
		ObservedSpan: &full,
	})
	if !usableFull.Usable || usableFull.Speculative {
		t.Fatalf("usable full projection = %#v", usableFull)
	}
}
