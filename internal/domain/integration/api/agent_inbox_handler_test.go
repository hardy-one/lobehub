package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func TestAgentInboxHandlerLifecyclePaginationAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertAgent(t, "agt_alice_personal", "alice", nil, "private")
	insertAgent(t, "agt_bob_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_private", "alice", strPtr(wsOne), "private")
	insertAgentAccount(t, "33333333-3333-3333-3333-333333333339", "agt_alice_personal", "alice", nil)
	insertTopic(t, "tpc_api_inbox", "alice", "agt_alice_personal", nil)

	const (
		sourceOne   = "22222222-2222-2222-2222-222222222231"
		sourceTwo   = "22222222-2222-2222-2222-222222222232"
		sourceThree = "22222222-2222-2222-2222-222222222233"
		sourceFour  = "22222222-2222-2222-2222-222222222234"
		sourceFive  = "22222222-2222-2222-2222-222222222235"
		accountOne  = "33333333-3333-3333-3333-333333333339"
		missingID   = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	)

	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clockNow })}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)

	base := clockNow
	first, err := alice.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId:    "agt_alice_personal",
			SourceType: "mail",
			SourceId:   sourceOne,
			Sender:     "billing@example.com",
			Title:      strPtr("Invoice 1"),
			Preview:    strPtr("Your invoice is ready"),
			ThreadKey:  strPtr("thread-a"),
			ReceivedAt: timestamppb.New(base.Add(time.Second)),
		}),
	)
	if err != nil {
		t.Fatalf("DeliverInboxMessage first: %v", err)
	}
	firstMessage := first.Msg.GetMessage()
	if !first.Msg.GetCreated() || firstMessage.GetUserId() != "alice" ||
		firstMessage.WorkspaceId != nil || firstMessage.GetAgentId() != "agt_alice_personal" ||
		firstMessage.GetSourceType() != "mail" || firstMessage.GetSourceId() != sourceOne ||
		firstMessage.GetSender() != "billing@example.com" ||
		firstMessage.GetTitle() != "Invoice 1" || firstMessage.GetReadAt() != nil ||
		len(firstMessage.GetWaitConsumedBy()) != 0 {
		t.Fatalf("first inbox message = %#v", firstMessage)
	}
	duplicate, err := alice.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId:    "agt_alice_personal",
			SourceType: "mail",
			SourceId:   sourceOne,
			Sender:     "duplicate@example.com",
			ReceivedAt: timestamppb.New(base),
		}),
	)
	if err != nil || duplicate.Msg.GetCreated() ||
		duplicate.Msg.GetMessage().GetId() != firstMessage.GetId() {
		t.Fatalf("duplicate delivery = %v, %v", duplicate, err)
	}
	_, err = bob.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId:    "agt_bob_personal",
			SourceType: "mail",
			SourceId:   sourceOne,
			Sender:     "bob@example.com",
			ReceivedAt: timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodeAlreadyExists)

	second, err := alice.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId:    "agt_alice_personal",
			AccountId:  strPtr(accountOne),
			SourceType: "mail",
			SourceId:   sourceTwo,
			Sender:     "alerts@example.com",
			Title:      strPtr("Alert"),
			Preview:    strPtr("CPU high"),
			ThreadKey:  strPtr("thread-b"),
			ReceivedAt: timestamppb.New(base.Add(2 * time.Second)),
		}),
	)
	if err != nil {
		t.Fatalf("DeliverInboxMessage second: %v", err)
	}
	third, err := alice.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId:    "agt_alice_personal",
			SourceType: "mail",
			SourceId:   sourceThree,
			Sender:     "billing@example.com",
			Title:      strPtr("Invoice 2"),
			Preview:    strPtr("Second invoice"),
			ThreadKey:  strPtr("thread-a"),
			ReceivedAt: timestamppb.New(base.Add(3 * time.Second)),
		}),
	)
	if err != nil {
		t.Fatalf("DeliverInboxMessage third: %v", err)
	}

	// Cross-user isolation.
	_, err = bob.agentInbox.GetInboxMessage(
		ctx, connect.NewRequest(&integrationv1.GetInboxMessageRequest{Id: firstMessage.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobList, err := bob.agentInbox.ListInboxMessages(
		ctx, connect.NewRequest(&integrationv1.ListInboxMessagesRequest{}),
	)
	if err != nil || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob ListInboxMessages = %v, %v", bobList, err)
	}
	_, err = bob.agentInbox.ListInboxMessages(
		ctx,
		connect.NewRequest(&integrationv1.ListInboxMessagesRequest{
			AgentId: strPtr("agt_alice_personal"),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	// Keyset pagination.
	pageOne, err := alice.agentInbox.ListInboxMessages(
		ctx, connect.NewRequest(&integrationv1.ListInboxMessagesRequest{Limit: int32Ptr(2)}),
	)
	if err != nil || len(pageOne.Msg.GetItems()) != 2 ||
		pageOne.Msg.GetItems()[0].GetId() != third.Msg.GetMessage().GetId() ||
		pageOne.Msg.GetItems()[1].GetId() != second.Msg.GetMessage().GetId() ||
		pageOne.Msg.GetNextCursor() == nil ||
		pageOne.Msg.GetNextCursor().GetId() != second.Msg.GetMessage().GetId() {
		t.Fatalf("page one = %v, %v", pageOne, err)
	}
	pageTwo, err := alice.agentInbox.ListInboxMessages(
		ctx,
		connect.NewRequest(&integrationv1.ListInboxMessagesRequest{
			Limit:  int32Ptr(2),
			Before: pageOne.Msg.GetNextCursor(),
		}),
	)
	if err != nil || len(pageTwo.Msg.GetItems()) != 1 ||
		pageTwo.Msg.GetItems()[0].GetId() != firstMessage.GetId() ||
		pageTwo.Msg.GetNextCursor() != nil {
		t.Fatalf("page two = %v, %v", pageTwo, err)
	}
	_, err = alice.agentInbox.ListInboxMessages(
		ctx, connect.NewRequest(&integrationv1.ListInboxMessagesRequest{Limit: int32Ptr(101)}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.agentInbox.ListInboxMessages(
		ctx,
		connect.NewRequest(&integrationv1.ListInboxMessagesRequest{
			Before: &integrationv1.InboxCursor{Id: firstMessage.GetId()},
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	filterCases := []struct {
		name string
		req  *integrationv1.ListInboxMessagesRequest
		want []string
	}{
		{
			"agent",
			&integrationv1.ListInboxMessagesRequest{AgentId: strPtr("agt_alice_personal")},
			[]string{third.Msg.GetMessage().GetId(), second.Msg.GetMessage().GetId(), firstMessage.GetId()},
		},
		{
			"account",
			&integrationv1.ListInboxMessagesRequest{AccountId: strPtr(accountOne)},
			[]string{second.Msg.GetMessage().GetId()},
		},
		{
			"thread",
			&integrationv1.ListInboxMessagesRequest{ThreadKey: strPtr("thread-a")},
			[]string{third.Msg.GetMessage().GetId(), firstMessage.GetId()},
		},
		{
			"from",
			&integrationv1.ListInboxMessagesRequest{FromContains: strPtr("billing")},
			[]string{third.Msg.GetMessage().GetId(), firstMessage.GetId()},
		},
		{
			"subject",
			&integrationv1.ListInboxMessagesRequest{SubjectContains: strPtr("Invoice")},
			[]string{third.Msg.GetMessage().GetId(), firstMessage.GetId()},
		},
		{
			"query preview",
			&integrationv1.ListInboxMessagesRequest{QueryContains: strPtr("CPU")},
			[]string{second.Msg.GetMessage().GetId()},
		},
		{
			"unread",
			&integrationv1.ListInboxMessagesRequest{UnreadOnly: true},
			[]string{third.Msg.GetMessage().GetId(), second.Msg.GetMessage().GetId(), firstMessage.GetId()},
		},
		{
			"received window",
			&integrationv1.ListInboxMessagesRequest{
				ReceivedAfter:  timestamppb.New(base.Add(2 * time.Second)),
				ReceivedBefore: timestamppb.New(base.Add(3 * time.Second)),
			},
			[]string{second.Msg.GetMessage().GetId()},
		},
	}
	for _, tc := range filterCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := alice.agentInbox.ListInboxMessages(ctx, connect.NewRequest(tc.req))
			if err != nil {
				t.Fatalf("ListInboxMessages: %v", err)
			}
			if len(resp.Msg.GetItems()) != len(tc.want) {
				t.Fatalf("len = %d, want %d", len(resp.Msg.GetItems()), len(tc.want))
			}
			for i, id := range tc.want {
				if resp.Msg.GetItems()[i].GetId() != id {
					t.Fatalf("item[%d] = %s, want %s", i, resp.Msg.GetItems()[i].GetId(), id)
				}
			}
		})
	}

	clockNow = clockNow.Add(time.Minute)
	updated, err := alice.agentInbox.UpdateInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.UpdateInboxMessageRequest{
			Id:        firstMessage.GetId(),
			Title:     &integrationv1.NullableString{Value: strPtr("Invoice 1 updated")},
			Preview:   &integrationv1.NullableString{},
			ThreadKey: &integrationv1.NullableString{},
			TopicId:   &integrationv1.NullableString{Value: strPtr("tpc_api_inbox")},
			ReadAt:    &integrationv1.NullableTimestamp{Value: timestamppb.New(clockNow)},
		}),
	)
	if err != nil {
		t.Fatalf("UpdateInboxMessage: %v", err)
	}
	updatedMessage := updated.Msg.GetMessage()
	if updatedMessage.GetTitle() != "Invoice 1 updated" || updatedMessage.Preview != nil ||
		updatedMessage.ThreadKey != nil || updatedMessage.GetTopicId() != "tpc_api_inbox" ||
		updatedMessage.GetReadAt() == nil ||
		!updatedMessage.GetReadAt().AsTime().Equal(clockNow) ||
		!updatedMessage.GetUpdatedAt().AsTime().Equal(clockNow) {
		t.Fatalf("updated message = %#v", updatedMessage)
	}
	_, err = alice.agentInbox.UpdateInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.UpdateInboxMessageRequest{
			Id:      firstMessage.GetId(),
			TopicId: &integrationv1.NullableString{Value: strPtr("tpc_missing")},
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.agentInbox.UpdateInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.UpdateInboxMessageRequest{
			Id:    firstMessage.GetId(),
			Title: &integrationv1.NullableString{Value: strPtr("hijack")},
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	marked, err := alice.agentInbox.MarkInboxMessagesRead(
		ctx,
		connect.NewRequest(&integrationv1.MarkInboxMessagesReadRequest{
			Ids: []string{firstMessage.GetId(), second.Msg.GetMessage().GetId(), missingID},
		}),
	)
	if err != nil || marked.Msg.GetCount() != 2 {
		t.Fatalf("MarkInboxMessagesRead = %v, %v", marked, err)
	}
	_, err = alice.agentInbox.MarkInboxMessagesRead(
		ctx, connect.NewRequest(&integrationv1.MarkInboxMessagesReadRequest{}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	tooMany := make([]string, 201)
	for i := range tooMany {
		tooMany[i] = firstMessage.GetId()
	}
	_, err = alice.agentInbox.MarkInboxMessagesRead(
		ctx, connect.NewRequest(&integrationv1.MarkInboxMessagesReadRequest{Ids: tooMany}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	unread, err := alice.agentInbox.CountUnreadInboxMessages(
		ctx,
		connect.NewRequest(&integrationv1.CountUnreadInboxMessagesRequest{
			AgentId: "agt_alice_personal",
		}),
	)
	if err != nil || unread.Msg.GetUnreadCount() != 1 {
		t.Fatalf("CountUnreadInboxMessages = %v, %v", unread, err)
	}
	markedAll, err := alice.agentInbox.MarkAgentInboxRead(
		ctx,
		connect.NewRequest(&integrationv1.MarkAgentInboxReadRequest{
			AgentId: "agt_alice_personal",
		}),
	)
	if err != nil || markedAll.Msg.GetCount() != 1 {
		t.Fatalf("MarkAgentInboxRead = %v, %v", markedAll, err)
	}
	unread, err = alice.agentInbox.CountUnreadInboxMessages(
		ctx,
		connect.NewRequest(&integrationv1.CountUnreadInboxMessagesRequest{
			AgentId: "agt_alice_personal",
		}),
	)
	if err != nil || unread.Msg.GetUnreadCount() != 0 {
		t.Fatalf("CountUnread after all = %v, %v", unread, err)
	}

	deleted, err := alice.agentInbox.DeleteInboxMessage(
		ctx, connect.NewRequest(&integrationv1.DeleteInboxMessageRequest{Id: firstMessage.GetId()}),
	)
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteInboxMessage = %v, %v", deleted, err)
	}
	deletedAgain, err := alice.agentInbox.DeleteInboxMessage(
		ctx, connect.NewRequest(&integrationv1.DeleteInboxMessageRequest{Id: firstMessage.GetId()}),
	)
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteInboxMessage = %v, %v", deletedAgain, err)
	}

	// Workspace visibility and viewer rules.
	publicRow, err := aliceWS.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId: "agt_ws_public", SourceType: "mail", SourceId: sourceFour,
			Sender: "team@example.com", ReceivedAt: timestamppb.New(base.Add(4 * time.Second)),
		}),
	)
	if err != nil || publicRow.Msg.GetMessage().WorkspaceId == nil ||
		*publicRow.Msg.GetMessage().WorkspaceId != wsOne {
		t.Fatalf("aliceWS Deliver public = %v, %v", publicRow, err)
	}
	privateRow, err := aliceWS.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId: "agt_ws_private", SourceType: "mail", SourceId: sourceFive,
			Sender: "private@example.com", ReceivedAt: timestamppb.New(base.Add(5 * time.Second)),
		}),
	)
	if err != nil {
		t.Fatalf("aliceWS Deliver private: %v", err)
	}
	bobWSList, err := bobWS.agentInbox.ListInboxMessages(
		ctx, connect.NewRequest(&integrationv1.ListInboxMessagesRequest{}),
	)
	if err != nil || len(bobWSList.Msg.GetItems()) != 1 ||
		bobWSList.Msg.GetItems()[0].GetId() != publicRow.Msg.GetMessage().GetId() {
		t.Fatalf("bobWS List = %v, %v", bobWSList, err)
	}
	_, err = bobWS.agentInbox.GetInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.GetInboxMessageRequest{
			Id: privateRow.Msg.GetMessage().GetId(),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId: "agt_ws_private", SourceType: "mail",
			SourceId: "22222222-2222-2222-2222-222222222236",
			Sender:   "bob@example.com", ReceivedAt: timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.agentInbox.CountUnreadInboxMessages(
		ctx,
		connect.NewRequest(&integrationv1.CountUnreadInboxMessagesRequest{
			AgentId: "agt_ws_private",
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	daveList, err := daveWS.agentInbox.ListInboxMessages(
		ctx, connect.NewRequest(&integrationv1.ListInboxMessagesRequest{}),
	)
	if err != nil || len(daveList.Msg.GetItems()) != 1 {
		t.Fatalf("daveWS List = %v, %v", daveList, err)
	}
	daveMarked, err := daveWS.agentInbox.MarkInboxMessagesRead(
		ctx,
		connect.NewRequest(&integrationv1.MarkInboxMessagesReadRequest{
			Ids: []string{publicRow.Msg.GetMessage().GetId()},
		}),
	)
	if err != nil || daveMarked.Msg.GetCount() != 1 {
		t.Fatalf("viewer MarkInboxMessagesRead = %v, %v", daveMarked, err)
	}
	_, err = daveWS.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId: "agt_ws_public", SourceType: "mail",
			SourceId: "22222222-2222-2222-2222-222222222237",
			Sender:   "dave@example.com", ReceivedAt: timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.agentInbox.UpdateInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.UpdateInboxMessageRequest{
			Id:    publicRow.Msg.GetMessage().GetId(),
			Title: &integrationv1.NullableString{Value: strPtr("viewer edit")},
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.agentInbox.DeleteInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeleteInboxMessageRequest{
			Id: publicRow.Msg.GetMessage().GetId(),
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)

	_, err = alice.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId: "agt_alice_personal", SourceType: "mail",
			SourceId: "22222222-2222-2222-2222-222222222238", Sender: "x@example.com",
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.agentInbox.DeliverInboxMessage(
		ctx,
		connect.NewRequest(&integrationv1.DeliverInboxMessageRequest{
			AgentId: "agt_alice_personal", SourceType: "mail", SourceId: "not-a-uuid",
			Sender: "x@example.com", ReceivedAt: timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
}

func int32Ptr(value int32) *int32 { return &value }
