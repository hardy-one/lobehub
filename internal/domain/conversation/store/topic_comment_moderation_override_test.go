package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTopicCommentStoreModerationOverride(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")
	insertWorkspaceMember(t, "ws1", "carol")
	insertTopicRow(t, topicFixture{
		ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false),
		WorkspaceID: ptr("ws1"), Visibility: ptr("public"),
	})

	clock := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	ctx := testContext(t)
	ws := ptr("ws1")
	alice := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "alice", WorkspaceID: ws, Clock: func() time.Time { return clock },
	})
	bob := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "bob", WorkspaceID: ws, Clock: func() time.Time { return clock },
	})
	carol := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "carol", WorkspaceID: ws, Clock: func() time.Time { return clock },
	})

	created, err := bob.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "bob-1", Content: "bob text",
	})
	if err != nil {
		t.Fatalf("bob create: %v", err)
	}
	commentID := created.Comment.ID

	moderated, err := alice.ModerateRemove(ctx, commentID)
	if err != nil || moderated == nil || moderated.ModeratedByUserID == nil ||
		*moderated.ModeratedByUserID != "alice" {
		t.Fatalf("ModerateRemove = %#v, %v", moderated, err)
	}
	// The recorded-moderator path stays strict for other members.
	if restored, err := carol.RestoreModerated(ctx, commentID); err != nil || restored != nil {
		t.Fatalf("carol RestoreModerated = %#v, %v", restored, err)
	}
	if restored, err := carol.RestoreModeratedWithOverride(ctx, commentID, false); err != nil || restored != nil {
		t.Fatalf("carol override=false = %#v, %v", restored, err)
	}
	restored, err := carol.RestoreModeratedWithOverride(ctx, commentID, true)
	if err != nil || restored == nil || restored.ModeratedAt != nil ||
		restored.Content != "bob text" {
		t.Fatalf("carol override=true = %#v, %v", restored, err)
	}

	// Expired windows still fail even with the override.
	if _, err := alice.ModerateRemove(ctx, commentID); err != nil {
		t.Fatalf("ModerateRemove again: %v", err)
	}
	clock = clock.Add(store.TopicCommentModerationRecovery + time.Second)
	if restored, err := carol.RestoreModeratedWithOverride(ctx, commentID, true); !errors.Is(err, store.ErrModerationExpired) || restored != nil {
		t.Fatalf("expired override restore = %#v, %v", restored, err)
	}
	// Invalidated moderation row remains invisible to the normal read predicate.
	if rec, err := carol.FindByID(ctx, commentID, store.TopicCommentReadOptions{}); err != nil || rec != nil {
		t.Fatalf("carol normal read moderated = %#v, %v", rec, err)
	}
	if rec, err := carol.FindByID(ctx, commentID, store.TopicCommentReadOptions{IncludeAllModerated: true}); err != nil || rec == nil {
		t.Fatalf("carol include-all read moderated = %#v, %v", rec, err)
	}
}
