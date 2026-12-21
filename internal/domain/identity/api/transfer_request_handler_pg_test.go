package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func seedTransferFixture(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	for _, id := range []string{"owner_1", "member_1", "member_2", "recipient_1", "viewer_1", "other_1", "outsider_1"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspace(t, "ws_2", "outsider_1")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_1", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_2", "member", false)
	insertWorkspaceMember(t, "ws_1", "recipient_1", "member", false)
	insertWorkspaceMember(t, "ws_1", "viewer_1", "viewer", false)
	insertWorkspaceMember(t, "ws_1", "other_1", "member", false)
	insertWorkspaceMember(t, "ws_2", "outsider_1", "owner", false)

	ws1 := nullString("ws_1")
	ws2 := nullString("ws_2")
	insertAgent(t, "agent_owner", "owner_1", ws1, "public", false)
	insertAgent(t, "agent_member_1", "member_1", ws1, "public", false)
	insertAgent(t, "agent_member_2", "member_1", ws1, "public", false)
	insertAgent(t, "agent_other_private", "other_1", ws1, "private", false)
	insertAgent(t, "agent_deleted", "owner_1", ws1, "public", true)
	insertAgent(t, "agent_ws2", "outsider_1", ws2, "public", false)
	insertChatGroupFixture(t, "group_owner", "owner_1", "ws_1", "", "public")
}

func TestTransferRequestHandlerPGCreateAuthorizationListAndStateTransitions(t *testing.T) {
	seedTransferFixture(t)
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC))
	svc := app.NewTransferRequestService(testDB, app.WithTransferRequestClock(clock.Now))
	owner := startTransferRequestClient(t, svc, testActor(t, "owner_1", "ws_1"))
	ownerPersonal := startTransferRequestClient(t, svc, testActor(t, "owner_1", ""))
	member := startTransferRequestClient(t, svc, testActor(t, "member_1", "ws_1"))
	recipient := startTransferRequestClient(t, svc, testActor(t, "recipient_1", "ws_1"))
	other := startTransferRequestClient(t, svc, testActor(t, "other_1", "ws_1"))
	outsider := startTransferRequestClient(t, svc, testActor(t, "outsider_1", "ws_2"))
	unknownMember := startTransferRequestClient(t, svc, testActor(t, "recipient_1", "ws_2"))

	// Personal mode and non-members are rejected before touching resources.
	_, err := ownerPersonal.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
	}))
	connectErr := requireCode(t, err, connect.CodeInvalidArgument)
	if connectErr.Message() != "Resource transfer requests only apply inside a workspace" {
		t.Fatalf("personal message = %q", connectErr.Message())
	}
	_, err = unknownMember.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
	connectErr = requireCode(t, err, connect.CodePermissionDenied)
	if connectErr.Message() != "workspace membership required" {
		t.Fatalf("non-member message = %q", connectErr.Message())
	}
	_, err = ownerPersonal.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Create: owner initiates transfer of their own agent to recipient_1.
	created, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
		Options:      mustStruct(t, map[string]any{"note": "handover"}),
	}))
	if err != nil {
		t.Fatalf("CreateTransferRequest: %v", err)
	}
	req := created.Msg.GetRequest()
	if req.GetId() == "" || req.GetResourceType() != identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT ||
		req.GetResourceId() != "agent_owner" || req.GetWorkspaceId() != "ws_1" ||
		req.GetInitiatorId() != "owner_1" || req.GetRecipientId() != "recipient_1" ||
		req.GetPreviousOwnerId() != "owner_1" ||
		req.GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_PENDING ||
		req.GetOptions().AsMap()["note"] != "handover" ||
		!req.GetExpiresAt().AsTime().Equal(clock.Now().Add(7*24*time.Hour)) ||
		req.ResolvedAt != nil || !req.GetCreatedAt().AsTime().Equal(clock.Now()) ||
		!req.GetAccessedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("created transfer request = %+v", req)
	}

	// Duplicate live request for the same resource is an AlreadyExists conflict.
	_, err = owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Member may transfer their own agent; non-creator member cannot transfer
	// owner's public agent; private/foreign/deleted resources are NotFound.
	clock.Advance(time.Minute)
	memberCreated, err := member.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_member_1",
		RecipientId:  "recipient_1",
	}))
	if err != nil || memberCreated.Msg.GetRequest().GetPreviousOwnerId() != "member_1" ||
		memberCreated.Msg.GetRequest().GetInitiatorId() != "member_1" {
		t.Fatalf("member CreateTransferRequest = %+v, %v", memberCreated, err)
	}
	clock.Advance(time.Minute)
	groupCreated, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT_GROUP,
		ResourceId:   "group_owner",
		RecipientId:  "recipient_1",
	}))
	if err != nil || groupCreated.Msg.GetRequest().GetResourceType() !=
		identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT_GROUP {
		t.Fatalf("group CreateTransferRequest = %+v, %v", groupCreated, err)
	}

	authCases := []struct {
		name   string
		call   func() error
		code   connect.Code
		market string
	}{
		{"member cannot transfer owner agent", func() error {
			_, err := member.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_owner", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodePermissionDenied, ""},
		{"private resource hidden", func() error {
			_, err := member.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_other_private", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeNotFound, "Resource not found"},
		{"primary owner cannot see other member private resource", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_other_private", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeNotFound, "Resource not found"},
		{"deleted resource hidden", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_deleted", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeNotFound, "Resource not found"},
		{"cross-workspace resource hidden", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_ws2", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeNotFound, "Resource not found"},
		{"missing resource hidden", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_missing", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeNotFound, "Resource not found"},
		{"recipient is initiator", func() error {
			_, err := member.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_member_2", RecipientId: "member_1",
			}))
			return err
		}, connect.CodeInvalidArgument, "The resource already belongs to this member"},
		{"unsupported resource type", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_DOCUMENT,
				ResourceId:   "doc_x", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeInvalidArgument, ""},
		{"unspecified resource type", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceId: "agent_owner", RecipientId: "recipient_1",
			}))
			return err
		}, connect.CodeInvalidArgument, ""},
		{"missing recipient", func() error {
			_, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_owner",
			}))
			return err
		}, connect.CodeInvalidArgument, ""},
	}
	for _, tc := range authCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Helper()
			connectErr := requireCode(t, tc.call(), tc.code)
			if tc.market != "" && connectErr.Message() != tc.market {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.market)
			}
		})
	}
	// Validate recipient rules on a fresh agent resource.
	for _, tc := range []struct {
		name        string
		recipientID string
		wantMessage string
	}{
		{"recipient is inactive", "not_a_member", "The recipient is not an active member of this workspace"},
		{"recipient is viewer", "viewer_1", "The recipient cannot own resources in this workspace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := member.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
				ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_member_2",
				RecipientId:  tc.recipientID,
			}))
			connectErr := requireCode(t, err, connect.CodeInvalidArgument)
			if connectErr.Message() != tc.wantMessage {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.wantMessage)
			}
		})
	}

	// List: only parties see rows; filters and pagination work.
	list, err := owner.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
	if err != nil || list.Msg.GetTotalCount() != 2 || len(list.Msg.GetItems()) != 2 {
		t.Fatalf("owner List = %+v, %v", list, err)
	}
	if list.Msg.GetItems()[0].GetId() != groupCreated.Msg.GetRequest().GetId() ||
		list.Msg.GetItems()[1].GetId() != req.GetId() {
		t.Fatalf("owner List order = [%s, %s]", list.Msg.GetItems()[0].GetId(), list.Msg.GetItems()[1].GetId())
	}
	recipientList, err := recipient.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
	if err != nil || recipientList.Msg.GetTotalCount() != 3 {
		t.Fatalf("recipient List = %+v, %v", recipientList, err)
	}
	otherList, err := other.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
	if err != nil || otherList.Msg.GetTotalCount() != 0 {
		t.Fatalf("other List = %+v, %v", otherList, err)
	}
	outsiderList, err := outsider.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
	if err != nil || outsiderList.Msg.GetTotalCount() != 0 {
		t.Fatalf("outsider List = %+v, %v", outsiderList, err)
	}
	statusPending := identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_PENDING
	agentType := identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT
	filtered, err := owner.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{
		Status: &statusPending, ResourceType: &agentType,
	}))
	if err != nil || filtered.Msg.GetTotalCount() != 1 ||
		filtered.Msg.GetItems()[0].GetId() != req.GetId() {
		t.Fatalf("owner filtered List = %+v, %v", filtered, err)
	}
	page, err := owner.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{
		Limit: i32ptr(1), Offset: i32ptr(1),
	}))
	if err != nil || page.Msg.GetTotalCount() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetId() != req.GetId() {
		t.Fatalf("owner page List = %+v, %v", page, err)
	}
	// Get: parties only, scoped to workspace.
	got, err := owner.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: req.GetId()}))
	if err != nil || got.Msg.GetRequest().GetId() != req.GetId() {
		t.Fatalf("owner Get = %+v, %v", got, err)
	}
	gotRecipient, err := recipient.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: req.GetId()}))
	if err != nil || gotRecipient.Msg.GetRequest().GetId() != req.GetId() {
		t.Fatalf("recipient Get = %+v, %v", gotRecipient, err)
	}
	_, err = other.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: "not-a-uuid"}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: "00000000-0000-0000-0000-000000000000"}))
	requireCode(t, err, connect.CodeNotFound)

	// Reject: only recipient, terminal, and unauthorized callers see NotFound.
	clock.Advance(time.Minute)
	_, err = owner.RejectTransferRequest(ctx, connect.NewRequest(&identityv1.RejectTransferRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = other.RejectTransferRequest(ctx, connect.NewRequest(&identityv1.RejectTransferRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	rejected, err := recipient.RejectTransferRequest(ctx, connect.NewRequest(&identityv1.RejectTransferRequestRequest{Id: req.GetId()}))
	if err != nil || rejected.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_DECLINED ||
		!rejected.Msg.GetRequest().GetResolvedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("Reject = %+v, %v", rejected, err)
	}
	_, err = recipient.RejectTransferRequest(ctx, connect.NewRequest(&identityv1.RejectTransferRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Cancel: only initiator; terminal.
	memberReqID := memberCreated.Msg.GetRequest().GetId()
	_, err = recipient.CancelTransferRequest(ctx, connect.NewRequest(&identityv1.CancelTransferRequestRequest{Id: memberReqID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.CancelTransferRequest(ctx, connect.NewRequest(&identityv1.CancelTransferRequestRequest{Id: memberReqID}))
	requireCode(t, err, connect.CodeNotFound)
	cancelled, err := member.CancelTransferRequest(ctx, connect.NewRequest(&identityv1.CancelTransferRequestRequest{Id: memberReqID}))
	if err != nil || cancelled.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_CANCELLED {
		t.Fatalf("Cancel = %+v, %v", cancelled, err)
	}
	_, err = member.CancelTransferRequest(ctx, connect.NewRequest(&identityv1.CancelTransferRequestRequest{Id: memberReqID}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Approve: only recipient; unauthorized callers get NotFound; terminal
	// request status is accepted and the resource ownership migrates in the
	// same transaction.
	clock.Advance(time.Minute)
	approveBase, err := member.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_member_2",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("Create approveBase: %v", err)
	}
	approveID := approveBase.Msg.GetRequest().GetId()
	var notificationID string
	if err := testDB.QueryRowContext(ctx, `INSERT INTO notifications
		(user_id, category, type, title, content, metadata)
		VALUES ('member_1', 'transfer', 'resource_transfer', 'Transfer request', 'A transfer is waiting',
			jsonb_build_object('transfer', jsonb_build_object('requestId', $1::text)))
		RETURNING id::text`, approveID).Scan(&notificationID); err != nil {
		t.Fatalf("insert transfer notification: %v", err)
	}
	_, err = owner.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: approveID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = other.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: approveID}))
	requireCode(t, err, connect.CodeNotFound)
	clock.Advance(time.Minute)
	approved, err := recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: approveID}))
	if err != nil || approved.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_ACCEPTED ||
		!approved.Msg.GetRequest().GetResolvedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("Approve = %+v, %v", approved, err)
	}
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: approveID}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	var ownerAfter string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_member_2'`).Scan(&ownerAfter); err != nil {
		t.Fatalf("query agent owner: %v", err)
	}
	if ownerAfter != "recipient_1" {
		t.Fatalf("agent owner after approve = %q, want recipient_1", ownerAfter)
	}
	var notificationRead bool
	if err := testDB.QueryRowContext(ctx, `SELECT is_read FROM notifications WHERE id = $1::uuid`,
		notificationID).Scan(&notificationRead); err != nil {
		t.Fatalf("query settled notification: %v", err)
	}
	if !notificationRead {
		t.Fatalf("linked transfer notification was not settled")
	}
	// Recipient now passes transfer authorization for the migrated resource;
	// the previous owner no longer does.
	recipientReq, err := store.LoadPermissionContext(ctx, testDB, store.LoadRequest{
		ActorUserID: "recipient_1", WorkspaceID: "ws_1",
		ResourceType: identity.ResourceAgent, ResourceID: "agent_member_2",
		Action: identity.ActionTransfer,
	})
	if err != nil {
		t.Fatalf("load recipient permission: %v", err)
	}
	if decision := identity.EvaluatePermission(recipientReq); !decision.Allowed {
		t.Fatalf("recipient transfer permission denied: %+v", decision)
	}
	oldOwnerReq, err := store.LoadPermissionContext(ctx, testDB, store.LoadRequest{
		ActorUserID: "member_1", WorkspaceID: "ws_1",
		ResourceType: identity.ResourceAgent, ResourceID: "agent_member_2",
		Action: identity.ActionTransfer,
	})
	if err != nil {
		t.Fatalf("load old owner permission: %v", err)
	}
	if decision := identity.EvaluatePermission(oldOwnerReq); decision.Allowed {
		t.Fatalf("old owner still allowed to transfer migrated resource: %+v", decision)
	}

	// Listing enums/filters validation.
	unspecifiedStatus := identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_UNSPECIFIED
	unspecifiedType := identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_UNSPECIFIED
	for _, tc := range []struct {
		name string
		req  *identityv1.ListTransferRequestsRequest
	}{
		{"limit zero", &identityv1.ListTransferRequestsRequest{Limit: i32ptr(0)}},
		{"limit over cap", &identityv1.ListTransferRequestsRequest{Limit: i32ptr(101)}},
		{"negative offset", &identityv1.ListTransferRequestsRequest{Offset: i32ptr(-1)}},
		{"unspecified status", &identityv1.ListTransferRequestsRequest{Status: &unspecifiedStatus}},
		{"unspecified resource type", &identityv1.ListTransferRequestsRequest{ResourceType: &unspecifiedType}},
	} {
		t.Run("list "+tc.name, func(t *testing.T) {
			_, err := owner.ListTransferRequests(ctx, connect.NewRequest(tc.req))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
}

func TestTransferRequestHandlerPGExpiryStaleAndRecipientDowngrade(t *testing.T) {
	seedTransferFixture(t)
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC))
	svc := app.NewTransferRequestService(testDB, app.WithTransferRequestClock(clock.Now))
	owner := startTransferRequestClient(t, svc, testActor(t, "owner_1", "ws_1"))
	recipient := startTransferRequestClient(t, svc, testActor(t, "recipient_1", "ws_1"))

	expiring, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("Create expiring: %v", err)
	}
	expiringID := expiring.Msg.GetRequest().GetId()

	// Lazy expiry on read.
	clock.Advance(7*24*time.Hour + time.Second)
	read, err := owner.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: expiringID}))
	if err != nil || read.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_EXPIRED ||
		read.Msg.GetRequest().GetResolvedAt() == nil ||
		!read.Msg.GetRequest().GetResolvedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("expired Get = %+v, %v", read, err)
	}
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: expiringID}))
	connectErr := requireCode(t, err, connect.CodeFailedPrecondition)
	if connectErr.Message() != "This transfer request expired" {
		t.Fatalf("expired approve message = %q", connectErr.Message())
	}

	// Direct transition on an unread overdue request reports expiry and stamps
	// the row expired; the resource becomes free for a replacement request.
	clock.Advance(time.Minute)
	overdue, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_member_1",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("Create overdue: %v", err)
	}
	overdueID := overdue.Msg.GetRequest().GetId()
	clock.Advance(7*24*time.Hour + time.Second)
	_, err = recipient.RejectTransferRequest(ctx, connect.NewRequest(&identityv1.RejectTransferRequestRequest{Id: overdueID}))
	connectErr = requireCode(t, err, connect.CodeFailedPrecondition)
	if connectErr.Message() != "This transfer request expired" {
		t.Fatalf("overdue reject message = %q", connectErr.Message())
	}
	replacement, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_member_1",
		RecipientId:  "recipient_1",
	}))
	if err != nil || replacement.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_PENDING {
		t.Fatalf("replacement after expiry = %+v, %v", replacement, err)
	}

	// Stale resource: owner changes before approval -> request is cancelled and
	// approval fails with FailedPrecondition.
	clock.Advance(time.Minute)
	stale, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("Create stale: %v", err)
	}
	staleID := stale.Msg.GetRequest().GetId()
	execSQL(t, `UPDATE agents SET user_id = 'member_1' WHERE id = 'agent_owner'`)
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: staleID}))
	connectErr = requireCode(t, err, connect.CodeFailedPrecondition)
	if connectErr.Message() != "The resource changed since this request was created" {
		t.Fatalf("stale approve message = %q", connectErr.Message())
	}
	staleRead, err := recipient.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: staleID}))
	if err != nil || staleRead.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_CANCELLED {
		t.Fatalf("stale request after invalidation = %+v, %v", staleRead, err)
	}

	// Recipient downgraded to viewer before approval is rejected and the
	// pending request stays pending.
	clock.Advance(time.Minute)
	viewerTarget, err := owner.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
		ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_owner",
		RecipientId:  "recipient_1",
	}))
	if err != nil {
		t.Fatalf("Create viewerTarget: %v", err)
	}
	viewerTargetID := viewerTarget.Msg.GetRequest().GetId()
	execSQL(t, `UPDATE workspace_members SET role = 'viewer' WHERE workspace_id = 'ws_1' AND user_id = 'recipient_1'`)
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: viewerTargetID}))
	connectErr = requireCode(t, err, connect.CodeInvalidArgument)
	if connectErr.Message() != "The recipient cannot own resources in this workspace" {
		t.Fatalf("viewer approve message = %q", connectErr.Message())
	}
	stillPending, err := owner.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: viewerTargetID}))
	if err != nil || stillPending.Msg.GetRequest().GetStatus() != identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_PENDING {
		t.Fatalf("pending after viewer rejection = %+v, %v", stillPending, err)
	}

	// Removed recipient membership is rejected at approval as well.
	execSQL(t, `UPDATE workspace_members SET role = 'member', deleted_at = now() WHERE workspace_id = 'ws_1' AND user_id = 'recipient_1'`)
	// The caller can no longer act as an active workspace member in the API.
	_, err = recipient.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: viewerTargetID}))
	connectErr = requireCode(t, err, connect.CodePermissionDenied)
	if connectErr.Message() != "workspace membership required" {
		t.Fatalf("removed recipient approve message = %q", connectErr.Message())
	}
}
