package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentHandlerUpdateAgentDeepMergeAndMigration(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""),
		api.WithClock(func() time.Time { return clock }))

	created, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug:  strPtr("merge-agent"),
		Title: strPtr("Merge Agent"),
		Tags:  []string{"a", "b"},
		ChatConfig: mustValue(t, map[string]any{
			"enableHistoryCount": true,
			"historyCount":       10,
		}),
		AgencyConfig: mustValue(t, map[string]any{
			"heterogeneousProvider": map[string]any{
				"type": "claude-code",
				"apiConfig": map[string]any{
					"apiKey":         "must-not-persist",
					"model":          "claude-primary",
					"providerId":     "anthropic",
					"smallFastModel": "claude-fast",
				},
			},
		}),
		Params: mustValue(t, map[string]any{"temperature": 0.7, "topP": 0.9}),
		Profile: mustValue(t, map[string]any{
			"artworkStyle":    "anime",
			"fullBodyArtwork": "https://cdn/full-body.png",
		}),
		EditorData: mustValue(t, map[string]any{"blocks": []any{}}),
	}))
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	agentID := created.Msg.GetAgent().GetId()

	// JSON columns deep-merge; array fields replace; API bindings keep only
	// non-secret reference fields.
	clock = clock.Add(time.Minute)
	updated, err := alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID,
		Tags:    &agentv1.NullableStringList{Values: []string{"c"}},
		ChatConfig: &agentv1.NullableValue{Value: mustValue(t, map[string]any{
			"enableReasoning": true,
		})},
		AgencyConfig: &agentv1.NullableValue{Value: mustValue(t, map[string]any{
			"heterogeneousProvider": map[string]any{
				"apiConfig": map[string]any{"smallFastModel": nil},
			},
		})},
		Profile: &agentv1.NullableValue{Value: mustValue(t, map[string]any{
			"artworkStyle": "anime",
		})},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent merge: %v", err)
	}
	merged := updated.Msg.GetAgent()
	if merged.GetChatConfig().AsInterface().(map[string]any)["enableReasoning"] != true ||
		merged.GetChatConfig().AsInterface().(map[string]any)["historyCount"] != float64(10) ||
		merged.GetChatConfig().AsInterface().(map[string]any)["enableHistoryCount"] != true {
		t.Fatalf("merged chatConfig = %#v", merged.GetChatConfig().AsInterface())
	}
	agency := merged.GetAgencyConfig().AsInterface().(map[string]any)
	provider := agency["heterogeneousProvider"].(map[string]any)
	apiConfig := provider["apiConfig"].(map[string]any)
	if provider["type"] != "claude-code" || apiConfig["model"] != "claude-primary" ||
		apiConfig["providerId"] != "anthropic" || apiConfig["smallFastModel"] != nil {
		t.Fatalf("merged agencyConfig = %#v", agency)
	}
	if _, exists := apiConfig["apiKey"]; exists {
		t.Fatal("apiKey persisted in agencyConfig")
	}
	if len(merged.GetTags()) != 1 || merged.GetTags()[0] != "c" {
		t.Fatalf("tags = %#v", merged.GetTags())
	}
	profile := merged.GetProfile().AsInterface().(map[string]any)
	if _, exists := profile["fullBodyArtwork"]; exists {
		t.Fatalf("profile was deep-merged instead of replaced: %#v", profile)
	}

	// params: null disables a flag; params_delete_keys performs JS undefined
	// deletion for the remaining key.
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId:          agentID,
		Params:           &agentv1.NullableValue{Value: mustValue(t, map[string]any{"temperature": nil})},
		ParamsDeleteKeys: []string{"topP"},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent params: %v", err)
	}
	params := updated.Msg.GetAgent().GetParams().AsInterface().(map[string]any)
	if temperature, exists := params["temperature"]; !exists || temperature != nil {
		t.Fatalf("params temperature = %#v", params)
	}
	if _, exists := params["topP"]; exists {
		t.Fatalf("params topP was not deleted: %#v", params)
	}

	// Legacy chatConfig graph migrates onto agencyConfig and is stripped.
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID,
		ChatConfig: &agentv1.NullableValue{Value: mustValue(t, map[string]any{
			"enableGraphMode": true,
			"graph":           map[string]any{"name": "legacy-graph"},
		})},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent legacy graph: %v", err)
	}
	agency = updated.Msg.GetAgent().GetAgencyConfig().AsInterface().(map[string]any)
	if agency["graph"].(map[string]any)["name"] != "legacy-graph" ||
		agency["enableGraphMode"] != true {
		t.Fatalf("migrated graph = %#v", agency)
	}
	chat := updated.Msg.GetAgent().GetChatConfig().AsInterface().(map[string]any)
	if _, exists := chat["graph"]; exists {
		t.Fatalf("legacy chatConfig graph survived: %#v", chat)
	}
	if _, exists := chat["enableGraphMode"]; exists {
		t.Fatalf("legacy chatConfig enableGraphMode survived: %#v", chat)
	}

	// Explicit agencyConfig.graph=null clears the graph and keeps the legacy
	// chatConfig fields removed.
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID,
		AgencyConfig: &agentv1.NullableValue{Value: mustValue(t, map[string]any{
			"graph": nil,
		})},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent clear graph: %v", err)
	}
	agency = updated.Msg.GetAgent().GetAgencyConfig().AsInterface().(map[string]any)
	if graph, exists := agency["graph"]; !exists || graph != nil {
		t.Fatalf("cleared graph = %#v", agency)
	}
	chat = updated.Msg.GetAgent().GetChatConfig().AsInterface().(map[string]any)
	if _, exists := chat["graph"]; exists {
		t.Fatalf("legacy chatConfig graph resurrected: %#v", chat)
	}

	// workingDirByDevice replacement drops stale metadata only for listed ids.
	execSQL(t, `UPDATE agents SET agency_config = '{"workingDirByDevice":{"device-a":{"path":"/a","git":{"branch":"main"}},"device-b":{"path":"/b","git":{"branch":"dev"}}}}'::jsonb WHERE id = $1`, agentID)
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID,
		AgencyConfig: &agentv1.NullableValue{Value: mustValue(t, map[string]any{
			"workingDirByDevice": map[string]any{
				"device-a": map[string]any{"path": "/a-new"},
				"device-b": map[string]any{"path": "/b-new"},
			},
		})},
		ReplaceWorkingDirDeviceIds: []string{"device-a"},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent working dir: %v", err)
	}
	agency = updated.Msg.GetAgent().GetAgencyConfig().AsInterface().(map[string]any)
	working := agency["workingDirByDevice"].(map[string]any)
	deviceA := working["device-a"].(map[string]any)
	deviceB := working["device-b"].(map[string]any)
	if _, hasGit := deviceA["git"]; hasGit || deviceA["path"] != "/a-new" {
		t.Fatalf("replaced device-a = %#v", deviceA)
	}
	if deviceB["git"].(map[string]any)["branch"] != "dev" {
		t.Fatalf("unmarked device-b lost metadata: %#v", deviceB)
	}

	// systemRole-only writes clear the rich prompt document.
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId:    agentID,
		SystemRole: &agentv1.NullableString{Value: strPtr("new role")},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent systemRole: %v", err)
	}
	if updated.Msg.GetAgent().EditorData != nil {
		t.Fatalf("editorData survived systemRole-only write: %#v", updated.Msg.GetAgent().EditorData)
	}

	// Invalid payloads and empty patches are rejected.
	_, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId:      agentID,
		AgencyConfig: &agentv1.NullableValue{Value: mustValue(t, []any{1})},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID,
		Params:  &agentv1.NullableValue{Value: mustValue(t, "not-an-object")},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeInvalidArgument)
}

func TestAgentHandlerUpdateAgentProtectedAndInboxRules(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""))

	// Agent Builder's own row rejects protected fields outright, with no
	// half-write of the other fields in the same patch.
	insertRawAgent(t, "agt_builder", "alice", nil, "public", "agent-builder", true)
	_, err := alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: "agt_builder",
		Title:   &agentv1.NullableString{Value: strPtr("Hacked")},
		Model:   &agentv1.NullableString{Value: strPtr("gpt-4")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if got := queryString(t, `SELECT COALESCE(model, '') FROM agents WHERE id = 'agt_builder'`); got != "" {
		t.Fatalf("builder model half-written: %q", got)
	}
	if got := queryString(t, `SELECT COALESCE(title, '') FROM agents WHERE id = 'agt_builder'`); got != "Raw agt_builder" {
		t.Fatalf("builder title changed: %q", got)
	}

	// Inbox sanitizes both the heterogeneous provider and a legacy hetero model.
	insertRawAgent(t, "agt_inbox", "alice", nil, "public", "inbox", true)
	execSQL(t, `UPDATE agents SET model = 'claude-code',
		agency_config = '{"heterogeneousProvider":{"type":"claude-code"},"executionTarget":"auto"}'::jsonb
		WHERE id = 'agt_inbox'`)
	updated, err := alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: "agt_inbox",
		Title:   &agentv1.NullableString{Value: strPtr("Inbox Renamed")},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent inbox: %v", err)
	}
	if updated.Msg.GetAgent().Model != nil {
		t.Fatalf("inbox hetero model survived: %#v", updated.Msg.GetAgent().Model)
	}
	agency := updated.Msg.GetAgent().GetAgencyConfig().AsInterface().(map[string]any)
	if _, exists := agency["heterogeneousProvider"]; exists {
		t.Fatalf("inbox heterogeneousProvider survived: %#v", agency)
	}
	// A normal cloud model still lands on the inbox.
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: "agt_inbox",
		Model:   &agentv1.NullableString{Value: strPtr("gpt-4")},
	}))
	if err != nil || updated.Msg.GetAgent().GetModel() != "gpt-4" {
		t.Fatalf("inbox cloud model update = %v, %v", updated, err)
	}

	// Platform agents drop definition-locked fields and keep user overrides.
	insertRawAgent(t, "agt_platform", "alice", nil, "public", "platform:writer", false)
	execSQL(t, `UPDATE agents SET title = 'Platform Title' WHERE id = 'agt_platform'`)
	updated, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: "agt_platform",
		Title:   &agentv1.NullableString{Value: strPtr("Hacked")},
		Model:   &agentv1.NullableString{Value: strPtr("gpt-4")},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent platform: %v", err)
	}
	if updated.Msg.GetAgent().GetTitle() != "Platform Title" ||
		updated.Msg.GetAgent().GetModel() != "gpt-4" {
		t.Fatalf("platform update = %#v", updated.Msg.GetAgent())
	}

	// A patch consisting only of stripped platform fields is a successful no-op.
	noop, err := alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: "agt_platform",
		Title:   &agentv1.NullableString{Value: strPtr("Still Hacked")},
	}))
	if err != nil || noop.Msg.GetAgent().GetTitle() != "Platform Title" {
		t.Fatalf("platform noop = %v, %v", noop, err)
	}
}

func TestAgentHandlerUpdateAgentPinnedPermissions(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "erin", "dave", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "erin", "admin")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	erin := startAgentServer(t, pgtest.DB, testActor(t, "erin", wsOne))
	dave := startAgentServer(t, pgtest.DB, testActor(t, "dave", wsOne))
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne))
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo))

	publicCreated, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Public"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create public: %v", err)
	}
	publicID := publicCreated.Msg.GetAgent().GetId()
	privateCreated, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Private"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private: %v", err)
	}
	privateID := privateCreated.Msg.GetAgent().GetId()

	// Public workspace pin = team pin: owner/admin only.
	_, err = bob.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: true,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = dave.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: true,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	pinned, err := erin.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: true,
	}))
	if err != nil || pinned.Msg.GetAgent().Pinned == nil || !pinned.Msg.GetAgent().GetPinned() {
		t.Fatalf("admin pin = %v, %v", pinned, err)
	}
	unpinned, err := alice.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: false,
	}))
	if err != nil || unpinned.Msg.GetAgent().GetPinned() {
		t.Fatalf("owner unpin = %v, %v", unpinned, err)
	}

	// A private row is visible only to its creator, so the creator may pin it
	// despite being a member-level role (tested via a member-owned private row).
	bobPrivate, err := bob.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Bob Private"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("bob private create: %v", err)
	}
	bobPinned, err := bob.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: bobPrivate.Msg.GetAgent().GetId(), Pinned: true,
	}))
	if err != nil || !bobPinned.Msg.GetAgent().GetPinned() {
		t.Fatalf("bob private pin = %v, %v", bobPinned, err)
	}
	_, err = erin.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: privateID, Pinned: true,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: true,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: true,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceOther.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: publicID, Pinned: true,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = erin.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: "agt_missing", Pinned: true,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Personal scope pinning works without workspace RBAC.
	alicePersonal := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""))
	personal, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Personal"),
	}))
	if err != nil {
		t.Fatalf("personal create: %v", err)
	}
	personalPinned, err := alicePersonal.client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
		AgentId: personal.Msg.GetAgent().GetId(), Pinned: true,
	}))
	if err != nil || !personalPinned.Msg.GetAgent().GetPinned() {
		t.Fatalf("personal pin = %v, %v", personalPinned, err)
	}
}

func TestAgentHandlerGetBuiltinAgentProvisioning(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "outsider")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""))

	verify, err := alice.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "verify-agent",
	}))
	if err != nil {
		t.Fatalf("GetBuiltinAgent verify: %v", err)
	}
	if !verify.Msg.GetFound() {
		t.Fatal("verify-agent not created")
	}
	verifyAgent := verify.Msg.GetAgent()
	if verifyAgent.GetSlug() != "verify-agent" || !verifyAgent.GetVirtual() ||
		verifyAgent.GetModel() != "deepseek-flash" || verifyAgent.GetProvider() != "lobebase" ||
		verifyAgent.GetChatConfig().AsInterface().(map[string]any)["toolMode"] != "custom" {
		t.Fatalf("verify agent = %#v", verifyAgent)
	}
	again, err := alice.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "verify-agent",
	}))
	if err != nil || again.Msg.GetAgent().GetId() != verifyAgent.GetId() {
		t.Fatalf("second GetBuiltinAgent = %v, %v", again, err)
	}
	// Persisted chatConfig is refreshed from the builtin definition on read.
	execSQL(t, `UPDATE agents SET chat_config = '{"toolMode":"auto"}'::jsonb WHERE id = $1`, verifyAgent.GetId())
	refreshed, err := alice.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "verify-agent",
	}))
	if err != nil || refreshed.Msg.GetAgent().GetChatConfig().AsInterface().(map[string]any)["toolMode"] != "custom" {
		t.Fatalf("refreshed chatConfig = %v, %v", refreshed, err)
	}

	inbox, err := alice.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "inbox",
	}))
	if err != nil || !inbox.Msg.GetFound() {
		t.Fatalf("GetBuiltinAgent inbox = %v, %v", inbox, err)
	}
	if inboxAgent := inbox.Msg.GetAgent(); inboxAgent.GetTitle() != "Lobe AI" ||
		inboxAgent.GetAvatar() != "/avatars/lobe-ai.png" || !inboxAgent.GetVirtual() {
		t.Fatalf("inbox agent = %#v", inboxAgent)
	}
	missing, err := alice.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "not-a-builtin",
	}))
	if err != nil || missing.Msg.GetFound() {
		t.Fatalf("unknown builtin = %v, %v", missing, err)
	}

	// Legacy session-backed inbox is migrated instead of provisioning a new row.
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", ""))
	insertSession(t, "ssn_legacy_inbox", "bob", nil)
	execSQL(t, `UPDATE sessions SET slug = 'inbox' WHERE id = 'ssn_legacy_inbox'`)
	insertRawAgent(t, "agt_legacy_inbox", "bob", nil, "public", "legacy-inbox", false)
	execSQL(t, `INSERT INTO agents_to_sessions (agent_id, session_id, user_id)
		VALUES ('agt_legacy_inbox', 'ssn_legacy_inbox', 'bob')`)
	migrated, err := bob.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "inbox",
	}))
	if err != nil || migrated.Msg.GetAgent().GetId() != "agt_legacy_inbox" ||
		migrated.Msg.GetAgent().GetSlug() != "inbox" || !migrated.Msg.GetAgent().GetVirtual() {
		t.Fatalf("migrated legacy inbox = %v, %v", migrated, err)
	}

	// Workspace scope is independent; non-members are rejected.
	aliceWS := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	wsBuiltin, err := aliceWS.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "onboarding-understanding",
	}))
	if err != nil {
		t.Fatalf("workspace builtin: %v", err)
	}
	wsBuiltinAgent := wsBuiltin.Msg.GetAgent()
	if wsBuiltinAgent.GetWorkspaceId() != wsOne ||
		wsBuiltinAgent.GetAgencyConfig().AsInterface().(map[string]any)["executionTargetSelectionPolicy"] != "member" {
		t.Fatalf("workspace builtin = %#v", wsBuiltinAgent)
	}
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo))
	otherBuiltin, err := aliceOther.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "onboarding-understanding",
	}))
	if err != nil || otherBuiltin.Msg.GetAgent().GetId() == wsBuiltinAgent.GetId() ||
		otherBuiltin.Msg.GetAgent().GetWorkspaceId() != wsTwo {
		t.Fatalf("other workspace builtin = %v, %v", otherBuiltin, err)
	}
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne))
	_, err = outsider.client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
		Slug: "inbox",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
}

type fakePlatformCatalog struct {
	summaries   []app.PlatformAgentSummary
	definitions map[string]*app.PlatformAgentDefinition
}

func (f *fakePlatformCatalog) List(context.Context) ([]app.PlatformAgentSummary, error) {
	return f.summaries, nil
}

func (f *fakePlatformCatalog) Get(
	_ context.Context,
	id string,
) (*app.PlatformAgentDefinition, bool, error) {
	definition, ok := f.definitions[id]
	return definition, ok, nil
}

func TestAgentHandlerPlatformAgents(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	ctx := testContext(t)

	// Default OSS catalog is empty and unknown ids are NotFound.
	defaultServer := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	empty, err := defaultServer.client.ListPlatformAgents(ctx, connect.NewRequest(&agentv1.ListPlatformAgentsRequest{}))
	if err != nil || len(empty.Msg.GetItems()) != 0 {
		t.Fatalf("default ListPlatformAgents = %v, %v", empty, err)
	}
	_, err = defaultServer.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: "writer"}))
	requireCode(t, err, connect.CodeNotFound)

	catalog := &fakePlatformCatalog{
		summaries: []app.PlatformAgentSummary{{
			ID: "writer", Title: "Writer", Description: "Writes", Avatar: "emoji:pen",
			BackgroundColor: strPtr("#fff"), Tags: []string{"writing"},
		}},
		definitions: map[string]*app.PlatformAgentDefinition{
			"writer": {
				ID: "writer", Title: "Writer", Description: "Writes", Avatar: "emoji:pen",
				BackgroundColor: strPtr("#fff"), SystemRole: "You write.",
				OpeningMessage: strPtr("Hello"), OpeningQuestions: []string{"What now?"},
				Plugins: []any{"tool-writer"}, Tags: []string{"writing"},
			},
			"shared": {
				ID: "shared", Title: "Shared", Description: "Shared", Avatar: "emoji:share",
				SystemRole: "You share.",
			},
		},
	}
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne),
		api.WithPlatformAgentCatalog(catalog))
	listed, err := alice.client.ListPlatformAgents(ctx, connect.NewRequest(&agentv1.ListPlatformAgentsRequest{}))
	if err != nil || len(listed.Msg.GetItems()) != 1 ||
		listed.Msg.GetItems()[0].GetId() != "writer" ||
		listed.Msg.GetItems()[0].GetTitle() != "Writer" ||
		listed.Msg.GetItems()[0].GetTags()[0] != "writing" {
		t.Fatalf("ListPlatformAgents = %v, %v", listed, err)
	}

	added, err := alice.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: "writer"}))
	if err != nil || !added.Msg.GetCreated() || added.Msg.GetAgentId() == "" {
		t.Fatalf("AddPlatformAgent = %v, %v", added, err)
	}
	agentID := added.Msg.GetAgentId()
	row := struct {
		slug, title, systemRole string
		virtual                 bool
	}{}
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT slug, title, system_role, virtual FROM agents WHERE id = $1`, agentID).Scan(
		&row.slug, &row.title, &row.systemRole, &row.virtual,
	); err != nil {
		t.Fatalf("query platform agent: %v", err)
	}
	if row.slug != "platform:writer" || row.title != "Writer" || row.systemRole != "You write." || row.virtual {
		t.Fatalf("platform agent row = %#v", row)
	}
	if got := queryString(t, `SELECT agency_config ->> 'executionTargetSelectionPolicy' FROM agents WHERE id = $1`, agentID); got != "member" {
		t.Fatalf("platform agency defaults = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2
			AND user_id IS NULL AND access_level = 'edit'`, agentID, wsOne); got != 1 {
		t.Fatalf("platform permission rows = %d", got)
	}
	again, err := alice.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: "writer"}))
	if err != nil || again.Msg.GetCreated() || again.Msg.GetAgentId() != agentID {
		t.Fatalf("idempotent AddPlatformAgent = %v, %v", again, err)
	}

	// Another member's private platform row is invisible and blocks a second copy.
	insertRawAgent(t, "agt_bob_platform", "bob", strPtr(wsOne), "private", "platform:shared", false)
	_, err = alice.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: "shared"}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Unknown, invalid, and unauthorized calls.
	_, err = alice.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: "missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: ""}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{
		Id: strings.Repeat("x", 65),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne))
	_, err = outsider.client.ListPlatformAgents(ctx, connect.NewRequest(&agentv1.ListPlatformAgentsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Personal scope has no permission row.
	bobPersonal := startAgentServer(t, pgtest.DB, testActor(t, "bob", ""),
		api.WithPlatformAgentCatalog(catalog))
	personalAdded, err := bobPersonal.client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{Id: "writer"}))
	if err != nil || !personalAdded.Msg.GetCreated() {
		t.Fatalf("personal AddPlatformAgent = %v, %v", personalAdded, err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions WHERE resource_type = 'agent' AND resource_id = $1`, personalAdded.Msg.GetAgentId()); got != 0 {
		t.Fatalf("personal platform permission rows = %d", got)
	}
}
