package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func startNotificationClient(
	t *testing.T,
	svc *app.NotificationService,
	actor *kernel.ActorContext,
) identityv1connect.NotificationServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, actor, func(mux *http.ServeMux) {
		api.NewNotificationHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewNotificationServiceClient(httpClient, url)
}

func TestNotificationHandlerPGPersonalLifecycleDeliveriesAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "other_1")
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	svc := app.NewNotificationService(testDB, app.WithNotificationClock(clock.Now))
	owner := startNotificationClient(t, svc, testActor(t, "owner_1", ""))
	other := startNotificationClient(t, svc, testActor(t, "other_1", ""))

	dedupe := "dedupe-1"
	contextText := "Research Agent / Q3 roadmap"
	actionURL := "https://app.example.com/notifications/1"
	created, err := owner.CreateNotification(ctx, connect.NewRequest(&identityv1.CreateNotificationRequest{
		Category:  "workspace",
		Type:      "workspace_member_added",
		Title:     "Member added",
		Content:   "A member joined.",
		Context:   &contextText,
		Metadata:  mustStruct(t, map[string]any{"kind": "test", "count": float64(2)}),
		DedupeKey: &dedupe,
		ActionUrl: &actionURL,
	}))
	if err != nil {
		t.Fatalf("CreateNotification: %v", err)
	}
	n1 := created.Msg.GetNotification()
	if !created.Msg.GetCreated() || n1 == nil || n1.GetId() == "" || n1.GetUserId() != "owner_1" ||
		n1.WorkspaceId != nil || n1.GetCategory() != "workspace" ||
		n1.GetType() != "workspace_member_added" || n1.GetTitle() != "Member added" ||
		n1.GetContent() != "A member joined." || n1.GetContext() != contextText ||
		n1.GetMetadata().AsMap()["kind"] != "test" || n1.GetDedupeKey() != dedupe ||
		n1.GetActionUrl() != actionURL || n1.GetIsRead() || n1.GetIsArchived() ||
		!n1.GetCreatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("created notification = %+v", n1)
	}
	duplicate, err := owner.CreateNotification(ctx, connect.NewRequest(&identityv1.CreateNotificationRequest{
		Category: "workspace", Type: "duplicate", Title: "Duplicate", Content: "Ignored", DedupeKey: &dedupe,
	}))
	if err != nil || duplicate.Msg.GetCreated() || duplicate.Msg.Notification != nil {
		t.Fatalf("duplicate CreateNotification = %+v, %v", duplicate, err)
	}

	clock.Advance(time.Minute)
	created2, err := owner.CreateNotification(ctx, connect.NewRequest(&identityv1.CreateNotificationRequest{
		Category: "pending", Type: "transfer_request", Title: "Transfer", Content: "Pending transfer",
	}))
	if err != nil || !created2.Msg.GetCreated() {
		t.Fatalf("CreateNotification n2 = %+v, %v", created2, err)
	}
	n2 := created2.Msg.GetNotification()
	clock.Advance(time.Minute)
	created3, err := owner.CreateNotification(ctx, connect.NewRequest(&identityv1.CreateNotificationRequest{
		Category: "workspace", Type: "workspace_member_removed", Title: "Second", Content: "Second body",
	}))
	if err != nil || !created3.Msg.GetCreated() {
		t.Fatalf("CreateNotification n3 = %+v, %v", created3, err)
	}
	n3 := created3.Msg.GetNotification()
	clock.Advance(time.Minute)
	created4, err := owner.CreateNotification(ctx, connect.NewRequest(&identityv1.CreateNotificationRequest{
		Category: "system", Type: "archived", Title: "Archived", Content: "Hidden",
	}))
	if err != nil || !created4.Msg.GetCreated() {
		t.Fatalf("CreateNotification n4 = %+v, %v", created4, err)
	}
	n4 := created4.Msg.GetNotification()
	archived, err := owner.ArchiveNotification(ctx, connect.NewRequest(
		&identityv1.ArchiveNotificationRequest{Id: n4.GetId()}))
	if err != nil || !archived.Msg.GetArchived() {
		t.Fatalf("ArchiveNotification n4 = %+v, %v", archived, err)
	}

	list, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{}))
	if err != nil || len(list.Msg.GetItems()) != 3 {
		t.Fatalf("ListNotifications = %+v, %v", list, err)
	}
	items := list.Msg.GetItems()
	if items[0].GetId() != n3.GetId() || items[1].GetId() != n2.GetId() || items[2].GetId() != n1.GetId() {
		t.Fatalf("ListNotifications order = %+v", items)
	}
	page1, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		Limit: i32ptr(1),
	}))
	if err != nil || len(page1.Msg.GetItems()) != 1 || page1.Msg.GetItems()[0].GetId() != n3.GetId() {
		t.Fatalf("ListNotifications page1 = %+v, %v", page1, err)
	}
	page2, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		Cursor: sptr(n3.GetId()), Limit: i32ptr(1),
	}))
	if err != nil || len(page2.Msg.GetItems()) != 1 || page2.Msg.GetItems()[0].GetId() != n2.GetId() {
		t.Fatalf("ListNotifications page2 = %+v, %v", page2, err)
	}
	page3, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		Cursor: sptr(n2.GetId()), Limit: i32ptr(1),
	}))
	if err != nil || len(page3.Msg.GetItems()) != 1 || page3.Msg.GetItems()[0].GetId() != n1.GetId() {
		t.Fatalf("ListNotifications page3 = %+v, %v", page3, err)
	}
	categoryList, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		Category: sptr("pending"),
	}))
	if err != nil || len(categoryList.Msg.GetItems()) != 1 ||
		categoryList.Msg.GetItems()[0].GetId() != n2.GetId() {
		t.Fatalf("ListNotifications category = %+v, %v", categoryList, err)
	}
	unreadList, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		UnreadOnly: true,
	}))
	if err != nil || len(unreadList.Msg.GetItems()) != 3 {
		t.Fatalf("ListNotifications unreadOnly = %+v, %v", unreadList, err)
	}

	for name, req := range map[string]*identityv1.ListNotificationsRequest{
		"bad limit zero": {Limit: i32ptr(0)},
		"bad limit high": {Limit: i32ptr(51)},
		"bad cursor":     {Cursor: sptr("not-a-uuid")},
		"bad category":   {Category: sptr("bad\x00cat")},
	} {
		_, err := owner.ListNotifications(ctx, connect.NewRequest(req))
		if err == nil {
			t.Fatalf("%s unexpectedly succeeded", name)
		}
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	for name, req := range map[string]*identityv1.CreateNotificationRequest{
		"missing category": {Type: "t", Title: "T", Content: "C"},
		"missing content":  {Category: "c", Type: "t", Title: "T"},
	} {
		_, err := owner.CreateNotification(ctx, connect.NewRequest(req))
		if err == nil {
			t.Fatalf("%s unexpectedly succeeded", name)
		}
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	counts, err := owner.GetNotificationNavigationCounts(ctx, connect.NewRequest(
		&identityv1.GetNotificationNavigationCountsRequest{}))
	if err != nil || len(counts.Msg.GetItems()) != 2 {
		t.Fatalf("GetNotificationNavigationCounts = %+v, %v", counts, err)
	}
	pendingCount := counts.Msg.GetItems()[0]
	workspaceCount := counts.Msg.GetItems()[1]
	if pendingCount.GetCategory() != "pending" || pendingCount.GetTotalCount() != 1 ||
		pendingCount.GetUnreadCount() != 1 || pendingCount.GetReadCount() != 0 ||
		workspaceCount.GetCategory() != "workspace" || workspaceCount.GetTotalCount() != 2 ||
		workspaceCount.GetUnreadCount() != 2 {
		t.Fatalf("navigation counts = %+v", counts.Msg.GetItems())
	}
	unread, err := owner.GetNotificationUnreadCount(ctx, connect.NewRequest(
		&identityv1.GetNotificationUnreadCountRequest{}))
	if err != nil || unread.Msg.GetUnreadCount() != 3 {
		t.Fatalf("GetNotificationUnreadCount = %+v, %v", unread, err)
	}

	marked, err := owner.MarkNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkNotificationsAsReadRequest{Ids: []string{n2.GetId()}}))
	if err != nil || marked.Msg.GetUpdated() != 1 {
		t.Fatalf("MarkNotificationsAsRead = %+v, %v", marked, err)
	}
	otherMarked, err := other.MarkNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkNotificationsAsReadRequest{Ids: []string{n2.GetId()}}))
	if err != nil || otherMarked.Msg.GetUpdated() != 0 {
		t.Fatalf("cross-user MarkNotificationsAsRead = %+v, %v", otherMarked, err)
	}
	readOnly := true
	readList, err := owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		IsRead: &readOnly,
	}))
	if err != nil || len(readList.Msg.GetItems()) != 1 ||
		readList.Msg.GetItems()[0].GetId() != n2.GetId() || !readList.Msg.GetItems()[0].GetIsRead() {
		t.Fatalf("ListNotifications read = %+v, %v", readList, err)
	}
	unreadList, err = owner.ListNotifications(ctx, connect.NewRequest(&identityv1.ListNotificationsRequest{
		UnreadOnly: true,
	}))
	if err != nil || len(unreadList.Msg.GetItems()) != 2 {
		t.Fatalf("ListNotifications unread after mark = %+v, %v", unreadList, err)
	}
	_, err = owner.MarkNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkNotificationsAsReadRequest{Ids: []string{"bad"}}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.MarkNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkNotificationsAsReadRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = n1.GetId()
	}
	_, err = owner.MarkNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkNotificationsAsReadRequest{Ids: tooMany}))
	requireCode(t, err, connect.CodeInvalidArgument)

	allRead, err := owner.MarkAllNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkAllNotificationsAsReadRequest{}))
	if err != nil || allRead.Msg.GetUpdated() != 2 {
		t.Fatalf("MarkAllNotificationsAsRead = %+v, %v", allRead, err)
	}
	unread, err = owner.GetNotificationUnreadCount(ctx, connect.NewRequest(
		&identityv1.GetNotificationUnreadCountRequest{}))
	if err != nil || unread.Msg.GetUnreadCount() != 0 {
		t.Fatalf("unread after mark all = %+v, %v", unread, err)
	}
	if archived, err := other.ArchiveNotification(ctx, connect.NewRequest(
		&identityv1.ArchiveNotificationRequest{Id: n1.GetId()})); err != nil || archived.Msg.GetArchived() {
		t.Fatalf("cross-user ArchiveNotification = %+v, %v", archived, err)
	}
	if archived, err := owner.ArchiveNotification(ctx, connect.NewRequest(
		&identityv1.ArchiveNotificationRequest{Id: n1.GetId()})); err != nil || !archived.Msg.GetArchived() {
		t.Fatalf("ArchiveNotification n1 = %+v, %v", archived, err)
	}
	archiveAll, err := owner.ArchiveAllNotifications(ctx, connect.NewRequest(
		&identityv1.ArchiveAllNotificationsRequest{}))
	if err != nil || archiveAll.Msg.GetUpdated() != 2 {
		t.Fatalf("ArchiveAllNotifications = %+v, %v", archiveAll, err)
	}
	if emptyList, err := owner.ListNotifications(ctx, connect.NewRequest(
		&identityv1.ListNotificationsRequest{})); err != nil || len(emptyList.Msg.GetItems()) != 0 {
		t.Fatalf("ListNotifications after archive all = %+v, %v", emptyList, err)
	}

	// Deliveries are scoped through the owning notification.
	sentAt := timestamppb.New(clock.Now().Add(-time.Minute))
	failed := "temporary failure"
	providerID := "resend-1"
	delivery, err := owner.CreateNotificationDelivery(ctx, connect.NewRequest(
		&identityv1.CreateNotificationDeliveryRequest{
			NotificationId: n2.GetId(), Channel: "email", Status: "pending",
			ProviderMessageId: &providerID, FailedReason: &failed, SentAt: sentAt,
		}))
	if err != nil {
		t.Fatalf("CreateNotificationDelivery: %v", err)
	}
	d1 := delivery.Msg.GetDelivery()
	if d1.GetId() == "" || d1.GetNotificationId() != n2.GetId() || d1.GetChannel() != "email" ||
		d1.GetStatus() != "pending" || d1.GetProviderMessageId() != providerID ||
		d1.GetFailedReason() != failed || !d1.GetSentAt().AsTime().Equal(sentAt.AsTime()) {
		t.Fatalf("created delivery = %+v", d1)
	}
	_, err = other.CreateNotificationDelivery(ctx, connect.NewRequest(
		&identityv1.CreateNotificationDeliveryRequest{
			NotificationId: n2.GetId(), Channel: "email", Status: "pending",
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.CreateNotificationDelivery(ctx, connect.NewRequest(
		&identityv1.CreateNotificationDeliveryRequest{
			NotificationId: "not-a-uuid", Channel: "email", Status: "pending",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.CreateNotificationDelivery(ctx, connect.NewRequest(
		&identityv1.CreateNotificationDeliveryRequest{
			NotificationId: n2.GetId(), Channel: "sms", Status: "pending",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)

	updatedSentAt := timestamppb.New(clock.Now())
	updated, err := owner.UpdateNotificationDeliveryStatus(ctx, connect.NewRequest(
		&identityv1.UpdateNotificationDeliveryStatusRequest{
			Id: d1.GetId(), Status: "sent",
			ProviderMessageId: &identityv1.NotificationDeliveryStringPatch{Value: sptr("resend-2")},
			FailedReason:      &identityv1.NotificationDeliveryStringPatch{},
			SentAt:            &identityv1.NotificationDeliveryTimestampPatch{Value: updatedSentAt},
		}))
	if err != nil {
		t.Fatalf("UpdateNotificationDeliveryStatus sent: %v", err)
	}
	if updated.Msg.GetDelivery().GetStatus() != "sent" ||
		updated.Msg.GetDelivery().GetProviderMessageId() != "resend-2" ||
		updated.Msg.GetDelivery().FailedReason != nil ||
		!updated.Msg.GetDelivery().GetSentAt().AsTime().Equal(updatedSentAt.AsTime()) {
		t.Fatalf("updated delivery = %+v", updated.Msg.GetDelivery())
	}
	cleared, err := owner.UpdateNotificationDeliveryStatus(ctx, connect.NewRequest(
		&identityv1.UpdateNotificationDeliveryStatusRequest{
			Id: d1.GetId(), Status: "failed",
			ProviderMessageId: &identityv1.NotificationDeliveryStringPatch{},
			FailedReason:      &identityv1.NotificationDeliveryStringPatch{Value: sptr("provider rejected")},
			SentAt:            &identityv1.NotificationDeliveryTimestampPatch{},
		}))
	if err != nil || cleared.Msg.GetDelivery().GetProviderMessageId() != "" ||
		cleared.Msg.GetDelivery().ProviderMessageId != nil ||
		cleared.Msg.GetDelivery().SentAt != nil ||
		cleared.Msg.GetDelivery().GetFailedReason() != "provider rejected" {
		t.Fatalf("cleared delivery = %+v, %v", cleared, err)
	}
	_, err = other.UpdateNotificationDeliveryStatus(ctx, connect.NewRequest(
		&identityv1.UpdateNotificationDeliveryStatusRequest{Id: d1.GetId(), Status: "sent"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.UpdateNotificationDeliveryStatus(ctx, connect.NewRequest(
		&identityv1.UpdateNotificationDeliveryStatusRequest{Id: d1.GetId(), Status: "queued"}))
	requireCode(t, err, connect.CodeInvalidArgument)

	clock.Advance(time.Minute)
	delivery2, err := owner.CreateNotificationDelivery(ctx, connect.NewRequest(
		&identityv1.CreateNotificationDeliveryRequest{
			NotificationId: n2.GetId(), Channel: "inbox", Status: "delivered",
		}))
	if err != nil {
		t.Fatalf("CreateNotificationDelivery d2: %v", err)
	}
	deliveries, err := owner.ListNotificationDeliveries(ctx, connect.NewRequest(
		&identityv1.ListNotificationDeliveriesRequest{NotificationId: n2.GetId()}))
	if err != nil || len(deliveries.Msg.GetItems()) != 2 ||
		deliveries.Msg.GetItems()[0].GetId() != d1.GetId() ||
		deliveries.Msg.GetItems()[1].GetId() != delivery2.Msg.GetDelivery().GetId() {
		t.Fatalf("ListNotificationDeliveries = %+v, %v", deliveries, err)
	}
	_, err = other.ListNotificationDeliveries(ctx, connect.NewRequest(
		&identityv1.ListNotificationDeliveriesRequest{NotificationId: n2.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.ListNotificationDeliveries(ctx, connect.NewRequest(
		&identityv1.ListNotificationDeliveriesRequest{
			NotificationId: "11111111-1111-4111-8111-111111111111",
		}))
	requireCode(t, err, connect.CodeNotFound)

	if deleted, err := other.DeleteNotification(ctx, connect.NewRequest(
		&identityv1.DeleteNotificationRequest{Id: n2.GetId()})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("cross-user DeleteNotification = %+v, %v", deleted, err)
	}
	deleted, err := owner.DeleteNotification(ctx, connect.NewRequest(
		&identityv1.DeleteNotificationRequest{Id: n2.GetId()}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteNotification = %+v, %v", deleted, err)
	}
	var deliveryCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM notification_deliveries WHERE notification_id = $1`, n2.GetId()).
		Scan(&deliveryCount); err != nil || deliveryCount != 0 {
		t.Fatalf("delivery cascade count = %d, %v", deliveryCount, err)
	}
	_, err = owner.DeleteNotification(ctx, connect.NewRequest(
		&identityv1.DeleteNotificationRequest{Id: "not-a-uuid"}))
	requireCode(t, err, connect.CodeInvalidArgument)

	_, err = startNotificationClient(t, svc, nil).ListNotifications(ctx, connect.NewRequest(
		&identityv1.ListNotificationsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
}

func TestNotificationHandlerPGWorkspaceScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "member_1")
	insertUser(t, "other_1")
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspace(t, "ws_2", "other_1")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_1", "member", false)
	insertWorkspaceMember(t, "ws_2", "other_1", "owner", false)

	ctx := sessionTestContext(t)
	svc := app.NewNotificationService(testDB)
	ownerWS := startNotificationClient(t, svc, testActor(t, "owner_1", "ws_1"))
	memberWS := startNotificationClient(t, svc, testActor(t, "member_1", "ws_1"))
	outsiderWS := startNotificationClient(t, svc, testActor(t, "other_1", "ws_1"))
	ownerPersonal := startNotificationClient(t, svc, testActor(t, "owner_1", ""))
	otherWS := startNotificationClient(t, svc, testActor(t, "other_1", "ws_2"))

	create := func(client identityv1connect.NotificationServiceClient, title string) *identityv1.Notification {
		t.Helper()
		resp, err := client.CreateNotification(ctx, connect.NewRequest(&identityv1.CreateNotificationRequest{
			Category: "workspace", Type: "scope", Title: title, Content: title,
		}))
		if err != nil || !resp.Msg.GetCreated() {
			t.Fatalf("CreateNotification %s = %+v, %v", title, resp, err)
		}
		return resp.Msg.GetNotification()
	}
	ownerWorkspace := create(ownerWS, "owner workspace")
	memberWorkspace := create(memberWS, "member workspace")
	ownerPersonalRec := create(ownerPersonal, "owner personal")
	ownerOtherWorkspace := create(otherWS, "other workspace")

	cases := []struct {
		name   string
		client identityv1connect.NotificationServiceClient
		wantID string
		wantWS string
	}{
		{"owner ws1", ownerWS, ownerWorkspace.GetId(), "ws_1"},
		{"member ws1", memberWS, memberWorkspace.GetId(), "ws_1"},
		{"owner personal", ownerPersonal, ownerPersonalRec.GetId(), ""},
		{"other ws2", otherWS, ownerOtherWorkspace.GetId(), "ws_2"},
	}
	for _, tc := range cases {
		resp, err := tc.client.ListNotifications(ctx, connect.NewRequest(
			&identityv1.ListNotificationsRequest{}))
		if err != nil || len(resp.Msg.GetItems()) != 1 ||
			resp.Msg.GetItems()[0].GetId() != tc.wantID ||
			resp.Msg.GetItems()[0].GetWorkspaceId() != tc.wantWS {
			t.Fatalf("%s ListNotifications = %+v, %v", tc.name, resp, err)
		}
	}
	_, err := outsiderWS.ListNotifications(ctx, connect.NewRequest(
		&identityv1.ListNotificationsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsiderWS.CreateNotification(ctx, connect.NewRequest(
		&identityv1.CreateNotificationRequest{
			Category: "workspace", Type: "scope", Title: "Denied", Content: "Denied",
		}))
	requireCode(t, err, connect.CodePermissionDenied)

	marked, err := ownerWS.MarkAllNotificationsAsRead(ctx, connect.NewRequest(
		&identityv1.MarkAllNotificationsAsReadRequest{}))
	if err != nil || marked.Msg.GetUpdated() != 1 {
		t.Fatalf("workspace MarkAllNotificationsAsRead = %+v, %v", marked, err)
	}
	memberUnread, err := memberWS.GetNotificationUnreadCount(ctx, connect.NewRequest(
		&identityv1.GetNotificationUnreadCountRequest{}))
	if err != nil || memberUnread.Msg.GetUnreadCount() != 1 {
		t.Fatalf("member unread after owner mark = %+v, %v", memberUnread, err)
	}
	if strings.TrimSpace(ownerPersonalRec.GetWorkspaceId()) != "" {
		t.Fatal("personal notification unexpectedly carried a workspace id")
	}
}
