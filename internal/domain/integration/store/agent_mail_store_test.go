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
	mailAccountAlice   = "55555555-5555-5555-5555-555555555551"
	mailAccountBob     = "55555555-5555-5555-5555-555555555552"
	mailAccountPublic  = "55555555-5555-5555-5555-555555555553"
	mailAccountPrivate = "55555555-5555-5555-5555-555555555554"
	mailAccountPers    = "55555555-5555-5555-5555-555555555555"
	mailSignalAlice    = "66666666-6666-6666-6666-666666666661"
	mailSignalBob      = "66666666-6666-6666-6666-666666666662"
)

func int64Ptr(value int64) *int64 { return &value }

func TestAgentMailStoreLifecyclePaginationAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_mail_alice", "alice", nil, "private")
	insertAgent(t, "agt_mail_bob", "bob", nil, "private")
	insertAgentAccount(t, mailAccountAlice, "agt_mail_alice", "alice", nil)
	insertAgentAccount(t, mailAccountBob, "agt_mail_bob", "bob", nil)
	insertSignal(t, mailSignalAlice, "alice", nil, strPtr("agt_mail_alice"), strPtr(mailAccountAlice))
	insertSignal(t, mailSignalBob, "bob", nil, strPtr("agt_mail_bob"), strPtr(mailAccountBob))

	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "alice", Clock: now,
	})
	bob := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "bob", Clock: now,
	})
	base := clock

	fromName := "Billing"
	toName := "Agent Alice"
	ccName := "Copy Desk"
	attachmentType := "application/pdf"
	attachmentName := "invoice.pdf"
	first, created, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountAlice,
		SignalID:          strPtr(mailSignalAlice),
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-1",
		MessageID:         strPtr("<msg-1@example.com>"),
		InReplyTo:         strPtr("<msg-0@example.com>"),
		References:        []string{"<msg-0@example.com>"},
		ThreadKey:         strPtr("thread-a"),
		FromAddress:       "  Billing@Example.COM ",
		FromName:          &fromName,
		To: []store.AgentMailAddress{
			{Address: "{{EMAIL_5cuqp66o}}", Name: &toName},
		},
		Cc:      []store.AgentMailAddress{{Address: "copy@example.com", Name: &ccName}},
		ReplyTo: []store.AgentMailAddress{{Address: "reply@example.com"}},
		Subject: strPtr("Invoice 1"),
		Text:    "Your code is 123456",
		Attachments: []store.AgentMailAttachment{
			{ContentType: &attachmentType, Filename: &attachmentName, Index: 0, Size: int64Ptr(2048)},
		},
		Codes:       []string{"123456"},
		DeliveredAt: base.Add(time.Second),
	})
	if err != nil || !created || first == nil {
		t.Fatalf("Record first = %v, %v, %v", first, created, err)
	}
	if first.AgentID != "agt_mail_alice" || first.UserID != "alice" ||
		first.WorkspaceID != nil || first.AccountID != mailAccountAlice ||
		first.SignalID == nil || *first.SignalID != mailSignalAlice ||
		first.Direction != "inbound" || first.Provider != "agent-mail" ||
		first.ProviderMessageID != "pm-1" ||
		first.MessageID == nil || *first.MessageID != "<msg-1@example.com>" ||
		first.InReplyTo == nil || *first.InReplyTo != "<msg-0@example.com>" ||
		len(first.References) != 1 || first.References[0] != "<msg-0@example.com>" ||
		first.ThreadKey == nil || *first.ThreadKey != "thread-a" ||
		first.FromAddress != "billing@example.com" || first.FromName == nil ||
		*first.FromName != "Billing" || len(first.To) != 1 ||
		first.To[0].Address != "{{EMAIL_5cuqp66o}}" || first.To[0].Name == nil ||
		*first.To[0].Name != "Agent Alice" || len(first.Cc) != 1 ||
		first.Cc[0].Address != "copy@example.com" || len(first.ReplyTo) != 1 ||
		first.ReplyTo[0].Address != "reply@example.com" ||
		first.Subject == nil || *first.Subject != "Invoice 1" ||
		first.Text != "Your code is 123456" || len(first.Attachments) != 1 ||
		first.Attachments[0].ContentType == nil ||
		*first.Attachments[0].ContentType != "application/pdf" ||
		first.Attachments[0].Filename == nil ||
		*first.Attachments[0].Filename != "invoice.pdf" ||
		first.Attachments[0].Size == nil || *first.Attachments[0].Size != 2048 ||
		len(first.Codes) != 1 || first.Codes[0] != "123456" ||
		!first.DeliveredAt.Equal(base.Add(time.Second)) ||
		!first.AccessedAt.Equal(clock) || !first.CreatedAt.Equal(clock) ||
		!first.UpdatedAt.Equal(clock) {
		t.Fatalf("first mail = %#v", first)
	}

	duplicate, created, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountAlice,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-1",
		FromAddress:       "other@example.com",
		Subject:           strPtr("Duplicate subject ignored"),
		DeliveredAt:       base,
	})
	if err != nil || created || duplicate.ID != first.ID {
		t.Fatalf("duplicate Record = %v, %v, %v", duplicate, created, err)
	}

	second, created, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountAlice,
		Direction:         "outbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-2",
		ThreadKey:         strPtr("thread-a"),
		FromAddress:       "{{EMAIL_5cuqp66o}}",
		To:                []store.AgentMailAddress{{Address: "billing@example.com"}},
		Subject:           strPtr("Re: Invoice 1"),
		Text:              "Thanks",
		DeliveredAt:       base.Add(2 * time.Second),
	})
	if err != nil || !created {
		t.Fatalf("Record second = %v, %v, %v", second, created, err)
	}
	third, created, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountAlice,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-3",
		ThreadKey:         strPtr("thread-b"),
		FromAddress:       "alerts@example.com",
		FromName:          strPtr("Alerts"),
		Subject:           strPtr("Alert 2"),
		Text:              "CPU high",
		DeliveredAt:       base.Add(3 * time.Second),
	})
	if err != nil || !created {
		t.Fatalf("Record third = %v, %v, %v", third, created, err)
	}

	got, err := alice.GetByID(ctx, first.ID)
	if err != nil || got.ID != first.ID {
		t.Fatalf("GetByID = %v, %v", got, err)
	}
	byKey, err := alice.FindByProviderMessage(ctx, mailAccountAlice, "pm-2")
	if err != nil || byKey.ID != second.ID {
		t.Fatalf("FindByProviderMessage = %v, %v", byKey, err)
	}

	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountAlice,
		Direction:         "sideways",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-bad",
		FromAddress:       "x@example.com",
		DeliveredAt:       base,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid direction err = %v", err)
	}
	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         "not-a-uuid",
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-bad",
		FromAddress:       "x@example.com",
		DeliveredAt:       base,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid account uuid err = %v", err)
	}
	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountBob,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-bad",
		FromAddress:       "x@example.com",
		DeliveredAt:       base,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign account err = %v", err)
	}
	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_bob",
		AccountID:         mailAccountBob,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-bad",
		FromAddress:       "x@example.com",
		DeliveredAt:       base,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign agent err = %v", err)
	}
	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_mail_alice",
		AccountID:         mailAccountAlice,
		SignalID:          strPtr(mailSignalBob),
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-bad",
		FromAddress:       "x@example.com",
		DeliveredAt:       base,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign signal err = %v", err)
	}

	if _, err := bob.GetByID(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v", err)
	}
	if _, err := bob.FindByProviderMessage(ctx, mailAccountAlice, "pm-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob FindByProviderMessage err = %v", err)
	}
	if items, err := bob.List(ctx, store.ListAgentMailsParams{}); err != nil || len(items) != 0 {
		t.Fatalf("bob List = %v, %v", items, err)
	}
	if items, err := bob.ListThread(ctx, mailAccountAlice, "thread-a"); err != nil || len(items) != 0 {
		t.Fatalf("bob ListThread = %v, %v", items, err)
	}
	if _, err := bob.List(ctx, store.ListAgentMailsParams{
		AgentID: strPtr("agt_mail_alice"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob List foreign agent err = %v", err)
	}
	if _, err := bob.ListMailboxes(ctx, store.ListAgentMailboxesParams{
		AgentID: strPtr("agt_mail_alice"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob ListMailboxes foreign agent err = %v", err)
	}
	if _, err := bob.MarkRead(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob MarkRead err = %v", err)
	}
	if err := bob.Delete(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob Delete err = %v", err)
	}

	page, err := alice.List(ctx, store.ListAgentMailsParams{Limit: 2})
	if err != nil || len(page) != 2 || page[0].ID != third.ID || page[1].ID != second.ID {
		t.Fatalf("first page = %v, %v", page, err)
	}
	nextPage, err := alice.List(ctx, store.ListAgentMailsParams{
		Limit:  2,
		Before: &store.AgentMailCursor{ID: page[1].ID, DeliveredAt: page[1].DeliveredAt},
	})
	if err != nil || len(nextPage) != 1 || nextPage[0].ID != first.ID {
		t.Fatalf("second page = %v, %v", nextPage, err)
	}

	after := base.Add(2 * time.Second)
	before := base.Add(3 * time.Second)
	filterCases := []struct {
		name   string
		params store.ListAgentMailsParams
		want   []string
	}{
		{"agent filter", store.ListAgentMailsParams{AgentID: strPtr("agt_mail_alice")}, []string{third.ID, second.ID, first.ID}},
		{"account filter", store.ListAgentMailsParams{AccountID: strPtr(mailAccountAlice)}, []string{third.ID, second.ID, first.ID}},
		{"direction filter", store.ListAgentMailsParams{Direction: strPtr("outbound")}, []string{second.ID}},
		{"provider filter", store.ListAgentMailsParams{Provider: strPtr("agent-mail")}, []string{third.ID, second.ID, first.ID}},
		{"thread filter", store.ListAgentMailsParams{ThreadKey: strPtr("thread-a")}, []string{second.ID, first.ID}},
		{"from contains", store.ListAgentMailsParams{FromContains: strPtr("billing")}, []string{first.ID}},
		{"subject contains", store.ListAgentMailsParams{SubjectContains: strPtr("Invoice")}, []string{second.ID, first.ID}},
		{"query contains body", store.ListAgentMailsParams{QueryContains: strPtr("CPU")}, []string{third.ID}},
		{"delivered window", store.ListAgentMailsParams{DeliveredAfter: &after, DeliveredBefore: &before}, []string{second.ID}},
	}
	for _, tc := range filterCases {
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
	if _, err := alice.List(ctx, store.ListAgentMailsParams{
		Before: &store.AgentMailCursor{ID: first.ID},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("cursor missing delivered_at err = %v", err)
	}
	if _, err := alice.List(ctx, store.ListAgentMailsParams{
		Direction: strPtr("sideways"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid list direction err = %v", err)
	}

	thread, err := alice.ListThread(ctx, mailAccountAlice, "thread-a")
	if err != nil || len(thread) != 2 || thread[0].ID != first.ID || thread[1].ID != second.ID {
		t.Fatalf("ListThread = %v, %v", thread, err)
	}
	if _, err := alice.ListThread(ctx, mailAccountAlice, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty thread key err = %v", err)
	}

	mailboxes, err := alice.ListMailboxes(ctx, store.ListAgentMailboxesParams{})
	if err != nil || len(mailboxes) != 1 {
		t.Fatalf("ListMailboxes = %v, %v", mailboxes, err)
	}
	mailbox := mailboxes[0]
	if mailbox.ID != mailAccountAlice || mailbox.AgentID != "agt_mail_alice" ||
		mailbox.Provider != "lobe-mail" || mailbox.Status != "provisioning" ||
		mailbox.MessageCount != 3 || mailbox.ThreadCount != 2 ||
		mailbox.LastDeliveredAt == nil || !mailbox.LastDeliveredAt.Equal(base.Add(3*time.Second)) {
		t.Fatalf("mailbox = %#v", mailbox)
	}
	if filtered, err := alice.ListMailboxes(ctx, store.ListAgentMailboxesParams{
		AgentID: strPtr("agt_mail_alice"),
	}); err != nil || len(filtered) != 1 || filtered[0].ID != mailAccountAlice {
		t.Fatalf("filtered ListMailboxes = %v, %v", filtered, err)
	}

	clock = base.Add(10 * time.Second)
	marked, err := alice.MarkRead(ctx, first.ID)
	if err != nil || marked.ID != first.ID ||
		!marked.AccessedAt.Equal(clock) || !marked.UpdatedAt.Equal(clock) ||
		!marked.CreatedAt.Equal(base.Add(time.Second)) && !marked.CreatedAt.Equal(base) {
		t.Fatalf("MarkRead = %v, %v", marked, err)
	}
	if marked.CreatedAt.After(base) {
		t.Fatalf("MarkRead changed created_at: %v", marked.CreatedAt)
	}

	if err := alice.Delete(ctx, first.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := alice.Delete(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete err = %v", err)
	}
	if _, err := alice.GetByID(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetByID after delete err = %v", err)
	}
	if _, err := store.NewAgentMailStore(nil, store.AgentMailStoreOptions{
		UserID: "alice",
	}).GetByID(ctx, first.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestAgentMailStoreWorkspaceScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "dave")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertAgent(t, "agt_ws_mail_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_mail_private", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_personal_mail", "alice", nil, "private")
	insertAgentAccount(t, mailAccountPublic, "agt_ws_mail_public", "alice", strPtr(wsOne))
	insertAgentAccount(t, mailAccountPrivate, "agt_ws_mail_private", "alice", strPtr(wsOne))
	insertAgentAccount(t, mailAccountPers, "agt_personal_mail", "alice", nil)

	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	aliceWS := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	alicePersonal := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "alice", Clock: now,
	})

	publicMail, _, err := aliceWS.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_ws_mail_public",
		AccountID:         mailAccountPublic,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "ws-pm-1",
		ThreadKey:         strPtr("ws-thread"),
		FromAddress:       "sender@example.com",
		Subject:           strPtr("Public agent mail"),
		Text:              "shared",
		DeliveredAt:       clock,
	})
	if err != nil || publicMail.WorkspaceID == nil || *publicMail.WorkspaceID != wsOne ||
		publicMail.UserID != "alice" {
		t.Fatalf("workspace Record public = %v, %v", publicMail, err)
	}
	bobMail, _, err := bobWS.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_ws_mail_public",
		AccountID:         mailAccountPublic,
		Direction:         "outbound",
		Provider:          "agent-mail",
		ProviderMessageID: "ws-pm-2",
		ThreadKey:         strPtr("ws-thread"),
		FromAddress:       "{{EMAIL_5cuqp66o}}",
		To:                []store.AgentMailAddress{{Address: "sender@example.com"}},
		Text:              "member reply",
		DeliveredAt:       clock.Add(time.Minute),
	})
	if err != nil || bobMail.UserID != "bob" {
		t.Fatalf("workspace Record as bob = %v, %v", bobMail, err)
	}
	privateMail, _, err := aliceWS.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_ws_mail_private",
		AccountID:         mailAccountPrivate,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "ws-priv-1",
		FromAddress:       "secret@example.com",
		Text:              "private",
		DeliveredAt:       clock,
	})
	if err != nil {
		t.Fatalf("workspace Record private: %v", err)
	}

	if got, err := bobWS.GetByID(ctx, publicMail.ID); err != nil || got.ID != publicMail.ID {
		t.Fatalf("bob Get public mail = %v, %v", got, err)
	}
	if items, err := bobWS.List(ctx, store.ListAgentMailsParams{}); err != nil || len(items) != 2 {
		t.Fatalf("bob workspace List = %v, %v", items, err)
	}
	if _, err := bobWS.GetByID(ctx, privateMail.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob Get private mail err = %v", err)
	}
	if _, _, err := bobWS.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_ws_mail_private",
		AccountID:         mailAccountPrivate,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "ws-priv-2",
		FromAddress:       "x@example.com",
		DeliveredAt:       clock,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob Record private agent err = %v", err)
	}
	if items, err := bobWS.List(ctx, store.ListAgentMailsParams{
		AgentID: strPtr("agt_ws_mail_private"),
	}); !errors.Is(err, store.ErrReferenceViolation) || items != nil {
		t.Fatalf("bob List private agent = %v, %v", items, err)
	}
	if items, err := alicePersonal.List(ctx, store.ListAgentMailsParams{}); err != nil || len(items) != 0 {
		t.Fatalf("personal List leaks workspace rows = %v, %v", items, err)
	}
	if _, _, err := alicePersonal.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_ws_mail_public",
		AccountID:         mailAccountPublic,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "personal-ws-bad",
		FromAddress:       "x@example.com",
		DeliveredAt:       clock,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("personal Record workspace agent err = %v", err)
	}

	bobBoxes, err := bobWS.ListMailboxes(ctx, store.ListAgentMailboxesParams{})
	if err != nil || len(bobBoxes) != 1 || bobBoxes[0].ID != mailAccountPublic ||
		bobBoxes[0].MessageCount != 2 || bobBoxes[0].ThreadCount != 1 {
		t.Fatalf("bob ListMailboxes = %v, %v", bobBoxes, err)
	}
	aliceBoxes, err := aliceWS.ListMailboxes(ctx, store.ListAgentMailboxesParams{})
	if err != nil || len(aliceBoxes) != 2 {
		t.Fatalf("alice ListMailboxes = %v, %v", aliceBoxes, err)
	}
	if thread, err := bobWS.ListThread(ctx, mailAccountPublic, "ws-thread"); err != nil ||
		len(thread) != 2 || thread[0].ID != publicMail.ID || thread[1].ID != bobMail.ID {
		t.Fatalf("bob ListThread = %v, %v", thread, err)
	}
	if items, err := bobWS.ListThread(ctx, mailAccountPrivate, "ws-thread"); err != nil || len(items) != 0 {
		t.Fatalf("bob ListThread private = %v, %v", items, err)
	}
}

func TestAgentMailStoreCascadesAndSignalNulling(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertAgent(t, "agt_cascade_mail", "alice", nil, "private")
	insertAgentAccount(t, mailAccountAlice, "agt_cascade_mail", "alice", nil)
	insertSignal(t, mailSignalAlice, "alice", nil, strPtr("agt_cascade_mail"), strPtr(mailAccountAlice))
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	alice := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	mail, created, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_cascade_mail",
		AccountID:         mailAccountAlice,
		SignalID:          strPtr(mailSignalAlice),
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "cascade-pm-1",
		FromAddress:       "sender@example.com",
		Text:              "cascade",
		DeliveredAt:       clock,
	})
	if err != nil || !created || mail.SignalID == nil {
		t.Fatalf("Record cascade = %v, %v, %v", mail, created, err)
	}

	execSQL(t, `DELETE FROM signals WHERE id = $1::uuid`, mailSignalAlice)
	afterSignalDelete, err := alice.GetByID(ctx, mail.ID)
	if err != nil || afterSignalDelete.SignalID != nil {
		t.Fatalf("mail after signal delete = %v, %v", afterSignalDelete, err)
	}

	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_cascade_mail",
		AccountID:         mailAccountAlice,
		Direction:         "outbound",
		Provider:          "agent-mail",
		ProviderMessageID: "cascade-pm-2",
		FromAddress:       "{{EMAIL_5cuqp66o}}",
		Text:              "second",
		DeliveredAt:       clock,
	}); err != nil {
		t.Fatalf("Record second: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_mails WHERE account_id = $1::uuid`, mailAccountAlice); got != 2 {
		t.Fatalf("mails before cascade = %d, want 2", got)
	}
	execSQL(t, `DELETE FROM agent_accounts WHERE id = $1::uuid`, mailAccountAlice)
	if got := countRows(t, `SELECT count(*) FROM agent_mails WHERE account_id = $1::uuid`, mailAccountAlice); got != 0 {
		t.Fatalf("mails after account cascade = %d, want 0", got)
	}

	insertAgentAccount(t, mailAccountAlice, "agt_cascade_mail", "alice", nil)
	if _, _, err := alice.Record(ctx, store.RecordAgentMailInput{
		AgentID:           "agt_cascade_mail",
		AccountID:         mailAccountAlice,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "cascade-pm-3",
		FromAddress:       "sender@example.com",
		DeliveredAt:       clock,
	}); err != nil {
		t.Fatalf("Record third: %v", err)
	}
	execSQL(t, `DELETE FROM agents WHERE id = $1`, "agt_cascade_mail")
	if got := countRows(t, `SELECT count(*) FROM agent_mails WHERE agent_id = $1`, "agt_cascade_mail"); got != 0 {
		t.Fatalf("mails after agent cascade = %d, want 0", got)
	}
}
