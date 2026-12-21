package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func insertTransferNotification(t *testing.T, userID, requestID string) string {
	t.Helper()
	var id string
	if err := testDB.QueryRowContext(testContext(t), `INSERT INTO notifications
		(user_id, category, type, title, content, metadata)
		VALUES ($1, 'transfer', 'resource_transfer', 'Transfer request', 'A transfer is waiting',
			jsonb_build_object('transfer', jsonb_build_object('requestId', $2::text)))
		RETURNING id::text`, userID, requestID).Scan(&id); err != nil {
		t.Fatalf("insert transfer notification: %v", err)
	}
	return id
}

func notificationRead(t *testing.T, id string) bool {
	t.Helper()
	var read bool
	if err := testDB.QueryRowContext(testContext(t), `SELECT is_read FROM notifications WHERE id = $1::uuid`, id).Scan(&read); err != nil {
		t.Fatalf("query notification: %v", err)
	}
	return read
}

func TestTransferRequestStoreApproveAgentMigrationNotificationsAndRollback(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	for _, id := range []string{"initiator", "recipient", "other"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "initiator")
	insertWorkspaceMember(t, "ws_1", "initiator", "owner", false)
	insertWorkspaceMember(t, "ws_1", "recipient", "member", false)
	insertWorkspaceMember(t, "ws_1", "other", "member", false)
	ws := nullString("ws_1")
	insertAgent(t, "agent_move", "initiator", ws, "public", "", false, false)
	execSQL(t, `INSERT INTO agent_cron_jobs (id, agent_id, user_id, cron_pattern, content, enabled)
		VALUES ('cron_1', 'agent_move', 'initiator', '0 0 * * *', 'hi', true)`)
	execSQL(t, `INSERT INTO agent_bot_providers (agent_id, user_id, platform, application_id, enabled)
		VALUES ('agent_move', 'initiator', 'discord', 'app_1', true)`)

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current := start
	storeFor := store.NewTransferRequestStore(testDB, store.TransferStoreOptions{
		WorkspaceID: "ws_1", Clock: func() time.Time { return current },
	})
	req, err := storeFor.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_move", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	notificationID := insertTransferNotification(t, "initiator", req.ID)
	current = current.Add(time.Minute)
	approved, err := storeFor.Approve(ctx, req.ID, "recipient")
	if err != nil || approved.Status != "accepted" || approved.ResolvedAt == nil ||
		!approved.ResolvedAt.Equal(current) {
		t.Fatalf("Approve = %+v, %v", approved, err)
	}
	var (
		agentOwner    string
		agentClientID *string
		cronOwner     string
		cronEnabled   bool
		botOwner      string
		botEnabled    bool
	)
	if err := testDB.QueryRowContext(ctx, `SELECT user_id, client_id FROM agents WHERE id = 'agent_move'`).
		Scan(&agentOwner, &agentClientID); err != nil {
		t.Fatalf("query agent: %v", err)
	}
	if agentOwner != "recipient" || agentClientID != nil {
		t.Fatalf("agent after approve = owner %q client %v", agentOwner, agentClientID)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT user_id, enabled FROM agent_cron_jobs WHERE id = 'cron_1'`).
		Scan(&cronOwner, &cronEnabled); err != nil {
		t.Fatalf("query cron job: %v", err)
	}
	if cronOwner != "recipient" || cronEnabled {
		t.Fatalf("cron job after approve = owner %q enabled %v", cronOwner, cronEnabled)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT user_id, enabled FROM agent_bot_providers WHERE agent_id = 'agent_move'`).
		Scan(&botOwner, &botEnabled); err != nil {
		t.Fatalf("query bot provider: %v", err)
	}
	if botOwner != "recipient" || botEnabled {
		t.Fatalf("bot provider after approve = owner %q enabled %v", botOwner, botEnabled)
	}
	if !notificationRead(t, notificationID) {
		t.Fatalf("linked notification not settled after approve")
	}

	// Share link blocks the handover and rolls the transaction back: request
	// stays pending, agent keeps its owner, notification stays unread.
	insertAgent(t, "agent_shared", "initiator", ws, "public", "", false, false)
	if _, err := testDB.ExecContext(ctx, `INSERT INTO agent_shares (agent_id, visibility) VALUES ('agent_shared', 'private')`); err != nil {
		t.Fatalf("insert share: %v", err)
	}
	sharedReq, err := storeFor.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_shared", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create shared: %v", err)
	}
	sharedNotification := insertTransferNotification(t, "initiator", sharedReq.ID)
	if _, err := storeFor.Approve(ctx, sharedReq.ID, "recipient"); !errors.Is(err, store.ErrTransferSharedBlocked) {
		t.Fatalf("shared Approve error = %v, want ErrTransferSharedBlocked", err)
	}
	var sharedOwner string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_shared'`).Scan(&sharedOwner); err != nil {
		t.Fatalf("query shared agent: %v", err)
	}
	if sharedOwner != "initiator" {
		t.Fatalf("blocked accept mutated owner to %q", sharedOwner)
	}
	stillPending, err := storeFor.GetByID(ctx, sharedReq.ID)
	if err != nil || stillPending.Status != "pending" {
		t.Fatalf("blocked request = %+v, %v", stillPending, err)
	}
	if notificationRead(t, sharedNotification) {
		t.Fatalf("blocked accept settled notification prematurely")
	}

	// Stale resource cancels the request and settles its notification.
	insertAgent(t, "agent_stale", "initiator", ws, "public", "", false, false)
	staleReq, err := storeFor.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_stale", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create stale: %v", err)
	}
	staleNotification := insertTransferNotification(t, "initiator", staleReq.ID)
	execSQL(t, `UPDATE agents SET user_id = 'other' WHERE id = 'agent_stale'`)
	if _, err := storeFor.Approve(ctx, staleReq.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestStale) {
		t.Fatalf("stale Approve error = %v, want ErrTransferRequestStale", err)
	}
	staleAfter, err := storeFor.GetByID(ctx, staleReq.ID)
	if err != nil || staleAfter.Status != "cancelled" {
		t.Fatalf("stale request after approve = %+v, %v", staleAfter, err)
	}
	if !notificationRead(t, staleNotification) {
		t.Fatalf("stale cancellation did not settle notification")
	}

	// Forced failure on the final request transition rolls back the agent
	// ownership write and notification settlement (single transaction).
	insertAgent(t, "agent_rollback", "initiator", ws, "public", "", false, false)
	rollbackReq, err := storeFor.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_rollback", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create rollback: %v", err)
	}
	rollbackNotification := insertTransferNotification(t, "initiator", rollbackReq.ID)
	execSQL(t, `CREATE OR REPLACE FUNCTION lobe825_fail_accept() RETURNS trigger AS $$
		BEGIN
			IF NEW.status = 'accepted' THEN
				RAISE EXCEPTION 'forced accept failure';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER lobe825_fail_accept_trg BEFORE UPDATE ON resource_transfer_requests
		FOR EACH ROW EXECUTE FUNCTION lobe825_fail_accept()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(ctx, `DROP TRIGGER IF EXISTS lobe825_fail_accept_trg ON resource_transfer_requests`)
		_, _ = testDB.ExecContext(ctx, `DROP FUNCTION IF EXISTS lobe825_fail_accept()`)
	})
	if _, err := storeFor.Approve(ctx, rollbackReq.ID, "recipient"); err == nil {
		t.Fatalf("Approve unexpectedly succeeded with failing trigger")
	}
	var rollbackOwner string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_rollback'`).Scan(&rollbackOwner); err != nil {
		t.Fatalf("query rollback agent: %v", err)
	}
	if rollbackOwner != "initiator" {
		t.Fatalf("rollback failed: owner = %q, want initiator", rollbackOwner)
	}
	rollbackAfter, err := storeFor.GetByID(ctx, rollbackReq.ID)
	if err != nil || rollbackAfter.Status != "pending" {
		t.Fatalf("rollback request = %+v, %v", rollbackAfter, err)
	}
	if notificationRead(t, rollbackNotification) {
		t.Fatalf("rollback failed: notification was settled")
	}
}

func TestTransferRequestStoreApproveGroupMigrationAndHiddenMember(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	for _, id := range []string{"owner_1", "recipient_1", "other_1"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "recipient_1", "member", false)
	insertWorkspaceMember(t, "ws_1", "other_1", "member", false)
	ws := nullString("ws_1")

	insertAgentGroup(t, "group_1", "owner_1", ws, "public", false)
	insertAgent(t, "agent_owned", "owner_1", ws, "public", "", true, false)
	insertAgent(t, "agent_referenced", "other_1", ws, "public", "", false, false)
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role)
		VALUES ('group_1', 'agent_owned', 'owner_1', 'supervisor'),
		       ('group_1', 'agent_referenced', 'owner_1', 'participant')`)

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current := start
	storeFor := store.NewTransferRequestStore(testDB, store.TransferStoreOptions{
		WorkspaceID: "ws_1", Clock: func() time.Time { return current },
	})
	req, err := storeFor.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agentGroup", ResourceID: "group_1", InitiatorID: "owner_1",
		RecipientID: "recipient_1", PreviousOwnerID: "owner_1",
	})
	if err != nil {
		t.Fatalf("Create group request: %v", err)
	}
	notificationID := insertTransferNotification(t, "owner_1", req.ID)
	current = current.Add(time.Minute)
	approved, err := storeFor.Approve(ctx, req.ID, "recipient_1")
	if err != nil || approved.Status != "accepted" {
		t.Fatalf("Approve group = %+v, %v", approved, err)
	}
	var groupOwner, ownedAgentOwner, referencedOwner string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM chat_groups WHERE id = 'group_1'`).Scan(&groupOwner); err != nil {
		t.Fatalf("query group: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_owned'`).Scan(&ownedAgentOwner); err != nil {
		t.Fatalf("query owned agent: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_referenced'`).Scan(&referencedOwner); err != nil {
		t.Fatalf("query referenced agent: %v", err)
	}
	if groupOwner != "recipient_1" || ownedAgentOwner != "recipient_1" || referencedOwner != "other_1" {
		t.Fatalf("group migration owners = group:%q owned:%q referenced:%q",
			groupOwner, ownedAgentOwner, referencedOwner)
	}
	var memberOwners []string
	rows, err := testDB.QueryContext(ctx, `SELECT DISTINCT user_id FROM chat_groups_agents WHERE chat_group_id = 'group_1'`)
	if err != nil {
		t.Fatalf("query group members: %v", err)
	}
	for rows.Next() {
		var owner string
		if err := rows.Scan(&owner); err != nil {
			t.Fatalf("scan group member: %v", err)
		}
		memberOwners = append(memberOwners, owner)
	}
	rows.Close()
	if len(memberOwners) != 1 || memberOwners[0] != "recipient_1" {
		t.Fatalf("group membership owners = %v, want [recipient_1]", memberOwners)
	}
	if !notificationRead(t, notificationID) {
		t.Fatalf("group accept did not settle notification")
	}

	// Referenced private member owned by someone else blocks the transfer and
	// leaves the group and request untouched.
	insertAgentGroup(t, "group_hidden", "owner_1", ws, "public", false)
	insertAgent(t, "agent_private_member", "other_1", ws, "private", "", false, false)
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role)
		VALUES ('group_hidden', 'agent_private_member', 'owner_1', 'participant')`)
	hiddenReq, err := storeFor.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agentGroup", ResourceID: "group_hidden", InitiatorID: "owner_1",
		RecipientID: "recipient_1", PreviousOwnerID: "owner_1",
	})
	if err != nil {
		t.Fatalf("Create hidden group request: %v", err)
	}
	if _, err := storeFor.Approve(ctx, hiddenReq.ID, "recipient_1"); !errors.Is(err, store.ErrTransferGroupHiddenMember) {
		t.Fatalf("hidden group Approve error = %v, want ErrTransferGroupHiddenMember", err)
	}
	var hiddenGroupOwner string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM chat_groups WHERE id = 'group_hidden'`).Scan(&hiddenGroupOwner); err != nil {
		t.Fatalf("query hidden group: %v", err)
	}
	if hiddenGroupOwner != "owner_1" {
		t.Fatalf("hidden group owner mutated to %q", hiddenGroupOwner)
	}
	hiddenAfter, err := storeFor.GetByID(ctx, hiddenReq.ID)
	if err != nil || hiddenAfter.Status != "pending" {
		t.Fatalf("hidden group request = %+v, %v", hiddenAfter, err)
	}
}
