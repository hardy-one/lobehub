package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

const personalConnectorID = "22222222-2222-2222-2222-222222222222"

func validWebhookRPCCalls(
	t *testing.T,
	ctx context.Context,
	client integrationv1connect.InboundWebhookServiceClient,
) map[string]func() error {
	return map[string]func() error{
		"CreateInboundWebhook": func() error {
			_, err := client.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
				AgentId: "agt_1",
				Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
			}))
			return err
		},
		"GetInboundWebhook": func() error {
			_, err := client.GetInboundWebhook(ctx, connect.NewRequest(&integrationv1.GetInboundWebhookRequest{Id: missingUUID}))
			return err
		},
		"ListInboundWebhooks": func() error {
			_, err := client.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{}))
			return err
		},
		"UpdateInboundWebhook": func() error {
			_, err := client.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
				Id:   missingUUID,
				Name: &integrationv1.NullableString{Value: strPtr("Renamed")},
			}))
			return err
		},
		"DeleteInboundWebhook": func() error {
			_, err := client.DeleteInboundWebhook(ctx, connect.NewRequest(&integrationv1.DeleteInboundWebhookRequest{Id: missingUUID}))
			return err
		},
		"RotateInboundWebhookSecret": func() error {
			_, err := client.RotateInboundWebhookSecret(ctx, connect.NewRequest(&integrationv1.RotateInboundWebhookSecretRequest{Id: missingUUID}))
			return err
		},
		"MergeInboundWebhookState": func() error {
			_, err := client.MergeInboundWebhookState(ctx, connect.NewRequest(&integrationv1.MergeInboundWebhookStateRequest{
				Id:    missingUUID,
				Patch: mustStruct(t, map[string]any{}),
			}))
			return err
		},
		"ReserveInboundWebhookWake": func() error {
			_, err := client.ReserveInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReserveInboundWebhookWakeRequest{Id: missingUUID}))
			return err
		},
		"ReleaseInboundWebhookWake": func() error {
			_, err := client.ReleaseInboundWebhookWake(ctx, connect.NewRequest(&integrationv1.ReleaseInboundWebhookWakeRequest{
				Id:         missingUUID,
				WakeWindow: "2026-12-21T12:00:00Z",
			}))
			return err
		},
	}
}

func TestInboundWebhookHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)

	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil, api.WithSecretCipher(testCipher(t)))
		for name, call := range validWebhookRPCCalls(t, ctx, server.webhook) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t), api.WithSecretCipher(testCipher(t)))
		for name, call := range validWebhookRPCCalls(t, ctx, server.webhook) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", wsOne), api.WithSecretCipher(testCipher(t)))
		for name, call := range validWebhookRPCCalls(t, ctx, server.webhook) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestInboundWebhookHandlerPersonalLifecycleAndSecrets(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertTopic(t, "tpc_personal", "alice", "agt_personal", nil)
	insertTopic(t, "tpc_ws", "alice", "agt_ws_pub", strPtr(wsOne))
	insertConnectorRow(t, personalConnectorID, "alice", nil, "private")

	ctx := testContext(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cipher := testCipher(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(cipher),
		api.WithTokenGenerator(deterministicTokens("token")),
		api.WithClock(fixedClock(now)),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:      "agt_personal",
		Kind:         integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Name:         strPtr("My Hook"),
		Instructions: strPtr("Summarize"),
		Verification: mustStruct(t, map[string]any{"scheme": "bearer_token"}),
		Config:       mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "new"}),
		DedupeKey:    strPtr("dk-1"),
	}))
	if err != nil {
		t.Fatalf("CreateInboundWebhook: %v", err)
	}
	if created.Msg.GetSecret() != "token-1" {
		t.Fatalf("create secret = %q", created.Msg.GetSecret())
	}
	webhook := created.Msg.GetWebhook()
	if webhook.GetUserId() != "alice" || webhook.WorkspaceId != nil ||
		webhook.GetKind() != integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC ||
		webhook.GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE ||
		webhook.GetAgentId() != "agt_personal" || !webhook.GetHasSecret() ||
		webhook.GetName() != "My Hook" || webhook.GetInstructions() != "Summarize" ||
		webhook.GetDedupeKey() != "dk-1" ||
		webhook.GetVerification().AsMap()["scheme"] != "bearer_token" ||
		webhook.GetConfig().AsMap()["topicMode"] != "new" {
		t.Fatalf("created webhook = %#v", webhook)
	}
	if strings.Contains(marshalProtoString(t, webhook), "token-1") {
		t.Fatal("webhook message leaked the plaintext secret")
	}
	rawSecret := queryString(t, `SELECT secret FROM inbound_webhooks WHERE id = $1::uuid`, webhook.GetId())
	if rawSecret == "token-1" || strings.Contains(rawSecret, "token-1") {
		t.Fatalf("secret stored in plaintext: %q", rawSecret)
	}
	if decrypted, err := cipher.Decrypt(rawSecret); err != nil || decrypted != "token-1" {
		t.Fatalf("decrypt stored secret = %q, %v", decrypted, err)
	}

	got, err := alice.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: webhook.GetId()}))
	if err != nil {
		t.Fatalf("GetInboundWebhook: %v", err)
	}
	if got.Msg.GetWebhook().GetId() != webhook.GetId() || !got.Msg.GetWebhook().GetHasSecret() {
		t.Fatalf("GetInboundWebhook = %#v", got.Msg)
	}
	if strings.Contains(marshalProtoString(t, got.Msg), "token-1") {
		t.Fatal("GetInboundWebhook leaked the secret")
	}

	listed, err := alice.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{}))
	if err != nil || len(listed.Msg.GetItems()) != 1 {
		t.Fatalf("ListInboundWebhooks = %v, %v", listed, err)
	}
	if strings.Contains(marshalProtoString(t, listed.Msg), "token-1") {
		t.Fatal("ListInboundWebhooks leaked the secret")
	}
	if items, err := alice.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{
		Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
	})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("kind filter = %v, %v", items, err)
	}
	if items, err := alice.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{
		AgentId: strPtr("agt_personal"),
	})); err != nil || len(items.Msg.GetItems()) != 1 {
		t.Fatalf("agent filter = %v, %v", items, err)
	}

	pending, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:      "agt_personal",
		Kind:         integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS,
		Verification: mustStruct(t, map[string]any{"scheme": "standard_webhooks"}),
		Config:       mustStruct(t, map[string]any{"arguments": map[string]any{}, "eventName": "issue.created"}),
	}))
	if err != nil {
		t.Fatalf("create pending: %v", err)
	}
	if pending.Msg.GetWebhook().GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PENDING ||
		pending.Msg.GetSecret() != "token-2" {
		t.Fatalf("pending webhook = %#v", pending.Msg)
	}
	if items, err := alice.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{})); err != nil || len(items.Msg.GetItems()) != 1 {
		t.Fatalf("pending visible by default: %v, %v", items, err)
	}
	if items, err := alice.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{
		IncludeHidden: true,
	})); err != nil || len(items.Msg.GetItems()) != 2 {
		t.Fatalf("include_hidden list = %v, %v", items, err)
	}

	updated, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:           webhook.GetId(),
		Name:         &integrationv1.NullableString{Value: strPtr("Updated Hook")},
		Instructions: &integrationv1.NullableString{},
		Status: &integrationv1.NullableInboundWebhookStatus{
			Value: webhookStatusForTest(integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED),
		},
		Config:  &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "reuse"})},
		TopicId: &integrationv1.NullableString{Value: strPtr("tpc_personal")},
	}))
	if err != nil {
		t.Fatalf("UpdateInboundWebhook: %v", err)
	}
	updatedWebhook := updated.Msg.GetWebhook()
	if updatedWebhook.GetName() != "Updated Hook" || updatedWebhook.Instructions != nil ||
		updatedWebhook.GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED ||
		updatedWebhook.GetConfig().AsMap()["topicMode"] != "reuse" ||
		updatedWebhook.GetTopicId() != "tpc_personal" {
		t.Fatalf("updated webhook = %#v", updatedWebhook)
	}
	if strings.Contains(marshalProtoString(t, updated.Msg), "token-1") {
		t.Fatal("UpdateInboundWebhook leaked the secret")
	}

	rotated, err := alice.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(
		&integrationv1.RotateInboundWebhookSecretRequest{Id: webhook.GetId()}))
	if err != nil {
		t.Fatalf("RotateInboundWebhookSecret: %v", err)
	}
	if rotated.Msg.GetSecret() != "token-3" || !rotated.Msg.GetWebhook().GetHasSecret() {
		t.Fatalf("rotated = %#v", rotated.Msg)
	}
	newRaw := queryString(t, `SELECT secret FROM inbound_webhooks WHERE id = $1::uuid`, webhook.GetId())
	if newRaw == rawSecret || newRaw == "token-3" {
		t.Fatal("rotation did not replace the stored ciphertext")
	}
	if decrypted, err := cipher.Decrypt(newRaw); err != nil || decrypted != "token-3" {
		t.Fatalf("decrypt rotated secret = %q, %v", decrypted, err)
	}
	explicit, err := alice.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(
		&integrationv1.RotateInboundWebhookSecretRequest{Id: webhook.GetId(), Secret: strPtr("explicit-key-123")}))
	if err != nil || explicit.Msg.GetSecret() != "explicit-key-123" {
		t.Fatalf("explicit rotate = %v, %v", explicit, err)
	}
	explicitRaw := queryString(t, `SELECT secret FROM inbound_webhooks WHERE id = $1::uuid`, webhook.GetId())
	if decrypted, err := cipher.Decrypt(explicitRaw); err != nil || decrypted != "explicit-key-123" {
		t.Fatalf("decrypt explicit secret = %q, %v", decrypted, err)
	}
	if got, err := alice.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: webhook.GetId()})); err != nil ||
		strings.Contains(marshalProtoString(t, got.Msg), "explicit-key-123") {
		t.Fatalf("Get after rotate leaked secret: %v, %v", got, err)
	}

	// Bob's personal scope cannot see, update, rotate or delete Alice's rows.
	if items, err := bob.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{
		IncludeHidden: true,
	})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("bob list = %v, %v", items, err)
	}
	if _, err := bob.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: webhook.GetId()})); err == nil {
		t.Fatal("bob read alice's webhook")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: webhook.GetId(), Name: &integrationv1.NullableString{Value: strPtr("stolen")},
	})); err == nil {
		t.Fatal("bob updated alice's webhook")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(
		&integrationv1.RotateInboundWebhookSecretRequest{Id: webhook.GetId()})); err == nil {
		t.Fatal("bob rotated alice's webhook")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.DeleteInboundWebhookRequest{Id: webhook.GetId()})); err == nil {
		t.Fatal("bob deleted alice's webhook")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Dedupe conflicts, scope references and validation.
	_, err = alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:   "agt_personal",
		Kind:      integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		DedupeKey: strPtr("dk-1"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_missing",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_UNSPECIFIED,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Secret:  strPtr(strings.Repeat("s", 513)),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:      webhook.GetId(),
		TopicId: &integrationv1.NullableString{Value: strPtr("tpc_ws")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.webhook.GetInboundWebhook(ctx, connect.NewRequest(&integrationv1.GetInboundWebhookRequest{Id: "bad-uuid"}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.webhook.GetInboundWebhook(ctx, connect.NewRequest(&integrationv1.GetInboundWebhookRequest{Id: missingUUID}))
	requireCode(t, err, connect.CodeNotFound)

	// No cipher: secret writes fail closed.
	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))
	_, err = noCipher.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	deleted, err := alice.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.DeleteInboundWebhookRequest{Id: webhook.GetId()}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteInboundWebhook = %v, %v", deleted, err)
	}
	if _, err := alice.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: webhook.GetId()})); err == nil {
		t.Fatal("deleted webhook still readable")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
}

func webhookStatusForTest(
	value integrationv1.InboundWebhookStatus,
) *integrationv1.InboundWebhookStatus {
	return &value
}

func TestInboundWebhookHandlerWorkspacePermissionsAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertUser(t, "outsider")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_bob_priv", "bob", strPtr(wsOne), "private")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws2", "alice", strPtr(wsTwo), "public")
	insertTopic(t, "tpc_ws", "alice", "agt_ws_pub", strPtr(wsOne))
	insertTopic(t, "tpc_bob_ws", "bob", "agt_ws_pub", strPtr(wsOne))
	insertConnectorRow(t, connectorID, "alice", strPtr(wsOne), "public")

	ctx := testContext(t)
	cipher := testCipher(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(cipher),
		api.WithTokenGenerator(deterministicTokens("ws-token")),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	outsider := startIntegrationServer(t, pgtest.DB, testActor(t, "outsider", wsOne), opts...)
	aliceOther := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	aliceHook, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:      "agt_ws_pub",
		Kind:         integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Name:         strPtr("Alice Hook"),
		Verification: mustStruct(t, map[string]any{"scheme": "bearer_token"}),
		Config:       mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "new"}),
	}))
	if err != nil {
		t.Fatalf("alice workspace create: %v", err)
	}
	aliceHookID := aliceHook.Msg.GetWebhook().GetId()
	if aliceHook.Msg.GetWebhook().WorkspaceId == nil ||
		aliceHook.Msg.GetWebhook().GetWorkspaceId() != wsOne ||
		aliceHook.Msg.GetSecret() != "ws-token-1" {
		t.Fatalf("alice workspace webhook = %#v", aliceHook.Msg)
	}
	bobHook, err := bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:      "agt_ws_pub",
		Kind:         integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		Name:         strPtr("Bob Hook"),
		TopicId:      strPtr("tpc_bob_ws"),
		ConnectorId:  strPtr(connectorID),
		Verification: mustStruct(t, map[string]any{"scheme": "bearer_token"}),
		Config:       mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "new"}),
	}))
	if err != nil {
		t.Fatalf("bob workspace create: %v", err)
	}
	bobHookID := bobHook.Msg.GetWebhook().GetId()

	// Viewer reads are allowed; viewer writes and non-member reads are not.
	if got, err := dave.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: aliceHookID})); err != nil || got.Msg.GetWebhook().GetId() != aliceHookID {
		t.Fatalf("viewer read = %v, %v", got, err)
	}
	if _, err := dave.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub", Kind: integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	})); err == nil {
		t.Fatal("viewer created webhook")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := dave.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.DeleteInboundWebhookRequest{Id: aliceHookID})); err == nil {
		t.Fatal("viewer deleted webhook")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := outsider.webhook.ListInboundWebhooks(ctx, connect.NewRequest(
		&integrationv1.ListInboundWebhooksRequest{})); err == nil {
		t.Fatal("non-member listed workspace webhooks")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Workspace members read all workspace rows; non-creators cannot manage.
	if got, err := bob.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: aliceHookID})); err != nil || got.Msg.GetWebhook().GetId() != aliceHookID {
		t.Fatalf("bob read alice hook = %v, %v", got, err)
	}
	if _, err := bob.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:   aliceHookID,
		Name: &integrationv1.NullableString{Value: strPtr("Hijacked")},
	})); err == nil {
		t.Fatal("non-creator member renamed webhook")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := bob.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: aliceHookID,
		Status: &integrationv1.NullableInboundWebhookStatus{
			Value: webhookStatusForTest(integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED),
		},
	})); err == nil {
		t.Fatal("non-creator member paused webhook")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := carol.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(
		&integrationv1.RotateInboundWebhookSecretRequest{Id: aliceHookID})); err == nil {
		t.Fatal("non-creator member rotated secret")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := bob.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.DeleteInboundWebhookRequest{Id: aliceHookID})); err == nil {
		t.Fatal("non-creator member deleted webhook")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Owner can pause/delete a member's webhook but cannot change what it runs.
	pausedByOwner, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id: bobHookID,
		Status: &integrationv1.NullableInboundWebhookStatus{
			Value: webhookStatusForTest(integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED),
		},
	}))
	if err != nil || pausedByOwner.Msg.GetWebhook().GetStatus() != integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED {
		t.Fatalf("owner pause = %v, %v", pausedByOwner, err)
	}
	if _, err := alice.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:   bobHookID,
		Name: &integrationv1.NullableString{Value: strPtr("Owner Rename")},
	})); err == nil {
		t.Fatal("owner changed what a member's webhook runs")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Creator can configure/rotate their own webhook.
	bobUpdated, err := bob.webhook.UpdateInboundWebhook(ctx, connect.NewRequest(&integrationv1.UpdateInboundWebhookRequest{
		Id:           bobHookID,
		Name:         &integrationv1.NullableString{Value: strPtr("Bob Renamed")},
		Instructions: &integrationv1.NullableString{Value: strPtr("Summarize")},
		Config:       &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"autoApprove": false, "topicMode": "reuse"})},
		TopicId:      &integrationv1.NullableString{},
	}))
	if err != nil || bobUpdated.Msg.GetWebhook().GetName() != "Bob Renamed" ||
		bobUpdated.Msg.GetWebhook().GetTopicId() != "" {
		t.Fatalf("bob update own = %v, %v", bobUpdated, err)
	}
	if rotated, err := bob.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(
		&integrationv1.RotateInboundWebhookSecretRequest{Id: bobHookID})); err != nil || rotated.Msg.GetSecret() != "ws-token-3" {
		t.Fatalf("bob rotate own = %v, %v", rotated, err)
	}

	// Reference scope checks.
	if _, err := bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		TopicId: strPtr("tpc_ws"),
	})); err == nil {
		t.Fatal("bob pinned alice's topic")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_personal",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	})); err == nil {
		t.Fatal("bob used alice's personal agent from workspace")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_bob_priv",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	})); err != nil {
		t.Fatalf("bob own private agent webhook: %v", err)
	}

	// Other workspace cannot read or mutate, and cross-workspace agents are
	// rejected while dedupe keys remain global per (user, kind, key).
	for label, call := range map[string]func() error{
		"list": func() error {
			_, err := aliceOther.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{}))
			return err
		},
		"get": func() error {
			_, err := aliceOther.webhook.GetInboundWebhook(ctx, connect.NewRequest(&integrationv1.GetInboundWebhookRequest{Id: aliceHookID}))
			return err
		},
		"rotate": func() error {
			_, err := aliceOther.webhook.RotateInboundWebhookSecret(ctx, connect.NewRequest(&integrationv1.RotateInboundWebhookSecretRequest{Id: aliceHookID}))
			return err
		},
		"delete": func() error {
			_, err := aliceOther.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(&integrationv1.DeleteInboundWebhookRequest{Id: aliceHookID}))
			return err
		},
	} {
		err := call()
		if label == "list" {
			if err != nil {
				t.Fatalf("other workspace list: %v", err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("other workspace %s succeeded", label)
		}
		requireCode(t, err, connect.CodeNotFound)
	}
	if items, err := aliceOther.webhook.ListInboundWebhooks(ctx, connect.NewRequest(&integrationv1.ListInboundWebhooksRequest{})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("other workspace list items = %v, %v", items, err)
	}
	if _, err := aliceOther.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId: "agt_ws_pub",
		Kind:    integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
	})); err == nil {
		t.Fatal("other workspace used wsOne agent")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:   "agt_ws_pub",
		Kind:      integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		DedupeKey: strPtr("global-dk"),
	})); err != nil {
		t.Fatalf("create dedupe anchor: %v", err)
	}
	if _, err := aliceOther.webhook.CreateInboundWebhook(ctx, connect.NewRequest(&integrationv1.CreateInboundWebhookRequest{
		AgentId:   "agt_ws2",
		Kind:      integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC,
		DedupeKey: strPtr("global-dk"),
	})); err == nil {
		t.Fatal("global dedupe key reused across workspaces")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}

	// Owner can delete a member's webhook.
	if deleted, err := alice.webhook.DeleteInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.DeleteInboundWebhookRequest{Id: bobHookID})); err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("owner delete bob hook = %v, %v", deleted, err)
	}
	if _, err := bob.webhook.GetInboundWebhook(ctx, connect.NewRequest(
		&integrationv1.GetInboundWebhookRequest{Id: bobHookID})); err == nil {
		t.Fatal("deleted bob hook still readable")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
}
