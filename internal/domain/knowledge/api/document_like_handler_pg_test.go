package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func TestDocumentLikeServicePG(t *testing.T) {
	resetSocialDB(t)
	for _, user := range [][4]string{
		{"alice", "alice_u", "Alice", "alice.png"},
		{"bob", "bob_u", "Bob", "bob.png"},
		{"dave", "dave_u", "Dave", "dave.png"},
		{"carol", "carol_u", "Carol", "carol.png"},
	} {
		socialInsertUser(t, user[0], user[1], user[2], user[3])
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	socialInsertMember(t, "ws1", "alice", "owner")
	socialInsertMember(t, "ws1", "bob", "member")
	socialInsertMember(t, "ws1", "dave", "viewer")
	socialInsertMember(t, "ws2", "carol", "owner")

	insertDocumentRow(t, documentRowSeed{
		ID: "doc_pub", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Public",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_priv_bob", UserID: "bob", WorkspaceID: "ws1", Visibility: "private",
		FileType: "custom/document", Title: "Bob Private",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws2", UserID: "carol", WorkspaceID: "ws2", Visibility: "public",
		FileType: "custom/document", Title: "WS2",
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_trashed", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Trashed", IsDeleted: &trashed,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_agentshare", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Agent share",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
		}},
	})

	now := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	opts := []api.SocialOption{api.WithSocialClock(clock)}
	alice := startSocialServer(t, testDB, browserActor(t, "alice", "ws1"), opts...)
	bob := startSocialServer(t, testDB, browserActor(t, "bob", "ws1"), opts...)
	dave := startSocialServer(t, testDB, browserActor(t, "dave", "ws1"), opts...)
	carol := startSocialServer(t, testDB, browserActor(t, "carol", "ws2"), opts...)
	eve := startSocialServer(t, testDB, browserActor(t, "eve", "ws1"), opts...)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	likeAlice, err := alice.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_pub"}))
	if err != nil {
		t.Fatalf("alice like: %v", err)
	}
	summary := likeAlice.Msg.GetSummary()
	if !likeAlice.Msg.GetCreated() || summary == nil || summary.GetTotal() != 1 ||
		!summary.GetLiked() || len(summary.GetLikers()) != 1 {
		t.Fatalf("alice like response = %+v", likeAlice.Msg)
	}
	liker := summary.GetLikers()[0]
	if liker.GetId() != "alice" || liker.GetUsername() != "alice_u" ||
		liker.GetFullName() != "Alice" || liker.GetAvatar() != "alice.png" {
		t.Fatalf("alice liker = %+v", liker)
	}
	dupAlice, err := alice.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_pub"}))
	if err != nil || dupAlice.Msg.GetCreated() || dupAlice.Msg.GetSummary().GetTotal() != 1 ||
		!dupAlice.Msg.GetSummary().GetLiked() {
		t.Fatalf("duplicate alice like = (%+v, %v)", dupAlice.Msg, err)
	}

	now = now.Add(time.Minute)
	likeBob, err := bob.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_pub"}))
	if err != nil || !likeBob.Msg.GetCreated() || likeBob.Msg.GetSummary().GetTotal() != 2 ||
		!likeBob.Msg.GetSummary().GetLiked() || len(likeBob.Msg.GetSummary().GetLikers()) != 2 ||
		likeBob.Msg.GetSummary().GetLikers()[0].GetId() != "bob" ||
		likeBob.Msg.GetSummary().GetLikers()[1].GetId() != "alice" {
		t.Fatalf("bob like = (%+v, %v)", likeBob.Msg, err)
	}
	aliceSummary, err := alice.likes.Summary(ctx, connect.NewRequest(&knowledgev1.SummaryRequest{DocumentId: "doc_pub"}))
	if err != nil || aliceSummary.Msg.GetSummary().GetTotal() != 2 ||
		!aliceSummary.Msg.GetSummary().GetLiked() ||
		len(aliceSummary.Msg.GetSummary().GetLikers()) != 2 {
		t.Fatalf("alice summary = (%+v, %v)", aliceSummary.Msg, err)
	}
	unlikeBob, err := bob.likes.Unlike(ctx, connect.NewRequest(&knowledgev1.UnlikeRequest{DocumentId: "doc_pub"}))
	if err != nil || !unlikeBob.Msg.GetRemoved() || unlikeBob.Msg.GetSummary().GetTotal() != 1 ||
		unlikeBob.Msg.GetSummary().GetLiked() || len(unlikeBob.Msg.GetSummary().GetLikers()) != 1 ||
		unlikeBob.Msg.GetSummary().GetLikers()[0].GetId() != "alice" {
		t.Fatalf("bob unlike = (%+v, %v)", unlikeBob.Msg, err)
	}
	unlikeBobAgain, err := bob.likes.Unlike(ctx, connect.NewRequest(&knowledgev1.UnlikeRequest{DocumentId: "doc_pub"}))
	if err != nil || unlikeBobAgain.Msg.GetRemoved() || unlikeBobAgain.Msg.GetSummary().GetTotal() != 1 {
		t.Fatalf("bob unlike again = (%+v, %v)", unlikeBobAgain.Msg, err)
	}

	now = now.Add(time.Minute)
	likeDave, err := dave.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_pub"}))
	if err != nil || !likeDave.Msg.GetCreated() || likeDave.Msg.GetSummary().GetTotal() != 2 {
		t.Fatalf("viewer like = (%+v, %v)", likeDave.Msg, err)
	}
	unlikeAlice, err := alice.likes.Unlike(ctx, connect.NewRequest(&knowledgev1.UnlikeRequest{DocumentId: "doc_pub"}))
	if err != nil || !unlikeAlice.Msg.GetRemoved() || unlikeAlice.Msg.GetSummary().GetTotal() != 1 ||
		unlikeAlice.Msg.GetSummary().GetLiked() {
		t.Fatalf("alice unlike = (%+v, %v)", unlikeAlice.Msg, err)
	}
	bobSummary, err := bob.likes.Summary(ctx, connect.NewRequest(&knowledgev1.SummaryRequest{DocumentId: "doc_pub"}))
	if err != nil || bobSummary.Msg.GetSummary().GetTotal() != 1 ||
		bobSummary.Msg.GetSummary().GetLiked() ||
		bobSummary.Msg.GetSummary().GetLikers()[0].GetId() != "dave" {
		t.Fatalf("bob summary = (%+v, %v)", bobSummary.Msg, err)
	}

	// Access and scope isolation.
	_, err = eve.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this document")
	_, err = alice.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_priv_bob"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this document")
	if resp, err := bob.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_priv_bob"})); err != nil ||
		!resp.Msg.GetCreated() || resp.Msg.GetSummary().GetTotal() != 1 {
		t.Fatalf("bob like own private doc = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := carol.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc_ws2"})); err != nil ||
		resp.Msg.GetSummary().GetTotal() != 1 {
		t.Fatalf("carol like own workspace doc = (%+v, %v)", resp.Msg, err)
	}
	for _, docID := range []string{"missing", "doc_ws2", "doc_trashed", "doc_agentshare"} {
		_, err = alice.likes.Summary(ctx, connect.NewRequest(&knowledgev1.SummaryRequest{DocumentId: docID}))
		requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	}
}
