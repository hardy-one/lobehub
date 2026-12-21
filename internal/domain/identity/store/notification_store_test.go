package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func notificationClock(start time.Time) (*time.Time, func() time.Time) {
	current := start
	return &current, func() time.Time { return current }
}

func TestNotificationStorePersonalLifecycle(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current, clock := notificationClock(start)
	store1 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{
		UserID: "user_1", Clock: clock,
	})
	store2 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{
		UserID: "user_2", Clock: clock,
	})

	dedupe := "dedupe-1"
	contextText := "Research Agent / Q3 roadmap"
	actionURL := "https://app.example.com/notifications/1"
	metadata := map[string]any{"kind": "test", "count": float64(2)}
	n1, created, err := store1.Create(ctx, store.NotificationCreateParams{
		Category: "workspace", Type: "workspace_member_added", Title: "Member added",
		Content: "A member joined.", Context: &contextText, Metadata: metadata,
		DedupeKey: &dedupe, ActionURL: &actionURL,
	})
	if err != nil || !created || n1 == nil {
		t.Fatalf("Create n1 = %+v, %v, %v", n1, created, err)
	}
	if n1.ID == "" || n1.UserID != "user_1" || n1.WorkspaceID != nil ||
		n1.Category != "workspace" || n1.Type != "workspace_member_added" ||
		n1.Title != "Member added" || n1.Content != "A member joined." ||
		n1.Context == nil || *n1.Context != contextText ||
		n1.DedupeKey == nil || *n1.DedupeKey != dedupe ||
		n1.ActionURL == nil || *n1.ActionURL != actionURL ||
		n1.Metadata["kind"] != "test" || n1.IsRead || n1.IsArchived ||
		!n1.CreatedAt.Equal(start) || !n1.UpdatedAt.Equal(start) {
		t.Fatalf("created n1 = %+v", n1)
	}

	dup, created, err := store1.Create(ctx, store.NotificationCreateParams{
		Category: "workspace", Type: "duplicate", Title: "Duplicate", Content: "Ignored",
		DedupeKey: &dedupe,
	})
	if err != nil || created || dup != nil {
		t.Fatalf("duplicate dedupe Create = %+v, %v, %v", dup, created, err)
	}

	*current = current.Add(time.Minute)
	n2, created, err := store1.Create(ctx, store.NotificationCreateParams{
		Category: "pending", Type: "transfer_request", Title: "Transfer", Content: "Pending transfer",
	})
	if err != nil || !created {
		t.Fatalf("Create n2 = %+v, %v, %v", n2, created, err)
	}
	*current = current.Add(time.Minute)
	n3, created, err := store1.Create(ctx, store.NotificationCreateParams{
		Category: "workspace", Type: "workspace_member_removed", Title: "Second", Content: "Second body",
	})
	if err != nil || !created {
		t.Fatalf("Create n3 = %+v, %v, %v", n3, created, err)
	}
	*current = current.Add(time.Minute)
	n4, created, err := store1.Create(ctx, store.NotificationCreateParams{
		Category: "system", Type: "archived", Title: "Archived", Content: "Hidden",
	})
	if err != nil || !created {
		t.Fatalf("Create n4 = %+v, %v, %v", n4, created, err)
	}
	if archived, err := store1.Archive(ctx, n4.ID); err != nil || !archived {
		t.Fatalf("Archive n4 = %v, %v", archived, err)
	}

	// The same dedupe key is independent across users.
	if rec, created, err := store2.Create(ctx, store.NotificationCreateParams{
		Category: "workspace", Type: "other", Title: "Other user", Content: "Other body",
		DedupeKey: &dedupe,
	}); err != nil || !created || rec == nil || rec.UserID != "user_2" {
		t.Fatalf("Create other user = %+v, %v, %v", rec, created, err)
	}

	list, err := store1.List(ctx, store.NotificationListOptions{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 || list[0].ID != n3.ID || list[1].ID != n2.ID || list[2].ID != n1.ID {
		t.Fatalf("List order = %+v", list)
	}
	category := "pending"
	filtered, err := store1.List(ctx, store.NotificationListOptions{Category: &category})
	if err != nil || len(filtered) != 1 || filtered[0].ID != n2.ID {
		t.Fatalf("List category = %+v, %v", filtered, err)
	}
	isReadFalse := false
	unread, err := store1.List(ctx, store.NotificationListOptions{IsRead: &isReadFalse})
	if err != nil || len(unread) != 3 {
		t.Fatalf("List isRead=false = %+v, %v", unread, err)
	}
	unreadOnly, err := store1.List(ctx, store.NotificationListOptions{UnreadOnly: true})
	if err != nil || len(unreadOnly) != 3 {
		t.Fatalf("List unreadOnly = %+v, %v", unreadOnly, err)
	}

	page1, err := store1.List(ctx, store.NotificationListOptions{Limit: 1})
	if err != nil || len(page1) != 1 || page1[0].ID != n3.ID {
		t.Fatalf("List page1 = %+v, %v", page1, err)
	}
	page2, err := store1.List(ctx, store.NotificationListOptions{Cursor: &page1[0].ID, Limit: 1})
	if err != nil || len(page2) != 1 || page2[0].ID != n2.ID {
		t.Fatalf("List page2 = %+v, %v", page2, err)
	}
	page3, err := store1.List(ctx, store.NotificationListOptions{Cursor: &page2[0].ID, Limit: 1})
	if err != nil || len(page3) != 1 || page3[0].ID != n1.ID {
		t.Fatalf("List page3 = %+v, %v", page3, err)
	}
	otherRows, err := store2.List(ctx, store.NotificationListOptions{})
	if err != nil || len(otherRows) != 1 {
		t.Fatalf("other user List = %+v, %v", otherRows, err)
	}
	otherCursor := otherRows[0].ID
	ignoredCursor, err := store1.List(ctx, store.NotificationListOptions{Cursor: &otherCursor})
	if err != nil || len(ignoredCursor) != 3 {
		t.Fatalf("cross-user cursor List = %+v, %v", ignoredCursor, err)
	}
	badCursor := "not-a-uuid"
	if _, err := store1.List(ctx, store.NotificationListOptions{Cursor: &badCursor}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid cursor err = %v", err)
	}
	if _, err := store1.List(ctx, store.NotificationListOptions{Limit: 51}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid limit err = %v", err)
	}

	counts, err := store1.GetNavigationCounts(ctx)
	if err != nil {
		t.Fatalf("GetNavigationCounts: %v", err)
	}
	if len(counts) != 2 || counts[0].Category != "pending" ||
		counts[0].ReadCount != 0 || counts[0].TotalCount != 1 || counts[0].UnreadCount != 1 ||
		counts[1].Category != "workspace" || counts[1].TotalCount != 2 || counts[1].UnreadCount != 2 {
		t.Fatalf("navigation counts = %+v", counts)
	}
	if count, err := store1.GetUnreadCount(ctx); err != nil || count != 3 {
		t.Fatalf("GetUnreadCount = %d, %v", count, err)
	}
	if count, err := store2.GetUnreadCount(ctx); err != nil || count != 1 {
		t.Fatalf("other GetUnreadCount = %d, %v", count, err)
	}

	*current = current.Add(time.Minute)
	updated, err := store1.MarkAsRead(ctx, []string{n2.ID})
	if err != nil || updated != 1 {
		t.Fatalf("MarkAsRead = %d, %v", updated, err)
	}
	if zero, err := store2.MarkAsRead(ctx, []string{n2.ID}); err != nil || zero != 0 {
		t.Fatalf("cross-user MarkAsRead = %d, %v", zero, err)
	}
	readTrue := true
	readRows, err := store1.List(ctx, store.NotificationListOptions{IsRead: &readTrue})
	if err != nil || len(readRows) != 1 || readRows[0].ID != n2.ID || !readRows[0].IsRead {
		t.Fatalf("List read = %+v, %v", readRows, err)
	}
	unreadOnly, err = store1.List(ctx, store.NotificationListOptions{UnreadOnly: true})
	if err != nil || len(unreadOnly) != 2 {
		t.Fatalf("List unreadOnly after mark = %+v, %v", unreadOnly, err)
	}
	if _, err := store1.MarkAsRead(ctx, []string{}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("empty MarkAsRead err = %v", err)
	}
	tooMany := make([]string, store.NotificationMaxMarkReadIDs+1)
	for i := range tooMany {
		tooMany[i] = n1.ID
	}
	if _, err := store1.MarkAsRead(ctx, tooMany); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("too many MarkAsRead err = %v", err)
	}

	*current = current.Add(time.Minute)
	if marked, err := store1.MarkAllAsRead(ctx); err != nil || marked != 2 {
		t.Fatalf("MarkAllAsRead = %d, %v", marked, err)
	}
	if count, err := store1.GetUnreadCount(ctx); err != nil || count != 0 {
		t.Fatalf("GetUnreadCount after mark all = %d, %v", count, err)
	}
	if marked, err := store1.MarkAllAsRead(ctx); err != nil || marked != 0 {
		t.Fatalf("second MarkAllAsRead = %d, %v", marked, err)
	}

	if archived, err := store2.Archive(ctx, n1.ID); err != nil || archived {
		t.Fatalf("cross-user Archive = %v, %v", archived, err)
	}
	if archived, err := store1.Archive(ctx, n1.ID); err != nil || !archived {
		t.Fatalf("Archive n1 = %v, %v", archived, err)
	}
	if archivedAll, err := store1.ArchiveAll(ctx); err != nil || archivedAll != 2 {
		t.Fatalf("ArchiveAll = %d, %v", archivedAll, err)
	}
	if archivedAll, err := store1.ArchiveAll(ctx); err != nil || archivedAll != 0 {
		t.Fatalf("second ArchiveAll = %d, %v", archivedAll, err)
	}
	if list, err := store1.List(ctx, store.NotificationListOptions{}); err != nil || len(list) != 0 {
		t.Fatalf("List after archive all = %+v, %v", list, err)
	}
	if counts, err := store1.GetNavigationCounts(ctx); err != nil || len(counts) != 0 {
		t.Fatalf("navigation counts after archive = %+v, %v", counts, err)
	}
}

func TestNotificationStoreDeliveriesAndDelete(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")
	start := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	current, clock := notificationClock(start)
	store1 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{
		UserID: "user_1", Clock: clock,
	})
	store2 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{
		UserID: "user_2", Clock: clock,
	})
	notification, created, err := store1.Create(ctx, store.NotificationCreateParams{
		Category: "budget", Type: "budget_exhausted", Title: "Budget", Content: "Limit reached",
	})
	if err != nil || !created {
		t.Fatalf("Create notification = %+v, %v, %v", notification, created, err)
	}
	otherNotification, _, err := store2.Create(ctx, store.NotificationCreateParams{
		Category: "budget", Type: "budget_exhausted", Title: "Other", Content: "Other",
	})
	if err != nil {
		t.Fatalf("Create other notification: %v", err)
	}

	sentAt := start.Add(-time.Minute)
	providerID := "resend-1"
	failed := "temporary failure"
	delivery1, err := store1.CreateDelivery(ctx, store.NotificationDeliveryCreateParams{
		NotificationID: notification.ID, Channel: "email", Status: "pending",
		ProviderMessageID: &providerID, FailedReason: &failed, SentAt: &sentAt,
	})
	if err != nil {
		t.Fatalf("CreateDelivery: %v", err)
	}
	if delivery1.ID == "" || delivery1.NotificationID != notification.ID ||
		delivery1.Channel != "email" || delivery1.Status != "pending" ||
		delivery1.ProviderMessageID == nil || *delivery1.ProviderMessageID != providerID ||
		delivery1.FailedReason == nil || *delivery1.FailedReason != failed ||
		delivery1.SentAt == nil || !delivery1.SentAt.Equal(sentAt) ||
		!delivery1.CreatedAt.Equal(start) {
		t.Fatalf("delivery1 = %+v", delivery1)
	}
	if _, err := store1.CreateDelivery(ctx, store.NotificationDeliveryCreateParams{
		NotificationID: otherNotification.ID, Channel: "email", Status: "pending",
	}); !errors.Is(err, store.ErrDataNotFound) {
		t.Fatalf("cross-user CreateDelivery err = %v", err)
	}
	if _, err := store1.CreateDelivery(ctx, store.NotificationDeliveryCreateParams{
		NotificationID: "not-a-uuid", Channel: "email", Status: "pending",
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid CreateDelivery err = %v", err)
	}

	*current = current.Add(time.Minute)
	newProvider := "resend-2"
	newSentAt := *current
	updated, err := store1.UpdateDeliveryStatus(ctx, delivery1.ID, "sent",
		store.NotificationDeliveryStatusUpdate{
			ProviderMessageID: store.SetOptional(&newProvider),
			FailedReason:      store.SetOptional[*string](nil),
			SentAt:            store.SetOptional(&newSentAt),
		})
	if err != nil || updated == nil || updated.Status != "sent" ||
		updated.ProviderMessageID == nil || *updated.ProviderMessageID != newProvider ||
		updated.FailedReason != nil || updated.SentAt == nil || !updated.SentAt.Equal(newSentAt) {
		t.Fatalf("UpdateDeliveryStatus = %+v, %v", updated, err)
	}
	failure := "provider rejected"
	updated, err = store1.UpdateDeliveryStatus(ctx, delivery1.ID, "failed",
		store.NotificationDeliveryStatusUpdate{
			ProviderMessageID: store.SetOptional[*string](nil),
			FailedReason:      store.SetOptional(&failure),
			SentAt:            store.SetOptional[*time.Time](nil),
		})
	if err != nil || updated == nil || updated.Status != "failed" ||
		updated.ProviderMessageID != nil || updated.FailedReason == nil ||
		*updated.FailedReason != failure || updated.SentAt != nil {
		t.Fatalf("clear delivery patch = %+v, %v", updated, err)
	}
	if _, err := store2.UpdateDeliveryStatus(ctx, delivery1.ID, "sent",
		store.NotificationDeliveryStatusUpdate{}); !errors.Is(err, store.ErrDataNotFound) {
		t.Fatalf("cross-user UpdateDeliveryStatus err = %v", err)
	}
	if _, err := store1.UpdateDeliveryStatus(ctx, "not-a-uuid", "sent",
		store.NotificationDeliveryStatusUpdate{}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid UpdateDeliveryStatus err = %v", err)
	}

	*current = current.Add(time.Minute)
	delivery2, err := store1.CreateDelivery(ctx, store.NotificationDeliveryCreateParams{
		NotificationID: notification.ID, Channel: "inbox", Status: "delivered",
	})
	if err != nil {
		t.Fatalf("CreateDelivery delivery2: %v", err)
	}
	deliveries, err := store1.ListDeliveries(ctx, notification.ID)
	if err != nil || len(deliveries) != 2 || deliveries[0].ID != delivery1.ID ||
		deliveries[1].ID != delivery2.ID {
		t.Fatalf("ListDeliveries = %+v, %v", deliveries, err)
	}
	if _, err := store2.ListDeliveries(ctx, notification.ID); !errors.Is(err, store.ErrDataNotFound) {
		t.Fatalf("cross-user ListDeliveries err = %v", err)
	}
	if _, err := store1.ListDeliveries(ctx, "11111111-1111-4111-8111-111111111111"); !errors.Is(err, store.ErrDataNotFound) {
		t.Fatalf("missing ListDeliveries err = %v", err)
	}

	if deleted, err := store2.Delete(ctx, notification.ID); err != nil || deleted {
		t.Fatalf("cross-user Delete = %v, %v", deleted, err)
	}
	if deleted, err := store1.Delete(ctx, notification.ID); err != nil || !deleted {
		t.Fatalf("Delete = %v, %v", deleted, err)
	}
	if deleted, err := store1.Delete(ctx, notification.ID); err != nil || deleted {
		t.Fatalf("second Delete = %v, %v", deleted, err)
	}
	var count int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM notification_deliveries WHERE notification_id = $1`, notification.ID).
		Scan(&count); err != nil || count != 0 {
		t.Fatalf("delivery cascade count = %d, %v", count, err)
	}
}

func TestNotificationStoreWorkspaceScope(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")
	insertWorkspace(t, "ws_1", "user_1")
	insertWorkspace(t, "ws_2", "user_1")
	ws1 := "ws_1"
	ws2 := "ws_2"
	personal1 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{UserID: "user_1"})
	ws1User1 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{UserID: "user_1", WorkspaceID: &ws1})
	ws1User2 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{UserID: "user_2", WorkspaceID: &ws1})
	ws2User1 := store.NewNotificationStore(testDB, store.NotificationStoreOptions{UserID: "user_1", WorkspaceID: &ws2})

	create := func(s *store.NotificationStore, title string) *store.NotificationRecord {
		t.Helper()
		rec, created, err := s.Create(ctx, store.NotificationCreateParams{
			Category: "workspace", Type: "scope", Title: title, Content: title,
		})
		if err != nil || !created {
			t.Fatalf("Create %s = %+v, %v, %v", title, rec, created, err)
		}
		return rec
	}
	personalRec := create(personal1, "personal")
	ws1Rec := create(ws1User1, "ws1")
	ws2Rec := create(ws2User1, "ws2")
	ws1OtherRec := create(ws1User2, "ws1-other")

	cases := []struct {
		name  string
		store *store.NotificationStore
		want  string
	}{
		{"personal", personal1, personalRec.ID},
		{"ws1 user1", ws1User1, ws1Rec.ID},
		{"ws1 user2", ws1User2, ws1OtherRec.ID},
		{"ws2 user1", ws2User1, ws2Rec.ID},
	}
	for _, tc := range cases {
		items, err := tc.store.List(ctx, store.NotificationListOptions{})
		if err != nil || len(items) != 1 || items[0].ID != tc.want {
			t.Fatalf("%s List = %+v, %v (want %s)", tc.name, items, err, tc.want)
		}
	}
	if count, err := ws1User1.GetUnreadCount(ctx); err != nil || count != 1 {
		t.Fatalf("ws1 unread count = %d, %v", count, err)
	}
	if marked, err := ws1User1.MarkAllAsRead(ctx); err != nil || marked != 1 {
		t.Fatalf("ws1 MarkAllAsRead = %d, %v", marked, err)
	}
	if count, err := ws1User2.GetUnreadCount(ctx); err != nil || count != 1 {
		t.Fatalf("ws1 user2 unread count after user1 mark = %d, %v", count, err)
	}
}
