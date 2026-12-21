package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestTransferRequestHandlerPGApproveRollbackAndGroupMigration(t *testing.T) {
	seedTransferFixture(t)
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	svc := app.NewTransferRequestService(testDB, app.WithTransferRequestClock(clock.Now))
	owner := startTransferRequestClient(t, svc, testActor(t, "owner_1", "ws_1"))
	recipient := startTransferRequestClient(t, svc, testActor(t, "recipient_1", "ws_1"))

	// Force a failure on the final request transition: the agent ownership
	// rewrite and notification settlement must roll back together.
	created, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("CreateTransferRequest: %v", err)
	}
	requestID := created.Msg.GetRequest().GetId()
	execSQL(t, `INSERT INTO notifications
		(user_id, category, type, title, content, metadata)
		VALUES ('owner_1', 'transfer', 'resource_transfer', 'Transfer', 'Waiting',
			jsonb_build_object('transfer', jsonb_build_object('requestId', $1::text)))`, requestID)
	execSQL(t, `CREATE OR REPLACE FUNCTION lobe825_api_fail_accept() RETURNS trigger AS $$
		BEGIN
			IF NEW.status = 'accepted' THEN
				RAISE EXCEPTION 'forced accept failure';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER lobe825_api_fail_accept_trg BEFORE UPDATE ON resource_transfer_requests
		FOR EACH ROW EXECUTE FUNCTION lobe825_api_fail_accept()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(ctx, `DROP TRIGGER IF EXISTS lobe825_api_fail_accept_trg ON resource_transfer_requests`)
		_, _ = testDB.ExecContext(ctx, `DROP FUNCTION IF EXISTS lobe825_api_fail_accept()`)
	})
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(
		&identityv1.ApproveTransferRequestRequest{Id: requestID}))
	requireCode(t, err, connect.CodeInternal)
	var ownerAfter string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_owner'`).Scan(&ownerAfter); err != nil || ownerAfter != "owner_1" {
		t.Fatalf("rollback agent owner = %q, %v", ownerAfter, err)
	}
	var requestStatus string
	var notificationRead bool
	if err := testDB.QueryRowContext(ctx, `SELECT status FROM resource_transfer_requests WHERE id = $1::uuid`, requestID).Scan(&requestStatus); err != nil || requestStatus != "pending" {
		t.Fatalf("rollback request status = %q, %v", requestStatus, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT is_read FROM notifications WHERE metadata -> 'transfer' ->> 'requestId' = $1`, requestID).Scan(&notificationRead); err != nil || notificationRead {
		t.Fatalf("rollback notification is_read = %v, %v", notificationRead, err)
	}
	execSQL(t, `DROP TRIGGER lobe825_api_fail_accept_trg ON resource_transfer_requests`)
	execSQL(t, `DROP FUNCTION lobe825_api_fail_accept()`)

	// Group handover migrates the group, its membership rows and owned member
	// agents while leaving referenced member agents with their owners.
	execSQL(t, `INSERT INTO chat_groups (id, user_id, workspace_id, visibility)
		VALUES ('group_handover', 'owner_1', 'ws_1', 'public')`)
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual)
		VALUES ('group_owned_agent', 'owner_1', 'ws_1', 'public', NULL, true)`)
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual)
		VALUES ('group_ref_agent', 'member_1', 'ws_1', 'public', NULL, false)`)
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role, workspace_id)
		VALUES ('group_handover', 'group_owned_agent', 'owner_1', 'supervisor', 'ws_1'),
		       ('group_handover', 'group_ref_agent', 'owner_1', 'participant', 'ws_1')`)
	groupCreated, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT_GROUP,
		ResourceId:   "group_handover",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("Create group transfer: %v", err)
	}
	groupRequestID := groupCreated.Msg.GetRequest().GetId()
	execSQL(t, `INSERT INTO notifications
		(user_id, category, type, title, content, metadata)
		VALUES ('owner_1', 'transfer', 'resource_transfer', 'Group transfer', 'Waiting',
			jsonb_build_object('transfer', jsonb_build_object('requestId', $1::text)))`, groupRequestID)
	clock.Advance(time.Minute)
	approved, err := recipient.ApproveTransferRequest(ctx, connect.NewRequest(
		&identityv1.ApproveTransferRequestRequest{Id: groupRequestID}))
	if err != nil || approved.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_ACCEPTED {
		t.Fatalf("Approve group transfer = %+v, %v", approved, err)
	}
	var groupOwner, ownedAgentOwner, refAgentOwner string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM chat_groups WHERE id = 'group_handover'`).Scan(&groupOwner); err != nil {
		t.Fatalf("query group owner: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'group_owned_agent'`).Scan(&ownedAgentOwner); err != nil {
		t.Fatalf("query owned agent owner: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'group_ref_agent'`).Scan(&refAgentOwner); err != nil {
		t.Fatalf("query ref agent owner: %v", err)
	}
	if groupOwner != "recipient_1" || ownedAgentOwner != "recipient_1" || refAgentOwner != "member_1" {
		t.Fatalf("group handover owners = group:%q owned:%q ref:%q",
			groupOwner, ownedAgentOwner, refAgentOwner)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT is_read FROM notifications WHERE metadata -> 'transfer' ->> 'requestId' = $1`, groupRequestID).Scan(&notificationRead); err != nil || !notificationRead {
		t.Fatalf("group transfer notification is_read = %v, %v", notificationRead, err)
	}
}
