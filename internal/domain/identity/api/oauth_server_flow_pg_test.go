package api_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
)

func TestOauthServerHandlerPGInteractionsSessionsAndDeviceCodes(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE oidc_interactions, oidc_sessions RESTART IDENTITY CASCADE`)
	insertUser(t, "oauth_flow_owner")
	insertUser(t, "oauth_flow_other")
	insertOAuthAPIClient(t, "oauth_fc1", "oauth_flow_owner", nil, true, false)
	insertOAuthAPIClient(t, "oauth_fc2", "oauth_flow_owner", nil, true, false)
	insertOAuthAPIClient(t, "oauth_fc_other", "oauth_flow_other", nil, true, false)
	insertOAuthAPIClient(t, "oauth_fc_disabled", "oauth_flow_owner", nil, false, false)

	clock := newMutableClock(time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC))
	svc := newOAuthAPIService(t, clock)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	owner := startOAuthAPIClient(t, svc, testActor(t, "oauth_flow_owner", ""))
	other := startOAuthAPIClient(t, svc, testActor(t, "oauth_flow_other", ""))

	// Interactions: hashed capability, update, expiry and delete.
	interaction, err := owner.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{
		Data:      mustStruct(t, map[string]any{"prompt": "login"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(5 * time.Minute)),
	}))
	if err != nil {
		t.Fatalf("CreateInteraction: %v", err)
	}
	interactionID := interaction.Msg.GetInteractionId()
	interactionRec := interaction.Msg.GetRecord()
	if !strings.HasPrefix(interactionID, "lob_int_") || len(interactionRec.GetId()) != 64 ||
		interactionRec.GetId() == interactionID || interactionRec.GetData().AsMap()["prompt"] != "login" {
		t.Fatalf("created interaction = %+v", interaction.Msg)
	}
	if count := countOAuthAPIRows(t, "oidc_interactions", "id", interactionID); count != 0 {
		t.Fatal("plaintext interaction id stored as id")
	}
	gotInteraction, err := owner.GetInteraction(ctx, connect.NewRequest(&identityv1.GetInteractionRequest{
		InteractionId: interactionID,
	}))
	if err != nil || gotInteraction.Msg.GetRecord().GetData().AsMap()["prompt"] != "login" {
		t.Fatalf("GetInteraction = %+v, %v", gotInteraction, err)
	}
	gotInteractionJSON, _ := protojson.Marshal(gotInteraction.Msg)
	if strings.Contains(string(gotInteractionJSON), interactionID) {
		t.Fatal("GetInteraction leaked the plaintext interaction id")
	}
	if _, err := owner.GetInteraction(ctx, connect.NewRequest(&identityv1.GetInteractionRequest{
		InteractionId: "lob_int_unknown",
	})); err == nil {
		t.Fatal("unknown interaction succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	clock.Advance(time.Minute)
	updatedInteraction, err := owner.UpdateInteraction(ctx, connect.NewRequest(&identityv1.UpdateInteractionRequest{
		InteractionId: interactionID,
		Data:          mustStruct(t, map[string]any{"prompt": "consent"}),
		ExpiresAt:     oauthAPITimestamp(clock.Now().Add(10 * time.Minute)),
	}))
	if err != nil || updatedInteraction.Msg.GetRecord().GetData().AsMap()["prompt"] != "consent" ||
		!updatedInteraction.Msg.GetRecord().GetCreatedAt().AsTime().Equal(interactionRec.GetCreatedAt().AsTime()) {
		t.Fatalf("UpdateInteraction = %+v, %v", updatedInteraction, err)
	}
	updateJSON, _ := protojson.Marshal(updatedInteraction.Msg)
	if strings.Contains(string(updateJSON), interactionID) {
		t.Fatal("UpdateInteraction leaked the plaintext interaction id")
	}
	expiringInteraction, err := owner.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(30 * time.Second)),
	}))
	if err != nil {
		t.Fatalf("CreateInteraction expiring: %v", err)
	}
	clock.Advance(30 * time.Second)
	if _, err := owner.GetInteraction(ctx, connect.NewRequest(&identityv1.GetInteractionRequest{
		InteractionId: expiringInteraction.Msg.GetInteractionId(),
	})); err == nil {
		t.Fatal("expired interaction readable")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if deleted, err := owner.DeleteInteraction(ctx, connect.NewRequest(&identityv1.DeleteInteractionRequest{
		InteractionId: interactionID,
	})); err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteInteraction = %+v, %v", deleted, err)
	}
	if deleted, err := owner.DeleteInteraction(ctx, connect.NewRequest(&identityv1.DeleteInteractionRequest{
		InteractionId: interactionID,
	})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("second DeleteInteraction = %+v, %v", deleted, err)
	}

	// Sessions: hashed capability, strict user scope, expiry and delete.
	sessionExpiry := clock.Now().Add(5 * time.Minute)
	session, err := owner.CreateOauthSession(ctx, connect.NewRequest(&identityv1.CreateOauthSessionRequest{
		Data:      mustStruct(t, map[string]any{"uid": "session-uid"}),
		ExpiresAt: oauthAPITimestamp(sessionExpiry),
	}))
	if err != nil {
		t.Fatalf("CreateOauthSession: %v", err)
	}
	sessionID := session.Msg.GetSessionId()
	sessionRec := session.Msg.GetRecord()
	if !strings.HasPrefix(sessionID, "lob_ses_") || len(sessionRec.GetId()) != 64 ||
		sessionRec.GetId() == sessionID || sessionRec.GetUserId() != "oauth_flow_owner" ||
		sessionRec.GetData().AsMap()["uid"] != "session-uid" {
		t.Fatalf("created session = %+v", session.Msg)
	}
	if count := countOAuthAPIRows(t, "oidc_sessions", "id", sessionID); count != 0 {
		t.Fatal("plaintext session id stored as id")
	}
	gotSession, err := owner.GetOauthSession(ctx, connect.NewRequest(&identityv1.GetOauthSessionRequest{
		SessionId: sessionID,
	}))
	if err != nil || gotSession.Msg.GetRecord().GetData().AsMap()["uid"] != "session-uid" {
		t.Fatalf("GetOauthSession = %+v, %v", gotSession, err)
	}
	gotSessionJSON, _ := protojson.Marshal(gotSession.Msg)
	if strings.Contains(string(gotSessionJSON), sessionID) {
		t.Fatal("GetOauthSession leaked the plaintext session id")
	}
	if _, err := other.GetOauthSession(ctx, connect.NewRequest(&identityv1.GetOauthSessionRequest{
		SessionId: sessionID,
	})); err == nil {
		t.Fatal("cross-user GetOauthSession succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if otherList, err := other.ListOauthSessions(ctx, connect.NewRequest(&identityv1.ListOauthSessionsRequest{})); err != nil ||
		len(otherList.Msg.GetItems()) != 0 {
		t.Fatalf("other ListOauthSessions = %+v, %v", otherList, err)
	}
	clock.Advance(time.Minute)
	updatedSession, err := owner.UpdateOauthSession(ctx, connect.NewRequest(&identityv1.UpdateOauthSessionRequest{
		SessionId: sessionID,
		Data:      mustStruct(t, map[string]any{"uid": "session-uid-2"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(10 * time.Minute)),
	}))
	if err != nil || updatedSession.Msg.GetRecord().GetData().AsMap()["uid"] != "session-uid-2" {
		t.Fatalf("UpdateOauthSession = %+v, %v", updatedSession, err)
	}
	if _, err := other.UpdateOauthSession(ctx, connect.NewRequest(&identityv1.UpdateOauthSessionRequest{
		SessionId: sessionID,
		Data:      mustStruct(t, map[string]any{"uid": "hijack"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(20 * time.Minute)),
	})); err == nil {
		t.Fatal("cross-user UpdateOauthSession succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	listSessions, err := owner.ListOauthSessions(ctx, connect.NewRequest(&identityv1.ListOauthSessionsRequest{}))
	if err != nil || len(listSessions.Msg.GetItems()) != 1 ||
		listSessions.Msg.GetItems()[0].GetId() != sessionRec.GetId() {
		t.Fatalf("ListOauthSessions = %+v, %v", listSessions, err)
	}
	listJSON, _ := protojson.Marshal(listSessions.Msg)
	if strings.Contains(string(listJSON), sessionID) {
		t.Fatal("ListOauthSessions leaked the plaintext session id")
	}
	clock.Advance(10 * time.Minute)
	if _, err := owner.GetOauthSession(ctx, connect.NewRequest(&identityv1.GetOauthSessionRequest{
		SessionId: sessionID,
	})); err == nil {
		t.Fatal("expired session readable")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if deleted, err := other.DeleteOauthSession(ctx, connect.NewRequest(&identityv1.DeleteOauthSessionRequest{
		SessionId: sessionID,
	})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("cross-user DeleteOauthSession = %+v, %v", deleted, err)
	}
	if deleted, err := owner.DeleteOauthSession(ctx, connect.NewRequest(&identityv1.DeleteOauthSessionRequest{
		SessionId: sessionID,
	})); err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteOauthSession = %+v, %v", deleted, err)
	}
	if deleted, err := owner.DeleteOauthSession(ctx, connect.NewRequest(&identityv1.DeleteOauthSessionRequest{
		SessionId: sessionID,
	})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("second DeleteOauthSession = %+v, %v", deleted, err)
	}

	// Device code lifecycle.
	deviceExpiry := clock.Now().Add(10 * time.Minute)
	device, err := owner.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
		ClientId:  "oauth_fc1",
		GrantId:   "oauth_fgrant_1",
		Data:      mustStruct(t, map[string]any{"scope": "openid offline_access"}),
		ExpiresAt: oauthAPITimestamp(deviceExpiry),
	}))
	if err != nil {
		t.Fatalf("CreateDeviceCode: %v", err)
	}
	deviceCode := device.Msg.GetDeviceCode()
	userCode := device.Msg.GetUserCode()
	deviceRec := device.Msg.GetRecord()
	userCodePattern := regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`)
	if !strings.HasPrefix(deviceCode, "lob_dc_") || !userCodePattern.MatchString(userCode) ||
		len(deviceRec.GetId()) != 64 || deviceRec.GetId() == deviceCode || deviceRec.GetUserId() != "" ||
		deviceRec.GetConsumedAt() != nil || deviceRec.GetGrantId() != "oauth_fgrant_1" {
		t.Fatalf("created device code = %+v", device.Msg)
	}
	var storedID, storedUserCode string
	if err := testDB.QueryRowContext(ctx,
		`SELECT id, user_code FROM oidc_device_codes WHERE id = $1`, deviceRec.GetId()).
		Scan(&storedID, &storedUserCode); err != nil {
		t.Fatalf("query device row: %v", err)
	}
	if storedID != deviceRec.GetId() || storedUserCode == userCode || len(storedUserCode) != 64 {
		t.Fatalf("stored device id=%q user_code=%q", storedID, storedUserCode)
	}
	if _, err := owner.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
		ClientId: "oauth_fc_disabled", ExpiresAt: oauthAPITimestamp(deviceExpiry),
	})); err == nil {
		t.Fatal("disabled client CreateDeviceCode succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "oauth client is disabled" {
			t.Fatalf("disabled device message = %q", got.Message())
		}
	}

	polled, err := owner.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc1",
	}))
	if err != nil || polled.Msg.GetStatus() != identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_PENDING ||
		polled.Msg.GetRecord().GetUserId() != "" {
		t.Fatalf("Poll pending = %+v, %v", polled, err)
	}
	pollJSON, _ := protojson.Marshal(polled.Msg)
	if strings.Contains(string(pollJSON), deviceCode) || strings.Contains(string(pollJSON), userCode) {
		t.Fatal("PollDeviceCode leaked plaintext device/user code")
	}
	if _, err := owner.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc2",
	})); err == nil {
		t.Fatal("wrong-client PollDeviceCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := other.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc1",
	})); err == nil {
		t.Fatal("cross-user PollDeviceCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc1",
	})); err == nil {
		t.Fatal("consuming pending device code succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code has not been approved" {
			t.Fatalf("pending device message = %q", got.Message())
		}
	}
	if _, err := other.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{
		UserCode: userCode,
	})); err == nil {
		t.Fatal("cross-user ApproveDeviceCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	approved, err := owner.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{
		UserCode: userCode,
	}))
	if err != nil || approved.Msg.GetRecord().GetUserId() != "oauth_flow_owner" ||
		approved.Msg.GetRecord().GetConsumedAt() != nil {
		t.Fatalf("ApproveDeviceCode = %+v, %v", approved, err)
	}
	if _, err := owner.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{
		UserCode: userCode,
	})); err == nil {
		t.Fatal("second ApproveDeviceCode succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code already approved" {
			t.Fatalf("re-approve message = %q", got.Message())
		}
	}
	polled, err = owner.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc1",
	}))
	if err != nil || polled.Msg.GetStatus() != identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_APPROVED ||
		polled.Msg.GetRecord().GetUserId() != "oauth_flow_owner" {
		t.Fatalf("Poll approved = %+v, %v", polled, err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc2",
	})); err == nil {
		t.Fatal("wrong-client ConsumeDeviceCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	consumed, err := owner.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc1",
	}))
	if err != nil || consumed.Msg.GetRecord().GetConsumedAt() == nil ||
		!consumed.Msg.GetRecord().GetConsumedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("ConsumeDeviceCode = %+v, %v", consumed, err)
	}
	consumeJSON, _ := protojson.Marshal(consumed.Msg)
	if strings.Contains(string(consumeJSON), deviceCode) || strings.Contains(string(consumeJSON), userCode) {
		t.Fatal("ConsumeDeviceCode leaked plaintext device/user code")
	}
	familyAccess, err := owner.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId:  "oauth_fc1",
		GrantId:   "oauth_fgrant_1",
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("IssueAccessToken for device grant: %v", err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
		DeviceCode: deviceCode, ClientId: "oauth_fc1",
	})); err == nil {
		t.Fatal("reused ConsumeDeviceCode succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code already consumed" {
			t.Fatalf("reuse device message = %q", got.Message())
		}
	}
	if _, err := owner.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: familyAccess.Msg.GetAccessToken(), ClientId: "oauth_fc1",
	})); err == nil {
		t.Fatal("device grant access survived device code reuse")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}

	// Denied device code.
	deniedIssue, err := owner.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
		ClientId: "oauth_fc1", ExpiresAt: oauthAPITimestamp(clock.Now().Add(5 * time.Minute)),
	}))
	if err != nil {
		t.Fatalf("CreateDeviceCode deny: %v", err)
	}
	denied, err := owner.DenyDeviceCode(ctx, connect.NewRequest(&identityv1.DenyDeviceCodeRequest{
		UserCode: deniedIssue.Msg.GetUserCode(),
	}))
	if err != nil || denied.Msg.GetRecord().GetUserId() != "" ||
		denied.Msg.GetRecord().GetConsumedAt() == nil {
		t.Fatalf("DenyDeviceCode = %+v, %v", denied, err)
	}
	polled, err = owner.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
		DeviceCode: deniedIssue.Msg.GetDeviceCode(), ClientId: "oauth_fc1",
	}))
	if err != nil || polled.Msg.GetStatus() != identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_DENIED {
		t.Fatalf("Poll denied = %+v, %v", polled, err)
	}
	if _, err := owner.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{
		UserCode: deniedIssue.Msg.GetUserCode(),
	})); err == nil {
		t.Fatal("approving denied device code succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code was denied" {
			t.Fatalf("approve denied message = %q", got.Message())
		}
	}
	if _, err := owner.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
		DeviceCode: deniedIssue.Msg.GetDeviceCode(), ClientId: "oauth_fc1",
	})); err == nil {
		t.Fatal("consuming denied device code succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code was denied" {
			t.Fatalf("consume denied message = %q", got.Message())
		}
	}
	if _, err := owner.DenyDeviceCode(ctx, connect.NewRequest(&identityv1.DenyDeviceCodeRequest{
		UserCode: deniedIssue.Msg.GetUserCode(),
	})); err == nil {
		t.Fatal("second DenyDeviceCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
	}

	// Expired device code.
	expiredIssue, err := owner.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
		ClientId: "oauth_fc1", ExpiresAt: oauthAPITimestamp(clock.Now().Add(30 * time.Second)),
	}))
	if err != nil {
		t.Fatalf("CreateDeviceCode expiring: %v", err)
	}
	clock.Advance(30 * time.Second)
	polled, err = owner.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
		DeviceCode: expiredIssue.Msg.GetDeviceCode(), ClientId: "oauth_fc1",
	}))
	if err != nil || polled.Msg.GetStatus() != identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_EXPIRED {
		t.Fatalf("Poll expired = %+v, %v", polled, err)
	}
	if _, err := owner.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{
		UserCode: expiredIssue.Msg.GetUserCode(),
	})); err == nil {
		t.Fatal("approving expired device code succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code expired" {
			t.Fatalf("approve expired message = %q", got.Message())
		}
	}
	if _, err := owner.DenyDeviceCode(ctx, connect.NewRequest(&identityv1.DenyDeviceCodeRequest{
		UserCode: expiredIssue.Msg.GetUserCode(),
	})); err == nil {
		t.Fatal("denying expired device code succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
		DeviceCode: expiredIssue.Msg.GetDeviceCode(), ClientId: "oauth_fc1",
	})); err == nil {
		t.Fatal("consuming expired device code succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "device code expired" {
			t.Fatalf("consume expired message = %q", got.Message())
		}
	}
}
