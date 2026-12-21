package api_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func apiInsertChannelRow(t *testing.T, id, userID string, workspaceID *string, status string, isDeleted bool, agentID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO channels (
			id, user_id, workspace_id, title, visibility, status, is_deleted, agent_id
		) VALUES ($1, $2, $3, $4, 'private', $5, $6, $7)`,
		id, userID, workspaceID, "Channel "+id, status, isDeleted, agentID)
}

func apiInsertChannelUserMember(t *testing.T, channelID, userID, role, status string) {
	t.Helper()
	execSQL(t, `INSERT INTO channel_members (channel_id, actor_type, user_id, role, status)
		VALUES ($1, 'user', $2, $3, $4)`, channelID, userID, role, status)
}

func apiInsertChannelAgentMember(t *testing.T, channelID, agentID, status string, config map[string]any) {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("encode agent member config: %v", err)
	}
	execSQL(t, `INSERT INTO channel_members (
			channel_id, actor_type, agent_id, name, config, status
		) VALUES ($1, 'agent', $2, 'Agent member', $3::jsonb, $4)`,
		channelID, agentID, string(raw), status)
}

func apiInsertChannelThread(t *testing.T, id, channelID, userID, messageID string, sequence int, status string, isDeleted bool) {
	t.Helper()
	execSQL(t, `INSERT INTO channel_messages (
			id, channel_id, sequence, content, request_key, routing_status, user_id
		) VALUES ($1::uuid, $2, $3, 'root', $4, 'unassigned', $5)`,
		messageID, channelID, sequence, id+"-ack", userID)
	execSQL(t, `INSERT INTO channel_threads (
			id, channel_id, root_message_id, root_sequence, status, is_deleted, created_by_user_id
		) VALUES ($1, $2, $3::uuid, $4, $5, $6, $7)`,
		id, channelID, messageID, sequence, status, isDeleted, userID)
}

func bulkInsertWebhookRows(t *testing.T, count int, userID, agentID string, workspaceID, topicID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO inbound_webhooks (
			user_id, workspace_id, kind, name, status, agent_id, topic_id,
			verification, config, state
		)
		SELECT $1, $2, 'mcp_events', 'bulk ' || g, 'pending', $3, $4,
			'{"scheme":"standard_webhooks"}'::jsonb,
			'{"arguments":{},"eventName":"issue.created"}'::jsonb,
			'{}'::jsonb
		FROM generate_series(1, $5::int) AS g`,
		userID, workspaceID, agentID, topicID, count)
}

func webhookConfigMap(t *testing.T, req *integrationv1.InboundWebhook) map[string]any {
	t.Helper()
	if req == nil || req.GetConfig() == nil {
		t.Fatalf("webhook config is nil")
	}
	return req.GetConfig().AsMap()
}

func TestInboundWebhookHandlerPerKindSchemasAndIdentifierRules(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_other", "alice", strPtr(wsOne), "public")
	insertTopic(t, "tpc_personal", "alice", "agt_personal", nil)
	insertTopic(t, "tpc_ws", "alice", "agt_ws_pub", strPtr(wsOne))

	ctx := testContext(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithTokenGenerator(deterministicTokens("schema-token")),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)

	createGeneric := func(server integrationTestServer, name string) *integrationv1.CreateInboundWebhookResponse {
		t.Helper()
		resp, err := server.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal",
			Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Name:    strPtr(name),
		}))
		if err != nil {
			t.Fatalf("create generic %q: %v", name, err)
		}
		return resp.Msg
	}

	// Defaults mirror the baseline create flow: autoApprove=false, topicMode=new,
	// bearer_token verification, active status, and a name-derived unique identifier.
	first := createGeneric(alice, "CI alerts")
	firstWebhook := first.GetWebhook()
	if firstWebhook.GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE ||
		firstWebhook.GetIdentifier() != "ci-alerts" ||
		webhookConfigMap(t, firstWebhook)["autoApprove"] != false ||
		webhookConfigMap(t, firstWebhook)["topicMode"] != "new" ||
		firstWebhook.GetVerification().AsMap()["scheme"] != "bearer_token" {
		t.Fatalf("default generic webhook = %#v", firstWebhook)
	}
	second := createGeneric(alice, "CI alerts")
	if second.GetWebhook().GetIdentifier() != "ci-alerts-2" {
		t.Fatalf("second identifier = %q", second.GetWebhook().GetIdentifier())
	}
	third := createGeneric(alice, "告警")
	if third.GetWebhook().GetIdentifier() != "webhook" {
		t.Fatalf("cjk identifier = %q", third.GetWebhook().GetIdentifier())
	}
	fourth := createGeneric(alice, "通知")
	if fourth.GetWebhook().GetIdentifier() != "webhook-2" {
		t.Fatalf("cjk duplicate identifier = %q", fourth.GetWebhook().GetIdentifier())
	}
	explicitIdentifier, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Name:    strPtr("ignored"),
		Config: mustStruct(t, map[string]any{
			"autoApprove": false, "identifier": "ci-alerts", "topicMode": "new",
		}),
	}))
	if err != nil || explicitIdentifier.Msg.GetWebhook().GetIdentifier() != "ci-alerts-3" {
		t.Fatalf("explicit collision identifier = %#v, %v", explicitIdentifier, err)
	}

	// Renaming and config replacement keep the fixed identifier.
	renamed, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:   firstWebhook.GetId(),
		Name: &integrationv1.NullableString{Value: strPtr("Renamed Hook")},
	}))
	if err != nil || renamed.Msg.GetWebhook().GetIdentifier() != "ci-alerts" {
		t.Fatalf("rename = %v, %v", renamed, err)
	}
	updated, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: firstWebhook.GetId(),
		Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
			"autoApprove": true, "identifier": "ci-alerts", "topicMode": "reuse", "topicId": "tpc_personal",
		})},
	}))
	if err != nil {
		t.Fatalf("valid config update: %v", err)
	}
	if updated.Msg.GetWebhook().GetIdentifier() != "ci-alerts" ||
		webhookConfigMap(t, updated.Msg.GetWebhook())["autoApprove"] != true ||
		webhookConfigMap(t, updated.Msg.GetWebhook())["topicId"] != "tpc_personal" {
		t.Fatalf("updated generic webhook = %#v", updated.Msg.GetWebhook())
	}

	// Invalid generic configs, verification, name/secret and pinned-topic failures.
	beforeRows := countRows(t, `SELECT count(*) FROM inbound_webhooks`)
	invalidCreates := []struct {
		name string
		req  *integrationv1.CreateInboundWebhookRequest
	}{
		{"generic autoApprove type", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Config: mustStruct(t, map[string]any{"autoApprove": "yes", "topicMode": "new"}),
		}},
		{"generic topicMode", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Config: mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "other"}),
		}},
		{"generic unknown key", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Config: mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "new", "unknown": true}),
		}},
		{"generic bad identifier", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Config: mustStruct(t, map[string]any{"autoApprove": false, "identifier": "Bad ID", "topicMode": "new"}),
		}},
		{"generic wrong verification", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Verification: mustStruct(t, map[string]any{"scheme": "standard_webhooks"}),
		}},
		{"mcp missing eventName", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
			Verification: mustStruct(t, map[string]any{"scheme": "standard_webhooks"}),
			Config:       mustStruct(t, map[string]any{"arguments": map[string]any{}}),
		}},
		{"mcp arguments array", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
			Verification: mustStruct(t, map[string]any{"scheme": "standard_webhooks"}),
			Config:       mustStruct(t, map[string]any{"arguments": []any{}, "eventName": "issue.created"}),
		}},
		{"mcp unknown config", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
			Verification: mustStruct(t, map[string]any{"scheme": "standard_webhooks"}),
			Config:       mustStruct(t, map[string]any{"arguments": map[string]any{}, "eventName": "x", "unknown": 1}),
		}},
		{"mcp wrong verification", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
			Verification: mustStruct(t, map[string]any{"scheme": "bearer_token"}),
			Config:       mustStruct(t, map[string]any{"arguments": map[string]any{}, "eventName": "x"}),
		}},
		{"name too long", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Name: strPtr(strings.Repeat("n", 101)),
		}},
		{"secret too long", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Secret: strPtr(strings.Repeat("s", 513)),
		}},
		{"pinned foreign topic", &integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_personal", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Config: mustStruct(t, map[string]any{
				"autoApprove": false, "topicMode": "reuse", "topicId": "tpc_ws",
			}),
		}},
	}
	for _, tc := range invalidCreates {
		t.Run(tc.name, func(t *testing.T) {
			_, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(tc.req))
			connectErr := requireCode(t, err, connect.CodeInvalidArgument)
			if strings.Contains(connectErr.Message(), "SQL") || strings.Contains(connectErr.Message(), "inbound_webhooks") {
				t.Fatalf("error leaked persistence detail: %q", connectErr.Message())
			}
		})
	}
	if afterRows := countRows(t, `SELECT count(*) FROM inbound_webhooks`); afterRows != beforeRows {
		t.Fatalf("invalid API creates stored rows: before=%d after=%d", beforeRows, afterRows)
	}

	// MCP Events rows: valid config/verification, only name may be changed.
	mcpCreated, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
		Config: mustStruct(t, map[string]any{
			"arguments": map[string]any{"team": "ENG"},
			"eventName": "issue.created",
		}),
	}))
	if err != nil {
		t.Fatalf("mcp create: %v", err)
	}
	mcp := mcpCreated.Msg.GetWebhook()
	if mcp.GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PENDING ||
		mcp.GetIdentifier() != "issue.created" ||
		mcp.GetVerification().AsMap()["scheme"] != "standard_webhooks" ||
		webhookConfigMap(t, mcp)["eventName"] != "issue.created" {
		t.Fatalf("mcp webhook = %#v", mcp)
	}
	mcpRenamed, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:   mcp.GetId(),
		Name: &integrationv1.NullableString{Value: strPtr("Issue subscription")},
	}))
	if err != nil || mcpRenamed.Msg.GetWebhook().GetName() != "Issue subscription" {
		t.Fatalf("mcp rename = %v, %v", mcpRenamed, err)
	}
	mcpCleared, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:   mcp.GetId(),
		Name: &integrationv1.NullableString{},
	}))
	if err != nil || mcpCleared.Msg.GetWebhook().GetName() != "issue.created" {
		t.Fatalf("mcp clear name = %v, %v", mcpCleared, err)
	}
	for label, req := range map[string]*integrationv1.UpdateInboundWebhookRequest{
		"instructions": {Id: mcp.GetId(), Instructions: &integrationv1.NullableString{Value: strPtr("x")}},
		"status": {Id: mcp.GetId(), Status: &integrationv1.NullableInboundWebhookStatus{
			Value: webhookStatusForTest(integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED),
		}},
		"config": {Id: mcp.GetId(), Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
			"arguments": map[string]any{}, "eventName": "changed",
		})}},
		"topic": {Id: mcp.GetId(), TopicId: &integrationv1.NullableString{Value: strPtr("tpc_personal")}},
	} {
		t.Run("mcp update "+label, func(t *testing.T) {
			_, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(req))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
	// Rotating an MCP subscription secret is a generic-only operation.
	if _, err := alice.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(
		&integrationv1.RotateInboundWebhookSecretRequest{Id: mcp.GetId()})); err == nil {
		t.Fatal("mcp secret rotated")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Workspace pinned-topic scope: only the creator's own topic of this agent is valid.
	wsPinned, err := aliceWS.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Config: mustStruct(t, map[string]any{
			"autoApprove": false, "topicMode": "reuse", "topicId": "tpc_ws",
		}),
	}))
	if err != nil || webhookConfigMap(t, wsPinned.Msg.GetWebhook())["topicId"] != "tpc_ws" {
		t.Fatalf("workspace pinned topic = %v, %v", wsPinned, err)
	}
	for _, foreign := range []struct {
		agent  string
		topic  string
		config map[string]any
	}{
		{"agt_ws_pub", "tpc_personal", map[string]any{"autoApprove": false, "topicMode": "reuse", "topicId": "tpc_personal"}},
		{"agt_ws_other", "tpc_ws", map[string]any{"autoApprove": false, "topicMode": "reuse", "topicId": "tpc_ws"}},
	} {
		_, err := aliceWS.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
			AgentId: foreign.agent,
			Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Config:  mustStruct(t, foreign.config),
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := aliceWS.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: wsPinned.Msg.GetWebhook().GetId(),
		Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
			"autoApprove": false, "topicMode": "reuse", "topicId": "tpc_personal",
		})},
	})); err == nil {
		t.Fatal("workspace update accepted foreign pinned topic")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	// topicId is ignored/dropped for non-reuse mode.
	nonReuse, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Config: mustStruct(t, map[string]any{
			"autoApprove": false, "topicMode": "new", "topicId": "tpc_personal",
		}),
	}))
	if err != nil {
		t.Fatalf("non-reuse pinned topic create: %v", err)
	}
	if _, hasTopic := webhookConfigMap(t, nonReuse.Msg.GetWebhook())["topicId"]; hasTopic {
		t.Fatalf("non-reuse config kept topicId: %#v", webhookConfigMap(t, nonReuse.Msg.GetWebhook()))
	}
}

func TestInboundWebhookHandlerChannelDeliveryValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "dave")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_other", "alice", strPtr(wsOne), "public")

	const (
		chnPersonal = "chn_personal"
		chnWS       = "chn_ws"
		chnWSB      = "chn_ws_b"
		chnBob      = "chn_bob"
		chnArchived = "chn_archived"
		chnMuted    = "chn_muted"
		chnWS2      = "chn_ws2"
		m1          = "11111111-1111-1111-1111-111111111111"
		m2          = "22222222-2222-2222-2222-222222222222"
		m3          = "33333333-3333-3333-3333-333333333333"
	)
	apiInsertChannelRow(t, chnPersonal, "alice", nil, "active", false, nil)
	apiInsertChannelUserMember(t, chnPersonal, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnPersonal, "agt_personal", "active", map[string]any{"deviceId": "dev1"})

	apiInsertChannelRow(t, chnWS, "alice", strPtr(wsOne), "active", false, nil)
	apiInsertChannelUserMember(t, chnWS, "alice", "owner", "active")
	apiInsertChannelUserMember(t, chnWS, "bob", "member", "active")
	apiInsertChannelAgentMember(t, chnWS, "agt_ws_pub", "active", map[string]any{"deviceId": "dev1"})
	apiInsertChannelThread(t, "cht_active", chnWS, "alice", m1, 1, "active", false)
	apiInsertChannelThread(t, "cht_archived", chnWS, "alice", m2, 2, "archived", false)

	apiInsertChannelRow(t, chnWSB, "alice", strPtr(wsOne), "active", false, nil)
	apiInsertChannelUserMember(t, chnWSB, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnWSB, "agt_ws_pub", "active", map[string]any{"deviceId": "dev2"})

	apiInsertChannelRow(t, chnBob, "bob", strPtr(wsOne), "active", false, nil)
	apiInsertChannelUserMember(t, chnBob, "bob", "owner", "active")
	apiInsertChannelAgentMember(t, chnBob, "agt_ws_pub", "active", map[string]any{"deviceId": "dev3"})

	apiInsertChannelRow(t, chnArchived, "alice", strPtr(wsOne), "archived", false, nil)
	apiInsertChannelUserMember(t, chnArchived, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnArchived, "agt_ws_pub", "active", map[string]any{"deviceId": "dev4"})

	apiInsertChannelRow(t, chnMuted, "alice", strPtr(wsOne), "active", false, nil)
	apiInsertChannelUserMember(t, chnMuted, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnMuted, "agt_ws_pub", "active", map[string]any{"muted": true})

	apiInsertChannelRow(t, chnWS2, "alice", strPtr(wsTwo), "active", false, nil)
	apiInsertChannelUserMember(t, chnWS2, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnWS2, "agt_ws_pub", "active", map[string]any{"deviceId": "dev5"})
	_ = m3

	ctx := testContext(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithTokenGenerator(deterministicTokens("channel-token")),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)

	// Valid delivery and route targets in personal and workspace scopes.
	personalCreated, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Config: mustStruct(t, map[string]any{
			"autoApprove": false,
			"delivery":    map[string]any{"channelId": chnPersonal},
			"routes": []any{map[string]any{
				"channelId": chnPersonal, "id": "rt_personal", "instructions": "Post alerts",
			}},
			"topicMode": "new",
		}),
	}))
	if err != nil {
		t.Fatalf("personal channel delivery create: %v", err)
	}
	if delivery := webhookConfigMap(t, personalCreated.Msg.GetWebhook())["delivery"].(map[string]any); delivery["channelId"] != chnPersonal {
		t.Fatalf("personal delivery = %#v", delivery)
	}
	wsCreated, err := aliceWS.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Config: mustStruct(t, map[string]any{
			"autoApprove": false,
			"delivery":    map[string]any{"channelId": chnWS, "threadId": "cht_active"},
			"routes": []any{
				map[string]any{"channelId": chnWSB, "id": "rt_b", "instructions": "Post builds"},
			},
			"topicMode": "new",
		}),
	}))
	if err != nil {
		t.Fatalf("workspace channel delivery create: %v", err)
	}
	if delivery := webhookConfigMap(t, wsCreated.Msg.GetWebhook())["delivery"].(map[string]any); delivery["channelId"] != chnWS || delivery["threadId"] != "cht_active" {
		t.Fatalf("workspace delivery = %#v", delivery)
	}

	// Invalid targets and route shapes fail with caller-safe InvalidArgument.
	invalidCases := []struct {
		name   string
		server integrationTestServer
		agent  string
		config map[string]any
	}{
		{"missing channel", alice, "agt_personal", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": "chn_missing"}, "topicMode": "new",
		}},
		{"cross scope channel", alice, "agt_personal", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnWS}, "topicMode": "new",
		}},
		{"cross workspace channel", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnWS2}, "topicMode": "new",
		}},
		{"non-member channel", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnBob}, "topicMode": "new",
		}},
		{"agent not member", aliceWS, "agt_ws_other", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnWS}, "topicMode": "new",
		}},
		{"muted agent", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnMuted}, "topicMode": "new",
		}},
		{"archived channel", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnArchived}, "topicMode": "new",
		}},
		{"archived thread", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnWS, "threadId": "cht_archived"}, "topicMode": "new",
		}},
		{"missing thread", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnWS, "threadId": "cht_missing"}, "topicMode": "new",
		}},
		{"wrong thread channel", aliceWS, "agt_ws_pub", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnWSB, "threadId": "cht_active"}, "topicMode": "new",
		}},
		{"invalid route channel", alice, "agt_personal", map[string]any{
			"autoApprove": false, "routes": []any{map[string]any{
				"channelId": "chn_missing", "id": "rt_1", "instructions": "x",
			}}, "topicMode": "new",
		}},
		{"duplicate route id", alice, "agt_personal", map[string]any{
			"autoApprove": false, "routes": []any{
				map[string]any{"channelId": chnPersonal, "id": "rt_dup", "instructions": "a"},
				map[string]any{"channelId": chnPersonal, "id": "rt_dup", "instructions": "b"},
			}, "topicMode": "new",
		}},
		{"duplicate route target", alice, "agt_personal", map[string]any{
			"autoApprove": false, "routes": []any{
				map[string]any{"channelId": chnPersonal, "id": "rt_1", "instructions": "a"},
				map[string]any{"channelId": chnPersonal, "id": "rt_2", "instructions": "b"},
			}, "topicMode": "new",
		}},
		{"route instructions too long", alice, "agt_personal", map[string]any{
			"autoApprove": false, "routes": []any{map[string]any{
				"channelId": chnPersonal, "id": "rt_1", "instructions": strings.Repeat("x", 4001),
			}}, "topicMode": "new",
		}},
		{"delivery unknown field", alice, "agt_personal", map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": chnPersonal, "extra": true}, "topicMode": "new",
		}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.server.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
				AgentId: tc.agent,
				Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
				Config:  mustStruct(t, tc.config),
			}))
			connectErr := requireCode(t, err, connect.CodeInvalidArgument)
			if strings.Contains(connectErr.Message(), "SQL") || strings.Contains(connectErr.Message(), "inbound_webhooks") {
				t.Fatalf("error leaked persistence detail: %q", connectErr.Message())
			}
			if strings.Contains(tc.name, "channel") || strings.Contains(tc.name, "thread") {
				if connectErr.Message() != "channel delivery target is unavailable" {
					t.Fatalf("channel error message = %q", connectErr.Message())
				}
			}
		})
	}
	// Too many routes (>20).
	manyRoutes := make([]any, 21)
	for i := range manyRoutes {
		manyRoutes[i] = map[string]any{
			"channelId": chnPersonal, "id": "rt_" + string(rune('a'+i)), "instructions": "x",
		}
	}
	_, err = alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Config: mustStruct(t, map[string]any{
			"autoApprove": false, "routes": manyRoutes, "topicMode": "new",
		}),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Updating config re-validates channel targets and keeps the identifier.
	if _, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: personalCreated.Msg.GetWebhook().GetId(),
		Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
			"autoApprove": false, "delivery": map[string]any{"channelId": "chn_missing"}, "topicMode": "new",
		})},
	})); err == nil {
		t.Fatal("update accepted missing channel")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	updated, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: personalCreated.Msg.GetWebhook().GetId(),
		Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
			"autoApprove": true, "delivery": map[string]any{"channelId": chnPersonal}, "topicMode": "new",
		})},
	}))
	if err != nil || updated.Msg.GetWebhook().GetIdentifier() != personalCreated.Msg.GetWebhook().GetIdentifier() {
		t.Fatalf("valid update after channel validation = %v, %v", updated, err)
	}
}

func TestInboundWebhookHandlerCreateLimits(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "bulkuser")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertTopic(t, "tpc_bob", "bob", "agt_bob", nil)

	ctx := testContext(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithTokenGenerator(deterministicTokens("limit-token")),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)

	// Per-creator user limit: 49 existing + 1 create = 50, next is rejected.
	bulkInsertWebhookRows(t, 49, "alice", "agt_personal", nil, nil)
	if _, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Name:    strPtr("fiftieth"),
	})); err != nil {
		t.Fatalf("create 50th webhook: %v", err)
	}
	_, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Name:    strPtr("fifty-first"),
	}))
	connectErr := requireCode(t, err, connect.CodeResourceExhausted)
	if connectErr.Message() != "inbound webhook user subscription limit reached" {
		t.Fatalf("user limit message = %q", connectErr.Message())
	}

	// Per-topic limit: 9 existing + 1 = 10, next on same topic rejected; no-topic allowed.
	bulkInsertWebhookRows(t, 9, "bob", "agt_bob", nil, strPtr("tpc_bob"))
	if _, err := bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_bob",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		TopicId: strPtr("tpc_bob"),
	})); err != nil {
		t.Fatalf("create 10th topic webhook: %v", err)
	}
	_, err = bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_bob",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		TopicId: strPtr("tpc_bob"),
	}))
	connectErr = requireCode(t, err, connect.CodeResourceExhausted)
	if connectErr.Message() != "inbound webhook topic subscription limit reached" {
		t.Fatalf("topic limit message = %q", connectErr.Message())
	}
	if _, err := bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_bob",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	})); err != nil {
		t.Fatalf("create without topic under topic limit: %v", err)
	}

	// Workspace limit: perMember(50) * active members(2) = 100.
	bulkInsertWebhookRows(t, 33, "alice", "agt_ws_pub", strPtr(wsOne), nil)
	bulkInsertWebhookRows(t, 33, "bob", "agt_ws_pub", strPtr(wsOne), nil)
	bulkInsertWebhookRows(t, 33, "bulkuser", "agt_ws_pub", strPtr(wsOne), nil)
	if _, err := aliceWS.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	})); err != nil {
		t.Fatalf("create 100th workspace webhook: %v", err)
	}
	_, err = aliceWS.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	}))
	connectErr = requireCode(t, err, connect.CodeResourceExhausted)
	if connectErr.Message() != "inbound webhook workspace subscription limit reached" {
		t.Fatalf("workspace limit message = %q", connectErr.Message())
	}
}

func TestInboundWebhookHandlerStateMergeAndWakeQuota(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws2", "alice", strPtr(wsTwo), "public")

	ctx := testContext(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithTokenGenerator(deterministicTokens("runtime-token")),
		api.WithClock(clock),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	outsiderWS := startIntegrationServer(t, pgtest.DB, testActor(t, "outsider", wsOne), opts...)
	aliceWS2 := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	createMCP := func(server integrationTestServer, agentID string) *integrationv1.InboundWebhook {
		t.Helper()
		resp, err := server.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
			AgentId: agentID,
			Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
			Config: mustStruct(t, map[string]any{
				"arguments": map[string]any{"team": "ENG"},
				"eventName": "issue.created",
			}),
		}))
		if err != nil {
			t.Fatalf("create mcp webhook: %v", err)
		}
		return resp.Msg.GetWebhook()
	}
	createGeneric := func(server integrationTestServer, agentID string) *integrationv1.InboundWebhook {
		t.Helper()
		resp, err := server.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
			AgentId: agentID,
			Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Name:    strPtr("Wake hook"),
		}))
		if err != nil {
			t.Fatalf("create generic webhook: %v", err)
		}
		return resp.Msg.GetWebhook()
	}

	mcp := createMCP(alice, "agt_personal")
	merged, err := alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id: mcp.GetId(),
		Patch: mustStruct(t, map[string]any{
			"cursor":        "cursor-1",
			"truncated":     true,
			"refreshBefore": "2027-01-01T00:00:00Z",
			"deliveryStatus": map[string]any{
				"active": true, "serverHint": "future",
			},
		}),
	}))
	if err != nil || !merged.Msg.GetUpdated() {
		t.Fatalf("merge state = %v, %v", merged, err)
	}
	state := merged.Msg.GetWebhook().GetState().AsMap()
	if state["cursor"] != "cursor-1" || state["truncated"] != true ||
		state["refreshBefore"] != "2027-01-01T00:00:00Z" {
		t.Fatalf("merged state = %#v", state)
	}
	deliveryStatus, ok := state["deliveryStatus"].(map[string]any)
	if !ok || deliveryStatus["active"] != true {
		t.Fatalf("merged deliveryStatus = %#v", state["deliveryStatus"])
	}
	if _, hasHint := deliveryStatus["serverHint"]; hasHint {
		t.Fatalf("nested unknown state field persisted: %#v", deliveryStatus)
	}
	if strings.Contains(marshalProtoString(t, merged.Msg), "runtime-token") {
		t.Fatal("merge state response leaked a secret")
	}

	// Invalid state payloads / expectations and scope isolation.
	invalidMerge := []*integrationv1.MergeInboundWebhookStateRequest{
		{Id: mcp.GetId(), Patch: nil},
		{Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"cursor": 42})},
		{Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"unknown": true})},
		{Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}), Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "cursor", ExpectAbsent: true, Expected: mustValue(t, "x")},
		}},
		{Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}), Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "unknown", ExpectAbsent: true},
		}},
		{Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}), Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "cursor", Expected: mustValue(t, 42)},
		}},
		{Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}), Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "cursor", ExpectAbsent: true},
			{Key: "cursor", ExpectAbsent: true},
		}},
	}
	for index, req := range invalidMerge {
		_, err := alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(req))
		if index == 0 || index == 3 || index == 4 || index == 5 || index == 6 {
			requireCode(t, err, connect.CodeInvalidArgument)
		} else {
			requireCode(t, err, connect.CodeInvalidArgument)
		}
	}
	if _, err := bob.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id: mcp.GetId(), Patch: mustStruct(t, map[string]any{"truncated": false}),
	})); err == nil {
		t.Fatal("other user merged state")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// CAS: absent vs explicit JSON null.
	casRow := createMCP(alice, "agt_personal")
	casResp, err := alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id:    casRow.GetId(),
		Patch: mustStruct(t, map[string]any{"cursor": nil}),
		Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "cursor", ExpectAbsent: true},
		},
	}))
	if err != nil || !casResp.Msg.GetUpdated() {
		t.Fatalf("absent -> null CAS = %v, %v", casResp, err)
	}
	staleResp, err := alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id:    casRow.GetId(),
		Patch: mustStruct(t, map[string]any{"cursor": "stale"}),
		Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "cursor", ExpectAbsent: true},
		},
	}))
	if err != nil || staleResp.Msg.GetUpdated() {
		t.Fatalf("stale CAS = %v, %v", staleResp, err)
	}
	nullMatch, err := alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id:    casRow.GetId(),
		Patch: mustStruct(t, map[string]any{"cursor": "accepted"}),
		Expect: []*integrationv1.InboundWebhookStateExpectation{
			{Key: "cursor", Expected: mustValue(t, nil)},
		},
	}))
	if err != nil || !nullMatch.Msg.GetUpdated() || nullMatch.Msg.GetWebhook().GetState().AsMap()["cursor"] != "accepted" {
		t.Fatalf("null CAS = %v, %v", nullMatch, err)
	}

	// Generic rows only accept the strict empty state.
	generic := createGeneric(alice, "agt_personal")
	_, err = alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id: generic.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	genericEmpty, err := alice.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id: generic.GetId(), Patch: mustStruct(t, map[string]any{}),
	}))
	if err != nil || !genericEmpty.Msg.GetUpdated() {
		t.Fatalf("generic empty merge = %v, %v", genericEmpty, err)
	}

	// Wake quota: reserve 2, third exhausted, release fenced by exact window.
	reserve1, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: generic.GetId(), Limit: int32Ptr(2), WindowMs: int64Ptr(60000),
	}))
	if err != nil || !reserve1.Msg.GetReserved() || reserve1.Msg.GetWakeWindow() == "" ||
		reserve1.Msg.GetWebhook().GetWakeCount() != 1 {
		t.Fatalf("reserve 1 = %v, %v", reserve1, err)
	}
	reserve2, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: generic.GetId(), Limit: int32Ptr(2), WindowMs: int64Ptr(60000),
	}))
	if err != nil || !reserve2.Msg.GetReserved() || reserve2.Msg.GetWebhook().GetWakeCount() != 2 {
		t.Fatalf("reserve 2 = %v, %v", reserve2, err)
	}
	reserve3, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: generic.GetId(), Limit: int32Ptr(2), WindowMs: int64Ptr(60000),
	}))
	if err != nil || reserve3.Msg.GetReserved() || reserve3.Msg.GetWakeWindow() != "" ||
		reserve3.Msg.GetWebhook().GetWakeCount() != 2 {
		t.Fatalf("reserve 3 = %v, %v", reserve3, err)
	}
	wrongRelease, err := alice.webhook.ReleaseInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReleaseInboundWebhookWakeRequest{
		Id: generic.GetId(), WakeWindow: "2026-01-01T00:00:00Z",
	}))
	if err != nil || wrongRelease.Msg.GetReleased() {
		t.Fatalf("wrong window release = %v, %v", wrongRelease, err)
	}
	released, err := alice.webhook.ReleaseInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReleaseInboundWebhookWakeRequest{
		Id: generic.GetId(), WakeWindow: reserve1.Msg.GetWakeWindow(),
	}))
	if err != nil || !released.Msg.GetReleased() || released.Msg.GetWebhook().GetWakeCount() != 1 {
		t.Fatalf("release = %v, %v", released, err)
	}
	// Invalid parameters.
	for label, req := range map[string]*integrationv1.ReserveInboundWebhookWakeRequest{
		"limit zero":     {Id: generic.GetId(), Limit: int32Ptr(0)},
		"window zero":    {Id: generic.GetId(), WindowMs: int64Ptr(0)},
		"limit negative": {Id: generic.GetId(), Limit: int32Ptr(-1)},
		"bad id":         {Id: "bad-uuid"},
	} {
		t.Run("reserve "+label, func(t *testing.T) {
			_, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(req))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
	if _, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: missingUUID,
	})); err == nil {
		t.Fatal("reserve missing webhook succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.webhook.ReleaseInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReleaseInboundWebhookWakeRequest{
		Id: generic.GetId(), WakeWindow: reserve1.Msg.GetWakeWindow(),
	})); err == nil {
		t.Fatal("other user released wake")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.webhook.ReleaseInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReleaseInboundWebhookWakeRequest{
		Id: generic.GetId(), WakeWindow: "not-a-timestamp",
	})); err == nil {
		t.Fatal("invalid wake window accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Window expiry resets count and advances the fence.
	windowRow := createGeneric(alice, "agt_personal")
	firstWindow, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: windowRow.GetId(), Limit: int32Ptr(1), WindowMs: int64Ptr(600000),
	}))
	if err != nil || !firstWindow.Msg.GetReserved() {
		t.Fatalf("window first reserve = %v, %v", firstWindow, err)
	}
	exhausted, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: windowRow.GetId(), Limit: int32Ptr(1), WindowMs: int64Ptr(600000),
	}))
	if err != nil || exhausted.Msg.GetReserved() {
		t.Fatalf("window second reserve = %v, %v", exhausted, err)
	}
	now = now.Add(11 * time.Minute)
	nextWindow, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: windowRow.GetId(), Limit: int32Ptr(1), WindowMs: int64Ptr(600000),
	}))
	if err != nil || !nextWindow.Msg.GetReserved() || nextWindow.Msg.GetWebhook().GetWakeCount() != 1 ||
		nextWindow.Msg.GetWakeWindow() == firstWindow.Msg.GetWakeWindow() {
		t.Fatalf("expired window reserve = %v, %v", nextWindow, err)
	}

	// Concurrent reserves are atomic across API calls.
	concurrent := createGeneric(alice, "agt_personal")
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		reserved int
		apiErrs  []error
	)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := alice.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
				Id: concurrent.GetId(), Limit: int32Ptr(2), WindowMs: int64Ptr(600000),
			}))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				apiErrs = append(apiErrs, err)
				return
			}
			if resp.Msg.GetReserved() {
				reserved++
			}
		}()
	}
	wg.Wait()
	if len(apiErrs) != 0 {
		t.Fatalf("concurrent reserve errors = %v", apiErrs)
	}
	if reserved != 2 {
		t.Fatalf("concurrent reserved = %d, want 2", reserved)
	}
	afterConcurrent, err := alice.webhook.GetInboundWebhook(ctx, connect.NewRequest(&integrationv1.GetInboundWebhookRequest{Id: concurrent.GetId()}))
	if err != nil || afterConcurrent.Msg.GetWebhook().GetWakeCount() != 2 {
		t.Fatalf("concurrent wake count = %v, %v", afterConcurrent, err)
	}

	// Workspace role/scope rules for runtime rules.
	wsMCP := createMCP(aliceWS, "agt_ws_pub")
	wsGeneric := createGeneric(aliceWS, "agt_ws_pub")
	for _, server := range []struct {
		name string
		srv  integrationTestServer
	}{{"viewer", daveWS}, {"non-member", outsiderWS}} {
		if _, err := server.srv.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
			Id: wsMCP.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}),
		})); err == nil {
			t.Fatalf("%s merged state", server.name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
		if _, err := server.srv.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
			Id: wsGeneric.GetId(),
		})); err == nil {
			t.Fatalf("%s reserved wake", server.name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
		if _, err := server.srv.webhook.ReleaseInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReleaseInboundWebhookWakeRequest{
			Id: wsGeneric.GetId(), WakeWindow: "2026-12-21T12:00:00Z",
		})); err == nil {
			t.Fatalf("%s released wake", server.name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
	}
	if _, err := aliceWS2.webhook.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
		Id: wsMCP.GetId(), Patch: mustStruct(t, map[string]any{"truncated": true}),
	})); err == nil {
		t.Fatal("other workspace merged state")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := aliceWS2.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: wsGeneric.GetId(),
	})); err == nil {
		t.Fatal("other workspace reserved wake")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	// Member (non-viewer) may run runtime rules on workspace rows.
	wsReserved, err := aliceWS.webhook.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{
		Id: wsGeneric.GetId(), Limit: int32Ptr(5), WindowMs: int64Ptr(600000),
	}))
	if err != nil || !wsReserved.Msg.GetReserved() {
		t.Fatalf("workspace owner reserve = %v, %v", wsReserved, err)
	}
}

func int64Ptr(value int64) *int64 { return &value }
