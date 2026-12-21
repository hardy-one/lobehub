package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

const (
	apiMailAccountAlice   = "77777777-7777-7777-7777-777777777771"
	apiMailAccountBob     = "77777777-7777-7777-7777-777777777772"
	apiMailAccountPublic  = "77777777-7777-7777-7777-777777777773"
	apiMailAccountPrivate = "77777777-7777-7777-7777-777777777774"
	apiMailSignalAlice    = "88888888-8888-8888-8888-888888888881"
)

func TestAgentMailHandlerAuthAndNilDB(t *testing.T) {
	resetDatabase(t)
	missing := startIntegrationServer(t, pgtest.DB, nil)
	anonymous := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t))
	ctx := testContext(t)

	calls := map[string]func(client integrationv1connect.AgentMailServiceClient) error{
		"RecordAgentMail": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.RecordAgentMail(ctx, connect.NewRequest(
				&integrationv1.RecordAgentMailRequest{
					AgentId:           "agt_missing",
					AccountId:         missingUUID,
					Direction:         "inbound",
					Provider:          "agent-mail",
					ProviderMessageId: "pm-1",
					FromAddress:       "sender@example.com",
					DeliveredAt:       timestamppb.New(time.Unix(0, 0)),
				}))
			return err
		},
		"GetAgentMail": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.GetAgentMail(ctx, connect.NewRequest(
				&integrationv1.GetAgentMailRequest{Id: missingUUID}))
			return err
		},
		"ListAgentMails": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.ListAgentMails(ctx, connect.NewRequest(
				&integrationv1.ListAgentMailsRequest{}))
			return err
		},
		"ListAgentMailThread": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.ListAgentMailThread(ctx, connect.NewRequest(
				&integrationv1.ListAgentMailThreadRequest{
					AccountId: missingUUID, ThreadKey: "thread-a",
				}))
			return err
		},
		"ListAgentMailboxes": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.ListAgentMailboxes(ctx, connect.NewRequest(
				&integrationv1.ListAgentMailboxesRequest{}))
			return err
		},
		"MarkAgentMailRead": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.MarkAgentMailRead(ctx, connect.NewRequest(
				&integrationv1.MarkAgentMailReadRequest{Id: missingUUID}))
			return err
		},
		"DeleteAgentMail": func(client integrationv1connect.AgentMailServiceClient) error {
			_, err := client.DeleteAgentMail(ctx, connect.NewRequest(
				&integrationv1.DeleteAgentMailRequest{Id: missingUUID}))
			return err
		},
	}
	for name, call := range calls {
		t.Run(name+"/missing_actor", func(t *testing.T) {
			requireCode(t, call(missing.agentMail), connect.CodeUnauthenticated)
		})
		t.Run(name+"/anonymous", func(t *testing.T) {
			requireCode(t, call(anonymous.agentMail), connect.CodeUnauthenticated)
		})
	}

	nilServer := startIntegrationServer(t, nil, testActor(t, "alice", ""))
	for name, call := range calls {
		t.Run(name+"/nil_db", func(t *testing.T) {
			requireGenericInternal(t, call(nilServer.agentMail))
		})
	}
}

func TestAgentMailHandlerLifecyclePaginationAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertAgent(t, "agt_mail_alice", "alice", nil, "private")
	insertAgent(t, "agt_mail_bob", "bob", nil, "private")
	insertAgent(t, "agt_ws_mail_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_mail_private", "alice", strPtr(wsOne), "private")
	insertAgentAccount(t, apiMailAccountAlice, "agt_mail_alice", "alice", nil)
	insertAgentAccount(t, apiMailAccountBob, "agt_mail_bob", "bob", nil)
	insertAgentAccount(t, apiMailAccountPublic, "agt_ws_mail_public", "alice", strPtr(wsOne))
	insertAgentAccount(t, apiMailAccountPrivate, "agt_ws_mail_private", "alice", strPtr(wsOne))
	insertSignal(
		t, apiMailSignalAlice, "alice", nil,
		strPtr("agt_mail_alice"), strPtr(apiMailAccountAlice),
	)

	ctx := testContext(t)
	base := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	current := base
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return current })}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)

	first, err := alice.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			SignalId:          strPtr(apiMailSignalAlice),
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-1",
			MessageId:         strPtr("<msg-1@example.com>"),
			InReplyTo:         strPtr("<msg-0@example.com>"),
			References:        []string{"<msg-0@example.com>"},
			ThreadKey:         strPtr("thread-a"),
			FromAddress:       "  Billing@Example.COM ",
			FromName:          strPtr("Billing"),
			To: []*integrationv1.AgentMailAddress{
				{Address: "{{EMAIL_5cuqp66o}}", Name: strPtr("Agent Alice")},
			},
			Cc:      []*integrationv1.AgentMailAddress{{Address: "copy@example.com"}},
			ReplyTo: []*integrationv1.AgentMailAddress{{Address: "reply@example.com"}},
			Subject: strPtr("Invoice 1"),
			Text:    "Your code is 123456",
			Attachments: []*integrationv1.AgentMailAttachment{
				{
					ContentType: strPtr("application/pdf"),
					Filename:    strPtr("invoice.pdf"),
					Index:       0,
					Size:        int64PtrAPI(2048),
				},
			},
			Codes:       []string{"123456"},
			DeliveredAt: timestamppb.New(base.Add(time.Second)),
		}),
	)
	if err != nil || !first.Msg.GetCreated() {
		t.Fatalf("RecordAgentMail first = %v, %v", first, err)
	}
	firstMail := first.Msg.GetMail()
	if firstMail.GetId() == "" || firstMail.GetAgentId() != "agt_mail_alice" ||
		firstMail.GetUserId() != "alice" || firstMail.WorkspaceId != nil ||
		firstMail.GetAccountId() != apiMailAccountAlice ||
		firstMail.GetSignalId() != apiMailSignalAlice ||
		firstMail.GetDirection() != "inbound" || firstMail.GetProvider() != "agent-mail" ||
		firstMail.GetProviderMessageId() != "pm-1" ||
		firstMail.GetMessageId() != "<msg-1@example.com>" ||
		firstMail.GetInReplyTo() != "<msg-0@example.com>" ||
		len(firstMail.GetReferences()) != 1 ||
		firstMail.GetReferences()[0] != "<msg-0@example.com>" ||
		firstMail.GetThreadKey() != "thread-a" ||
		firstMail.GetFromAddress() != "billing@example.com" ||
		firstMail.GetFromName() != "Billing" || len(firstMail.GetTo()) != 1 ||
		firstMail.GetTo()[0].GetAddress() != "{{EMAIL_5cuqp66o}}" ||
		firstMail.GetTo()[0].GetName() != "Agent Alice" ||
		len(firstMail.GetCc()) != 1 || firstMail.GetCc()[0].GetAddress() != "copy@example.com" ||
		len(firstMail.GetReplyTo()) != 1 ||
		firstMail.GetReplyTo()[0].GetAddress() != "reply@example.com" ||
		firstMail.GetSubject() != "Invoice 1" ||
		firstMail.GetText() != "Your code is 123456" ||
		len(firstMail.GetAttachments()) != 1 ||
		firstMail.GetAttachments()[0].GetContentType() != "application/pdf" ||
		firstMail.GetAttachments()[0].GetFilename() != "invoice.pdf" ||
		firstMail.GetAttachments()[0].GetSize() != 2048 ||
		len(firstMail.GetCodes()) != 1 || firstMail.GetCodes()[0] != "123456" ||
		!firstMail.GetDeliveredAt().AsTime().Equal(base.Add(time.Second)) ||
		!firstMail.GetAccessedAt().AsTime().Equal(base) ||
		!firstMail.GetCreatedAt().AsTime().Equal(base) ||
		!firstMail.GetUpdatedAt().AsTime().Equal(base) {
		t.Fatalf("first mail = %#v", firstMail)
	}

	duplicate, err := alice.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-1",
			FromAddress:       "other@example.com",
			DeliveredAt:       timestamppb.New(base),
		}),
	)
	if err != nil || duplicate.Msg.GetCreated() ||
		duplicate.Msg.GetMail().GetId() != firstMail.GetId() {
		t.Fatalf("duplicate RecordAgentMail = %v, %v", duplicate, err)
	}

	second, err := alice.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			Direction:         "outbound",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-2",
			ThreadKey:         strPtr("thread-a"),
			FromAddress:       "{{EMAIL_5cuqp66o}}",
			To:                []*integrationv1.AgentMailAddress{{Address: "billing@example.com"}},
			Subject:           strPtr("Re: Invoice 1"),
			Text:              "Thanks",
			DeliveredAt:       timestamppb.New(base.Add(2 * time.Second)),
		}),
	)
	if err != nil || !second.Msg.GetCreated() {
		t.Fatalf("RecordAgentMail second = %v, %v", second, err)
	}
	third, err := alice.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-3",
			ThreadKey:         strPtr("thread-b"),
			FromAddress:       "alerts@example.com",
			FromName:          strPtr("Alerts"),
			Subject:           strPtr("Alert 2"),
			Text:              "CPU high",
			DeliveredAt:       timestamppb.New(base.Add(3 * time.Second)),
		}),
	)
	if err != nil || !third.Msg.GetCreated() {
		t.Fatalf("RecordAgentMail third = %v, %v", third, err)
	}

	got, err := alice.agentMail.GetAgentMail(
		ctx, connect.NewRequest(&integrationv1.GetAgentMailRequest{Id: firstMail.GetId()}),
	)
	if err != nil || got.Msg.GetMail().GetId() != firstMail.GetId() {
		t.Fatalf("GetAgentMail = %v, %v", got, err)
	}

	pageOne, err := alice.agentMail.ListAgentMails(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailsRequest{Limit: int32Ptr(2)}),
	)
	if err != nil || len(pageOne.Msg.GetItems()) != 2 ||
		pageOne.Msg.GetItems()[0].GetId() != third.Msg.GetMail().GetId() ||
		pageOne.Msg.GetItems()[1].GetId() != second.Msg.GetMail().GetId() ||
		pageOne.Msg.GetNextCursor() == nil ||
		pageOne.Msg.GetNextCursor().GetId() != second.Msg.GetMail().GetId() ||
		pageOne.Msg.GetNextCursor().GetDeliveredAt() == nil {
		t.Fatalf("page one = %v, %v", pageOne, err)
	}
	pageTwo, err := alice.agentMail.ListAgentMails(
		ctx,
		connect.NewRequest(&integrationv1.ListAgentMailsRequest{
			Limit:  int32Ptr(2),
			Before: pageOne.Msg.GetNextCursor(),
		}),
	)
	if err != nil || len(pageTwo.Msg.GetItems()) != 1 ||
		pageTwo.Msg.GetItems()[0].GetId() != firstMail.GetId() ||
		pageTwo.Msg.GetNextCursor() != nil {
		t.Fatalf("page two = %v, %v", pageTwo, err)
	}
	_, err = alice.agentMail.ListAgentMails(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailsRequest{Limit: int32Ptr(101)}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.agentMail.ListAgentMails(
		ctx,
		connect.NewRequest(&integrationv1.ListAgentMailsRequest{
			Before: &integrationv1.AgentMailCursor{Id: firstMail.GetId()},
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.agentMail.ListAgentMails(
		ctx,
		connect.NewRequest(&integrationv1.ListAgentMailsRequest{
			Direction: strPtr("sideways"),
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-missing-delivered",
			FromAddress:       "sender@example.com",
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			Direction:         "sideways",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-bad-direction",
			FromAddress:       "sender@example.com",
			DeliveredAt:       timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	after := base.Add(2 * time.Second)
	before := base.Add(3 * time.Second)
	filterCases := []struct {
		name string
		req  *integrationv1.ListAgentMailsRequest
		want []string
	}{
		{
			"agent",
			&integrationv1.ListAgentMailsRequest{AgentId: strPtr("agt_mail_alice")},
			[]string{third.Msg.GetMail().GetId(), second.Msg.GetMail().GetId(), firstMail.GetId()},
		},
		{
			"account",
			&integrationv1.ListAgentMailsRequest{AccountId: strPtr(apiMailAccountAlice)},
			[]string{third.Msg.GetMail().GetId(), second.Msg.GetMail().GetId(), firstMail.GetId()},
		},
		{
			"direction",
			&integrationv1.ListAgentMailsRequest{Direction: strPtr("outbound")},
			[]string{second.Msg.GetMail().GetId()},
		},
		{
			"provider",
			&integrationv1.ListAgentMailsRequest{Provider: strPtr("agent-mail")},
			[]string{third.Msg.GetMail().GetId(), second.Msg.GetMail().GetId(), firstMail.GetId()},
		},
		{
			"thread",
			&integrationv1.ListAgentMailsRequest{ThreadKey: strPtr("thread-a")},
			[]string{second.Msg.GetMail().GetId(), firstMail.GetId()},
		},
		{
			"from contains",
			&integrationv1.ListAgentMailsRequest{FromContains: strPtr("billing")},
			[]string{firstMail.GetId()},
		},
		{
			"subject contains",
			&integrationv1.ListAgentMailsRequest{SubjectContains: strPtr("Invoice")},
			[]string{second.Msg.GetMail().GetId(), firstMail.GetId()},
		},
		{
			"query contains",
			&integrationv1.ListAgentMailsRequest{QueryContains: strPtr("CPU")},
			[]string{third.Msg.GetMail().GetId()},
		},
		{
			"delivered window",
			&integrationv1.ListAgentMailsRequest{
				DeliveredAfter:  timestamppb.New(after),
				DeliveredBefore: timestamppb.New(before),
			},
			[]string{second.Msg.GetMail().GetId()},
		},
	}
	for _, tc := range filterCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := alice.agentMail.ListAgentMails(ctx, connect.NewRequest(tc.req))
			if err != nil {
				t.Fatalf("ListAgentMails: %v", err)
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

	thread, err := alice.agentMail.ListAgentMailThread(
		ctx,
		connect.NewRequest(&integrationv1.ListAgentMailThreadRequest{
			AccountId: apiMailAccountAlice,
			ThreadKey: "thread-a",
		}),
	)
	if err != nil || len(thread.Msg.GetMessages()) != 2 ||
		thread.Msg.GetMessages()[0].GetId() != firstMail.GetId() ||
		thread.Msg.GetMessages()[1].GetId() != second.Msg.GetMail().GetId() {
		t.Fatalf("ListAgentMailThread = %v, %v", thread, err)
	}
	_, err = alice.agentMail.ListAgentMailThread(
		ctx,
		connect.NewRequest(&integrationv1.ListAgentMailThreadRequest{
			AccountId: apiMailAccountAlice,
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	mailboxes, err := alice.agentMail.ListAgentMailboxes(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailboxesRequest{}),
	)
	if err != nil || len(mailboxes.Msg.GetMailboxes()) != 1 {
		t.Fatalf("ListAgentMailboxes = %v, %v", mailboxes, err)
	}
	mailbox := mailboxes.Msg.GetMailboxes()[0]
	if mailbox.GetId() != apiMailAccountAlice || mailbox.GetAgentId() != "agt_mail_alice" ||
		mailbox.GetProvider() != "lobe-mail" || mailbox.GetStatus() != "provisioning" ||
		mailbox.GetMessageCount() != 3 || mailbox.GetThreadCount() != 2 ||
		mailbox.GetLastDeliveredAt() == nil ||
		!mailbox.GetLastDeliveredAt().AsTime().Equal(base.Add(3*time.Second)) {
		t.Fatalf("mailbox = %#v", mailbox)
	}

	// Cross-user isolation.
	_, err = bob.agentMail.GetAgentMail(
		ctx, connect.NewRequest(&integrationv1.GetAgentMailRequest{Id: firstMail.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobList, err := bob.agentMail.ListAgentMails(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailsRequest{}),
	)
	if err != nil || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob ListAgentMails = %v, %v", bobList, err)
	}
	_, err = bob.agentMail.ListAgentMails(
		ctx,
		connect.NewRequest(&integrationv1.ListAgentMailsRequest{
			AgentId: strPtr("agt_mail_alice"),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_mail_alice",
			AccountId:         apiMailAccountAlice,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "pm-foreign",
			FromAddress:       "sender@example.com",
			DeliveredAt:       timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.agentMail.MarkAgentMailRead(
		ctx, connect.NewRequest(&integrationv1.MarkAgentMailReadRequest{Id: firstMail.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobDelete, err := bob.agentMail.DeleteAgentMail(
		ctx, connect.NewRequest(&integrationv1.DeleteAgentMailRequest{Id: firstMail.GetId()}),
	)
	if err != nil || bobDelete.Msg.GetDeleted() {
		t.Fatalf("bob DeleteAgentMail = %v, %v", bobDelete, err)
	}

	// Workspace visibility and viewer permissions.
	wsPublic, err := aliceWS.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_ws_mail_public",
			AccountId:         apiMailAccountPublic,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "ws-pm-1",
			ThreadKey:         strPtr("ws-thread"),
			FromAddress:       "sender@example.com",
			Subject:           strPtr("Workspace mail"),
			Text:              "shared",
			DeliveredAt:       timestamppb.New(base.Add(time.Minute)),
		}),
	)
	if err != nil || wsPublic.Msg.GetMail().GetWorkspaceId() != wsOne {
		t.Fatalf("workspace RecordAgentMail public = %v, %v", wsPublic, err)
	}
	wsPrivate, err := aliceWS.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_ws_mail_private",
			AccountId:         apiMailAccountPrivate,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "ws-priv-1",
			FromAddress:       "secret@example.com",
			Text:              "private",
			DeliveredAt:       timestamppb.New(base.Add(time.Minute)),
		}),
	)
	if err != nil {
		t.Fatalf("workspace RecordAgentMail private: %v", err)
	}
	bobWSGet, err := bobWS.agentMail.GetAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.GetAgentMailRequest{Id: wsPublic.Msg.GetMail().GetId()}),
	)
	if err != nil || bobWSGet.Msg.GetMail().GetId() != wsPublic.Msg.GetMail().GetId() ||
		bobWSGet.Msg.GetMail().GetUserId() != "alice" {
		t.Fatalf("bob workspace GetAgentMail = %v, %v", bobWSGet, err)
	}
	_, err = bobWS.agentMail.GetAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.GetAgentMailRequest{Id: wsPrivate.Msg.GetMail().GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_ws_mail_private",
			AccountId:         apiMailAccountPrivate,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "ws-priv-2",
			FromAddress:       "sender@example.com",
			DeliveredAt:       timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	viewerList, err := daveWS.agentMail.ListAgentMails(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailsRequest{}),
	)
	if err != nil || len(viewerList.Msg.GetItems()) != 1 { // only wsPublic; personal row is outside workspace
		t.Fatalf("viewer ListAgentMails = %v, %v", viewerList, err)
	}
	_, err = daveWS.agentMail.RecordAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.RecordAgentMailRequest{
			AgentId:           "agt_ws_mail_public",
			AccountId:         apiMailAccountPublic,
			Direction:         "inbound",
			Provider:          "agent-mail",
			ProviderMessageId: "ws-viewer-write",
			FromAddress:       "sender@example.com",
			DeliveredAt:       timestamppb.New(base),
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.agentMail.DeleteAgentMail(
		ctx,
		connect.NewRequest(&integrationv1.DeleteAgentMailRequest{
			Id: wsPublic.Msg.GetMail().GetId(),
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := daveWS.agentMail.MarkAgentMailRead(
		ctx,
		connect.NewRequest(&integrationv1.MarkAgentMailReadRequest{
			Id: wsPublic.Msg.GetMail().GetId(),
		}),
	); err != nil {
		t.Fatalf("viewer MarkAgentMailRead: %v", err)
	}
	bobBoxes, err := bobWS.agentMail.ListAgentMailboxes(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailboxesRequest{}),
	)
	if err != nil || len(bobBoxes.Msg.GetMailboxes()) != 1 ||
		bobBoxes.Msg.GetMailboxes()[0].GetId() != apiMailAccountPublic {
		t.Fatalf("bob workspace ListAgentMailboxes = %v, %v", bobBoxes, err)
	}
	alicePersonalBoxes, err := alice.agentMail.ListAgentMailboxes(
		ctx, connect.NewRequest(&integrationv1.ListAgentMailboxesRequest{}),
	)
	if err != nil || len(alicePersonalBoxes.Msg.GetMailboxes()) != 1 ||
		alicePersonalBoxes.Msg.GetMailboxes()[0].GetId() != apiMailAccountAlice {
		t.Fatalf("alice personal ListAgentMailboxes = %v, %v", alicePersonalBoxes, err)
	}

	current = base.Add(10 * time.Second)
	marked, err := alice.agentMail.MarkAgentMailRead(
		ctx, connect.NewRequest(&integrationv1.MarkAgentMailReadRequest{Id: firstMail.GetId()}),
	)
	if err != nil || !marked.Msg.GetMail().GetAccessedAt().AsTime().Equal(current) ||
		!marked.Msg.GetMail().GetUpdatedAt().AsTime().Equal(current) ||
		!marked.Msg.GetMail().GetCreatedAt().AsTime().Equal(base) {
		t.Fatalf("MarkAgentMailRead = %v, %v", marked, err)
	}
	deleted, err := alice.agentMail.DeleteAgentMail(
		ctx, connect.NewRequest(&integrationv1.DeleteAgentMailRequest{Id: firstMail.GetId()}),
	)
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteAgentMail = %v, %v", deleted, err)
	}
	deletedAgain, err := alice.agentMail.DeleteAgentMail(
		ctx, connect.NewRequest(&integrationv1.DeleteAgentMailRequest{Id: firstMail.GetId()}),
	)
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteAgentMail = %v, %v", deletedAgain, err)
	}
	_, err = alice.agentMail.GetAgentMail(
		ctx, connect.NewRequest(&integrationv1.GetAgentMailRequest{Id: firstMail.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
}

func int64PtrAPI(value int64) *int64 { return &value }
