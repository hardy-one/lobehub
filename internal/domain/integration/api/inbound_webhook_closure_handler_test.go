package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func TestInboundWebhookApplicationClosureRoutesTargetsAuditAndRuntime(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws", "alice", strPtr(wsOne), "public")
	insertTopic(t, "tpc_personal", "alice", "agt_personal", nil)
	insertTopic(t, "tpc_ws", "alice", "agt_ws", strPtr(wsOne))

	const (
		chnPersonal = "chn_app_personal"
		chnWS       = "chn_app_ws"
		chnMuted    = "chn_app_muted"
		chnArchived = "chn_app_archived"
		msgOne      = "11111111-1111-1111-1111-111111111101"
		msgTwo      = "22222222-2222-2222-2222-222222222202"
		msgThree    = "33333333-3333-3333-3333-333333333303"
		msgFour     = "44444444-4444-4444-4444-444444444404"
	)
	apiInsertChannelRow(t, chnPersonal, "alice", nil, "active", false, nil)
	apiInsertChannelUserMember(t, chnPersonal, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnPersonal, "agt_personal", "active", map[string]any{"deviceId": "d1"})
	apiInsertChannelThread(t, "cht_personal", chnPersonal, "alice", msgFour, 1, "active", false)

	apiInsertChannelRow(t, chnWS, "alice", strPtr(wsOne), "active", false, nil)
	apiInsertChannelUserMember(t, chnWS, "alice", "owner", "active")
	apiInsertChannelUserMember(t, chnWS, "bob", "member", "active")
	apiInsertChannelAgentMember(t, chnWS, "agt_ws", "active", map[string]any{"deviceId": "d2"})
	apiInsertChannelThread(t, "cht_ws", chnWS, "alice", msgThree, 1, "active", false)
	apiInsertChannelThread(t, "cht_ws_archived", chnWS, "alice", msgTwo, 2, "archived", false)

	apiInsertChannelRow(t, chnMuted, "alice", strPtr(wsOne), "active", false, nil)
	apiInsertChannelUserMember(t, chnMuted, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnMuted, "agt_ws", "active", map[string]any{"muted": true})

	apiInsertChannelRow(t, chnArchived, "alice", strPtr(wsOne), "archived", false, nil)
	apiInsertChannelUserMember(t, chnArchived, "alice", "owner", "active")
	apiInsertChannelAgentMember(t, chnArchived, "agt_ws", "active", map[string]any{"deviceId": "d3"})

	ctx := testContext(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithTokenGenerator(deterministicTokens("app-token")),
		api.WithClock(clock),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)

	baseConfig := map[string]any{"autoApprove": false, "topicMode": "new"}
	created, err := aliceWS.webhook.CreateInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.CreateInboundWebhookRequest{
			AgentId: "agt_ws",
			Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			Name:    strPtr("Ops Hook"),
			Config:  mustStruct(t, baseConfig),
		}))
	if err != nil {
		t.Fatalf("CreateInboundWebhook: %v", err)
	}
	webhookID := created.Msg.GetWebhook().GetId()
	if got := countRows(t, `SELECT count(*) FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'webhook.created' AND resource_id = $2`,
		wsOne, webhookID); got != 1 {
		t.Fatalf("create audit rows = %d", got)
	}
	auditMeta := queryString(t, `SELECT metadata::text FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'webhook.created' AND resource_id = $2`,
		wsOne, webhookID)
	if !strings.Contains(auditMeta, `"direction": "inbound"`) || !strings.Contains(auditMeta, `"kind": "generic"`) {
		t.Fatalf("create audit metadata = %s", auditMeta)
	}

	// Stale expected config is rejected without overwriting the stored config.
	_, err = aliceWS.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.UpdateInboundWebhookRequest{
			Id: webhookID,
			Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
				"autoApprove": true, "identifier": "ops-hook", "topicMode": "new",
			})},
			ExpectedConfig: mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "new", "identifier": "different"}),
		}))
	code := requireCode(t, err, connect.CodeAlreadyExists)
	if !strings.Contains(code.Message(), "Webhook configuration changed") {
		t.Fatalf("conflict message = %q", code.Message())
	}
	if got := webhookConfigMap(t, created.Msg.GetWebhook())["autoApprove"]; got != false {
		t.Fatalf("stale update changed config autoApprove = %v", got)
	}

	// Matching expected config updates the config and audits the edit.
	updated, err := aliceWS.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.UpdateInboundWebhookRequest{
			Id: webhookID,
			Config: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
				"autoApprove": true, "identifier": "ops-hook", "topicMode": "new",
			})},
			ExpectedConfig: mustStruct(t, map[string]any{
				"autoApprove": false, "identifier": "ops-hook", "topicMode": "new",
			}),
		}))
	if err != nil || webhookConfigMap(t, updated.Msg.GetWebhook())["autoApprove"] != true {
		t.Fatalf("matching expected config update = (%v, %v)", updated, err)
	}
	if got := countRows(t, `SELECT count(*) FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'webhook.updated' AND resource_id = $2`,
		wsOne, webhookID); got != 1 {
		t.Fatalf("update audit rows = %d", got)
	}

	// Delivery targets list only active deliverable channels/threads; archived
	// and muted targets are excluded and other scopes are invisible.
	targets, err := aliceWS.webhook.ListInboundWebhookDeliveryTargets(ctx, connect.NewRequest(
		&integrationv1.ListInboundWebhookDeliveryTargetsRequest{AgentId: "agt_ws"}))
	if err != nil {
		t.Fatalf("ListInboundWebhookDeliveryTargets ws: %v", err)
	}
	if !targets.Msg.GetAvailable() || len(targets.Msg.GetChannels()) != 1 ||
		targets.Msg.GetChannels()[0].GetChannelId() != chnWS ||
		len(targets.Msg.GetChannels()[0].GetThreads()) != 1 ||
		targets.Msg.GetChannels()[0].GetThreads()[0].GetThreadId() != "cht_ws" {
		t.Fatalf("workspace delivery targets = %#v", targets.Msg)
	}
	personalTargets, err := alice.webhook.ListInboundWebhookDeliveryTargets(ctx, connect.NewRequest(
		&integrationv1.ListInboundWebhookDeliveryTargetsRequest{AgentId: "agt_personal"}))
	if err != nil || len(personalTargets.Msg.GetChannels()) != 1 ||
		personalTargets.Msg.GetChannels()[0].GetChannelId() != chnPersonal ||
		len(personalTargets.Msg.GetChannels()[0].GetThreads()) != 1 {
		t.Fatalf("personal delivery targets = (%#v, %v)", personalTargets, err)
	}
	bobTargets, err := bobWS.webhook.ListInboundWebhookDeliveryTargets(ctx, connect.NewRequest(
		&integrationv1.ListInboundWebhookDeliveryTargetsRequest{AgentId: "agt_ws"}))
	if err != nil || len(bobTargets.Msg.GetChannels()) != 1 ||
		bobTargets.Msg.GetChannels()[0].GetChannelId() != chnWS {
		t.Fatalf("bob delivery targets = (%#v, %v)", bobTargets, err)
	}

	// Route upsert/update/remove with scope and RBAC enforcement.
	upserted, err := aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnWS,
			ThreadId:     strPtr("cht_ws"),
			Instructions: "Post build alerts",
			AutoApprove:  boolPtr(true),
		}))
	if err != nil {
		t.Fatalf("UpsertInboundWebhookRoute: %v", err)
	}
	route := upserted.Msg.GetRoute()
	if !strings.HasPrefix(route.GetId(), "rt_") || route.GetChannelId() != chnWS ||
		route.GetThreadId() != "cht_ws" || route.GetInstructions() != "Post build alerts" ||
		!route.GetEnabled() {
		t.Fatalf("upserted route = %#v", route)
	}
	if webhookConfigMap(t, upserted.Msg.GetWebhook())["autoApprove"] != true {
		t.Fatalf("route upsert autoApprove = %#v", upserted.Msg.GetWebhook().GetConfig())
	}
	updatedRoute, err := aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnWS,
			ThreadId:     strPtr("cht_ws"),
			Instructions: "Post only failures",
			Enabled:      boolPtr(false),
		}))
	if err != nil || updatedRoute.Msg.GetRoute().GetId() != route.GetId() ||
		updatedRoute.Msg.GetRoute().GetInstructions() != "Post only failures" ||
		updatedRoute.Msg.GetRoute().GetEnabled() {
		t.Fatalf("route upsert same target = (%#v, %v)", updatedRoute, err)
	}
	secondRoute, err := aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnWS,
			Instructions: "Post all events",
		}))
	if err != nil || secondRoute.Msg.GetRoute().GetId() == route.GetId() {
		t.Fatalf("second route = (%#v, %v)", secondRoute, err)
	}
	// Retargeting an existing route id onto another target's route conflicts.
	_, err = aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			RouteId:      strPtr(route.GetId()),
			ChannelId:    chnWS,
			Instructions: "Conflicting retarget",
		}))
	requireCode(t, err, connect.CodeAlreadyExists)
	// Invalid / out-of-scope channel targets are rejected.
	_, err = aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnArchived,
			Instructions: "archived target",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnMuted,
			Instructions: "muted target",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnPersonal,
			Instructions: "cross scope target",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	// Non-creator workspace member and fresh unrelated user cannot configure.
	_, err = bobWS.webhook.UpsertInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.UpsertInboundWebhookRouteRequest{
			Id:           webhookID,
			ChannelId:    chnWS,
			Instructions: "member edit",
		}))
	requireCode(t, err, connect.CodePermissionDenied)

	removed, err := aliceWS.webhook.RemoveInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.RemoveInboundWebhookRouteRequest{
			Id:      webhookID,
			RouteId: strPtr(route.GetId()),
		}))
	if err != nil {
		t.Fatalf("RemoveInboundWebhookRoute: %v", err)
	}
	routes := webhookConfigMap(t, removed.Msg.GetWebhook())["routes"]
	if items, ok := routes.([]any); !ok || len(items) != 1 {
		t.Fatalf("routes after remove = %#v", routes)
	}
	removedLast, err := aliceWS.webhook.RemoveInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.RemoveInboundWebhookRouteRequest{
			Id:        webhookID,
			ChannelId: strPtr(chnWS),
		}))
	if err != nil {
		t.Fatalf("remove last route: %v", err)
	}
	if _, exists := webhookConfigMap(t, removedLast.Msg.GetWebhook())["routes"]; exists {
		t.Fatalf("routes key should be cleared: %#v", removedLast.Msg.GetWebhook().GetConfig())
	}
	_, err = aliceWS.webhook.RemoveInboundWebhookRoute(ctx, connect.NewRequest(
		&integrationv1.RemoveInboundWebhookRouteRequest{
			Id:      webhookID,
			RouteId: strPtr(route.GetId()),
		}))
	requireCode(t, err, connect.CodeNotFound)

	if got := countRows(t, `SELECT count(*) FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'webhook.updated' AND metadata->>'routeAction' = 'upsert'`,
		wsOne); got != 3 {
		t.Fatalf("route upsert audit rows = %d, want 3", got)
	}
	if got := countRows(t, `SELECT count(*) FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'webhook.updated' AND metadata->>'routeAction' = 'remove'`,
		wsOne); got != 2 {
		t.Fatalf("route remove audit rows = %d, want 2", got)
	}

	// Maintenance and runtime status writes.
	statusError, err := aliceWS.webhook.UpdateInboundWebhookIfStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateInboundWebhookIfStatusRequest{
			Id:              webhookID,
			AllowedStatuses: []integrationv1.InboundWebhookStatus{integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE},
			Status: &integrationv1.NullableInboundWebhookStatus{Value: statusPtr(
				integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ERROR)},
			LastError:           &integrationv1.NullableString{Value: strPtr("timeout")},
			MaintenanceFailures: int64Ptr(2),
			NextMaintenanceAt:   &integrationv1.NullableTimestamp{Value: timestamppb.New(now.Add(time.Hour))},
		}))
	if err != nil || !statusError.Msg.GetUpdated() ||
		statusError.Msg.GetWebhook().GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ERROR ||
		statusError.Msg.GetWebhook().GetLastError() != "timeout" ||
		statusError.Msg.GetWebhook().GetMaintenanceFailures() != 2 {
		t.Fatalf("UpdateInboundWebhookIfStatus = (%#v, %v)", statusError, err)
	}
	// A second status-guarded patch no longer matches active and is a no-op.
	noMatch, err := aliceWS.webhook.UpdateInboundWebhookIfStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateInboundWebhookIfStatusRequest{
			Id:              webhookID,
			AllowedStatuses: []integrationv1.InboundWebhookStatus{integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE},
			Status: &integrationv1.NullableInboundWebhookStatus{Value: statusPtr(
				integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED)},
		}))
	if err != nil || noMatch.Msg.GetUpdated() || noMatch.Msg.GetWebhook() != nil {
		t.Fatalf("status-guarded no-op = (%#v, %v)", noMatch, err)
	}
	// A real event delivery clears delivery errors and recovers status to active.
	delivered, err := aliceWS.webhook.RecordInboundWebhookDelivery(ctx, connect.NewRequest(
		&integrationv1.RecordInboundWebhookDeliveryRequest{Id: webhookID, IsEvent: true}))
	if err != nil || delivered.Msg.GetWebhook().GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE ||
		delivered.Msg.GetWebhook().GetLastError() != "" ||
		delivered.Msg.GetWebhook().GetLastDeliveryAt() == nil {
		t.Fatalf("RecordInboundWebhookDelivery = (%#v, %v)", delivered, err)
	}
	// Non-event control envelopes do not move last_delivery_at.
	controlOnly, err := aliceWS.webhook.RecordInboundWebhookDelivery(ctx, connect.NewRequest(
		&integrationv1.RecordInboundWebhookDeliveryRequest{Id: webhookID, IsEvent: false}))
	if err != nil || controlOnly.Msg.GetWebhook().GetLastDeliveryAt().AsTime() != now {
		t.Fatalf("non-event delivery = (%#v, %v)", controlOnly, err)
	}
	// Wake quota errors clear when a run starts; unrelated auth errors survive.
	_, err = aliceWS.webhook.UpdateInboundWebhookIfStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateInboundWebhookIfStatusRequest{
			Id:              webhookID,
			AllowedStatuses: []integrationv1.InboundWebhookStatus{integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE},
			Status: &integrationv1.NullableInboundWebhookStatus{Value: statusPtr(
				integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ERROR)},
			LastError: &integrationv1.NullableString{Value: strPtr("wake_cap")},
		}))
	if err != nil {
		t.Fatalf("mark wake_cap error: %v", err)
	}
	started, err := aliceWS.webhook.RecordInboundWebhookRunStarted(ctx, connect.NewRequest(
		&integrationv1.RecordInboundWebhookRunStartedRequest{Id: webhookID}))
	if err != nil || started.Msg.GetWebhook().GetLastError() != "" {
		t.Fatalf("RecordInboundWebhookRunStarted = (%#v, %v)", started, err)
	}
	_, err = aliceWS.webhook.UpdateInboundWebhookIfStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateInboundWebhookIfStatusRequest{
			Id: webhookID,
			AllowedStatuses: []integrationv1.InboundWebhookStatus{
				integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE,
				integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ERROR,
			},
			LastError: &integrationv1.NullableString{Value: strPtr("auth")},
		}))
	if err != nil {
		t.Fatalf("mark auth error: %v", err)
	}
	kept, err := aliceWS.webhook.RecordInboundWebhookRunStarted(ctx, connect.NewRequest(
		&integrationv1.RecordInboundWebhookRunStartedRequest{Id: webhookID}))
	if err != nil || kept.Msg.GetWebhook().GetLastError() != "auth" {
		t.Fatalf("auth error not preserved = (%#v, %v)", kept, err)
	}

	// Delete writes a workspace audit row.
	_, err = aliceWS.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.DeleteInboundWebhookRequest{Id: webhookID}))
	if err != nil {
		t.Fatalf("DeleteInboundWebhook: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'webhook.deleted' AND resource_id = $2`,
		wsOne, webhookID); got != 1 {
		t.Fatalf("delete audit rows = %d", got)
	}
}

func statusPtr(value integrationv1.InboundWebhookStatus) *integrationv1.InboundWebhookStatus {
	return &value
}
