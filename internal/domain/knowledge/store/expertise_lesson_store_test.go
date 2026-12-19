package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func mustCreateRule(
	t *testing.T,
	lessons *store.ExpertiseLessonStore,
	domainID, title string,
) *store.CreateRuleResult {
	t.Helper()
	result, err := lessons.CreateRule(testContext(t), store.CreateRuleInput{
		DomainID: domainID,
		Title:    title,
	})
	if err != nil {
		t.Fatalf("CreateRule(%q): %v", title, err)
	}
	if result == nil {
		t.Fatalf("CreateRule(%q) returned nil", title)
	}
	return result
}

func TestExpertiseLessonStoreRulesRevisionsMoveMergeAndDistill(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{"alice", "bob"} {
		insertUser(t, userID)
	}
	insertAgent(t, "ag1", "alice")
	insertAgent(t, "ag2", "alice")
	ctx := testContext(t)

	aliceDomains, aliceLessons, aliceMetrics := expertiseStores("alice", nil)
	_, bobLessons, _ := expertiseStores("bob", nil)
	domainA := mustCreateExpertiseDomain(t, aliceDomains, store.ExpertiseDomainCarrier{Type: "agent", ID: "ag1"}, "Domain A")
	domainB := mustCreateExpertiseDomain(t, aliceDomains, store.ExpertiseDomainCarrier{Type: "agent", ID: "ag2"}, "Domain B")
	domainD := mustCreateExpertiseDomain(t, aliceDomains, store.ExpertiseDomainCarrier{Type: "agent", ID: "ag1"}, "Domain D")
	domainC := mustCreateExpertiseDomain(t, aliceDomains, store.ExpertiseDomainCarrier{Type: "user"}, "Domain C")

	// Teach and revise.
	longText := strings.Repeat("a", 90)
	teach, err := aliceLessons.TeachLesson(ctx, store.TeachLessonInput{DomainID: domainA.ID, Text: longText})
	if err != nil || teach == nil || teach.Code != "P-01" {
		t.Fatalf("TeachLesson = %#v, %v", teach, err)
	}
	taughtLesson, err := aliceLessons.FindLesson(ctx, teach.ID)
	if err != nil || taughtLesson == nil {
		t.Fatalf("FindLesson taught = %#v, %v", taughtLesson, err)
	}
	if len([]rune(taughtLesson.Title)) != 80 || !strings.HasSuffix(taughtLesson.Title, "…") {
		t.Fatalf("taught title = %q", taughtLesson.Title)
	}
	if len(taughtLesson.Sections) != 1 || taughtLesson.Sections[0].Key != "rule" || taughtLesson.Sections[0].Body != longText {
		t.Fatalf("taught sections = %#v", taughtLesson.Sections)
	}
	if taughtLesson.CreatedByUserID == nil || *taughtLesson.CreatedByUserID != "alice" ||
		taughtLesson.SortOrder != nil || taughtLesson.Enforcement != nil {
		t.Fatalf("taught row = %#v", taughtLesson)
	}
	secondTeach, err := aliceLessons.TeachLesson(ctx, store.TeachLessonInput{DomainID: domainA.ID, Text: "second taught"})
	if err != nil || secondTeach == nil || secondTeach.Code != "P-02" {
		t.Fatalf("second TeachLesson = %#v, %v", secondTeach, err)
	}
	revised, err := aliceLessons.ReviseLesson(ctx, teach.ID, "  always check contrast  ")
	if err != nil || revised == nil || revised.Revision != 2 {
		t.Fatalf("ReviseLesson = %#v, %v", revised, err)
	}
	taughtLesson, _ = aliceLessons.FindLesson(ctx, teach.ID)
	if len(taughtLesson.Sections) != 2 || taughtLesson.Sections[1].Key != "limits" ||
		taughtLesson.Sections[1].Body != "always check contrast" || taughtLesson.CurrentRevision != 2 {
		t.Fatalf("revised lesson = %#v", taughtLesson)
	}
	revisions, err := aliceLessons.ListLessonRevisions(ctx, teach.ID, 10)
	if err != nil || len(revisions) != 1 || revisions[0].Revision != 2 ||
		revisions[0].Feedback == nil || *revisions[0].Feedback != "always check contrast" ||
		!revisions[0].ByViewer || revisions[0].Kind != "user-feedback" || revisions[0].ChangedBy != "user" {
		t.Fatalf("revisions = %#v, %v", revisions, err)
	}
	if foreign, err := bobLessons.FindLesson(ctx, teach.ID); err != nil || foreign != nil {
		t.Fatalf("bob FindLesson = %#v, %v", foreign, err)
	}
	if foreign, err := bobLessons.ReviseLesson(ctx, teach.ID, "hack"); err != nil || foreign != nil {
		t.Fatalf("bob ReviseLesson = %#v, %v", foreign, err)
	}
	if missing, err := aliceLessons.ReviseLesson(ctx, "00000000-0000-0000-0000-000000000009", "x"); err != nil || missing != nil {
		t.Fatalf("missing ReviseLesson = %#v, %v", missing, err)
	}
	if _, err := aliceLessons.ReviseLesson(ctx, teach.ID, "   "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank ReviseLesson error = %v", err)
	}
	if missing, err := aliceLessons.TeachLesson(ctx, store.TeachLessonInput{DomainID: domainB.ID, Text: "x"}); err != nil || missing == nil {
		t.Fatalf("teach other domain = %#v, %v", missing, err)
	}
	if foreignTeach, err := bobLessons.TeachLesson(ctx, store.TeachLessonInput{DomainID: domainA.ID, Text: "x"}); err != nil || foreignTeach != nil {
		t.Fatalf("bob TeachLesson = %#v, %v", foreignTeach, err)
	}
	if _, err := aliceLessons.TeachLesson(ctx, store.TeachLessonInput{DomainID: domainA.ID, Text: " "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank TeachLesson error = %v", err)
	}

	// CreateRule with every field.
	enforcement := "block"
	direction := "positive"
	compilability := "compilable"
	rule1, err := aliceLessons.CreateRule(ctx, store.CreateRuleInput{
		DomainID:      domainA.ID,
		Title:         "  Use semantic tokens  ",
		Why:           " because ",
		How:           " apply ",
		Limits:        " never elsewhere ",
		Enforcement:   &enforcement,
		Direction:     &direction,
		Compilability: &compilability,
	})
	if err != nil || rule1 == nil || rule1.Code != "P-03" {
		t.Fatalf("CreateRule rule1 = %#v, %v", rule1, err)
	}
	rule1Lesson, err := aliceLessons.FindLesson(ctx, rule1.ID)
	if err != nil || rule1Lesson == nil {
		t.Fatalf("FindLesson rule1 = %#v, %v", rule1Lesson, err)
	}
	if rule1Lesson.Title != "Use semantic tokens" || rule1Lesson.Polarity != "rule" ||
		rule1Lesson.Status != "active" || rule1Lesson.Compilability != "compilable" ||
		rule1Lesson.Enforcement == nil || *rule1Lesson.Enforcement != "block" ||
		rule1Lesson.Direction == nil || *rule1Lesson.Direction != "positive" ||
		rule1Lesson.ReasonKind == nil || *rule1Lesson.ReasonKind != "taste" ||
		rule1Lesson.ReasonSource == nil || *rule1Lesson.ReasonSource != "reviewer" ||
		rule1Lesson.SortOrder == nil || *rule1Lesson.SortOrder != 0 {
		t.Fatalf("rule1 row = %#v", rule1Lesson)
	}
	wantSections := []core.ExpertiseLessonSection{
		{Key: "rule", Body: "Use semantic tokens"},
		{Key: "why", Body: "because"},
		{Key: "how", Body: "apply"},
		{Key: "limits", Body: "never elsewhere"},
	}
	if len(rule1Lesson.Sections) != len(wantSections) {
		t.Fatalf("rule1 sections = %#v", rule1Lesson.Sections)
	}
	for i := range wantSections {
		if rule1Lesson.Sections[i] != wantSections[i] {
			t.Fatalf("rule1 sections[%d] = %#v, want %#v", i, rule1Lesson.Sections[i], wantSections[i])
		}
	}
	bad := "bad"
	if _, err := aliceLessons.CreateRule(ctx, store.CreateRuleInput{
		DomainID: domainA.ID, Title: "bad", Enforcement: &bad,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid enforcement error = %v", err)
	}
	if missing, err := aliceLessons.CreateRule(ctx, store.CreateRuleInput{
		DomainID: "missing-domain", Title: "x",
	}); err != nil || missing != nil {
		t.Fatalf("missing domain CreateRule = %#v, %v", missing, err)
	}
	if foreign, err := bobLessons.CreateRule(ctx, store.CreateRuleInput{
		DomainID: domainA.ID, Title: "x",
	}); err != nil || foreign != nil {
		t.Fatalf("bob CreateRule = %#v, %v", foreign, err)
	}

	// UpdateRule: wording is versioned, switches are not.
	newTitle := " Better tokens "
	updated, err := aliceLessons.UpdateRule(ctx, rule1.ID, core.ExpertiseRuleUpdatePatch{Title: &newTitle})
	if err != nil || updated == nil || updated.Revision != 2 {
		t.Fatalf("UpdateRule title = %#v, %v", updated, err)
	}
	rule1Lesson, _ = aliceLessons.FindLesson(ctx, rule1.ID)
	if rule1Lesson.Title != "Better tokens" || rule1Lesson.CurrentRevision != 2 ||
		rule1Lesson.Sections[0] != (core.ExpertiseLessonSection{Key: "rule", Body: "Better tokens"}) {
		t.Fatalf("rule1 after title = %#v", rule1Lesson)
	}
	revisions, err = aliceLessons.ListLessonRevisions(ctx, rule1.ID, 10)
	if err != nil || len(revisions) != 1 || revisions[0].Revision != 2 ||
		revisions[0].PrevTitle == nil || *revisions[0].PrevTitle != "Use semantic tokens" ||
		revisions[0].Feedback == nil || *revisions[0].Feedback != "Better tokens" {
		t.Fatalf("title revision = %#v, %v", revisions, err)
	}
	remind := "remind"
	negative := "negative"
	compilable := "compilable"
	mechanism := "mechanism"
	updated, err = aliceLessons.UpdateRule(ctx, rule1.ID, core.ExpertiseRuleUpdatePatch{
		Enforcement: &remind, Direction: &negative,
		Compilability: &compilable, ReasonKind: &mechanism,
	})
	if err != nil || updated == nil || updated.Revision != 2 {
		t.Fatalf("UpdateRule switches = %#v, %v", updated, err)
	}
	rule1Lesson, _ = aliceLessons.FindLesson(ctx, rule1.ID)
	if *rule1Lesson.Enforcement != "remind" || *rule1Lesson.Direction != "negative" ||
		rule1Lesson.Compilability != "compilable" || *rule1Lesson.ReasonKind != "mechanism" {
		t.Fatalf("rule1 switches = %#v", rule1Lesson)
	}
	if revisions, _ = aliceLessons.ListLessonRevisions(ctx, rule1.ID, 10); len(revisions) != 1 {
		t.Fatalf("switch edit created revision: %#v", revisions)
	}
	emptyWhy := ""
	newHow := "new how"
	updated, err = aliceLessons.UpdateRule(ctx, rule1.ID, core.ExpertiseRuleUpdatePatch{
		Sections: &core.ExpertiseRuleSectionPatch{Why: &emptyWhy, How: &newHow},
	})
	if err != nil || updated == nil || updated.Revision != 3 {
		t.Fatalf("UpdateRule sections = %#v, %v", updated, err)
	}
	rule1Lesson, _ = aliceLessons.FindLesson(ctx, rule1.ID)
	// rule -> limits stays, why/how removed and how re-appended after limits.
	if len(rule1Lesson.Sections) != 3 || rule1Lesson.Sections[0].Key != "rule" ||
		rule1Lesson.Sections[1].Key != "limits" || rule1Lesson.Sections[2].Key != "how" ||
		rule1Lesson.Sections[2].Body != "new how" {
		t.Fatalf("rule1 patched sections = %#v", rule1Lesson.Sections)
	}
	revisions, _ = aliceLessons.ListLessonRevisions(ctx, rule1.ID, 10)
	if len(revisions) != 2 || revisions[0].Revision != 3 || revisions[0].Feedback == nil ||
		*revisions[0].Feedback != "new how" || revisions[0].PrevTitle != nil {
		t.Fatalf("section revision = %#v", revisions)
	}
	updated, err = aliceLessons.UpdateRule(ctx, rule1.ID, core.ExpertiseRuleUpdatePatch{
		Sections: &core.ExpertiseRuleSectionPatch{},
	})
	if err != nil || updated == nil || updated.Revision != 4 {
		t.Fatalf("UpdateRule empty sections = %#v, %v", updated, err)
	}
	if _, err := aliceLessons.UpdateRule(ctx, rule1.ID, core.ExpertiseRuleUpdatePatch{
		Enforcement: &bad,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid UpdateRule error = %v", err)
	}
	if foreign, err := bobLessons.UpdateRule(ctx, rule1.ID, core.ExpertiseRuleUpdatePatch{Title: &newTitle}); err != nil || foreign != nil {
		t.Fatalf("bob UpdateRule = %#v, %v", foreign, err)
	}
	if missing, err := aliceLessons.UpdateRule(ctx, "00000000-0000-0000-0000-000000000009", core.ExpertiseRuleUpdatePatch{Title: &newTitle}); err != nil || missing != nil {
		t.Fatalf("missing UpdateRule = %#v, %v", missing, err)
	}

	// ReorderRule.
	ruleX := mustCreateRule(t, aliceLessons, domainA.ID, "Rule X")
	ruleY := mustCreateRule(t, aliceLessons, domainA.ID, "Rule Y")
	// Existing sort order: ruleY(-2), ruleX(-1), rule1(0), teach/secondTeach nulls.
	firstOrder := []string{ruleY.ID, ruleX.ID, rule1.ID, teach.ID, secondTeach.ID}
	reordered, err := aliceLessons.ReorderRule(ctx, domainA.ID, ruleY.ID, &rule1.ID)
	if err != nil || reordered == nil {
		t.Fatalf("ReorderRule = %#v, %v", reordered, err)
	}
	wantOrder := []string{ruleX.ID, ruleY.ID, rule1.ID, teach.ID, secondTeach.ID}
	if len(reordered.Order) != len(wantOrder) {
		t.Fatalf("reordered order = %v, want %v (initial %v)", reordered.Order, wantOrder, firstOrder)
	}
	for i := range wantOrder {
		if reordered.Order[i] != wantOrder[i] {
			t.Fatalf("reordered order = %v, want %v", reordered.Order, wantOrder)
		}
		var sortOrder int
		if err := testDB.QueryRowContext(ctx,
			`SELECT sort_order FROM expertise_lessons WHERE id::text = $1`, wantOrder[i],
		).Scan(&sortOrder); err != nil || sortOrder != i {
			t.Fatalf("sort_order[%s] = %d, %v, want %d", wantOrder[i], sortOrder, err, i)
		}
	}
	reordered, err = aliceLessons.ReorderRule(ctx, domainA.ID, ruleY.ID, nil)
	if err != nil || reordered == nil {
		t.Fatalf("ReorderRule end = %#v, %v", reordered, err)
	}
	wantEnd := []string{ruleX.ID, rule1.ID, teach.ID, secondTeach.ID, ruleY.ID}
	for i := range wantEnd {
		if reordered.Order[i] != wantEnd[i] {
			t.Fatalf("reorder end = %v, want %v", reordered.Order, wantEnd)
		}
	}
	if foreign, err := bobLessons.ReorderRule(ctx, domainA.ID, ruleY.ID, nil); err != nil || foreign != nil {
		t.Fatalf("bob ReorderRule = %#v, %v", foreign, err)
	}
	if missing, err := aliceLessons.ReorderRule(ctx, domainA.ID, "00000000-0000-0000-0000-000000000009", nil); err != nil || missing != nil {
		t.Fatalf("missing ReorderRule = %#v, %v", missing, err)
	}

	// Retire / restore.
	retired, err := aliceLessons.RetireLesson(ctx, ruleX.ID)
	if err != nil || !retired {
		t.Fatalf("RetireLesson = %v, %v", retired, err)
	}
	ruleXLesson, _ := aliceLessons.FindLesson(ctx, ruleX.ID)
	if ruleXLesson.Status != "retired" || ruleXLesson.RetiredAt == nil {
		t.Fatalf("retired ruleX = %#v", ruleXLesson)
	}
	if activeList, err := aliceLessons.ListLessons(ctx, domainA.ID, nil, nil); err != nil {
		t.Fatalf("ListLessons after retire: %v", err)
	} else {
		for _, item := range activeList {
			if item.Lesson.ID == ruleX.ID {
				t.Fatalf("retired lesson present in listLessons: %#v", item)
			}
		}
	}
	if restored, err := bobLessons.RestoreLesson(ctx, ruleX.ID); err != nil || restored {
		t.Fatalf("bob RestoreLesson = %v, %v", restored, err)
	}
	if restored, err := aliceLessons.RestoreLesson(ctx, ruleX.ID); err != nil || !restored {
		t.Fatalf("RestoreLesson = %v, %v", restored, err)
	}
	ruleXLesson, _ = aliceLessons.FindLesson(ctx, ruleX.ID)
	if ruleXLesson.Status != "active" || ruleXLesson.RetiredAt != nil {
		t.Fatalf("restored ruleX = %#v", ruleXLesson)
	}
	if retired, err := bobLessons.RetireLesson(ctx, ruleX.ID); err != nil || retired {
		t.Fatalf("bob RetireLesson = %v, %v", retired, err)
	}

	// ListLessons ordering/tiers with hit counts.
	execSQL(t, `UPDATE expertise_lessons SET hit_count = 10 WHERE id::text = $1`, rule1.ID)
	execSQL(t, `UPDATE expertise_lessons SET hit_count = 4 WHERE id::text = $1`, ruleX.ID)
	execSQL(t, `UPDATE expertise_lessons SET hit_count = 1, layer = 'L1' WHERE id::text = $1`, ruleY.ID)
	listed, err := aliceLessons.ListLessons(ctx, domainA.ID, nil, nil)
	if err != nil || len(listed) != 5 {
		t.Fatalf("ListLessons = %d, %v", len(listed), err)
	}
	if listed[0].Lesson.ID != rule1.ID || listed[0].Tier != "core" ||
		listed[1].Lesson.ID != ruleX.ID || listed[1].Tier != "core" ||
		listed[3].Lesson.ID != teach.ID || listed[3].Tier != "unused" {
		t.Fatalf("ListLessons tiers = %#v", listed)
	}
	layer := "L1"
	filtered, err := aliceLessons.ListLessons(ctx, domainA.ID, &layer, nil)
	if err != nil || len(filtered) != 1 || filtered[0].Lesson.ID != ruleY.ID {
		t.Fatalf("ListLessons layer = %#v, %v", filtered, err)
	}
	search := "tokens"
	searched, err := aliceLessons.ListLessons(ctx, domainA.ID, nil, &search)
	if err != nil || len(searched) != 1 || searched[0].Lesson.ID != rule1.ID {
		t.Fatalf("ListLessons search = %#v, %v", searched, err)
	}
	if foreign, err := bobLessons.ListLessons(ctx, domainA.ID, nil, nil); err != nil || len(foreign) != 0 {
		t.Fatalf("bob ListLessons = %#v, %v", foreign, err)
	}

	// MoveRule: zero-hit move, same-reach guard and hit-bearing copy.
	moved, err := aliceLessons.MoveRule(ctx, ruleY.ID, domainD.ID)
	if err != nil || moved == nil || moved.ID != ruleY.ID || moved.DomainID != domainD.ID {
		t.Fatalf("MoveRule zero hits = %#v, %v", moved, err)
	}
	movedLesson, _ := aliceLessons.FindLesson(ctx, ruleY.ID)
	if movedLesson.DomainID != domainD.ID || movedLesson.Code != "P-01" {
		t.Fatalf("moved zero-hit lesson = %#v", movedLesson)
	}
	if missing, err := aliceLessons.MoveRule(ctx, ruleX.ID, domainB.ID); err != nil || missing != nil {
		t.Fatalf("cross-reach MoveRule = %#v, %v", missing, err)
	}
	if missing, err := aliceLessons.MoveRule(ctx, ruleX.ID, domainC.ID); err != nil || missing != nil {
		t.Fatalf("mine-reach MoveRule = %#v, %v", missing, err)
	}
	same, err := aliceLessons.MoveRule(ctx, ruleY.ID, domainD.ID)
	if err != nil || same == nil || same.ID != ruleY.ID {
		t.Fatalf("same-domain MoveRule = %#v, %v", same, err)
	}
	moveRun, err := aliceLessons.InsertMaterialRun(ctx, store.MaterialRunInput{
		DomainID: domainA.ID, ReflectionKey: "material:text:move",
		SubjectID: "material-1", SubjectType: "standalone",
	})
	if err != nil || moveRun == nil {
		t.Fatalf("InsertMaterialRun move = %#v, %v", moveRun, err)
	}
	if _, err := aliceLessons.InsertMaterialHit(ctx, store.MaterialHitInput{
		DomainID: domainA.ID, LessonID: rule1.ID, RunID: moveRun.ID,
		Quote: "quoted evidence", Where: "material title",
	}); err != nil {
		t.Fatalf("InsertMaterialHit move: %v", err)
	}
	copied, err := aliceLessons.MoveRule(ctx, rule1.ID, domainD.ID)
	if err != nil || copied == nil || copied.ID == rule1.ID || copied.DomainID != domainD.ID {
		t.Fatalf("MoveRule with hits = %#v, %v", copied, err)
	}
	sourceAfterMove, _ := aliceLessons.FindLesson(ctx, rule1.ID)
	if sourceAfterMove.Status != "rejected" || sourceAfterMove.RejectedReason == nil ||
		*sourceAfterMove.RejectedReason != "moved-to:"+copied.ID {
		t.Fatalf("source after move = %#v", sourceAfterMove)
	}
	copyLesson, _ := aliceLessons.FindLesson(ctx, copied.ID)
	if copyLesson.SalvagedFromID == nil || *copyLesson.SalvagedFromID != rule1.ID ||
		copyLesson.Code != "P-02" || copyLesson.CurrentRevision != sourceAfterMove.CurrentRevision {
		t.Fatalf("copy after move = %#v", copyLesson)
	}
	copyRevisions, err := aliceLessons.ListLessonRevisions(ctx, copied.ID, 10)
	if err != nil || len(copyRevisions) == 0 {
		t.Fatalf("copy revisions = %#v, %v", copyRevisions, err)
	}
	copySources, err := aliceLessons.ListLessonSources(ctx, copied.ID, 20)
	if err != nil || len(copySources) != 1 || copySources[0].Example == nil ||
		*copySources[0].Example != "quoted evidence" || copySources[0].MaterialType == nil ||
		*copySources[0].MaterialType != "text" || copySources[0].FromAcceptance {
		t.Fatalf("copy sources = %#v, %v", copySources, err)
	}
	if foreign, err := bobLessons.MoveRule(ctx, ruleX.ID, domainD.ID); err != nil || foreign != nil {
		t.Fatalf("bob MoveRule = %#v, %v", foreign, err)
	}

	// MergeRules: counts, revision, lineage and restore refusal.
	mergeRun, err := aliceLessons.InsertMaterialRun(ctx, store.MaterialRunInput{
		DomainID: domainD.ID, ReflectionKey: "material:text:merge",
		SubjectID: "material-2", SubjectType: "standalone",
	})
	if err != nil || mergeRun == nil {
		t.Fatalf("InsertMaterialRun merge = %#v, %v", mergeRun, err)
	}
	if _, err := aliceLessons.InsertMaterialHit(ctx, store.MaterialHitInput{
		DomainID: domainD.ID, LessonID: ruleY.ID, RunID: mergeRun.ID,
		Quote: "merge quote", Where: "merge material",
	}); err != nil {
		t.Fatalf("InsertMaterialHit merge: %v", err)
	}
	later := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	earlier := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	execSQL(t, `UPDATE expertise_lessons SET hit_count = 3, example_count = 2,
		false_positive_count = 1, last_hit_at = $2 WHERE id::text = $1`, ruleY.ID, earlier)
	execSQL(t, `UPDATE expertise_lessons SET hit_count = 2, example_count = 1,
		false_positive_count = 0, last_hit_at = $2 WHERE id::text = $1`, copied.ID, later)
	merged, err := aliceLessons.MergeRules(ctx, ruleY.ID, copied.ID)
	if err != nil || merged == nil || merged.FromID != ruleY.ID || merged.IntoID != copied.ID ||
		merged.Revision != copyLesson.CurrentRevision+1 {
		t.Fatalf("MergeRules = %#v, %v", merged, err)
	}
	mergedFrom, _ := aliceLessons.FindLesson(ctx, ruleY.ID)
	if mergedFrom.Status != "retired" || mergedFrom.RejectedReason == nil ||
		*mergedFrom.RejectedReason != "merged-into:"+copied.ID || mergedFrom.RetiredAt == nil {
		t.Fatalf("merged source = %#v", mergedFrom)
	}
	mergedInto, _ := aliceLessons.FindLesson(ctx, copied.ID)
	if mergedInto.CurrentRevision != merged.Revision || mergedInto.HitCount != 5 ||
		mergedInto.ExampleCount != 3 || mergedInto.FalsePositiveCount != 1 ||
		mergedInto.HitRunCount != 2 || mergedInto.LastHitAt == nil || !mergedInto.LastHitAt.Equal(later) {
		t.Fatalf("merged target = %#v", mergedInto)
	}
	foundGeneralized := false
	for _, id := range mergedInto.GeneralizedFromIDs {
		if id == ruleY.ID {
			foundGeneralized = true
		}
	}
	if !foundGeneralized {
		t.Fatalf("generalized_from_ids = %v", mergedInto.GeneralizedFromIDs)
	}
	mergeRevisions, _ := aliceLessons.ListLessonRevisions(ctx, copied.ID, 10)
	if len(mergeRevisions) == 0 || mergeRevisions[0].Kind != "generalize" ||
		mergeRevisions[0].Feedback == nil || *mergeRevisions[0].Feedback != "Rule Y" ||
		mergeRevisions[0].PrevTitle != nil {
		t.Fatalf("merge revisions = %#v", mergeRevisions)
	}
	if restored, err := aliceLessons.RestoreLesson(ctx, ruleY.ID); err != nil || restored {
		t.Fatalf("RestoreLesson merged-into = %v, %v", restored, err)
	}
	if retired, err := aliceLessons.RetireLesson(ctx, copied.ID); err != nil || !retired {
		t.Fatalf("RetireLesson copied = %v, %v", retired, err)
	}
	if restored, err := aliceLessons.RestoreLesson(ctx, copied.ID); err != nil || !restored {
		t.Fatalf("RestoreLesson copied = %v, %v", restored, err)
	}
	if missing, err := aliceLessons.MergeRules(ctx, ruleY.ID, ruleY.ID); err != nil || missing != nil {
		t.Fatalf("self MergeRules = %#v, %v", missing, err)
	}
	ruleB := mustCreateRule(t, aliceLessons, domainB.ID, "B rule")
	if missing, err := aliceLessons.MergeRules(ctx, ruleX.ID, ruleB.ID); err != nil || missing != nil {
		t.Fatalf("cross-reach MergeRules = %#v, %v", missing, err)
	}

	// ListRules and rejection backlog.
	execSQL(t, `INSERT INTO verify_runs (user_id, title, visibility)
		VALUES ('alice', 'Rejected round', 'public')`)
	var verifyRunID string
	if err := testDB.QueryRowContext(ctx,
		`SELECT id::text FROM verify_runs WHERE user_id = 'alice' ORDER BY created_at DESC LIMIT 1`,
	).Scan(&verifyRunID); err != nil {
		t.Fatalf("load verify run: %v", err)
	}
	execSQL(t, `INSERT INTO verify_check_results
		(user_id, check_item_id, verifier_type, verify_run_id, user_decision)
		VALUES ('alice', 'check-1', 'agent', $1::uuid, 'rejected')`, verifyRunID)
	backlog, err := aliceLessons.CountUndistilledRejectionRounds(ctx)
	if err != nil || backlog != 1 {
		t.Fatalf("CountUndistilledRejectionRounds = %d, %v", backlog, err)
	}
	reflectionKey := "acceptance:test:run:" + verifyRunID
	runInC, err := aliceMetrics.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domainC.ID, ActorType: "user", ActorID: "alice",
		SubjectType: "standalone", SubjectID: "acceptance-round", ReflectionKey: &reflectionKey,
	})
	if err != nil || runInC == nil {
		t.Fatalf("CreateRun acceptance key = %#v, %v", runInC, err)
	}
	backlog, err = aliceLessons.CountUndistilledRejectionRounds(ctx)
	if err != nil || backlog != 0 {
		t.Fatalf("CountUndistilledRejectionRounds after distill = %d, %v", backlog, err)
	}
	if bobBacklog, err := bobLessons.CountUndistilledRejectionRounds(ctx); err != nil || bobBacklog != 0 {
		t.Fatalf("bob backlog = %d, %v", bobBacklog, err)
	}
	groups, err := aliceLessons.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules: %v", err)
	}
	if len(groups) == 0 {
		t.Fatal("ListRules returned no groups")
	}
	var domainDGroup *store.ExpertiseRuleGroupRecord
	for i := range groups {
		if groups[i].DomainID == domainD.ID {
			domainDGroup = &groups[i]
		}
	}
	if domainDGroup == nil || domainDGroup.Owner.Kind != "agent" ||
		domainDGroup.Owner.Agent == nil || domainDGroup.Owner.Agent.ID != "ag1" {
		t.Fatalf("domain D group = %#v", domainDGroup)
	}
	foundCopy := false
	for _, rule := range domainDGroup.Rules {
		if rule.Lesson.ID == copied.ID {
			foundCopy = true
			if rule.MaterialHitCount != 2 || !rule.Authored {
				t.Fatalf("copy rule view = %#v", rule)
			}
		}
	}
	if !foundCopy {
		t.Fatalf("copied lesson missing from domain D group: %#v", domainDGroup.Rules)
	}
	if len(domainDGroup.Scopes) == 0 || domainDGroup.Scopes[0].Kind != "agent" ||
		domainDGroup.Scopes[0].ID != "ag1" {
		t.Fatalf("domain D scopes = %#v", domainDGroup.Scopes)
	}

	// CommitDistilledRules: create, merge and new-group reuse.
	existingC := mustCreateRule(t, aliceLessons, domainC.ID, "Existing C")
	results, err := aliceLessons.CommitDistilled(ctx,
		store.DistilledMaterial{SubjectType: "standalone", Title: "Material Title", Type: "text"},
		[]store.DistilledItem{
			{
				Kind:     "create",
				DomainID: &domainC.ID,
				Quote:    "q1",
				Rule:     &store.DistilledRule{Title: "Distilled A", Why: expertiseStringPtr("w")},
			},
			{
				Kind:   "merge",
				IntoID: &existingC.ID,
				Quote:  "q2",
			},
			{
				Kind:     "create",
				NewGroup: &store.DistilledNewGroup{Gate: "Gate two", Title: "Group Two"},
				Quote:    "q3",
				Rule:     &store.DistilledRule{Title: "Distilled B"},
			},
		},
	)
	if err != nil || len(results) != 3 || results[0].Kind != "create" ||
		results[1].Kind != "merge" || results[2].Kind != "create" {
		t.Fatalf("CommitDistilled = %#v, %v", results, err)
	}
	distilledA, _ := aliceLessons.FindLesson(ctx, results[0].ID)
	if distilledA == nil || distilledA.DomainID != domainC.ID || distilledA.Code != "P-02" ||
		distilledA.OriginRunID == nil || distilledA.OriginHitID == nil ||
		distilledA.ExampleCount != 1 || len(distilledA.Sections) != 2 ||
		distilledA.Sections[1] != (core.ExpertiseLessonSection{Key: "why", Body: "w"}) {
		t.Fatalf("distilledA = %#v", distilledA)
	}
	existingAfter, _ := aliceLessons.FindLesson(ctx, existingC.ID)
	if existingAfter.ExampleCount != 1 {
		t.Fatalf("existingAfter = %#v", existingAfter)
	}
	distilledHits, err := aliceLessons.ListLessonHits(ctx, results[0].ID, 20)
	if err != nil || len(distilledHits) != 1 || distilledHits[0].Example == nil ||
		*distilledHits[0].Example != "q1" || distilledHits[0].Where == nil ||
		*distilledHits[0].Where != "Material Title" || distilledHits[0].Outcome != "pass" {
		t.Fatalf("distilled hits = %#v, %v", distilledHits, err)
	}
	distilledSources, err := aliceLessons.ListLessonSources(ctx, results[0].ID, 20)
	if err != nil || len(distilledSources) != 1 || distilledSources[0].MaterialType == nil ||
		*distilledSources[0].MaterialType != "text" || distilledSources[0].Where == nil ||
		*distilledSources[0].Where != "Material Title" {
		t.Fatalf("distilled sources = %#v, %v", distilledSources, err)
	}
	owned, err := aliceDomains.ListDomainsForOwner(ctx)
	if err != nil {
		t.Fatalf("ListDomainsForOwner after commit: %v", err)
	}
	var groupTwoID string
	for _, entry := range owned {
		if entry.Domain.Title == "Group Two" {
			groupTwoID = entry.Domain.ID
		}
	}
	if groupTwoID == "" {
		t.Fatalf("Group Two not created: %#v", owned)
	}
	distilledB, _ := aliceLessons.FindLesson(ctx, results[2].ID)
	if distilledB == nil || distilledB.DomainID != groupTwoID || distilledB.Code != "P-01" ||
		distilledB.OriginRunID == nil {
		t.Fatalf("distilledB = %#v", distilledB)
	}
	var materialRunsC int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*)::int FROM expertise_runs WHERE domain_id = $1 AND reflection_key LIKE 'material:text:%'`,
		domainC.ID,
	).Scan(&materialRunsC); err != nil || materialRunsC != 1 {
		t.Fatalf("material runs in C = %d, %v", materialRunsC, err)
	}
	var materialRunsGroup int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*)::int FROM expertise_runs WHERE domain_id = $1 AND reflection_key LIKE 'material:text:%'`,
		groupTwoID,
	).Scan(&materialRunsGroup); err != nil || materialRunsGroup != 1 {
		t.Fatalf("material runs in Group Two = %d, %v", materialRunsGroup, err)
	}
	var subjectID string
	if err := testDB.QueryRowContext(ctx,
		`SELECT subject_id FROM expertise_runs WHERE domain_id = $1 LIMIT 1`, domainC.ID,
	).Scan(&subjectID); err != nil || subjectID == "" {
		t.Fatalf("material run subject id = %q, %v", subjectID, err)
	}
	if empty, err := aliceLessons.CommitDistilled(ctx,
		store.DistilledMaterial{SubjectType: "standalone", Type: "text"}, nil,
	); err != nil || len(empty) != 0 {
		t.Fatalf("CommitDistilled empty = %#v, %v", empty, err)
	}
	if _, err := aliceLessons.CommitDistilled(ctx,
		store.DistilledMaterial{SubjectType: "standalone", Type: "bad"}, nil,
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid material type error = %v", err)
	}
	if _, err := aliceLessons.CommitDistilled(ctx,
		store.DistilledMaterial{SubjectType: "standalone", Type: "text"},
		[]store.DistilledItem{{Kind: "bad"}},
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid item kind error = %v", err)
	}
	if _, err := aliceLessons.CommitDistilled(ctx,
		store.DistilledMaterial{SubjectType: "standalone", Type: "text"},
		[]store.DistilledItem{{Kind: "merge"}},
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing merge into error = %v", err)
	}

	// Error and cancellation guards.
	nilLessons := store.NewExpertiseLessonStore(nil, store.ExpertiseStoreOptions{UserID: "alice"})
	if _, err := nilLessons.FindLesson(ctx, teach.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindLesson error = %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := aliceLessons.TeachLesson(canceled, store.TeachLessonInput{
		DomainID: domainA.ID, Text: "x",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled TeachLesson error = %v", err)
	}
}
