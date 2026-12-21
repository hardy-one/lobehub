package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestMessageStoreCompressionGroupLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice"})
	insertTopicRow(t, topicFixture{ID: "tpc_b", UserID: "bob"})
	ctx := testContext(t)
	fixed := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	alice := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice", Clock: fixedClock(fixed)})
	bob := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "bob", Clock: fixedClock(fixed)})

	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	ids := []string{"msg_u1", "msg_a1", "msg_u2", "msg_a2"}
	roles := []string{"user", "assistant", "user", "assistant"}
	for index, id := range ids {
		at := base.Add(time.Duration(index) * time.Minute)
		if _, err := alice.Create(ctx, store.CreateMessageInput{
			ID: id, Role: roles[index], Content: ptr(id), TopicID: ptr("tpc_a"),
			CreatedAt: &at, UpdatedAt: &at,
		}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	created, err := alice.CreateCompressionGroup(ctx, "tpc_a", nil, []string{"msg_u1", "msg_a1"}, nil)
	if err != nil || created == nil || created.MessageGroupID == "" || created.Group == nil {
		t.Fatalf("CreateCompressionGroup = %#v, %v", created, err)
	}
	if created.Group.Type == nil || *created.Group.Type != "compression" {
		t.Fatalf("group = %#v", created.Group)
	}
	if len(created.MessagesToSummarize) != 2 || created.MessagesToSummarize[0].MessageGroupID == nil ||
		*created.MessagesToSummarize[0].MessageGroupID != created.MessageGroupID {
		t.Fatalf("summarize = %#v", created.MessagesToSummarize)
	}
	if created.Group.CreatedAt.Equal(base.Add(time.Minute)) == false {
		t.Fatalf("group createdAt = %v", created.Group.CreatedAt)
	}
	if _, err := bob.CreateCompressionGroup(ctx, "tpc_a", nil, []string{"msg_u2"}, nil); !errors.Is(err, store.ErrMessageGroupScope) {
		t.Fatalf("bob create compression err = %v", err)
	}
	members, nextUntil, err := alice.GetCompressedGroupMembers(ctx, created.MessageGroupID, "tpc_a", "msg_a1", 1)
	if err != nil || len(members) != 1 || members[0].ID != "msg_a1" || nextUntil == nil || *nextUntil != "msg_u1" {
		t.Fatalf("GetCompressedGroupMembers = %#v next=%v err=%v", members, nextUntil, err)
	}
	if bobMembers, _, err := bob.GetCompressedGroupMembers(ctx, created.MessageGroupID, "tpc_a", "msg_a1", 1); err != nil || len(bobMembers) != 0 {
		t.Fatalf("bob members = %#v, %v", bobMembers, err)
	}
	created2, err := alice.CreateCompressionGroup(ctx, "tpc_a", nil, []string{"msg_u2", "msg_a2"}, []string{created.MessageGroupID})
	if err != nil || created2.ExistingSummary == nil || *created2.ExistingSummary != "..." {
		t.Fatalf("CreateCompressionGroup source = %#v, %v", created2, err)
	}
	finalized, err := alice.FinalizeCompression(ctx, "tpc_a", nil, created2.MessageGroupID, "summary", []string{created.MessageGroupID})
	if err != nil || finalized.Group.Content == nil || *finalized.Group.Content != "summary" {
		t.Fatalf("FinalizeCompression = %#v, %v", finalized, err)
	}
	if old, err := alice.MessageGroupByID(ctx, created.MessageGroupID); err != nil || old != nil {
		t.Fatalf("old source group should be superseded: %#v, %v", old, err)
	}
	if err := bob.CancelCompression(ctx, "tpc_a", nil, created2.MessageGroupID); !errors.Is(err, store.ErrMessageGroupNotFound) {
		t.Fatalf("bob cancel err = %v", err)
	}
	if err := alice.CancelCompression(ctx, "tpc_a", nil, created2.MessageGroupID); err != nil {
		t.Fatalf("CancelCompression: %v", err)
	}
	if _, err := alice.MessageGroupByID(ctx, created2.MessageGroupID); err != nil {
		t.Fatalf("group lookup after cancel: %v", err)
	}
	rows, err := alice.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), PageSize: 10})
	if err != nil || len(rows.Items) != 4 {
		t.Fatalf("query after cancel = %#v, %v", rows, err)
	}
}
