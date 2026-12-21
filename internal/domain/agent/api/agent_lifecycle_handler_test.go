package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func insertDeviceRow(t *testing.T, userID, deviceID, workspaceID, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO devices (user_id, device_id, identity_source, workspace_id, visibility)
		VALUES ($1, $2, 'cli', $3, $4)`, userID, deviceID, workspaceID, visibility)
}

func TestAgentHandlerLifecyclePersonalTransferDuplicateAndTrash(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)
	execSQL(t, `INSERT INTO session_groups (id, name, user_id) VALUES ('sg_personal', 'Personal', 'alice')`)

	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	alicePersonal := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bobPersonal := startAgentServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)

	created, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug:             strPtr("orig-slug"),
		Title:            strPtr("Original"),
		Name:             strPtr("Original Name"),
		Description:      strPtr("Original description"),
		Tags:             []string{"one", "two"},
		Avatar:           strPtr("emoji:robot"),
		BackgroundColor:  strPtr("#123456"),
		Plugins:          mustValue(t, []any{"tool-a"}),
		ChatConfig:       mustValue(t, map[string]any{"mode": "auto"}),
		FewShots:         mustValue(t, []any{map[string]any{"role": "user"}}),
		Model:            strPtr("gpt-test"),
		Params:           mustValue(t, map[string]any{"temperature": 0.2}),
		Provider:         strPtr("openai"),
		SystemRole:       strPtr("You are helpful"),
		Tts:              mustValue(t, map[string]any{"voice": "alloy"}),
		ClientId:         strPtr("client-source"),
		OpeningMessage:   strPtr("Hello"),
		OpeningQuestions: []string{"First?", "Second?"},
		MarketIdentifier: strPtr("market-source"),
		EditorData:       mustValue(t, map[string]any{"blocks": []any{}}),
		Pinned:           boolPtr(true),
		SessionGroupId:   strPtr("sg_personal"),
		AgencyConfig:     mustValue(t, map[string]any{"boundDeviceId": "dev-personal", "executionTarget": "auto"}),
		Visibility:       agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
		Metadata:         mustValue(t, map[string]any{"origin": "source"}),
		Profile:          mustValue(t, map[string]any{"tone": "calm"}),
		SocietyId:        strPtr("soc-source"),
	}))
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	source := created.Msg.GetAgent()
	sourceID := source.GetId()

	duplicated, err := alicePersonal.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: sourceID,
	}))
	if err != nil {
		t.Fatalf("DuplicateAgent: %v", err)
	}
	copyAgent := duplicated.Msg.GetAgent()
	if duplicated.Msg.GetAgentId() == sourceID || copyAgent.GetId() != duplicated.Msg.GetAgentId() ||
		copyAgent.GetTitle() != "Original (Copy)" ||
		copyAgent.GetSlug() == "" || copyAgent.GetSlug() == "orig-slug" ||
		copyAgent.GetUserId() != "alice" || copyAgent.WorkspaceId != nil ||
		copyAgent.GetDescription() != "Original description" ||
		copyAgent.GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE ||
		!copyAgent.GetPinned() || copyAgent.GetSessionGroupId() != "sg_personal" {
		t.Fatalf("copy identity/content = %#v", copyAgent)
	}
	if len(copyAgent.GetTags()) != 2 || copyAgent.GetTags()[0] != "one" ||
		len(copyAgent.GetOpeningQuestions()) != 2 || copyAgent.GetOpeningQuestions()[1] != "Second?" ||
		copyAgent.GetModel() != "gpt-test" || copyAgent.GetProvider() != "openai" ||
		copyAgent.GetSystemRole() != "You are helpful" || copyAgent.GetOpeningMessage() != "Hello" ||
		copyAgent.GetAvatar() != "emoji:robot" || copyAgent.GetBackgroundColor() != "#123456" {
		t.Fatalf("copy scalar/list fields = %#v", copyAgent)
	}
	if copyAgent.GetPlugins().AsInterface().([]any)[0] != "tool-a" ||
		copyAgent.GetChatConfig().AsInterface().(map[string]any)["mode"] != "auto" ||
		copyAgent.GetFewShots().AsInterface().([]any)[0].(map[string]any)["role"] != "user" ||
		copyAgent.GetParams().AsInterface().(map[string]any)["temperature"] != 0.2 ||
		copyAgent.GetTts().AsInterface().(map[string]any)["voice"] != "alloy" ||
		copyAgent.GetAgencyConfig().AsInterface().(map[string]any)["boundDeviceId"] != "dev-personal" {
		t.Fatalf("copy JSON fields = %#v", copyAgent)
	}
	if copyAgent.Name != nil || copyAgent.ClientId != nil || copyAgent.MarketIdentifier != nil ||
		copyAgent.EditorData != nil || copyAgent.Metadata != nil || copyAgent.Profile != nil ||
		copyAgent.SocietyId != nil || copyAgent.GetVirtual() {
		t.Fatalf("copy inherited non-copied fields = %#v", copyAgent)
	}

	customTitle, err := alicePersonal.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId:  sourceID,
		NewTitle: strPtr("Custom Fork"),
	}))
	if err != nil || customTitle.Msg.GetAgent().GetTitle() != "Custom Fork" {
		t.Fatalf("DuplicateAgent custom title = %v, %v", customTitle, err)
	}
	_, err = alicePersonal.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: sourceID, NewTitle: strPtr(strings.Repeat("x", 256)),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alicePersonal.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: "agt_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobPersonal.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: sourceID,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Target workspace slug collision and cross-scope transfer.
	if _, err := aliceWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("orig-slug"), Title: strPtr("Collision"),
	})); err != nil {
		t.Fatalf("create workspace collision: %v", err)
	}
	transferred, err := alicePersonal.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId:           sourceID,
		TargetWorkspaceId: wsOne,
		TargetVisibility:  agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("TransferAgent personal to workspace: %v", err)
	}
	moved := transferred.Msg.GetAgent().GetAgent()
	if transferred.Msg.GetAgent().GetAgentId() != sourceID ||
		transferred.Msg.GetAgent().GetSlug() != "orig-slug-1" ||
		moved.GetWorkspaceId() != wsOne || moved.GetUserId() != "alice" ||
		moved.GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC ||
		moved.GetPinned() || moved.SessionGroupId != nil {
		t.Fatalf("transferred record = %#v", transferred.Msg.GetAgent())
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2
			AND user_id IS NULL AND access_level = 'edit'`, sourceID, wsOne); got != 1 {
		t.Fatalf("target resource permission rows = %d", got)
	}
	if _, err := alicePersonal.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{
		AgentId: sourceID,
	})); err == nil {
		t.Fatal("transferred source still visible in personal scope")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if got, err := aliceWS.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{
		AgentId: sourceID,
	})); err != nil || got.Msg.GetAgent().GetWorkspaceId() != wsOne {
		t.Fatalf("target GetAgent = %v, %v", got, err)
	}
	_, err = aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: sourceID, TargetWorkspaceId: wsOne,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: sourceID, TargetWorkspaceId: wsTwo,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: "agt_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: sourceID, TargetVisibility: agentv1.AgentVisibility(99),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	back, err := aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId:          sourceID,
		TargetVisibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("TransferAgent workspace to personal: %v", err)
	}
	if back.Msg.GetAgent().GetAgent().WorkspaceId != nil ||
		back.Msg.GetAgent().GetAgent().GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC {
		t.Fatalf("personal transfer result = %#v", back.Msg.GetAgent().GetAgent())
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions WHERE resource_type = 'agent' AND resource_id = $1`, sourceID); got != 0 {
		t.Fatalf("source permissions remain = %d", got)
	}
	_, err = alicePersonal.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: sourceID,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Batch transfer is ordered and atomic on a missing member.
	batchIDs := make([]string, 0, 2)
	for _, slug := range []string{"batch-one", "batch-two"} {
		created, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
			Slug: strPtr(slug), Title: strPtr(slug),
		}))
		if err != nil {
			t.Fatalf("create %s: %v", slug, err)
		}
		batchIDs = append(batchIDs, created.Msg.GetAgent().GetId())
	}
	batch, err := alicePersonal.client.TransferAgents(ctx, connect.NewRequest(&agentv1.TransferAgentsRequest{
		AgentIds:          batchIDs,
		TargetWorkspaceId: wsOne,
		TargetVisibility:  agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil || len(batch.Msg.GetItems()) != 2 ||
		batch.Msg.GetItems()[0].GetAgentId() != batchIDs[0] ||
		batch.Msg.GetItems()[1].GetAgentId() != batchIDs[1] ||
		batch.Msg.GetItems()[0].GetAgent().GetWorkspaceId() != wsOne {
		t.Fatalf("TransferAgents batch = %v, %v", batch, err)
	}
	pending, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("batch-pending"), Title: strPtr("Pending"),
	}))
	if err != nil {
		t.Fatalf("create batch pending: %v", err)
	}
	_, err = alicePersonal.client.TransferAgents(ctx, connect.NewRequest(&agentv1.TransferAgentsRequest{
		AgentIds:          []string{pending.Msg.GetAgent().GetId(), "agt_missing"},
		TargetWorkspaceId: wsOne,
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alicePersonal.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{
		AgentId: pending.Msg.GetAgent().GetId(),
	})); err != nil {
		t.Fatalf("failed batch moved pending agent: %v", err)
	}
	_, err = alicePersonal.client.TransferAgents(ctx, connect.NewRequest(&agentv1.TransferAgentsRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Batch trash, purge and empty-trash on personal rows.
	deletedIDs := make([]string, 0, 2)
	for _, slug := range []string{"del-one", "del-two"} {
		created, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
			Slug: strPtr(slug), Title: strPtr(slug),
		}))
		if err != nil {
			t.Fatalf("create %s: %v", slug, err)
		}
		deletedIDs = append(deletedIDs, created.Msg.GetAgent().GetId())
	}
	deleted, err := alicePersonal.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: deletedIDs,
	}))
	if err != nil || len(deleted.Msg.GetItems()) != 2 ||
		deleted.Msg.GetItems()[0].GetAgentId() != deletedIDs[0] ||
		deleted.Msg.GetItems()[1].GetAgentId() != deletedIDs[1] ||
		deleted.Msg.GetItems()[0].GetDeletedAt() == nil ||
		!deleted.Msg.GetItems()[0].GetDeletedAt().AsTime().Equal(clock) {
		t.Fatalf("DeleteAgents = %v, %v", deleted, err)
	}
	_, err = alicePersonal.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: deletedIDs,
	}))
	requireCode(t, err, connect.CodeNotFound)
	insertRawAgent(t, "agt_inbox", "alice", nil, "public", "inbox", true)
	_, err = alicePersonal.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{"agt_inbox"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	d3, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("del-three"), Title: strPtr("del-three"),
	}))
	if err != nil {
		t.Fatalf("create d3: %v", err)
	}
	d3ID := d3.Msg.GetAgent().GetId()
	_, err = alicePersonal.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{d3ID, "agt_missing"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alicePersonal.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{
		AgentId: d3ID,
	})); err != nil {
		t.Fatalf("atomic DeleteAgents removed d3: %v", err)
	}
	_, err = alicePersonal.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: d3ID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	purgedOne, err := alicePersonal.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: deletedIDs[0],
	}))
	if err != nil || purgedOne.Msg.GetAgentId() != deletedIDs[0] {
		t.Fatalf("PurgeAgent = %v, %v", purgedOne, err)
	}
	purgedMany, err := alicePersonal.client.PurgeAgents(ctx, connect.NewRequest(&agentv1.PurgeAgentsRequest{
		AgentIds: []string{deletedIDs[1]},
	}))
	if err != nil || len(purgedMany.Msg.GetAgentIds()) != 1 ||
		purgedMany.Msg.GetAgentIds()[0] != deletedIDs[1] {
		t.Fatalf("PurgeAgents = %v, %v", purgedMany, err)
	}
	d4, err := alicePersonal.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("del-four"), Title: strPtr("del-four"),
	}))
	if err != nil {
		t.Fatalf("create d4: %v", err)
	}
	if _, err := alicePersonal.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{d4.Msg.GetAgent().GetId()},
	})); err != nil {
		t.Fatalf("trash d4: %v", err)
	}
	emptied, err := alicePersonal.client.EmptyAgentTrash(ctx, connect.NewRequest(&agentv1.EmptyAgentTrashRequest{}))
	if err != nil || emptied.Msg.GetPurged() != 1 || len(emptied.Msg.GetAgentIds()) != 1 {
		t.Fatalf("EmptyAgentTrash = %v, %v", emptied, err)
	}
}

func TestAgentHandlerLifecycleWorkspaceGuardsDuplicateAndTrash(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "member")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)
	insertDeviceRow(t, "bob", "dev_public", wsOne, "public")
	insertDeviceRow(t, "alice", "dev_alice_private", wsOne, "private")
	insertDeviceRow(t, "bob", "dev_bob_private", wsOne, "private")

	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	aliceWS := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	daveWS := startAgentServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	sourceResp, err := aliceWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug:       strPtr("src"),
		Title:      strPtr("Source"),
		Pinned:     boolPtr(true),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
		AgencyConfig: mustValue(t, map[string]any{
			"boundDeviceId":                  "dev_alice_private",
			"executionTarget":                "device",
			"executionTargetSelectionPolicy": "fixed",
			"workingDirByDevice": map[string]any{
				"dev_public":        "/public",
				"dev_alice_private": "/alice",
				"dev_bob_private":   "/bob",
			},
		}),
	}))
	if err != nil {
		t.Fatalf("alice CreateAgent: %v", err)
	}
	sourceID := sourceResp.Msg.GetAgent().GetId()

	duplicated, err := bobWS.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: sourceID,
	}))
	if err != nil {
		t.Fatalf("bob DuplicateAgent: %v", err)
	}
	copyAgent := duplicated.Msg.GetAgent()
	if copyAgent.GetId() == sourceID || copyAgent.GetUserId() != "bob" ||
		copyAgent.GetWorkspaceId() != wsOne || copyAgent.GetPinned() ||
		copyAgent.GetTitle() != "Source (Copy)" ||
		copyAgent.GetSlug() == "" || copyAgent.GetSlug() == "src" ||
		copyAgent.GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC {
		t.Fatalf("workspace duplicate identity = %#v", copyAgent)
	}
	agency := copyAgent.GetAgencyConfig().AsInterface().(map[string]any)
	if _, exists := agency["boundDeviceId"]; exists ||
		agency["executionTargetSelectionPolicy"] != "member" {
		t.Fatalf("duplicate agency sanitization = %#v", agency)
	}
	working := agency["workingDirByDevice"].(map[string]any)
	if len(working) != 2 || working["dev_public"] != "/public" ||
		working["dev_bob_private"] != "/bob" ||
		working["dev_alice_private"] != nil {
		t.Fatalf("duplicate working dirs = %#v", working)
	}
	_, err = daveWS.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: sourceID,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bobWS.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: "agt_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceOther.client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
		AgentId: sourceID,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Transfer authority: creator or primary owner only; foreign content needs owner.
	_, err = bobWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: sourceID,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	bobPub, err := bobWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("bob-pub"), Title: strPtr("Bob Pub"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("bob create public: %v", err)
	}
	ownerMove, err := aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: bobPub.Msg.GetAgent().GetId(),
	}))
	if err != nil || ownerMove.Msg.GetAgent().GetAgent().GetUserId() != "alice" ||
		ownerMove.Msg.GetAgent().GetAgent().WorkspaceId != nil {
		t.Fatalf("primary owner transfer = %v, %v", ownerMove, err)
	}

	foreign, err := bobWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("bob-foreign"), Title: strPtr("Bob Foreign"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("bob create foreign: %v", err)
	}
	foreignID := foreign.Msg.GetAgent().GetId()
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, agent_id, title, visibility)
		VALUES ('top_foreign', 'alice', $1, $2, 'Teammate Topic', 'public')`, wsOne, foreignID)
	foreignErr := requireCode(t, func() error {
		_, err := bobWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
			AgentId: foreignID,
		}))
		return err
	}(), connect.CodePermissionDenied)
	if foreignErr.Message() != "only the workspace owner can transfer an agent carrying others' conversations" {
		t.Fatalf("foreign transfer message = %q", foreignErr.Message())
	}
	if _, err := aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: foreignID,
	})); err != nil {
		t.Fatalf("primary owner transfer with foreign content: %v", err)
	}

	shared, err := aliceWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("shared-transfer"), Title: strPtr("Shared Transfer"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create shared transfer: %v", err)
	}
	execSQL(t, `INSERT INTO agent_shares (agent_id) VALUES ($1)`, shared.Msg.GetAgent().GetId())
	shareErr := requireCode(t, func() error {
		_, err := aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
			AgentId: shared.Msg.GetAgent().GetId(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if shareErr.Message() != "agent cannot be transferred while a share exists" {
		t.Fatalf("share conflict message = %q", shareErr.Message())
	}

	pending, err := aliceWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("pending-copy"), Title: strPtr("Pending Copy"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create pending copy: %v", err)
	}
	pendingID := pending.Msg.GetAgent().GetId()
	execSQL(t, `INSERT INTO agent_history_jobs
		(id, status, type, agent_ids, session_ids, source_user_id, target_user_id, total_topics, payload)
		VALUES ('job_copy_api', 'pending', 'copy', '[]'::jsonb, '[]'::jsonb, 'alice', 'alice', 0, $1::jsonb)`,
		`{"agents":[{"newAgentId":"agt_new","sourceAgentId":"`+pendingID+`"}]}`)
	requireCode(t, func() error {
		_, err := aliceWS.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
			AgentId: pendingID,
		}))
		return err
	}(), connect.CodeAlreadyExists)
	requireCode(t, func() error {
		_, err := aliceWS.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
			AgentIds: []string{pendingID},
		}))
		return err
	}(), connect.CodeAlreadyExists)

	// Workspace delete authority, purge authority and empty-trash sides.
	aliceAgent, err := aliceWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("alice-trash"), Title: strPtr("Alice Trash"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create alice trash: %v", err)
	}
	aliceAgentID := aliceAgent.Msg.GetAgent().GetId()
	bobAgent, err := bobWS.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("bob-trash"), Title: strPtr("Bob Trash"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create bob trash: %v", err)
	}
	bobAgentID := bobAgent.Msg.GetAgent().GetId()
	if _, err := bobWS.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{bobAgentID},
	})); err != nil {
		t.Fatalf("bob DeleteAgents: %v", err)
	}
	if _, err := aliceWS.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{aliceAgentID},
	})); err != nil {
		t.Fatalf("alice DeleteAgents: %v", err)
	}
	_, err = bobWS.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{sourceID},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bobWS.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: aliceAgentID,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{sourceID},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	bobEmpty, err := bobWS.client.EmptyAgentTrash(ctx, connect.NewRequest(&agentv1.EmptyAgentTrashRequest{}))
	if err != nil || bobEmpty.Msg.GetPurged() != 1 ||
		len(bobEmpty.Msg.GetAgentIds()) != 1 || bobEmpty.Msg.GetAgentIds()[0] != bobAgentID {
		t.Fatalf("bob workspace EmptyAgentTrash = %v, %v", bobEmpty, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = $1 AND is_deleted = true`, aliceAgentID); got != 1 {
		t.Fatalf("alice trash removed by member empty = %d", got)
	}
	aliceEmpty, err := aliceWS.client.EmptyAgentTrash(ctx, connect.NewRequest(&agentv1.EmptyAgentTrashRequest{}))
	if err != nil || aliceEmpty.Msg.GetPurged() != 1 ||
		len(aliceEmpty.Msg.GetAgentIds()) != 1 || aliceEmpty.Msg.GetAgentIds()[0] != aliceAgentID {
		t.Fatalf("owner workspace EmptyAgentTrash = %v, %v", aliceEmpty, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = $1`, aliceAgentID); got != 0 {
		t.Fatalf("alice trash not purged = %d", got)
	}
	_, err = aliceWS.client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
		AgentIds: []string{sourceID, "agt_missing"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := aliceWS.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{
		AgentId: sourceID,
	})); err != nil {
		t.Fatalf("atomic workspace DeleteAgents removed source: %v", err)
	}
}
