package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func expertiseStringPtr(value string) *string {
	return &value
}

func expertiseStores(userID string, workspaceID *string) (
	*store.ExpertiseDomainStore,
	*store.ExpertiseLessonStore,
	*store.ExpertiseMetricsStore,
) {
	opts := store.ExpertiseStoreOptions{UserID: userID, WorkspaceID: workspaceID}
	return store.NewExpertiseDomainStore(testDB, opts),
		store.NewExpertiseLessonStore(testDB, opts),
		store.NewExpertiseMetricsStore(testDB, opts)
}

func mustCreateExpertiseDomain(
	t *testing.T,
	domains *store.ExpertiseDomainStore,
	carrier store.ExpertiseDomainCarrier,
	title string,
) *store.ExpertiseDomainRecord {
	t.Helper()
	rec, err := domains.CreateDomain(testContext(t), store.CreateExpertiseDomainInput{
		Brief:        "brief for " + title,
		Title:        title,
		DomainFilter: "gate for " + title,
		Carrier:      carrier,
	})
	if err != nil {
		t.Fatalf("CreateDomain(%q): %v", title, err)
	}
	if rec == nil {
		t.Fatalf("CreateDomain(%q) returned nil", title)
	}
	return rec
}

func TestExpertiseDomainStoreCreateScopeBindingsAndInsights(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertAgent(t, "ag1", "alice")
	insertAgent(t, "ag2", "alice")
	execSQL(t, `INSERT INTO projects (id, name, user_id, workspace_id, visibility)
		VALUES ('proj1', 'Project One', 'alice', NULL, 'public')`)

	ctx := testContext(t)
	aliceDomains, _, _ := expertiseStores("alice", nil)
	bobDomains, _, _ := expertiseStores("bob", nil)

	created := mustCreateExpertiseDomain(t, aliceDomains, store.ExpertiseDomainCarrier{Type: "agent", ID: "ag1"}, "Design Review")
	if !strings.HasPrefix(created.ID, "epd_") {
		t.Fatalf("domain id = %q, want epd_ prefix", created.ID)
	}
	if created.Slug != "design-review-"+created.ID[len(created.ID)-6:] {
		t.Fatalf("slug = %q for id %q", created.Slug, created.ID)
	}
	if created.Title != "Design Review" || created.DomainFilter != "gate for Design Review" ||
		created.Description == nil || *created.Description != "brief for Design Review" {
		t.Fatalf("created domain = %#v", created)
	}
	if created.SeedState != "seeded" || created.AnchorChosenAt == nil ||
		created.AnchorChosenByUserID == nil || *created.AnchorChosenByUserID != "alice" {
		t.Fatalf("anchor fields = %#v", created)
	}
	if created.Visibility != "private" || created.Source != "user" || created.LayerSource != "invented" {
		t.Fatalf("defaults = %#v", created)
	}
	candidates, ok := created.AnchorCandidates.([]any)
	if !ok || len(candidates) != 1 {
		t.Fatalf("anchor candidates = %#v", created.AnchorCandidates)
	}
	candidate, _ := candidates[0].(map[string]any)
	if candidate["key"] != "chosen" || candidate["domainFilter"] != "gate for Design Review" {
		t.Fatalf("candidate = %#v", candidate)
	}

	found, err := aliceDomains.FindDomain(ctx, created.ID)
	if err != nil || found == nil || found.ID != created.ID {
		t.Fatalf("FindDomain alice = %#v, %v", found, err)
	}
	if foreign, err := bobDomains.FindDomain(ctx, created.ID); err != nil || foreign != nil {
		t.Fatalf("FindDomain bob = %#v, %v", foreign, err)
	}
	bound, err := aliceDomains.ListDomainsForAgent(ctx, "ag1")
	if err != nil || len(bound) != 1 || bound[0].Domain.ID != created.ID {
		t.Fatalf("ListDomainsForAgent ag1 = %#v, %v", bound, err)
	}
	if bound[0].Binding.ID == "" || bound[0].Binding.SortOrder != 0 {
		t.Fatalf("binding summary = %#v", bound[0].Binding)
	}
	if other, err := aliceDomains.ListDomainsForAgent(ctx, "ag2"); err != nil || len(other) != 0 {
		t.Fatalf("ListDomainsForAgent ag2 = %#v, %v", other, err)
	}
	if foreign, err := bobDomains.ListDomainsForAgent(ctx, "ag1"); err != nil || len(foreign) != 0 {
		t.Fatalf("bob ListDomainsForAgent = %#v, %v", foreign, err)
	}
	if missingAgent, err := aliceDomains.ListDomainsForAgent(ctx, "missing-agent"); err != nil || len(missingAgent) != 0 {
		t.Fatalf("missing agent = %#v, %v", missingAgent, err)
	}
	bindings, err := aliceDomains.ListBindings(ctx, created.ID)
	if err != nil || len(bindings) != 1 || bindings[0].AgentID == nil || *bindings[0].AgentID != "ag1" {
		t.Fatalf("ListBindings = %#v, %v", bindings, err)
	}
	if bindings[0].WorkspaceID != nil || bindings[0].AddedByUserID == nil || *bindings[0].AddedByUserID != "alice" {
		t.Fatalf("binding row = %#v", bindings[0])
	}
	if foreignBindings, err := bobDomains.ListBindings(ctx, created.ID); err != nil || len(foreignBindings) != 0 {
		t.Fatalf("bob ListBindings = %#v, %v", foreignBindings, err)
	}

	groupID, err := aliceDomains.CreateRuleGroup(ctx, "Rule  Group", "Is it a rule?", "exclude")
	if err != nil || groupID == "" {
		t.Fatalf("CreateRuleGroup = %q, %v", groupID, err)
	}
	if duplicate, err := aliceDomains.CreateRuleGroup(ctx, " rule  group ", "other gate", ""); err != nil || duplicate != groupID {
		t.Fatalf("duplicate group = %q, %v, want %q", duplicate, err, groupID)
	}
	ownerDomains, err := aliceDomains.ListDomainsForOwner(ctx)
	if err != nil || len(ownerDomains) != 1 || ownerDomains[0].Domain.ID != groupID {
		t.Fatalf("ListDomainsForOwner = %#v, %v", ownerDomains, err)
	}
	if ownerDomains[0].Binding.SortOrder != 0 {
		t.Fatalf("owner bound domain = %#v", ownerDomains[0])
	}
	newTitle := " Renamed Group "
	newGate := " New gate "
	updated, err := aliceDomains.UpdateDomain(ctx, groupID, store.ExpertiseDomainPatch{
		Title:      &newTitle,
		Gate:       &newGate,
		OutOfScope: store.SetOptional[*string](nil),
	})
	if err != nil || !updated {
		t.Fatalf("UpdateDomain = %v, %v", updated, err)
	}
	groupRec, err := aliceDomains.FindDomain(ctx, groupID)
	if err != nil || groupRec == nil || groupRec.Title != "Renamed Group" ||
		groupRec.DomainFilter != "New gate" || groupRec.OutOfScope != nil {
		t.Fatalf("updated group = %#v, %v", groupRec, err)
	}
	if updatedByBob, err := bobDomains.UpdateDomain(ctx, groupID, store.ExpertiseDomainPatch{Title: &newTitle}); err != nil || updatedByBob {
		t.Fatalf("bob UpdateDomain = %v, %v", updatedByBob, err)
	}

	// Binding CRUD on the agent-bound domain.
	contribute := "contribute"
	disabled := false
	sortFive := 5
	binding, err := aliceDomains.CreateBinding(ctx, store.CreateExpertiseBindingInput{
		DomainID:         created.ID,
		CarrierType:      "project",
		CarrierID:        "proj1",
		ContributionMode: &contribute,
		Enabled:          &disabled,
		SortOrder:        &sortFive,
	})
	if err != nil || binding == nil || binding.ProjectID == nil || *binding.ProjectID != "proj1" ||
		binding.ContributionMode != "contribute" || binding.Enabled || binding.SortOrder != 5 {
		t.Fatalf("CreateBinding = %#v, %v", binding, err)
	}
	allBindings, err := aliceDomains.ListBindings(ctx, created.ID)
	if err != nil || len(allBindings) != 2 || allBindings[0].AgentID == nil || allBindings[1].ProjectID == nil {
		t.Fatalf("bindings order = %#v, %v", allBindings, err)
	}
	enabled := true
	updatedBinding, err := aliceDomains.UpdateBinding(ctx, binding.ID, store.ExpertiseBindingPatch{
		ContributionMode: store.SetOptional("derive"),
		Enabled:          store.SetOptional(enabled),
		SortOrder:        store.SetOptional(1),
	})
	if err != nil || updatedBinding == nil || updatedBinding.ContributionMode != "derive" ||
		!updatedBinding.Enabled || updatedBinding.SortOrder != 1 {
		t.Fatalf("UpdateBinding = %#v, %v", updatedBinding, err)
	}
	if _, err := aliceDomains.UpdateBinding(ctx, binding.ID, store.ExpertiseBindingPatch{
		ContributionMode: store.SetOptional("invalid"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid contribution mode error = %v", err)
	}
	if updatedByBob, err := bobDomains.UpdateBinding(ctx, binding.ID, store.ExpertiseBindingPatch{
		Enabled: store.SetOptional(false),
	}); err != nil || updatedByBob != nil {
		t.Fatalf("bob UpdateBinding = %#v, %v", updatedByBob, err)
	}
	if _, err := aliceDomains.CreateBinding(ctx, store.CreateExpertiseBindingInput{
		DomainID: created.ID, CarrierType: "agent", CarrierID: "missing-agent",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing agent binding error = %v", err)
	}
	if _, err := aliceDomains.CreateBinding(ctx, store.CreateExpertiseBindingInput{
		DomainID: created.ID, CarrierType: "user", CarrierID: "bob",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user binding error = %v", err)
	}
	if deleted, err := bobDomains.DeleteBinding(ctx, binding.ID); err != nil || deleted {
		t.Fatalf("bob DeleteBinding = %v, %v", deleted, err)
	}
	if deleted, err := aliceDomains.DeleteBinding(ctx, binding.ID); err != nil || !deleted {
		t.Fatalf("DeleteBinding = %v, %v", deleted, err)
	}
	if deletedAgain, err := aliceDomains.DeleteBinding(ctx, binding.ID); err != nil || deletedAgain {
		t.Fatalf("DeleteBinding again = %v, %v", deletedAgain, err)
	}
	if remaining, err := aliceDomains.ListBindings(ctx, created.ID); err != nil || len(remaining) != 1 {
		t.Fatalf("remaining bindings = %#v, %v", remaining, err)
	}

	// Workspace scope isolation and public visibility.
	aliceWS, _, _ := expertiseStores("alice", expertiseStringPtr("ws1"))
	bobWS, _, _ := expertiseStores("bob", expertiseStringPtr("ws1"))
	carolWS, _, _ := expertiseStores("carol", expertiseStringPtr("ws2"))
	wsDomain := mustCreateExpertiseDomain(t, aliceWS, store.ExpertiseDomainCarrier{Type: "user"}, "Shared Domain")
	if wsDomain.WorkspaceID == nil || *wsDomain.WorkspaceID != "ws1" {
		t.Fatalf("workspace domain = %#v", wsDomain)
	}
	if rec, err := bobWS.FindDomain(ctx, wsDomain.ID); err != nil || rec != nil {
		t.Fatalf("bob sees alice private workspace domain: %#v, %v", rec, err)
	}
	execSQL(t, `UPDATE expertise_domains SET visibility = 'public' WHERE id = $1`, wsDomain.ID)
	if rec, err := bobWS.FindDomain(ctx, wsDomain.ID); err != nil || rec == nil {
		t.Fatalf("bob should see public workspace domain: %#v, %v", rec, err)
	}
	if rec, err := carolWS.FindDomain(ctx, wsDomain.ID); err != nil || rec != nil {
		t.Fatalf("carol cross-workspace sees domain: %#v, %v", rec, err)
	}
	if rec, err := aliceDomains.FindDomain(ctx, wsDomain.ID); err != nil || rec != nil {
		t.Fatalf("alice personal sees workspace domain: %#v, %v", rec, err)
	}
	if owner, err := aliceWS.ListDomainsForOwner(ctx); err != nil || len(owner) != 1 || owner[0].Domain.ID != wsDomain.ID {
		t.Fatalf("workspace owner domains = %#v, %v", owner, err)
	}
	if _, err := aliceWS.CreateBinding(ctx, store.CreateExpertiseBindingInput{
		DomainID: wsDomain.ID, CarrierType: "workspace", CarrierID: "ws2",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-workspace carrier binding error = %v", err)
	}

	// Constraints and input validation.
	if _, err := aliceDomains.CreateDomain(ctx, store.CreateExpertiseDomainInput{
		Brief: "b", Title: "  ", DomainFilter: "gate", Carrier: store.ExpertiseDomainCarrier{Type: "user"},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty title error = %v", err)
	}
	if _, err := aliceDomains.CreateDomain(ctx, store.CreateExpertiseDomainInput{
		Brief: "b", Title: "x", DomainFilter: "gate", LayerSource: "bogus",
		Carrier: store.ExpertiseDomainCarrier{Type: "user"},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid layer source error = %v", err)
	}
	if _, err := aliceDomains.CreateDomain(ctx, store.CreateExpertiseDomainInput{
		Brief: "b", Title: "x", DomainFilter: "gate", Carrier: store.ExpertiseDomainCarrier{Type: "agent", ID: "nope"},
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing agent carrier error = %v", err)
	}
	if _, err := aliceDomains.CreateDomain(ctx, store.CreateExpertiseDomainInput{
		Brief: "b", Title: "Dup", DomainFilter: "gate", Slug: "dup-slug",
		Carrier: store.ExpertiseDomainCarrier{Type: "user"},
	}); err != nil {
		t.Fatalf("first dup slug: %v", err)
	}
	if _, err := aliceDomains.CreateDomain(ctx, store.CreateExpertiseDomainInput{
		Brief: "b", Title: "Dup2", DomainFilter: "gate", Slug: "dup-slug",
		Carrier: store.ExpertiseDomainCarrier{Type: "user"},
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate slug error = %v", err)
	}
	nilStore := store.NewExpertiseDomainStore(nil, store.ExpertiseStoreOptions{UserID: "alice"})
	if _, err := nilStore.FindDomain(ctx, created.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := aliceDomains.FindDomain(canceled, created.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v", err)
	}

	// Insights: creation, ordering, dismissal, scope isolation.
	confidenceHigh := 0.9
	confidenceLow := 0.5
	cross, err := aliceDomains.CreateInsight(ctx, store.CreateExpertiseInsightInput{
		Kind: "cross", Headline: "Cross", Body: "Body", Confidence: &confidenceHigh,
	})
	if err != nil || cross == nil || cross.UserID == nil || *cross.UserID != "alice" {
		t.Fatalf("CreateInsight cross = %#v, %v", cross, err)
	}
	domainInsight, err := aliceDomains.CreateInsight(ctx, store.CreateExpertiseInsightInput{
		DomainID: &created.ID, Kind: "repeated-mistake", Headline: "Headline", Body: "Body",
		Evidence: []any{map[string]any{"type": "lesson", "ids": []any{"l1"}}}, Confidence: &confidenceLow,
	})
	if err != nil || domainInsight == nil || domainInsight.DomainID == nil || *domainInsight.DomainID != created.ID {
		t.Fatalf("CreateInsight domain = %#v, %v", domainInsight, err)
	}
	listed, err := aliceDomains.ListInsights(ctx, []string{created.ID})
	if err != nil || len(listed) != 2 || listed[0].ID != cross.ID || listed[1].ID != domainInsight.ID {
		t.Fatalf("ListInsights = %#v, %v", listed, err)
	}
	if bobInsights, err := bobDomains.ListInsights(ctx, []string{created.ID}); err != nil || len(bobInsights) != 0 {
		t.Fatalf("bob ListInsights = %#v, %v", bobInsights, err)
	}
	if dismissed, err := bobDomains.DismissInsight(ctx, domainInsight.ID, expertiseStringPtr("no")); err != nil || dismissed {
		t.Fatalf("bob DismissInsight = %v, %v", dismissed, err)
	}
	if dismissed, err := aliceDomains.DismissInsight(ctx, domainInsight.ID, expertiseStringPtr("wrong")); err != nil || !dismissed {
		t.Fatalf("DismissInsight = %v, %v", dismissed, err)
	}
	listed, err = aliceDomains.ListInsights(ctx, []string{created.ID})
	if err != nil || len(listed) != 1 || listed[0].ID != cross.ID {
		t.Fatalf("ListInsights after dismiss = %#v, %v", listed, err)
	}
	if dismissed, err := aliceDomains.DismissInsight(ctx, domainInsight.ID, nil); err != nil || !dismissed {
		t.Fatalf("DismissInsight again = %v, %v", dismissed, err)
	}
	if _, err := aliceDomains.CreateInsight(ctx, store.CreateExpertiseInsightInput{
		DomainID: expertiseStringPtr("missing"), Kind: "k", Headline: "h", Body: "b",
	}); !errors.Is(err, store.ErrExpertiseDomainNotFound) {
		t.Fatalf("CreateInsight missing domain error = %v", err)
	}

	// Delete cascades lessons, runs, hits, snapshots and insights.
	_, _, personalMetrics := expertiseStores("alice", nil)
	lesson, err := store.NewExpertiseLessonStore(testDB, store.ExpertiseStoreOptions{UserID: "alice"}).
		TeachLesson(ctx, store.TeachLessonInput{DomainID: created.ID, Text: "A lesson"})
	if err != nil || lesson == nil {
		t.Fatalf("TeachLesson for cascade: %v, %v", lesson, err)
	}
	run, err := personalMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: created.ID, ActorType: "agent", ActorID: "ag1",
		SubjectType: "standalone", SubjectID: "subj",
	})
	if err != nil || run == nil {
		t.Fatalf("CreateRun for cascade: %#v, %v", run, err)
	}
	if _, err := personalMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run.ID, LessonID: lesson.ID, DomainID: created.ID, Outcome: "pass",
	}); err != nil {
		t.Fatalf("CreateHit for cascade: %v", err)
	}
	if _, err := personalMetrics.CreateSnapshot(ctx, store.CreateExpertiseSnapshotInput{
		DomainID: created.ID, RunIndex: 1, LearnedTotal: 1, ActiveCount: 1,
	}); err != nil {
		t.Fatalf("CreateSnapshot for cascade: %v", err)
	}
	if deleted, err := bobDomains.DeleteDomain(ctx, created.ID); err != nil || deleted {
		t.Fatalf("bob DeleteDomain = %v, %v", deleted, err)
	}
	if deleted, err := aliceDomains.DeleteDomain(ctx, created.ID); err != nil || !deleted {
		t.Fatalf("DeleteDomain = %v, %v", deleted, err)
	}
	if rec, err := aliceDomains.FindDomain(ctx, created.ID); err != nil || rec != nil {
		t.Fatalf("deleted domain still visible: %#v, %v", rec, err)
	}
	for _, table := range []string{
		"expertise_bindings", "expertise_lessons", "expertise_runs",
		"expertise_hits", "expertise_domain_snapshots", "expertise_insights",
	} {
		var count int
		if err := testDB.QueryRowContext(ctx,
			"SELECT count(*)::int FROM "+table+" WHERE domain_id = $1", created.ID,
		).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s left %d rows after domain delete", table, count)
		}
	}
	if deleted, err := aliceDomains.DeleteDomain(ctx, created.ID); err != nil || deleted {
		t.Fatalf("DeleteDomain again = %v, %v", deleted, err)
	}
}

func TestExpertiseMetricsStoreRunsHitsSnapshotsAndPortrait(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{"alice", "bob"} {
		insertUser(t, userID)
	}
	insertAgent(t, "ag1", "alice")
	ctx := testContext(t)

	aliceDomains, aliceLessons, aliceMetrics := expertiseStores("alice", nil)
	bobDomains, bobLessons, bobMetrics := expertiseStores("bob", nil)
	domain := mustCreateExpertiseDomain(t, aliceDomains, store.ExpertiseDomainCarrier{Type: "user"}, "Metrics Domain")
	teach, err := aliceLessons.TeachLesson(ctx, store.TeachLessonInput{DomainID: domain.ID, Text: "Lesson one"})
	if err != nil || teach == nil {
		t.Fatalf("TeachLesson: %#v, %v", teach, err)
	}
	rule, err := aliceLessons.CreateRule(ctx, store.CreateRuleInput{DomainID: domain.ID, Title: "Rule two"})
	if err != nil || rule == nil {
		t.Fatalf("CreateRule: %#v, %v", rule, err)
	}
	execSQL(t, `UPDATE expertise_lessons SET layer = 'L1', canon_anchor = 'canon1', hit_count = 5 WHERE id = $1`, teach.ID)

	run1, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, ActorType: "agent", ActorID: "ag1",
		SubjectType: "standalone", SubjectID: "subj-1", HadHumanInLoop: true,
	})
	if err != nil || run1 == nil || run1.RunIndex != 1 || !run1.HadHumanInLoop {
		t.Fatalf("CreateRun run1 = %#v, %v", run1, err)
	}
	run2, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, ActorType: "user", ActorID: "alice",
		SubjectType: "topic", SubjectID: "topic1",
	})
	if err != nil || run2 == nil || run2.RunIndex != 2 {
		t.Fatalf("CreateRun run2 = %#v, %v", run2, err)
	}
	explicitIndex := 5
	run5, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, RunIndex: &explicitIndex, IsSeedRun: true,
		ActorType: "user", ActorID: "alice", SubjectType: "standalone", SubjectID: "seed",
	})
	if err != nil || run5 == nil || run5.RunIndex != 5 || !run5.IsSeedRun {
		t.Fatalf("CreateRun run5 = %#v, %v", run5, err)
	}
	if _, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, RunIndex: &explicitIndex,
		ActorType: "user", ActorID: "alice", SubjectType: "standalone", SubjectID: "dup",
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate run index error = %v", err)
	}
	if foreign, err := bobMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, ActorType: "user", ActorID: "bob",
		SubjectType: "standalone", SubjectID: "subj",
	}); err != nil || foreign != nil {
		t.Fatalf("bob CreateRun = %#v, %v", foreign, err)
	}
	if _, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, ActorType: "", ActorID: "alice",
		SubjectType: "standalone", SubjectID: "subj",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid run error = %v", err)
	}

	passHit, err := aliceMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run1.ID, LessonID: teach.ID, DomainID: domain.ID, Outcome: "pass",
		Where: expertiseStringPtr("line 1"), Note: expertiseStringPtr("ok"), Example: expertiseStringPtr("ex"),
	})
	if err != nil || passHit == nil || passHit.Outcome != "pass" || passHit.Where == nil || *passHit.Where != "line 1" {
		t.Fatalf("CreateHit pass = %#v, %v", passHit, err)
	}
	violationHit, err := aliceMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run1.ID, LessonID: rule.ID, DomainID: domain.ID, Outcome: "violation",
		Severity: expertiseStringPtr("high"),
	})
	if err != nil || violationHit == nil {
		t.Fatalf("CreateHit violation = %#v, %v", violationHit, err)
	}
	if _, err := aliceMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run2.ID, LessonID: teach.ID, DomainID: domain.ID, Outcome: "pass",
	}); err != nil {
		t.Fatalf("CreateHit run2: %v", err)
	}
	if _, err := aliceMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run2.ID, LessonID: teach.ID, DomainID: domain.ID, Outcome: "bad",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid outcome error = %v", err)
	}
	if _, err := aliceMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run2.ID, LessonID: "00000000-0000-0000-0000-000000000001", DomainID: domain.ID, Outcome: "pass",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing lesson reference error = %v", err)
	}
	if foreignHit, err := bobMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run2.ID, LessonID: teach.ID, DomainID: domain.ID, Outcome: "pass",
	}); err != nil || foreignHit != nil {
		t.Fatalf("bob CreateHit = %#v, %v", foreignHit, err)
	}

	decided, err := aliceMetrics.SetHitDecision(ctx, passHit.ID, expertiseStringPtr("agree"))
	if err != nil || decided == nil || decided.UserDecision == nil || *decided.UserDecision != "agree" ||
		decided.UserDecisionAt == nil {
		t.Fatalf("SetHitDecision agree = %#v, %v", decided, err)
	}
	cleared, err := aliceMetrics.SetHitDecision(ctx, passHit.ID, nil)
	if err != nil || cleared == nil || cleared.UserDecision != nil || cleared.UserDecisionAt != nil {
		t.Fatalf("SetHitDecision clear = %#v, %v", cleared, err)
	}
	if _, err := aliceMetrics.SetHitDecision(ctx, passHit.ID, expertiseStringPtr("bad")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid decision error = %v", err)
	}
	if foreign, err := bobMetrics.SetHitDecision(ctx, passHit.ID, expertiseStringPtr("reject")); err != nil || foreign != nil {
		t.Fatalf("bob SetHitDecision = %#v, %v", foreign, err)
	}

	runs, err := aliceMetrics.ListRuns(ctx, domain.ID, 0)
	if err != nil || len(runs) != 3 || runs[0].RunIndex != 5 || runs[2].RunIndex != 1 {
		t.Fatalf("ListRuns = %#v, %v", runs, err)
	}
	if limited, err := aliceMetrics.ListRuns(ctx, domain.ID, 1); err != nil || len(limited) != 1 || limited[0].RunIndex != 5 {
		t.Fatalf("ListRuns limit = %#v, %v", limited, err)
	}
	if count, err := aliceMetrics.CountRuns(ctx, domain.ID); err != nil || count != 3 {
		t.Fatalf("CountRuns = %d, %v", count, err)
	}
	if bobCount, err := bobMetrics.CountRuns(ctx, domain.ID); err != nil || bobCount != 0 {
		t.Fatalf("bob CountRuns = %d, %v", bobCount, err)
	}
	flags, err := aliceMetrics.RunHumanFlags(ctx, domain.ID)
	if err != nil || len(flags) != 3 || !flags[0].HadHumanInLoop || flags[1].HadHumanInLoop {
		t.Fatalf("RunHumanFlags = %#v, %v", flags, err)
	}
	stats, err := aliceMetrics.LessonStats(ctx, domain.ID)
	if err != nil || stats.Total != 2 || stats.Hits != 5 || stats.Unused != 1 {
		t.Fatalf("LessonStats = %#v, %v", stats, err)
	}
	layerCounts, err := aliceMetrics.LayerCounts(ctx, domain.ID)
	if err != nil || layerCounts["L1"] != 1 || len(layerCounts) != 1 {
		t.Fatalf("LayerCounts = %#v, %v", layerCounts, err)
	}
	canon, err := aliceMetrics.CanonAnchorCounts(ctx, domain.ID)
	if err != nil || canon.ByKey["canon1"] != 1 || canon.Unanchored != 1 {
		t.Fatalf("CanonAnchorCounts = %#v, %v", canon, err)
	}

	// Snapshots.
	firstSnapshot, err := aliceMetrics.CreateSnapshot(ctx, store.CreateExpertiseSnapshotInput{
		DomainID: domain.ID, RunID: &run1.ID, RunIndex: 1, LearnedTotal: 2, ActiveCount: 2,
		CompiledCount: 1, LayerCounts: map[string]any{"L1": 1},
	})
	if err != nil || firstSnapshot == nil || firstSnapshot.ID == "" || firstSnapshot.RunID == nil {
		t.Fatalf("CreateSnapshot first = %#v, %v", firstSnapshot, err)
	}
	if _, err := aliceMetrics.CreateSnapshot(ctx, store.CreateExpertiseSnapshotInput{
		DomainID: domain.ID, RunIndex: 1, LearnedTotal: 1, ActiveCount: 1,
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate snapshot error = %v", err)
	}
	if _, err := aliceMetrics.CreateSnapshot(ctx, store.CreateExpertiseSnapshotInput{
		DomainID: domain.ID, RunIndex: 2, LearnedTotal: 3, ActiveCount: 3,
	}); err != nil {
		t.Fatalf("CreateSnapshot second: %v", err)
	}
	if foreign, err := bobMetrics.CreateSnapshot(ctx, store.CreateExpertiseSnapshotInput{
		DomainID: domain.ID, RunIndex: 9, LearnedTotal: 1, ActiveCount: 1,
	}); err != nil || foreign != nil {
		t.Fatalf("bob CreateSnapshot = %#v, %v", foreign, err)
	}
	snapshots, err := aliceMetrics.ListSnapshots(ctx, domain.ID)
	if err != nil || len(snapshots) != 2 || snapshots[0].RunIndex != 1 || snapshots[1].RunIndex != 2 {
		t.Fatalf("ListSnapshots = %#v, %v", snapshots, err)
	}
	latest, err := aliceMetrics.LatestSnapshots(ctx, []string{domain.ID})
	if err != nil || len(latest) != 1 || latest[0].RunIndex != 2 {
		t.Fatalf("LatestSnapshots = %#v, %v", latest, err)
	}
	series, err := aliceMetrics.SeriesForDomains(ctx, []string{domain.ID})
	if err != nil || len(series) != 2 || series[0].ActiveCount != 2 || series[1].LearnedTotal != 3 {
		t.Fatalf("SeriesForDomains = %#v, %v", series, err)
	}
	if emptyLatest, err := aliceMetrics.LatestSnapshots(ctx, nil); err != nil || len(emptyLatest) != 0 {
		t.Fatalf("empty LatestSnapshots = %#v, %v", emptyLatest, err)
	}
	fitAt := time.Now().UTC().Truncate(time.Microsecond)
	updatedFit, err := aliceMetrics.UpdateSnapshotFit(ctx, firstSnapshot.ID, store.ExpertiseSnapshotFitPatch{
		PInf:          store.SetOptional(12.5),
		Tau:           store.SetOptional(3.5),
		Maturity:      store.SetOptional(0.25),
		FitSampleSize: store.SetOptional(4),
		FitR2:         store.SetOptional(0.98),
		FitConfidence: store.SetOptional("ok"),
		FitComputedAt: store.SetOptional(&fitAt),
		TauPinned:     store.SetOptional(false),
		ObservedSpan:  store.SetOptional(0.6),
		PlateauKind:   store.SetOptional("growing"),
		LayerCoverage: store.SetOptional(0.5),
		CanonCoverage: store.SetOptional(0.75),
		ActiveRate:    store.SetOptional(1.0),
	})
	if err != nil || !updatedFit {
		t.Fatalf("UpdateSnapshotFit = %v, %v", updatedFit, err)
	}
	snapshots, err = aliceMetrics.ListSnapshots(ctx, domain.ID)
	if err != nil || snapshots[0].PInf == nil || *snapshots[0].PInf != 12.5 ||
		snapshots[0].FitConfidence == nil || *snapshots[0].FitConfidence != "ok" ||
		snapshots[0].FitComputedAt == nil || !snapshots[0].FitComputedAt.Equal(fitAt) {
		t.Fatalf("fitted snapshot = %#v, %v", snapshots[0], err)
	}
	if foreign, err := bobMetrics.UpdateSnapshotFit(ctx, firstSnapshot.ID, store.ExpertiseSnapshotFitPatch{
		PInf: store.SetOptional(1.0),
	}); err != nil || foreign {
		t.Fatalf("bob UpdateSnapshotFit = %v, %v", foreign, err)
	}
	if noop, err := aliceMetrics.UpdateSnapshotFit(ctx, firstSnapshot.ID, store.ExpertiseSnapshotFitPatch{}); err != nil || !noop {
		t.Fatalf("noop UpdateSnapshotFit = %v, %v", noop, err)
	}
	if missing, err := aliceMetrics.UpdateSnapshotFit(ctx, "not-a-snapshot", store.ExpertiseSnapshotFitPatch{
		PInf: store.SetOptional(1.0),
	}); err != nil || missing {
		t.Fatalf("missing UpdateSnapshotFit = %v, %v", missing, err)
	}

	// Reliability excludes material runs; portrait includes recent outcomes.
	materialRun, err := aliceLessons.InsertMaterialRun(ctx, store.MaterialRunInput{
		DomainID: domain.ID, ReflectionKey: "material:text:test", SubjectID: "mat-1", SubjectType: "standalone",
	})
	if err != nil || materialRun == nil || materialRun.RunIndex != 6 {
		t.Fatalf("InsertMaterialRun = %#v, %v", materialRun, err)
	}
	if _, err := aliceLessons.InsertMaterialHit(ctx, store.MaterialHitInput{
		DomainID: domain.ID, LessonID: teach.ID, RunID: materialRun.ID, Quote: "reference quote", Where: "Material title",
	}); err != nil {
		t.Fatalf("InsertMaterialHit: %v", err)
	}
	reliability, err := aliceMetrics.ReliabilitySeries(ctx, []string{domain.ID})
	if err != nil || len(reliability) != 2 {
		t.Fatalf("ReliabilitySeries = %#v, %v", reliability, err)
	}
	if reliability[0].RunIndex != 1 || reliability[0].Pass != 1 || reliability[0].Violation != 1 ||
		reliability[1].RunIndex != 2 || reliability[1].Pass != 1 {
		t.Fatalf("ReliabilitySeries points = %#v", reliability)
	}
	execSQL(t, `INSERT INTO topics (id, user_id, title) VALUES ('topic1', 'alice', 'Topic Title')`)
	topicRun, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domain.ID, ActorType: "user", ActorID: "alice",
		SubjectType: "topic", SubjectID: "topic1",
	})
	if err != nil || topicRun == nil {
		t.Fatalf("CreateRun topic = %#v, %v", topicRun, err)
	}
	if _, err := aliceMetrics.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: topicRun.ID, LessonID: teach.ID, DomainID: domain.ID, Outcome: "pass",
	}); err != nil {
		t.Fatalf("CreateHit topic: %v", err)
	}
	portrait, err := aliceLessons.ListLessonsWithRecent(ctx, []string{domain.ID}, 6)
	if err != nil || len(portrait) != 2 {
		t.Fatalf("ListLessonsWithRecent = %#v, %v", portrait, err)
	}
	var teachPortrait *store.ExpertisePortraitLessonRecord
	for i := range portrait {
		if portrait[i].ID == teach.ID {
			teachPortrait = &portrait[i]
		}
	}
	if teachPortrait == nil || !teachPortrait.TaughtByUser || len(teachPortrait.Recent) == 0 {
		t.Fatalf("teach portrait = %#v", teachPortrait)
	}
	foundTopicTitle := false
	for _, recent := range teachPortrait.Recent {
		if recent.SubjectTitle != nil && *recent.SubjectTitle == "Topic Title" {
			foundTopicTitle = true
		}
	}
	if !foundTopicTitle {
		t.Fatalf("recent outcomes missing topic title: %#v", teachPortrait.Recent)
	}
	limited, err := aliceLessons.ListLessonsWithRecent(ctx, []string{domain.ID}, 1)
	if err != nil || len(limited) != 2 {
		t.Fatalf("limited portrait = %#v, %v", limited, err)
	}
	for _, lesson := range limited {
		if lesson.ID == teach.ID && len(lesson.Recent) != 1 {
			t.Fatalf("recent limit = %d, want 1", len(lesson.Recent))
		}
	}
	if foreignPortrait, err := bobLessons.ListLessonsWithRecent(ctx, []string{domain.ID}, 6); err != nil || len(foreignPortrait) != 0 {
		t.Fatalf("bob portrait = %#v, %v", foreignPortrait, err)
	}
	if bobPortrait, err := bobDomains.ListInsights(ctx, nil); err != nil || len(bobPortrait) != 0 {
		t.Fatalf("bob nil insights = %#v, %v", bobPortrait, err)
	}
}
