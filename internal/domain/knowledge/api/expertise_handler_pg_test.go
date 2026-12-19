package api_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type expertiseTestServer struct {
	client knowledgev1connect.ExpertiseServiceClient
}

func startExpertiseServer(
	t *testing.T,
	handler *api.ExpertiseHandler,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) expertiseTestServer {
	t.Helper()
	mux := http.NewServeMux()
	handler.Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	client := knowledgev1connect.NewExpertiseServiceClient(
		&http.Client{Transport: transport}, server.URL, opts...,
	)
	return expertiseTestServer{client: client}
}

func resetExpertiseDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		expertise_bindings, expertise_insights, expertise_hits,
		expertise_domain_snapshots, expertise_lesson_revisions,
		expertise_lessons, expertise_runs, expertise_domains,
		verify_check_results, verify_runs, topics, agents, projects,
		workspaces, users
		RESTART IDENTITY CASCADE`)
}

func expertiseValue(t *testing.T, value any) *structpb.Value {
	t.Helper()
	message, err := structpb.NewValue(value)
	if err != nil {
		t.Fatalf("structpb.NewValue(%#v): %v", value, err)
	}
	return message
}

func expertisePtr(value string) *string {
	return &value
}

func TestExpertiseServicePGConnectLifecycle(t *testing.T) {
	resetExpertiseDB(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertWorkspace(t, "ws1b", "bob")
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug) VALUES
		('ag1', 'alice', 'Agent 1', 'ag1'),
		('ag2', 'alice', 'Agent 2', 'ag2')`)
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug, workspace_id, visibility) VALUES
		('agw1', 'alice', 'Workspace Agent', 'agw1', 'ws1', 'public')`)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	alice := startExpertiseServer(t, api.NewExpertiseHandler(testDB), browserActor(t, "alice", ""))
	bob := startExpertiseServer(t, api.NewExpertiseHandler(testDB), browserActor(t, "bob", ""))
	aliceWithHeaders := startExpertiseServer(
		t, api.NewExpertiseHandler(testDB), browserActor(t, "alice", ""),
		withRequestHeaders(map[string]string{"X-User-Id": "bob", "X-Workspace-Id": "ws2"}),
	)
	aliceWS := startExpertiseServer(t, api.NewExpertiseHandler(testDB), browserActor(t, "alice", "ws1"))
	bobWS := startExpertiseServer(t, api.NewExpertiseHandler(testDB), browserActor(t, "bob", "ws1"))
	carolWS := startExpertiseServer(t, api.NewExpertiseHandler(testDB), browserActor(t, "carol", "ws2"))

	// CreateDomain + GetDomain + scope isolation.
	createResp, err := alice.client.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
		AgentId:       "ag1",
		Brief:         "Brief from the reviewer",
		Title:         "Design Review",
		DomainFilter:  "Is there a product insight?",
		OutOfScope:    expertisePtr("pure aesthetics"),
		Layers:        expertiseValue(t, []any{map[string]any{"key": "l1", "title": "Layer 1"}}),
		CanonEntries:  expertiseValue(t, []any{map[string]any{"key": "c1", "title": "Canon 1", "source": "book", "statement": "stated"}}),
		Flow:          expertiseValue(t, []any{"step"}),
		EvidenceSpec:  expertiseValue(t, []any{map[string]any{"key": "e1", "kind": "text", "label": "Evidence", "required": true}}),
		LayerSource:   expertisePtr("canonical"),
		LayerCanonRef: expertisePtr("cooper"),
		Rationale:     expertisePtr("chosen because"),
	}))
	if err != nil {
		t.Fatalf("CreateDomain: %v", err)
	}
	domainID := createResp.Msg.GetId()
	if !strings.HasPrefix(domainID, "epd_") || createResp.Msg.GetSlug() == "" {
		t.Fatalf("CreateDomain response = %+v", createResp.Msg)
	}
	getResp, err := alice.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: domainID}))
	if err != nil {
		t.Fatalf("GetDomain: %v", err)
	}
	domain := getResp.Msg.GetDomain()
	if domain.GetTitle() != "Design Review" || domain.GetUserId() != "alice" ||
		domain.GetWorkspaceId() != "" || domain.GetVisibility() != "private" ||
		domain.GetSeedState() != "seeded" || domain.GetAnchorChosenByUserId() != "alice" ||
		domain.GetLayerSource() != "canonical" || domain.GetOutOfScope() != "pure aesthetics" ||
		domain.GetAnchorChosenAt() == nil || domain.GetLayers() == nil ||
		domain.GetCanonEntries() == nil || domain.GetFlow() == nil || domain.GetEvidenceSpec() == nil {
		t.Fatalf("domain = %+v", domain)
	}
	if candidates := domain.GetAnchorCandidates().AsInterface(); candidates == nil {
		t.Fatal("anchor candidates missing")
	}
	if getResp.Msg.GetMaturity().GetReason() != "no-data" || getResp.Msg.GetMaturity().GetUsable() {
		t.Fatalf("empty maturity = %+v", getResp.Msg.GetMaturity())
	}
	// Verified actor wins over spoofed headers.
	if _, err := aliceWithHeaders.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: domainID})); err != nil {
		t.Fatalf("GetDomain with spoofed headers: %v", err)
	}
	_, err = bob.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: domainID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: domainID}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace private isolation.
	wsCreate, err := aliceWS.client.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
		AgentId: "agw1", Brief: "Workspace brief", Title: "Workspace Domain", DomainFilter: "Gate",
	}))
	if err != nil {
		t.Fatalf("CreateDomain workspace: %v", err)
	}
	if _, err := aliceWS.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: wsCreate.Msg.GetId()})); err != nil {
		t.Fatalf("alice workspace GetDomain: %v", err)
	}
	_, err = bobWS.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: wsCreate.Msg.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carolWS.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: wsCreate.Msg.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	// Bob's ListRules in ws1 must not contain alice's private domain.
	bobRules, err := bobWS.client.ListRules(ctx, connect.NewRequest(&knowledgev1.ListRulesRequest{}))
	if err != nil {
		t.Fatalf("bobWS ListRules: %v", err)
	}
	if len(bobRules.Msg.GetGroups()) != 0 {
		t.Fatalf("bobWS sees alice private groups: %+v", bobRules.Msg.GetGroups())
	}

	// Rule groups.
	groupResp, err := alice.client.CreateRuleGroup(ctx, connect.NewRequest(&knowledgev1.CreateRuleGroupRequest{
		Title: "My Rules", Gate: "Is it a rule?", OutOfScope: expertisePtr("out"),
	}))
	if err != nil || groupResp.Msg.GetId() == "" {
		t.Fatalf("CreateRuleGroup: %v, %+v", err, groupResp)
	}
	groupID := groupResp.Msg.GetId()
	duplicateGroup, err := alice.client.CreateRuleGroup(ctx, connect.NewRequest(&knowledgev1.CreateRuleGroupRequest{
		Title: "  my rules ", Gate: "other",
	}))
	if err != nil || duplicateGroup.Msg.GetId() != groupID {
		t.Fatalf("duplicate CreateRuleGroup = %+v, %v", duplicateGroup, err)
	}
	updateGroupResp, err := alice.client.UpdateRuleGroup(ctx, connect.NewRequest(&knowledgev1.UpdateRuleGroupRequest{
		DomainId: groupID, Title: expertisePtr("Renamed Rules"),
		Gate: expertisePtr("New gate"), OutOfScope: expertisePtr(""),
	}))
	if err != nil || updateGroupResp.Msg.GetId() != groupID {
		t.Fatalf("UpdateRuleGroup: %v, %+v", err, updateGroupResp)
	}
	groupDetail, err := alice.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: groupID}))
	if err != nil || groupDetail.Msg.GetDomain().GetTitle() != "Renamed Rules" ||
		groupDetail.Msg.GetDomain().GetDomainFilter() != "New gate" ||
		groupDetail.Msg.GetDomain().GetOutOfScope() != "" {
		t.Fatalf("updated group detail = %+v, %v", groupDetail, err)
	}
	_, err = bob.client.UpdateRuleGroup(ctx, connect.NewRequest(&knowledgev1.UpdateRuleGroupRequest{
		DomainId: groupID, Title: expertisePtr("Hack"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Rules, lessons, revisions.
	createRuleResp, err := alice.client.CreateRule(ctx, connect.NewRequest(&knowledgev1.CreateRuleRequest{
		DomainId: domainID, Title: "Use semantic tokens", Why: expertisePtr("because"),
		How: expertisePtr("apply"), Limits: expertisePtr("limits"),
		Enforcement: expertisePtr("block"), Direction: expertisePtr("positive"),
		Compilability: expertisePtr("compilable"),
	}))
	if err != nil || createRuleResp.Msg.GetCode() != "P-01" {
		t.Fatalf("CreateRule: %v, %+v", err, createRuleResp)
	}
	ruleID := createRuleResp.Msg.GetId()
	lessonsResp, err := alice.client.ListLessons(ctx, connect.NewRequest(&knowledgev1.ListLessonsRequest{DomainId: domainID}))
	if err != nil || len(lessonsResp.Msg.GetLessons()) != 1 ||
		lessonsResp.Msg.GetLessons()[0].GetTier() != "unused" ||
		lessonsResp.Msg.GetLessons()[0].GetLesson().GetId() != ruleID {
		t.Fatalf("ListLessons = %+v, %v", lessonsResp, err)
	}
	lessonDetail, err := alice.client.GetLesson(ctx, connect.NewRequest(&knowledgev1.GetLessonRequest{LessonId: ruleID}))
	if err != nil || lessonDetail.Msg.GetLesson().GetTitle() != "Use semantic tokens" ||
		lessonDetail.Msg.GetLesson().GetSections() == nil || len(lessonDetail.Msg.GetHits()) != 0 {
		t.Fatalf("GetLesson = %+v, %v", lessonDetail, err)
	}
	_, err = bob.client.GetLesson(ctx, connect.NewRequest(&knowledgev1.GetLessonRequest{LessonId: ruleID}))
	requireCode(t, err, connect.CodeNotFound)

	updateRuleResp, err := alice.client.UpdateRule(ctx, connect.NewRequest(&knowledgev1.UpdateRuleRequest{
		LessonId: ruleID,
		Title:    expertisePtr("Better tokens"),
		Sections: &knowledgev1.ExpertiseRuleSectionPatch{
			How:    expertisePtr("new how"),
			Limits: expertisePtr(""),
		},
		Enforcement: expertisePtr("remind"),
	}))
	if err != nil || updateRuleResp.Msg.GetRevision() != 2 {
		t.Fatalf("UpdateRule: %v, %+v", err, updateRuleResp)
	}
	revisionsResp, err := alice.client.RuleRevisions(ctx, connect.NewRequest(&knowledgev1.RuleRevisionsRequest{LessonId: ruleID}))
	if err != nil || len(revisionsResp.Msg.GetRevisions()) != 1 ||
		revisionsResp.Msg.GetRevisions()[0].GetRevision() != 2 ||
		!revisionsResp.Msg.GetRevisions()[0].GetByViewer() ||
		revisionsResp.Msg.GetRevisions()[0].GetPrevTitle() != "Use semantic tokens" {
		t.Fatalf("RuleRevisions = %+v, %v", revisionsResp, err)
	}
	_, err = bob.client.UpdateRule(ctx, connect.NewRequest(&knowledgev1.UpdateRuleRequest{
		LessonId: ruleID, Title: expertisePtr("Hack"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	teachResp, err := alice.client.TeachLesson(ctx, connect.NewRequest(&knowledgev1.TeachLessonRequest{
		DomainId: domainID, Text: "Teach me something",
	}))
	if err != nil || teachResp.Msg.GetCode() != "P-02" {
		t.Fatalf("TeachLesson: %v, %+v", err, teachResp)
	}
	reviseResp, err := alice.client.ReviseLesson(ctx, connect.NewRequest(&knowledgev1.ReviseLessonRequest{
		LessonId: teachResp.Msg.GetId(), Text: "always check contrast",
	}))
	if err != nil || reviseResp.Msg.GetRevision() != 2 {
		t.Fatalf("ReviseLesson: %v, %+v", err, reviseResp)
	}
	_, err = bob.client.ReviseLesson(ctx, connect.NewRequest(&knowledgev1.ReviseLessonRequest{
		LessonId: teachResp.Msg.GetId(), Text: "hack",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Bindings CRUD through the RPCs.
	bindingsResp, err := alice.client.ListBindings(ctx, connect.NewRequest(&knowledgev1.ListBindingsRequest{DomainId: domainID}))
	if err != nil || len(bindingsResp.Msg.GetBindings()) != 1 ||
		bindingsResp.Msg.GetBindings()[0].GetAgentId() != "ag1" {
		t.Fatalf("ListBindings = %+v, %v", bindingsResp, err)
	}
	createBindingResp, err := alice.client.CreateBinding(ctx, connect.NewRequest(&knowledgev1.CreateBindingRequest{
		DomainId: domainID, CarrierType: "agent", CarrierId: "ag2",
		ContributionMode: expertisePtr("contribute"), Enabled: boolPtr(false), SortOrder: int32Ptr(7),
	}))
	if err != nil || createBindingResp.Msg.GetBinding().GetAgentId() != "ag2" ||
		createBindingResp.Msg.GetBinding().GetContributionMode() != "contribute" ||
		createBindingResp.Msg.GetBinding().GetEnabled() ||
		createBindingResp.Msg.GetBinding().GetSortOrder() != 7 {
		t.Fatalf("CreateBinding = %+v, %v", createBindingResp, err)
	}
	bindingID := createBindingResp.Msg.GetBinding().GetId()
	updateBindingResp, err := alice.client.UpdateBinding(ctx, connect.NewRequest(&knowledgev1.UpdateBindingRequest{
		BindingId: bindingID, ContributionMode: expertisePtr("derive"),
		Enabled: boolPtr(true), SortOrder: int32Ptr(2),
	}))
	if err != nil || updateBindingResp.Msg.GetBinding().GetContributionMode() != "derive" ||
		!updateBindingResp.Msg.GetBinding().GetEnabled() ||
		updateBindingResp.Msg.GetBinding().GetSortOrder() != 2 {
		t.Fatalf("UpdateBinding = %+v, %v", updateBindingResp, err)
	}
	_, err = bob.client.UpdateBinding(ctx, connect.NewRequest(&knowledgev1.UpdateBindingRequest{BindingId: bindingID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.DeleteBinding(ctx, connect.NewRequest(&knowledgev1.DeleteBindingRequest{BindingId: bindingID}))
	requireCode(t, err, connect.CodeNotFound)
	deleteBindingResp, err := alice.client.DeleteBinding(ctx, connect.NewRequest(&knowledgev1.DeleteBindingRequest{BindingId: bindingID}))
	if err != nil || !deleteBindingResp.Msg.GetDeleted() {
		t.Fatalf("DeleteBinding = %+v, %v", deleteBindingResp, err)
	}
	_, err = alice.client.CreateBinding(ctx, connect.NewRequest(&knowledgev1.CreateBindingRequest{
		DomainId: domainID, CarrierType: "agent", CarrierId: "missing-agent",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Seed metrics/portrait state through the store layer (real PG).
	seedOpts := store.ExpertiseStoreOptions{UserID: "alice"}
	metricsStore := store.NewExpertiseMetricsStore(testDB, seedOpts)
	lessonStore := store.NewExpertiseLessonStore(testDB, seedOpts)
	run, err := metricsStore.CreateRun(ctx, store.CreateExpertiseRunInput{
		DomainID: domainID, ActorType: "agent", ActorID: "ag1",
		SubjectType: "topic", SubjectID: "topic1", HadHumanInLoop: true,
	})
	if err != nil || run == nil {
		t.Fatalf("seed CreateRun: %v, %#v", err, run)
	}
	execSQL(t, `INSERT INTO topics (id, user_id, title) VALUES ('topic1', 'alice', 'Topic Title')`)
	hit, err := metricsStore.CreateHit(ctx, store.CreateExpertiseHitInput{
		RunID: run.ID, LessonID: ruleID, DomainID: domainID, Outcome: "pass",
		Where: expertisePtr("line 7"),
	})
	if err != nil || hit == nil {
		t.Fatalf("seed CreateHit: %v, %#v", err, hit)
	}
	fitAt := time.Now().UTC().Truncate(time.Microsecond)
	snapshot, err := metricsStore.CreateSnapshot(ctx, store.CreateExpertiseSnapshotInput{
		DomainID: domainID, RunID: &run.ID, RunIndex: 1, LearnedTotal: 2, ActiveCount: 2,
		CompiledCount: 1, LayerCounts: map[string]any{"l1": 1},
		PInf: floatPtr(10), Tau: floatPtr(4), Maturity: floatPtr(0.2),
		FitSampleSize: intPtr(4), FitR2: floatPtr(0.97),
		FitConfidence: expertisePtr("ok"), FitComputedAt: &fitAt, TauPinned: false,
		ObservedSpan: floatPtr(0.5), PlateauKind: expertisePtr("growing"),
		LayerCoverage: floatPtr(0.5), CanonCoverage: floatPtr(0.5), ActiveRate: floatPtr(1),
	})
	if err != nil || snapshot == nil {
		t.Fatalf("seed CreateSnapshot: %v, %#v", err, snapshot)
	}
	if _, err := lessonStore.InsertMaterialRun(ctx, store.MaterialRunInput{
		DomainID: domainID, ReflectionKey: "material:text:api", SubjectID: "mat", SubjectType: "standalone",
	}); err != nil {
		t.Fatalf("seed InsertMaterialRun: %v", err)
	}

	// Portrait, detail, hits and decisions.
	portrait, err := alice.client.ListByAgent(ctx, connect.NewRequest(&knowledgev1.ListByAgentRequest{AgentId: "ag1"}))
	if err != nil || len(portrait.Msg.GetDomains()) != 1 {
		t.Fatalf("ListByAgent = %+v, %v", portrait, err)
	}
	portraitDomain := portrait.Msg.GetDomains()[0]
	if portraitDomain.GetDomain().GetId() != domainID ||
		portraitDomain.GetRunCount() != 1 ||
		portraitDomain.GetLayerCanonRef() != "cooper" ||
		len(portraitDomain.GetLessons()) != 2 ||
		len(portraitDomain.GetReliability()) != 1 ||
		len(portraitDomain.GetSeries()) != 1 {
		t.Fatalf("portrait domain = %+v", portraitDomain)
	}
	foundRecent := false
	for _, lesson := range portraitDomain.GetLessons() {
		if lesson.GetId() == ruleID {
			for _, recent := range lesson.GetRecent() {
				if recent.GetSubjectTitle() == "Topic Title" && recent.GetPass() {
					foundRecent = true
				}
			}
			if !lesson.GetTaughtByUser() {
				t.Fatalf("rule authored state = %+v", lesson)
			}
		}
		if lesson.GetId() == teachResp.Msg.GetId() && !lesson.GetTaughtByUser() {
			t.Fatalf("taught lesson by user should be true: %+v", lesson)
		}
	}
	if !foundRecent {
		t.Fatalf("portrait recent outcomes missing topic title: %+v", portraitDomain.GetLessons())
	}
	detailResp, err := alice.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: domainID}))
	if err != nil {
		t.Fatalf("GetDomain with data: %v", err)
	}
	detail := detailResp.Msg
	if detail.GetRunCount() != 2 || len(detail.GetSeries()) != 1 ||
		!detail.GetSeries()[0].GetHadHumanInLoop() || detail.GetLessonStats().GetTotal() != 2 ||
		detail.GetLayerCounts()["l1"] != 0 ||
		!detail.GetMaturity().GetUsable() || !detail.GetMaturity().GetSpeculative() ||
		detail.GetMaturity().GetPlateauKind() != "growing" {
		t.Fatalf("domain detail = %+v", detail)
	}
	lessonDetail, err = alice.client.GetLesson(ctx, connect.NewRequest(&knowledgev1.GetLessonRequest{LessonId: ruleID}))
	if err != nil || len(lessonDetail.Msg.GetHits()) != 1 ||
		lessonDetail.Msg.GetHits()[0].GetRunTitle() != "Topic Title" ||
		lessonDetail.Msg.GetHits()[0].GetWhere() != "line 7" {
		t.Fatalf("GetLesson hits = %+v, %v", lessonDetail, err)
	}
	setDecision, err := alice.client.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{
		HitId:    hit.ID,
		Decision: knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_AGREE.Enum(),
	}))
	if err != nil || setDecision.Msg.GetUserDecision() != "agree" || setDecision.Msg.GetUserDecisionAt() == nil {
		t.Fatalf("SetHitDecision agree = %+v, %v", setDecision, err)
	}
	clearDecision, err := alice.client.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{
		HitId: hit.ID, Clear: true,
	}))
	if err != nil || clearDecision.Msg.GetUserDecision() != "" || clearDecision.Msg.GetUserDecisionAt() != nil {
		t.Fatalf("SetHitDecision clear = %+v, %v", clearDecision, err)
	}
	_, err = bob.client.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{
		HitId:    hit.ID,
		Decision: knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_REJECT.Enum(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// RuleSources, Reorder/Move/Merge/Restore/Retire.
	sourcesResp, err := alice.client.RuleSources(ctx, connect.NewRequest(&knowledgev1.RuleSourcesRequest{LessonId: ruleID}))
	if err != nil || len(sourcesResp.Msg.GetSources()) != 1 ||
		sourcesResp.Msg.GetSources()[0].GetExample() != "" ||
		sourcesResp.Msg.GetSources()[0].GetWhere() != "line 7" {
		t.Fatalf("RuleSources = %+v, %v", sourcesResp, err)
	}
	domainBResp, err := alice.client.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
		AgentId: "ag1", Brief: "Domain B brief", Title: "Domain B", DomainFilter: "Gate B",
	}))
	if err != nil {
		t.Fatalf("CreateDomain B: %v", err)
	}
	domainB := domainBResp.Msg.GetId()
	ruleBResp, err := alice.client.CreateRule(ctx, connect.NewRequest(&knowledgev1.CreateRuleRequest{
		DomainId: domainB, Title: "B rule",
	}))
	if err != nil || ruleBResp.Msg.GetCode() != "P-01" {
		t.Fatalf("CreateRule B: %v, %+v", err, ruleBResp)
	}
	reorderResp, err := alice.client.ReorderRule(ctx, connect.NewRequest(&knowledgev1.ReorderRuleRequest{
		DomainId: domainID, LessonId: ruleID, BeforeId: expertisePtr(teachResp.Msg.GetId()),
	}))
	if err != nil || len(reorderResp.Msg.GetOrder()) != 2 ||
		reorderResp.Msg.GetOrder()[0] != ruleID {
		t.Fatalf("ReorderRule = %+v, %v", reorderResp, err)
	}
	moveResp, err := alice.client.MoveRule(ctx, connect.NewRequest(&knowledgev1.MoveRuleRequest{
		LessonId: teachResp.Msg.GetId(), DomainId: domainB,
	}))
	if err != nil || moveResp.Msg.GetId() != teachResp.Msg.GetId() ||
		moveResp.Msg.GetDomainId() != domainB {
		t.Fatalf("MoveRule = %+v, %v", moveResp, err)
	}
	mergeResp, err := alice.client.MergeRules(ctx, connect.NewRequest(&knowledgev1.MergeRulesRequest{
		FromId: ruleBResp.Msg.GetId(), IntoId: moveResp.Msg.GetId(),
	}))
	if err != nil || mergeResp.Msg.GetRevision() < 2 {
		t.Fatalf("MergeRules = %+v, %v", mergeResp, err)
	}
	_, err = alice.client.RestoreLesson(ctx, connect.NewRequest(&knowledgev1.RestoreLessonRequest{
		LessonId: ruleBResp.Msg.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.RetireLesson(ctx, connect.NewRequest(&knowledgev1.RetireLessonRequest{
		LessonId: ruleID,
	})); err != nil {
		t.Fatalf("RetireLesson: %v", err)
	}
	if _, err := alice.client.RestoreLesson(ctx, connect.NewRequest(&knowledgev1.RestoreLessonRequest{
		LessonId: ruleID,
	})); err != nil {
		t.Fatalf("RestoreLesson: %v", err)
	}

	// ListRules and backlog.
	execSQL(t, `INSERT INTO verify_runs (user_id, title, visibility) VALUES ('alice', 'Round', 'public')`)
	var verifyRunID string
	if err := testDB.QueryRowContext(ctx,
		`SELECT id::text FROM verify_runs WHERE user_id = 'alice' ORDER BY created_at DESC LIMIT 1`,
	).Scan(&verifyRunID); err != nil {
		t.Fatalf("load verify run: %v", err)
	}
	execSQL(t, `INSERT INTO verify_check_results
		(user_id, check_item_id, verifier_type, verify_run_id, user_decision)
		VALUES ('alice', 'check', 'agent', $1::uuid, 'rejected')`, verifyRunID)
	rulesResp, err := alice.client.ListRules(ctx, connect.NewRequest(&knowledgev1.ListRulesRequest{}))
	if err != nil || rulesResp.Msg.GetBacklogRounds() != 1 || len(rulesResp.Msg.GetGroups()) == 0 {
		t.Fatalf("ListRules = %+v, %v", rulesResp, err)
	}

	// CommitDistilledRules via API.
	movedID := moveResp.Msg.GetId()
	commitResp, err := alice.client.CommitDistilledRules(ctx, connect.NewRequest(&knowledgev1.CommitDistilledRulesRequest{
		Material: &knowledgev1.ExpertiseDistilledMaterial{
			SubjectType: "standalone", Title: "Material", Type: "text",
		},
		Items: []*knowledgev1.ExpertiseDistilledItem{
			{
				Kind: "create", DomainId: &domainB, Quote: "passage",
				Rule: &knowledgev1.ExpertiseDistilledRule{Title: "Distilled rule", Why: expertisePtr("why")},
			},
			{
				Kind: "merge", IntoId: &movedID,
				Quote: "merge passage",
			},
		},
	}))
	if err != nil || len(commitResp.Msg.GetResults()) != 2 ||
		commitResp.Msg.GetResults()[0].GetKind() != "create" ||
		commitResp.Msg.GetResults()[0].GetId() == "" ||
		commitResp.Msg.GetResults()[1].GetKind() != "merge" ||
		commitResp.Msg.GetResults()[1].GetId() != movedID {
		t.Fatalf("CommitDistilledRules = %+v, %v", commitResp, err)
	}

	// Insights (seeded via store) and dismissal.
	domainsStore := store.NewExpertiseDomainStore(testDB, seedOpts)
	confidence := 0.8
	insight, err := domainsStore.CreateInsight(ctx, store.CreateExpertiseInsightInput{
		DomainID: &domainID, Kind: "repeated-mistake", Headline: "Headline", Body: "Body",
		Evidence: []any{map[string]any{"type": "lesson", "ids": []any{ruleID}}}, Confidence: &confidence,
	})
	if err != nil || insight == nil {
		t.Fatalf("seed insight: %v", err)
	}
	insightsResp, err := alice.client.ListInsights(ctx, connect.NewRequest(&knowledgev1.ListInsightsRequest{
		DomainIds: []string{domainID},
	}))
	if err != nil || len(insightsResp.Msg.GetInsights()) != 1 ||
		insightsResp.Msg.GetInsights()[0].GetId() != insight.ID ||
		insightsResp.Msg.GetInsights()[0].GetHeadline() != "Headline" {
		t.Fatalf("ListInsights = %+v, %v", insightsResp, err)
	}
	_, err = bob.client.DismissInsight(ctx, connect.NewRequest(&knowledgev1.DismissInsightRequest{
		InsightId: insight.ID, Reason: expertisePtr("no"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.DismissInsight(ctx, connect.NewRequest(&knowledgev1.DismissInsightRequest{
		InsightId: insight.ID, Reason: expertisePtr("wrong"),
	})); err != nil {
		t.Fatalf("DismissInsight: %v", err)
	}
	insightsResp, err = alice.client.ListInsights(ctx, connect.NewRequest(&knowledgev1.ListInsightsRequest{
		DomainIds: []string{domainID},
	}))
	if err != nil || len(insightsResp.Msg.GetInsights()) != 0 {
		t.Fatalf("ListInsights after dismiss = %+v, %v", insightsResp, err)
	}

	// DeleteDomain and cascade.
	_, err = bob.client.DeleteDomain(ctx, connect.NewRequest(&knowledgev1.DeleteDomainRequest{DomainId: domainID}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.DeleteDomain(ctx, connect.NewRequest(&knowledgev1.DeleteDomainRequest{DomainId: domainID})); err != nil {
		t.Fatalf("DeleteDomain: %v", err)
	}
	_, err = alice.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: domainID}))
	requireCode(t, err, connect.CodeNotFound)
	portrait, err = alice.client.ListByAgent(ctx, connect.NewRequest(&knowledgev1.ListByAgentRequest{AgentId: "ag1"}))
	if err != nil || len(portrait.Msg.GetDomains()) != 1 || portrait.Msg.GetDomains()[0].GetDomain().GetId() != domainB {
		t.Fatalf("ListByAgent after delete = %+v, %v", portrait, err)
	}
}

func boolPtr(value bool) *bool { return &value }

func int32Ptr(value int32) *int32 { return &value }

func floatPtr(value float64) *float64 { return &value }

func intPtr(value int) *int { return &value }

func TestExpertiseHandlerUnauthenticatedValidationAndNilDB(t *testing.T) {
	// Every RPC requires a verified actor before touching storage.
	noActor := startExpertiseServer(t, api.NewExpertiseHandler(nil), nil)
	anonymous := startExpertiseServer(t, api.NewExpertiseHandler(nil), anonymousActor(t))
	ctx := context.Background()

	calls := []struct {
		name string
		call func(client knowledgev1connect.ExpertiseServiceClient) error
	}{
		{"ListByAgent", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ListByAgent(ctx, connect.NewRequest(&knowledgev1.ListByAgentRequest{AgentId: "a"}))
			return err
		}},
		{"GetDomain", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: "d"}))
			return err
		}},
		{"ListLessons", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ListLessons(ctx, connect.NewRequest(&knowledgev1.ListLessonsRequest{DomainId: "d"}))
			return err
		}},
		{"GetLesson", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.GetLesson(ctx, connect.NewRequest(&knowledgev1.GetLessonRequest{LessonId: "l"}))
			return err
		}},
		{"ListRules", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ListRules(ctx, connect.NewRequest(&knowledgev1.ListRulesRequest{}))
			return err
		}},
		{"RuleSources", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.RuleSources(ctx, connect.NewRequest(&knowledgev1.RuleSourcesRequest{LessonId: "l"}))
			return err
		}},
		{"RuleRevisions", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.RuleRevisions(ctx, connect.NewRequest(&knowledgev1.RuleRevisionsRequest{LessonId: "l"}))
			return err
		}},
		{"CreateRule", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.CreateRule(ctx, connect.NewRequest(&knowledgev1.CreateRuleRequest{DomainId: "d", Title: "t"}))
			return err
		}},
		{"UpdateRule", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.UpdateRule(ctx, connect.NewRequest(&knowledgev1.UpdateRuleRequest{LessonId: "l"}))
			return err
		}},
		{"ReorderRule", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ReorderRule(ctx, connect.NewRequest(&knowledgev1.ReorderRuleRequest{DomainId: "d", LessonId: "l"}))
			return err
		}},
		{"MoveRule", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.MoveRule(ctx, connect.NewRequest(&knowledgev1.MoveRuleRequest{LessonId: "l", DomainId: "d"}))
			return err
		}},
		{"MergeRules", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.MergeRules(ctx, connect.NewRequest(&knowledgev1.MergeRulesRequest{FromId: "a", IntoId: "b"}))
			return err
		}},
		{"RestoreLesson", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.RestoreLesson(ctx, connect.NewRequest(&knowledgev1.RestoreLessonRequest{LessonId: "l"}))
			return err
		}},
		{"RetireLesson", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.RetireLesson(ctx, connect.NewRequest(&knowledgev1.RetireLessonRequest{LessonId: "l"}))
			return err
		}},
		{"TeachLesson", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.TeachLesson(ctx, connect.NewRequest(&knowledgev1.TeachLessonRequest{DomainId: "d", Text: "t"}))
			return err
		}},
		{"ReviseLesson", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ReviseLesson(ctx, connect.NewRequest(&knowledgev1.ReviseLessonRequest{LessonId: "l", Text: "t"}))
			return err
		}},
		{"SetHitDecision", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{HitId: "h", Clear: true}))
			return err
		}},
		{"CreateRuleGroup", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.CreateRuleGroup(ctx, connect.NewRequest(&knowledgev1.CreateRuleGroupRequest{Title: "t", Gate: "g"}))
			return err
		}},
		{"UpdateRuleGroup", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.UpdateRuleGroup(ctx, connect.NewRequest(&knowledgev1.UpdateRuleGroupRequest{DomainId: "d"}))
			return err
		}},
		{"CreateDomain", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
				AgentId: "a", Brief: "b", Title: "t", DomainFilter: "f",
			}))
			return err
		}},
		{"DeleteDomain", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.DeleteDomain(ctx, connect.NewRequest(&knowledgev1.DeleteDomainRequest{DomainId: "d"}))
			return err
		}},
		{"CommitDistilledRules", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.CommitDistilledRules(ctx, connect.NewRequest(&knowledgev1.CommitDistilledRulesRequest{}))
			return err
		}},
		{"ListInsights", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ListInsights(ctx, connect.NewRequest(&knowledgev1.ListInsightsRequest{}))
			return err
		}},
		{"DismissInsight", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.DismissInsight(ctx, connect.NewRequest(&knowledgev1.DismissInsightRequest{InsightId: "i"}))
			return err
		}},
		{"ListBindings", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.ListBindings(ctx, connect.NewRequest(&knowledgev1.ListBindingsRequest{DomainId: "d"}))
			return err
		}},
		{"CreateBinding", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.CreateBinding(ctx, connect.NewRequest(&knowledgev1.CreateBindingRequest{
				DomainId: "d", CarrierType: "agent", CarrierId: "a",
			}))
			return err
		}},
		{"UpdateBinding", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.UpdateBinding(ctx, connect.NewRequest(&knowledgev1.UpdateBindingRequest{BindingId: "b"}))
			return err
		}},
		{"DeleteBinding", func(c knowledgev1connect.ExpertiseServiceClient) error {
			_, err := c.DeleteBinding(ctx, connect.NewRequest(&knowledgev1.DeleteBindingRequest{BindingId: "b"}))
			return err
		}},
	}
	for _, tc := range calls {
		t.Run("no-actor/"+tc.name, func(t *testing.T) {
			requireCode(t, tc.call(noActor.client), connect.CodeUnauthenticated)
		})
		t.Run("anonymous/"+tc.name, func(t *testing.T) {
			requireCode(t, tc.call(anonymous.client), connect.CodeUnauthenticated)
		})
	}

	// Validation and nil DB (valid auth, nil pool -> generic Internal).
	aliceNil := startExpertiseServer(t, api.NewExpertiseHandler(nil), browserActor(t, "alice", ""))
	_, err := aliceNil.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceNil.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: "missing"}))
	requireCode(t, err, connect.CodeInternal)
	internals := []struct {
		name string
		call func() error
	}{
		{"ListByAgent", func() error {
			_, err := aliceNil.client.ListByAgent(ctx, connect.NewRequest(&knowledgev1.ListByAgentRequest{AgentId: "a"}))
			return err
		}},
		{"GetDomain", func() error {
			_, err := aliceNil.client.GetDomain(ctx, connect.NewRequest(&knowledgev1.GetDomainRequest{DomainId: "d"}))
			return err
		}},
		{"ListLessons", func() error {
			_, err := aliceNil.client.ListLessons(ctx, connect.NewRequest(&knowledgev1.ListLessonsRequest{DomainId: "d"}))
			return err
		}},
		{"ListRules", func() error {
			_, err := aliceNil.client.ListRules(ctx, connect.NewRequest(&knowledgev1.ListRulesRequest{}))
			return err
		}},
		{"UpdateRule", func() error {
			_, err := aliceNil.client.UpdateRule(ctx, connect.NewRequest(&knowledgev1.UpdateRuleRequest{LessonId: "00000000-0000-0000-0000-000000000001"}))
			return err
		}},
		{"CreateBinding", func() error {
			_, err := aliceNil.client.CreateBinding(ctx, connect.NewRequest(&knowledgev1.CreateBindingRequest{
				DomainId: "d", CarrierType: "agent", CarrierId: "a",
			}))
			return err
		}},
		{"CommitDistilledRules", func() error {
			_, err := aliceNil.client.CommitDistilledRules(ctx, connect.NewRequest(&knowledgev1.CommitDistilledRulesRequest{
				Material: &knowledgev1.ExpertiseDistilledMaterial{SubjectType: "standalone", Type: "text"},
			}))
			return err
		}},
	}
	for _, tc := range internals {
		t.Run("nil-db/"+tc.name, func(t *testing.T) {
			err := tc.call()
			connectErr := requireCode(t, err, connect.CodeInternal)
			if connectErr.Message() != "internal error" {
				t.Fatalf("message leaked details: %q", connectErr.Message())
			}
		})
	}

	// Request validation checks (actor present, real PG for store-validated enums).
	resetExpertiseDB(t)
	insertUser(t, "alice")
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug) VALUES ('ag1', 'alice', 'Agent', 'ag1')`)
	aliceDB := startExpertiseServer(t, api.NewExpertiseHandler(testDB), browserActor(t, "alice", ""))
	_, err = aliceDB.client.ListLessons(ctx, connect.NewRequest(&knowledgev1.ListLessonsRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.GetLesson(ctx, connect.NewRequest(&knowledgev1.GetLessonRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.RuleSources(ctx, connect.NewRequest(&knowledgev1.RuleSourcesRequest{
		LessonId: "l", Limit: int32Ptr(-1),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.RuleRevisions(ctx, connect.NewRequest(&knowledgev1.RuleRevisionsRequest{
		LessonId: "l", Limit: int32Ptr(-2),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CreateRule(ctx, connect.NewRequest(&knowledgev1.CreateRuleRequest{
		DomainId: "d", Title: "t", Enforcement: expertisePtr("bad"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{
		HitId: "h",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{
		HitId: "h", Clear: true,
		Decision: knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_AGREE.Enum(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.SetHitDecision(ctx, connect.NewRequest(&knowledgev1.SetHitDecisionRequest{
		HitId:    "h",
		Decision: knowledgev1.ExpertiseHitUserDecision_EXPERTISE_HIT_USER_DECISION_UNSPECIFIED.Enum(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CreateRuleGroup(ctx, connect.NewRequest(&knowledgev1.CreateRuleGroupRequest{
		Title: " ", Gate: "gate",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.UpdateRuleGroup(ctx, connect.NewRequest(&knowledgev1.UpdateRuleGroupRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
		AgentId: "a",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
		AgentId: "ag1", Brief: "b", Title: "t", DomainFilter: "f", LayerSource: expertisePtr("bogus"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.DeleteDomain(ctx, connect.NewRequest(&knowledgev1.DeleteDomainRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CommitDistilledRules(ctx, connect.NewRequest(&knowledgev1.CommitDistilledRulesRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CommitDistilledRules(ctx, connect.NewRequest(&knowledgev1.CommitDistilledRulesRequest{
		Material: &knowledgev1.ExpertiseDistilledMaterial{SubjectType: "standalone", Type: "text"},
		Items: []*knowledgev1.ExpertiseDistilledItem{{
			Kind: "create", Quote: "q",
		}},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.DismissInsight(ctx, connect.NewRequest(&knowledgev1.DismissInsightRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.ListBindings(ctx, connect.NewRequest(&knowledgev1.ListBindingsRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.CreateBinding(ctx, connect.NewRequest(&knowledgev1.CreateBindingRequest{
		DomainId: "d",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.UpdateBinding(ctx, connect.NewRequest(&knowledgev1.UpdateBindingRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.DeleteBinding(ctx, connect.NewRequest(&knowledgev1.DeleteBindingRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.TeachLesson(ctx, connect.NewRequest(&knowledgev1.TeachLessonRequest{
		DomainId: "d", Text: " ",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.ReviseLesson(ctx, connect.NewRequest(&knowledgev1.ReviseLessonRequest{
		LessonId: "l", Text: " ",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.ReorderRule(ctx, connect.NewRequest(&knowledgev1.ReorderRuleRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.MoveRule(ctx, connect.NewRequest(&knowledgev1.MoveRuleRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.MergeRules(ctx, connect.NewRequest(&knowledgev1.MergeRulesRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.RestoreLesson(ctx, connect.NewRequest(&knowledgev1.RestoreLessonRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceDB.client.RetireLesson(ctx, connect.NewRequest(&knowledgev1.RetireLessonRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	// A valid request missing the agent reference maps to NotFound.
	_, err = aliceDB.client.CreateDomain(ctx, connect.NewRequest(&knowledgev1.CreateDomainRequest{
		AgentId: "missing-agent", Brief: "b", Title: "t", DomainFilter: "f",
	}))
	requireCode(t, err, connect.CodeNotFound)
	// A valid create against a non-existent domain maps to NotFound.
	_, err = aliceDB.client.CreateRule(ctx, connect.NewRequest(&knowledgev1.CreateRuleRequest{
		DomainId: "missing-domain", Title: "t",
	}))
	requireCode(t, err, connect.CodeNotFound)
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) || connectErr == nil {
		t.Fatal("expected connect error")
	}
}
