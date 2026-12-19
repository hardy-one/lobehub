package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

const (
	inboxSourceOne   = "22222222-2222-2222-2222-222222222221"
	inboxSourceTwo   = "22222222-2222-2222-2222-222222222222"
	inboxSourceThree = "22222222-2222-2222-2222-222222222223"
	inboxAccountOne  = "33333333-3333-3333-3333-333333333331"
)

func TestAgentInboxStoreLifecyclePaginationAndFilters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_alice_personal", "alice", nil, "private")
	insertAgent(t, "agt_bob_personal", "bob", nil, "private")
	insertAgentAccount(t, inboxAccountOne, "agt_alice_personal", "alice", nil)
	insertTopic(t, "tpc_inbox_one", "alice", "agt_alice_personal", nil)
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewAgentInboxStore(pgtest.DB, store.AgentInboxStoreOptions{
		UserID: "alice", Clock: now,
	})
	bob := store.NewAgentInboxStore(pgtest.DB, store.AgentInboxStoreOptions{
		UserID: "bob", Clock: now,
	})

	base := clock
	first, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_alice_personal", SourceType: "mail", SourceID: inboxSourceOne,
		Sender: "billing@example.com", Title: strPtr("Invoice 1"),
		Preview: strPtr("Your invoice is ready"), ThreadKey: strPtr("thread-a"),
		ReceivedAt: base.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	if first.UserID != "alice" || first.WorkspaceID != nil ||
		first.SourceID != inboxSourceOne || first.Sender != "billing@example.com" ||
		first.Title == nil || *first.Title != "Invoice 1" ||
		first.ReadAt != nil || first.WakeClaimedAt != nil ||
		len(first.WaitConsumedBy) != 0 || !first.CreatedAt.Equal(clock) {
		t.Fatalf("first inbox row = %#v", first)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_alice_personal", SourceType: "mail", SourceID: inboxSourceOne,
		Sender: "duplicate@example.com", ReceivedAt: base.Add(time.Second),
	}); !errors.Is(err, store.ErrInboxSourceConflict) {
		t.Fatalf("duplicate source err = %v", err)
	}
	second, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_alice_personal", SourceType: "mail", SourceID: inboxSourceTwo,
		AccountID: strPtr(inboxAccountOne), Sender: "alerts@example.com",
		Title: strPtr("Alert"), Preview: strPtr("CPU high"), ThreadKey: strPtr("thread-b"),
		ReceivedAt: base.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	third, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_alice_personal", SourceType: "mail", SourceID: inboxSourceThree,
		Sender: "billing@example.com", Title: strPtr("Invoice 2"),
		Preview: strPtr("Second invoice"), ThreadKey: strPtr("thread-a"),
		ReceivedAt: base.Add(3 * time.Second),
	})
	if err != nil {
		t.Fatalf("Create third: %v", err)
	}

	if _, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_alice_personal", SourceType: "mail",
		SourceID: "44444444-4444-4444-4444-444444444441", Sender: "x@example.com",
		ReceivedAt: base, AccountID: strPtr("44444444-4444-4444-4444-444444444442"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing account err = %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_alice_personal", SourceType: "mail",
		SourceID: "44444444-4444-4444-4444-444444444443", Sender: "x@example.com",
		ReceivedAt: base, TopicID: strPtr("tpc_missing"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing topic err = %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_bob_personal", SourceType: "mail",
		SourceID: "44444444-4444-4444-4444-444444444444", Sender: "x@example.com",
		ReceivedAt: base,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign agent err = %v", err)
	}
	if _, err := bob.GetByID(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v", err)
	}
	if _, err := bob.List(ctx, store.ListAgentInboxMessagesParams{
		AgentID: strPtr("agt_alice_personal"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob List foreign agent err = %v", err)
	}
	if items, err := bob.List(ctx, store.ListAgentInboxMessagesParams{}); err != nil || len(items) != 0 {
		t.Fatalf("bob List = %v, %v", items, err)
	}

	// Pagination: newest-first keyset using (received_at, id).
	page, err := alice.List(ctx, store.ListAgentInboxMessagesParams{Limit: 2})
	if err != nil || len(page) != 2 || page[0].ID != third.ID || page[1].ID != second.ID {
		t.Fatalf("first page = %v, %v", page, err)
	}
	nextPage, err := alice.List(ctx, store.ListAgentInboxMessagesParams{
		Limit:  2,
		Before: &store.AgentInboxCursor{ID: page[1].ID, ReceivedAt: page[1].ReceivedAt},
	})
	if err != nil || len(nextPage) != 1 || nextPage[0].ID != first.ID {
		t.Fatalf("second page = %v, %v", nextPage, err)
	}

	cases := []struct {
		name   string
		params store.ListAgentInboxMessagesParams
		want   []string
	}{
		{"agent filter", store.ListAgentInboxMessagesParams{AgentID: strPtr("agt_alice_personal")}, []string{third.ID, second.ID, first.ID}},
		{"account filter", store.ListAgentInboxMessagesParams{AccountID: strPtr(inboxAccountOne)}, []string{second.ID}},
		{"thread filter", store.ListAgentInboxMessagesParams{ThreadKey: strPtr("thread-a")}, []string{third.ID, first.ID}},
		{"from contains", store.ListAgentInboxMessagesParams{FromContains: strPtr("billing")}, []string{third.ID, first.ID}},
		{"subject contains", store.ListAgentInboxMessagesParams{SubjectContains: strPtr("Invoice")}, []string{third.ID, first.ID}},
		{"query contains preview", store.ListAgentInboxMessagesParams{QueryContains: strPtr("CPU")}, []string{second.ID}},
		{"unread only", store.ListAgentInboxMessagesParams{UnreadOnly: true}, []string{third.ID, second.ID, first.ID}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, err := alice.List(ctx, tc.params)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if len(items) != len(tc.want) {
				t.Fatalf("len = %d, want %d", len(items), len(tc.want))
			}
			for i, id := range tc.want {
				if items[i].ID != id {
					t.Fatalf("item[%d] = %s, want %s", i, items[i].ID, id)
				}
			}
		})
	}
	after := base.Add(2 * time.Second)
	before := base.Add(3 * time.Second)
	window, err := alice.List(ctx, store.ListAgentInboxMessagesParams{
		ReceivedAfter: &after, ReceivedBefore: &before,
	})
	if err != nil || len(window) != 1 || window[0].ID != second.ID {
		t.Fatalf("received window = %v, %v", window, err)
	}

	clock = clock.Add(time.Minute)
	updated, err := alice.Update(ctx, first.ID, store.AgentInboxMessageUpdate{
		Title:     store.SetOptional(strPtr("Invoice 1 revised")),
		Preview:   store.ClearOptional[*string](),
		ThreadKey: store.ClearOptional[*string](),
		TopicID:   store.SetOptional(strPtr("tpc_inbox_one")),
		ReadAt:    store.SetOptional(&clock),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title == nil || *updated.Title != "Invoice 1 revised" ||
		updated.Preview != nil || updated.ThreadKey != nil ||
		updated.TopicID == nil || *updated.TopicID != "tpc_inbox_one" ||
		updated.ReadAt == nil || !updated.ReadAt.Equal(clock) ||
		!updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated inbox row = %#v", updated)
	}
	if _, err := alice.Update(ctx, first.ID, store.AgentInboxMessageUpdate{
		TopicID: store.SetOptional(strPtr("tpc_missing")),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("invalid topic update err = %v", err)
	}
	if _, err := alice.Update(ctx, first.ID, store.AgentInboxMessageUpdate{
		ReadAt: store.ClearOptional[*time.Time](),
	}); err != nil {
		t.Fatalf("clear read_at: %v", err)
	}
	if count, err := alice.CountUnread(ctx, "agt_alice_personal", nil); err != nil || count != 3 {
		t.Fatalf("CountUnread = %d, %v", count, err)
	}
	if count, err := alice.MarkRead(ctx, []string{first.ID, second.ID, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}); err != nil || count != 2 {
		t.Fatalf("MarkRead = %d, %v", count, err)
	}
	if _, err := alice.MarkRead(ctx, []string{"not-a-uuid"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("MarkRead invalid id err = %v", err)
	}
	if count, err := alice.CountUnread(ctx, "agt_alice_personal", nil); err != nil || count != 1 {
		t.Fatalf("CountUnread after MarkRead = %d, %v", count, err)
	}
	if count, err := alice.CountUnread(ctx, "agt_alice_personal", strPtr(inboxAccountOne)); err != nil || count != 0 {
		t.Fatalf("CountUnread account = %d, %v", count, err)
	}
	if count, err := alice.MarkAllRead(ctx, "agt_alice_personal", nil); err != nil || count != 1 {
		t.Fatalf("MarkAllRead = %d, %v", count, err)
	}
	if count, err := alice.CountUnread(ctx, "agt_alice_personal", nil); err != nil || count != 0 {
		t.Fatalf("CountUnread after MarkAllRead = %d, %v", count, err)
	}

	if err := alice.Delete(ctx, first.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := alice.Delete(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete err = %v", err)
	}
	if _, err := store.NewAgentInboxStore(nil, store.AgentInboxStoreOptions{
		UserID: "alice",
	}).List(ctx, store.ListAgentInboxMessagesParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestAgentInboxStoreWorkspaceVisibility(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_private", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_ws_other", "alice", strPtr(wsTwo), "public")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewAgentInboxStore(pgtest.DB, store.AgentInboxStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bob := store.NewAgentInboxStore(pgtest.DB, store.AgentInboxStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	aliceOther := store.NewAgentInboxStore(pgtest.DB, store.AgentInboxStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: now,
	})

	publicRow, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_ws_public", SourceType: "mail", SourceID: inboxSourceOne,
		Sender: "shared@example.com", Title: strPtr("Shared"), ReceivedAt: clock,
	})
	if err != nil {
		t.Fatalf("alice Create public: %v", err)
	}
	privateRow, err := alice.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_ws_private", SourceType: "mail", SourceID: inboxSourceTwo,
		Sender: "private@example.com", Title: strPtr("Private"), ReceivedAt: clock,
	})
	if err != nil {
		t.Fatalf("alice Create private: %v", err)
	}
	if item, err := bob.GetByID(ctx, publicRow.ID); err != nil || item.ID != publicRow.ID {
		t.Fatalf("bob GetByID public = %#v, %v", item, err)
	}
	if _, err := bob.GetByID(ctx, privateRow.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID private err = %v", err)
	}
	items, err := bob.List(ctx, store.ListAgentInboxMessagesParams{})
	if err != nil || len(items) != 1 || items[0].ID != publicRow.ID {
		t.Fatalf("bob List = %v, %v", items, err)
	}
	if _, err := bob.List(ctx, store.ListAgentInboxMessagesParams{
		AgentID: strPtr("agt_ws_private"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob List private agent err = %v", err)
	}
	if _, err := bob.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_ws_private", SourceType: "mail",
		SourceID: "55555555-5555-5555-5555-555555555551",
		Sender:   "bob@example.com", ReceivedAt: clock,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob Create private err = %v", err)
	}
	if _, err := bob.CountUnread(ctx, "agt_ws_private", nil); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob CountUnread private err = %v", err)
	}
	if items, err := aliceOther.List(ctx, store.ListAgentInboxMessagesParams{}); err != nil || len(items) != 0 {
		t.Fatalf("other workspace List = %v, %v", items, err)
	}
	// Bob can deliver to the shared public agent.
	bobRow, err := bob.Create(ctx, store.CreateAgentInboxMessageInput{
		AgentID: "agt_ws_public", SourceType: "mail", SourceID: inboxSourceThree,
		Sender: "bob@example.com", ReceivedAt: clock.Add(time.Second),
	})
	if err != nil || bobRow.UserID != "bob" {
		t.Fatalf("bob Create public = %#v, %v", bobRow, err)
	}
	if items, err := bob.List(ctx, store.ListAgentInboxMessagesParams{}); err != nil || len(items) != 2 {
		t.Fatalf("bob List after create = %v, %v", items, err)
	}
}
