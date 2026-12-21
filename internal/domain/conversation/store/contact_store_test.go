package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func newContactStoreFor(userID string, workspaceID *string) *store.ContactStore {
	return store.NewContactStore(testDB, store.ContactStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
	})
}

func newContactStoreWithClock(userID string, workspaceID *string, clock func() time.Time) *store.ContactStore {
	return store.NewContactStore(testDB, store.ContactStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       clock,
	})
}

func requireStoreError(t *testing.T, err error, sentinel error) {
	t.Helper()
	if !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want %v", err, sentinel)
	}
}

func TestContactStoreCRUDListScopeAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws2", "alice", "owner")
	insertAgent(t, "agt_personal", "alice", nil, "private")
	insertAgent(t, "agt_ws", "alice", strRef("ws1"), "private")

	ctx := testContext(t)
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	now := base
	alice := newContactStoreWithClock("alice", nil, func() time.Time { return now })
	bob := newContactStoreFor("bob", nil)
	aliceWS1 := newContactStoreFor("alice", strRef("ws1"))
	aliceWS2 := newContactStoreFor("alice", strRef("ws2"))

	contact, err := alice.CreateContact(ctx, store.CreateContactInput{
		Type:          "user",
		ContactUserID: ptr("bob"),
		Remark:        ptr("  Buddy  "),
		Description:   ptr("  teammate  "),
		Phones:        []string{"123", "456"},
		Metadata:      map[string]any{"source": "manual"},
	})
	if err != nil {
		t.Fatalf("CreateContact user: %v", err)
	}
	if contact.ID == "" || contact.UserID != "alice" || contact.WorkspaceID != nil ||
		contact.Type != "user" || contact.ContactUserID == nil || *contact.ContactUserID != "bob" ||
		contact.AgentID != nil || contact.Remark == nil || *contact.Remark != "Buddy" ||
		contact.Description == nil || *contact.Description != "teammate" ||
		len(contact.Phones) != 2 || contact.Phones[0] != "123" || contact.Phones[1] != "456" ||
		contact.Metadata["source"] != "manual" || !contact.CreatedAt.Equal(base) ||
		!contact.AccessedAt.Equal(base) || !contact.UpdatedAt.Equal(base) {
		t.Fatalf("unexpected contact: %#v", contact)
	}

	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("bob")})
	requireStoreError(t, err, store.ErrContactUserConflict)
	requireStoreError(t, err, store.ErrConflict)
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("alice")})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("missing")})
	requireStoreError(t, err, store.ErrReferenceViolation)
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "user", AgentID: ptr("agt_personal")})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "unknown"})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("bob"), Remark: ptr(string(make([]rune, 70)))})
	requireStoreError(t, err, store.ErrInvalidInput)

	agentContact, err := alice.CreateContact(ctx, store.CreateContactInput{
		Type:     "agent",
		AgentID:  ptr("agt_personal"),
		Remark:   ptr("My Agent"),
		Metadata: map[string]any{"pinned": true},
	})
	if err != nil {
		t.Fatalf("CreateContact agent: %v", err)
	}
	if agentContact.Type != "agent" || agentContact.AgentID == nil || *agentContact.AgentID != "agt_personal" || agentContact.ContactUserID != nil {
		t.Fatalf("unexpected agent contact: %#v", agentContact)
	}
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "agent", AgentID: ptr("agt_personal")})
	requireStoreError(t, err, store.ErrContactAgentConflict)
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "agent", AgentID: ptr("agt_ws")})
	requireStoreError(t, err, store.ErrReferenceViolation)

	found, err := alice.FindContact(ctx, contact.ID)
	if err != nil || found == nil || found.ID != contact.ID || len(found.Phones) != 2 {
		t.Fatalf("FindContact alice = %#v, err=%v", found, err)
	}
	if rec, err := bob.FindContact(ctx, contact.ID); err != nil || rec != nil {
		t.Fatalf("FindContact cross user = %#v, err=%v", rec, err)
	}
	if rec, err := aliceWS1.FindContact(ctx, contact.ID); err != nil || rec != nil {
		t.Fatalf("FindContact cross scope = %#v, err=%v", rec, err)
	}

	now = base.Add(time.Minute)
	updated, err := alice.UpdateContact(ctx, contact.ID, store.ContactUpdate{
		Remark:      store.SetOptional(ptr("  Bestie  ")),
		Description: store.ClearOptional[*string](),
		Phones:      store.SetOptional([]string{"789"}),
		Metadata:    store.SetOptional(map[string]any{"source": "updated"}),
	})
	if err != nil {
		t.Fatalf("UpdateContact: %v", err)
	}
	if updated == nil || updated.Remark == nil || *updated.Remark != "Bestie" || updated.Description != nil ||
		len(updated.Phones) != 1 || updated.Phones[0] != "789" ||
		updated.Metadata["source"] != "updated" || !updated.UpdatedAt.Equal(now) || !updated.CreatedAt.Equal(base) {
		t.Fatalf("unexpected updated contact: %#v", updated)
	}
	// Explicit empty phone list patch clears phones to SQL NULL.
	now = base.Add(2 * time.Minute)
	cleared, err := alice.UpdateContact(ctx, contact.ID, store.ContactUpdate{Phones: store.SetOptional[[]string](nil)})
	if err != nil || cleared == nil || cleared.Phones != nil || !cleared.UpdatedAt.Equal(now) {
		t.Fatalf("clear phones = %#v, err=%v", cleared, err)
	}
	if rec, err := bob.UpdateContact(ctx, contact.ID, store.ContactUpdate{Remark: store.SetOptional(ptr("hack"))}); err != nil || rec != nil {
		t.Fatalf("cross user update = %#v, err=%v", rec, err)
	}

	carolContact, err := alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("carol"), Remark: ptr("Carol")})
	if err != nil {
		t.Fatalf("CreateContact carol: %v", err)
	}
	listed, err := alice.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || listed.Total != 3 || len(listed.Items) != 3 {
		t.Fatalf("QueryContacts all = %#v, err=%v", listed, err)
	}
	userType := "user"
	userListed, err := alice.QueryContacts(ctx, store.QueryContactsParams{Type: &userType, Current: 0, PageSize: 1})
	if err != nil || userListed.Total != 2 || len(userListed.Items) != 1 {
		t.Fatalf("QueryContacts user page = %#v, err=%v", userListed, err)
	}
	page2, err := alice.QueryContacts(ctx, store.QueryContactsParams{Type: &userType, Current: 1, PageSize: 1})
	if err != nil || page2.Total != 2 || len(page2.Items) != 1 || page2.Items[0].ID == userListed.Items[0].ID {
		t.Fatalf("QueryContacts user page2 = %#v, err=%v", page2, err)
	}
	query := "carol"
	filtered, err := alice.QueryContacts(ctx, store.QueryContactsParams{Query: &query})
	if err != nil || filtered.Total != 1 || filtered.Items[0].ID != carolContact.ID {
		t.Fatalf("QueryContacts query = %#v, err=%v", filtered, err)
	}

	if deleted, err := bob.DeleteContact(ctx, contact.ID); err == nil || deleted != 0 {
		t.Fatalf("cross user delete = %d, err=%v", deleted, err)
	} else {
		requireStoreError(t, err, store.ErrContactNotFound)
	}
	if deleted, err := alice.DeleteContact(ctx, contact.ID); err != nil || deleted != 2 {
		t.Fatalf("delete contact = %d, err=%v", deleted, err)
	}
	if deleted, err := alice.DeleteContact(ctx, contact.ID); err != nil || deleted != 0 {
		t.Fatalf("repeat delete contact = %d, err=%v", deleted, err)
	}
	if rec, err := alice.FindContact(ctx, contact.ID); err != nil || rec != nil {
		t.Fatalf("FindContact after delete = %#v, err=%v", rec, err)
	}

	// Workspace scope isolation and agent entries.
	wsAgent, err := aliceWS1.CreateContact(ctx, store.CreateContactInput{Type: "agent", AgentID: ptr("agt_ws")})
	if err != nil || wsAgent.WorkspaceID == nil || *wsAgent.WorkspaceID != "ws1" {
		t.Fatalf("workspace agent contact = %#v, err=%v", wsAgent, err)
	}
	wsUser, err := aliceWS1.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("bob")})
	if err != nil || wsUser.WorkspaceID == nil || *wsUser.WorkspaceID != "ws1" {
		t.Fatalf("workspace user contact = %#v, err=%v", wsUser, err)
	}
	if rec, err := alice.FindContact(ctx, wsUser.ID); err != nil || rec != nil {
		t.Fatalf("personal read workspace contact = %#v, err=%v", rec, err)
	}
	if rec, err := aliceWS2.FindContact(ctx, wsUser.ID); err != nil || rec != nil {
		t.Fatalf("other workspace read = %#v, err=%v", rec, err)
	}
	if deleted, err := aliceWS2.DeleteContact(ctx, wsUser.ID); err == nil || deleted != 0 {
		t.Fatalf("other workspace delete = %d, err=%v", deleted, err)
	} else {
		requireStoreError(t, err, store.ErrContactNotFound)
	}
	wsList, err := aliceWS1.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || wsList.Total != 2 || len(wsList.Items) != 2 {
		t.Fatalf("workspace list = %#v, err=%v", wsList, err)
	}
	// Cross-workspace agent is not visible in personal scope.
	_, err = alice.CreateContact(ctx, store.CreateContactInput{Type: "agent", AgentID: ptr("agt_ws")})
	requireStoreError(t, err, store.ErrReferenceViolation)

	// Deleting the user target cascades contacts referencing them.
	if _, err := testDB.ExecContext(ctx, `DELETE FROM users WHERE id = 'carol'`); err != nil {
		t.Fatalf("delete carol: %v", err)
	}
	listedAfterCascade, err := alice.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil {
		t.Fatalf("query after cascade: %v", err)
	}
	for _, item := range listedAfterCascade.Items {
		if item.ContactUserID != nil && *item.ContactUserID == "carol" {
			t.Fatalf("cascade left contact referencing deleted user: %#v", item)
		}
	}
}

func TestContactRequestStoreStateMachineScopeAndAcceptance(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")

	ctx := testContext(t)
	alice := newContactStoreFor("alice", nil)
	bob := newContactStoreFor("bob", nil)
	carol := newContactStoreFor("carol", nil)
	aliceWS := newContactStoreFor("alice", strRef("ws1"))
	bobWS := newContactStoreFor("bob", strRef("ws1"))

	// self / reference / message validation
	_, err := alice.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "alice"})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "missing"})
	requireStoreError(t, err, store.ErrReferenceViolation)
	_, err = alice.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob", Message: ptr(string(make([]rune, 201)))})
	requireStoreError(t, err, store.ErrInvalidInput)

	first, err := alice.SendContactRequest(ctx, store.SendContactRequestInput{
		AddresseeID: "bob",
		Message:     ptr("  hi  "),
		Source:      map[string]any{"type": "card", "channelId": "chn_x"},
	})
	if err != nil {
		t.Fatalf("SendContactRequest: %v", err)
	}
	if first.Status != "pending" || first.RequesterID != "alice" || first.AddresseeID != "bob" ||
		first.WorkspaceID != nil || first.Message == nil || *first.Message != "hi" ||
		first.Source["channelId"] != "chn_x" || first.RespondedAt != nil {
		t.Fatalf("unexpected request: %#v", first)
	}
	repeat, err := alice.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob"})
	if err != nil || repeat.ID != first.ID || repeat.Status != "pending" {
		t.Fatalf("repeat pending = %#v, err=%v", repeat, err)
	}
	// Bob's crossing request auto-accepts Alice's pending request and creates contacts both ways.
	autoAccepted, err := bob.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "alice"})
	if err != nil || autoAccepted.ID != first.ID || autoAccepted.Status != "accepted" || autoAccepted.RespondedAt == nil {
		t.Fatalf("crossing accept = %#v, err=%v", autoAccepted, err)
	}
	aliceContacts, err := alice.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || aliceContacts.Total != 1 || aliceContacts.Items[0].ContactUserID == nil || *aliceContacts.Items[0].ContactUserID != "bob" {
		t.Fatalf("alice contacts after accept = %#v, err=%v", aliceContacts, err)
	}
	bobContacts, err := bob.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || bobContacts.Total != 1 || bobContacts.Items[0].ContactUserID == nil || *bobContacts.Items[0].ContactUserID != "alice" {
		t.Fatalf("bob contacts after accept = %#v, err=%v", bobContacts, err)
	}
	_, err = alice.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob"})
	requireStoreError(t, err, store.ErrContactAlreadyExists)
	_, err = carol.AcceptContactRequest(ctx, first.ID)
	requireStoreError(t, err, store.ErrContactRequestNotFound)
	_, err = bob.AcceptContactRequest(ctx, first.ID)
	requireStoreError(t, err, store.ErrContactRequestNotPending)
	if _, err := bob.FindContactRequest(ctx, first.ID); err != nil {
		t.Fatalf("GetContactRequest party: %v", err)
	}
	if rec, err := carol.FindContactRequest(ctx, first.ID); err != nil || rec != nil {
		t.Fatalf("non-party FindContactRequest = %#v, err=%v", rec, err)
	}
	if _, err := carol.AcceptContactRequest(ctx, first.ID); err == nil {
		t.Fatalf("non-party accept unexpectedly succeeded")
	}

	// Decline then re-request, cancel, and strict state transitions.
	toCarol, err := bob.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "carol", Message: ptr("hello")})
	if err != nil {
		t.Fatalf("bob->carol: %v", err)
	}
	if _, err := alice.DeclineContactRequest(ctx, toCarol.ID); err == nil {
		t.Fatalf("non-addressee decline unexpectedly succeeded")
	}
	declined, err := carol.DeclineContactRequest(ctx, toCarol.ID)
	if err != nil || declined.Status != "declined" || declined.RespondedAt == nil {
		t.Fatalf("decline = %#v, err=%v", declined, err)
	}
	_, err = carol.AcceptContactRequest(ctx, toCarol.ID)
	requireStoreError(t, err, store.ErrContactRequestNotPending)
	_, err = bob.CancelContactRequest(ctx, toCarol.ID)
	requireStoreError(t, err, store.ErrContactRequestNotPending)

	reRequest, err := bob.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "carol"})
	if err != nil || reRequest.ID == toCarol.ID || reRequest.Status != "pending" {
		t.Fatalf("re-request after decline = %#v, err=%v", reRequest, err)
	}
	cancelled, err := bob.CancelContactRequest(ctx, reRequest.ID)
	if err != nil || cancelled.Status != "cancelled" || cancelled.RespondedAt == nil {
		t.Fatalf("cancel = %#v, err=%v", cancelled, err)
	}
	_, err = carol.AcceptContactRequest(ctx, reRequest.ID)
	requireStoreError(t, err, store.ErrContactRequestNotPending)
	_, err = bob.CancelContactRequest(ctx, reRequest.ID)
	requireStoreError(t, err, store.ErrContactRequestNotPending)

	acceptedReq, err := carol.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob"})
	if err != nil {
		t.Fatalf("carol->bob: %v", err)
	}
	if _, err := bob.AcceptContactRequest(ctx, acceptedReq.ID); err != nil {
		t.Fatalf("accept carol->bob: %v", err)
	}
	_, err = carol.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob"})
	requireStoreError(t, err, store.ErrContactAlreadyExists)

	// List filters and explicit status filter.
	incoming, err := carol.QueryContactRequests(ctx, store.QueryContactRequestsParams{Direction: "incoming"})
	if err != nil || incoming.Total != 2 || len(incoming.Items) != 2 {
		t.Fatalf("incoming list = %#v, err=%v", incoming, err)
	}
	seenIncoming := map[string]bool{}
	for _, item := range incoming.Items {
		seenIncoming[item.ID] = true
	}
	if !seenIncoming[toCarol.ID] || !seenIncoming[reRequest.ID] {
		t.Fatalf("incoming list missing expected rows: %#v", incoming.Items)
	}
	outgoing, err := bob.QueryContactRequests(ctx, store.QueryContactRequestsParams{Direction: "outgoing"})
	if err != nil || outgoing.Total != 2 || len(outgoing.Items) != 2 {
		t.Fatalf("outgoing list = %#v, err=%v", outgoing, err)
	}
	declinedStatus := "declined"
	declinedList, err := bob.QueryContactRequests(ctx, store.QueryContactRequestsParams{Status: &declinedStatus})
	if err != nil || declinedList.Total != 1 || declinedList.Items[0].ID != toCarol.ID {
		t.Fatalf("declined filter = %#v, err=%v", declinedList, err)
	}
	paged, err := bob.QueryContactRequests(ctx, store.QueryContactRequestsParams{Current: 0, PageSize: 1})
	if err != nil || paged.Total < 2 || len(paged.Items) != 1 {
		t.Fatalf("paged requests = %#v, err=%v", paged, err)
	}
	_, err = bob.QueryContactRequests(ctx, store.QueryContactRequestsParams{Direction: "sideways"})
	requireStoreError(t, err, store.ErrInvalidInput)
	badStatus := "weird"
	_, err = bob.QueryContactRequests(ctx, store.QueryContactRequestsParams{Status: &badStatus})
	requireStoreError(t, err, store.ErrInvalidInput)

	// Workspace invitations are answered by the addressee from the personal
	// space and create contacts in the request's workspace.
	wsReq, err := aliceWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob", Message: ptr("join as external")})
	if err != nil || wsReq.WorkspaceID == nil || *wsReq.WorkspaceID != "ws1" {
		t.Fatalf("workspace send = %#v, err=%v", wsReq, err)
	}
	if rec, err := alice.FindContactRequest(ctx, wsReq.ID); err != nil || rec != nil {
		t.Fatalf("personal alice read workspace request = %#v, err=%v", rec, err)
	}
	if rec, err := bob.FindContactRequest(ctx, wsReq.ID); err != nil || rec == nil || rec.ID != wsReq.ID {
		t.Fatalf("personal bob read workspace request = %#v, err=%v", rec, err)
	}
	pendingStatus := "pending"
	bobIncoming, err := bob.QueryContactRequests(ctx, store.QueryContactRequestsParams{
		Direction: "incoming", Status: &pendingStatus,
	})
	if err != nil || bobIncoming.Total != 1 || bobIncoming.Items[0].ID != wsReq.ID {
		t.Fatalf("bob personal incoming workspace invitation = %#v, err=%v", bobIncoming, err)
	}
	wsAccepted, err := bob.AcceptContactRequest(ctx, wsReq.ID)
	if err != nil || wsAccepted.Status != "accepted" {
		t.Fatalf("personal accept workspace invitation = %#v, err=%v", wsAccepted, err)
	}
	// Bob is now an external contact of ws1: he sees the paired member and no
	// requests in the workspace scope.
	if bobWSList, err := bobWS.QueryContactRequests(ctx, store.QueryContactRequestsParams{}); err != nil ||
		bobWSList.Total != 0 || len(bobWSList.Items) != 0 {
		t.Fatalf("external bob workspace requests = %#v, err=%v", bobWSList, err)
	}
	wsContacts, err := bobWS.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || wsContacts.Total != 1 || wsContacts.Items[0].WorkspaceID == nil ||
		*wsContacts.Items[0].WorkspaceID != "ws1" || wsContacts.Items[0].ContactUserID == nil ||
		*wsContacts.Items[0].ContactUserID != "alice" {
		t.Fatalf("workspace contacts after accept = %#v, err=%v", wsContacts, err)
	}
	if personalBob, err := bob.QueryContacts(ctx, store.QueryContactsParams{}); err != nil || personalBob.Total != 2 {
		t.Fatalf("personal bob contacts after workspace accept = %#v, err=%v", personalBob, err)
	} else {
		for _, item := range personalBob.Items {
			if item.WorkspaceID != nil {
				t.Fatalf("personal bob contacts leaked workspace row: %#v", item)
			}
		}
	}

	// Deleting the workspace cascades workspace requests and contacts.
	if _, err := testDB.ExecContext(ctx, `DELETE FROM workspaces WHERE id = 'ws1'`); err != nil {
		t.Fatalf("delete workspace: %v", err)
	}
	if rec, err := bob.FindContactRequest(ctx, wsReq.ID); err != nil || rec != nil {
		t.Fatalf("workspace request after cascade = %#v, err=%v", rec, err)
	}
	if _, err := testDB.ExecContext(ctx, `DELETE FROM users WHERE id = 'carol'`); err != nil {
		t.Fatalf("delete carol: %v", err)
	}
	var count int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM user_contact_requests WHERE addressee_id = 'carol' OR requester_id = 'carol'`).Scan(&count); err != nil {
		t.Fatalf("count requests after user delete: %v", err)
	}
	if count != 0 {
		t.Fatalf("requests referencing deleted user remained: %d", count)
	}
}

func TestContactTagStoreCRUDUniqueAssignmentsAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")

	ctx := testContext(t)
	alice := newContactStoreFor("alice", nil)
	bob := newContactStoreFor("bob", nil)
	aliceWS := newContactStoreFor("alice", strRef("ws1"))
	personalContact, err := alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("bob"), Remark: ptr("Bob P")})
	if err != nil {
		t.Fatalf("create personal contact: %v", err)
	}
	wsContact, err := aliceWS.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("bob"), Remark: ptr("Bob W")})
	if err != nil {
		t.Fatalf("create workspace contact: %v", err)
	}
	bobContact, err := bob.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("carol")})
	if err != nil {
		t.Fatalf("create bob contact: %v", err)
	}

	work, err := alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: "  Work  ", Color: ptr("  #fff  "), SortOrder: intPtr(2)})
	if err != nil {
		t.Fatalf("CreateContactTag work: %v", err)
	}
	if work.UserID != "alice" || work.Name != "Work" || work.Color == nil || *work.Color != "#fff" || work.SortOrder != 2 {
		t.Fatalf("unexpected tag: %#v", work)
	}
	family, err := alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: "Family", SortOrder: intPtr(1)})
	if err != nil || family.Color != nil || family.SortOrder != 1 {
		t.Fatalf("CreateContactTag family = %#v, err=%v", family, err)
	}
	_, err = alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: " Work "})
	requireStoreError(t, err, store.ErrContactTagNameConflict)
	_, err = alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: " "})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: string(make([]rune, 65))})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: "longcolor", Color: ptr(string(make([]rune, 40)))})
	requireStoreError(t, err, store.ErrInvalidInput)
	// Same tag name is allowed for another user.
	if _, err := bob.CreateContactTag(ctx, store.CreateContactTagInput{Name: "Work"}); err != nil {
		t.Fatalf("bob tag same name: %v", err)
	}

	if rec, err := bob.FindContactTag(ctx, work.ID); err != nil || rec != nil {
		t.Fatalf("bob FindContactTag alice = %#v, err=%v", rec, err)
	}
	if rec, err := bob.UpdateContactTag(ctx, work.ID, store.ContactTagUpdate{Name: store.SetOptional("Hacked")}); err != nil || rec != nil {
		t.Fatalf("bob UpdateContactTag alice = %#v, err=%v", rec, err)
	}
	if deleted, err := bob.DeleteContactTag(ctx, work.ID); err != nil || deleted != 0 {
		t.Fatalf("bob DeleteContactTag alice = %d, err=%v", deleted, err)
	}

	tags, total, err := alice.QueryContactTags(ctx, 0, 0)
	if err != nil || total != 2 || len(tags) != 2 || tags[0].ID != family.ID || tags[1].ID != work.ID {
		t.Fatalf("QueryContactTags order = %#v total=%d err=%v", tags, total, err)
	}
	tagsPage, total, err := alice.QueryContactTags(ctx, 0, 1)
	if err != nil || total != 2 || len(tagsPage) != 1 || tagsPage[0].ID != family.ID {
		t.Fatalf("QueryContactTags page = %#v total=%d err=%v", tagsPage, total, err)
	}

	updated, err := alice.UpdateContactTag(ctx, work.ID, store.ContactTagUpdate{
		Name:      store.SetOptional("Clients"),
		Color:     store.ClearOptional[*string](),
		SortOrder: store.SetOptional(0),
	})
	if err != nil || updated == nil || updated.Name != "Clients" || updated.Color != nil || updated.SortOrder != 0 {
		t.Fatalf("UpdateContactTag = %#v, err=%v", updated, err)
	}
	_, err = alice.UpdateContactTag(ctx, work.ID, store.ContactTagUpdate{Name: store.SetOptional("Family")})
	requireStoreError(t, err, store.ErrContactTagNameConflict)

	assignment, err := alice.AssignContactTag(ctx, work.ID, personalContact.ID)
	if err != nil {
		t.Fatalf("AssignContactTag personal: %v", err)
	}
	if assignment.TagID != work.ID || assignment.ContactID != personalContact.ID || assignment.UserID != "alice" {
		t.Fatalf("unexpected assignment: %#v", assignment)
	}
	_, err = alice.AssignContactTag(ctx, work.ID, personalContact.ID)
	requireStoreError(t, err, store.ErrContactTagAssignmentConflict)
	_, err = bob.AssignContactTag(ctx, work.ID, bobContact.ID)
	requireStoreError(t, err, store.ErrContactTagNotFound)
	_, err = alice.AssignContactTag(ctx, work.ID, bobContact.ID)
	requireStoreError(t, err, store.ErrContactNotFound)
	_, err = alice.AssignContactTag(ctx, work.ID, wsContact.ID)
	requireStoreError(t, err, store.ErrContactNotFound)
	if _, err := aliceWS.AssignContactTag(ctx, work.ID, wsContact.ID); err != nil {
		t.Fatalf("workspace AssignContactTag: %v", err)
	}

	tagsForContact, err := alice.ListTagsForContact(ctx, personalContact.ID)
	if err != nil || len(tagsForContact) != 1 || tagsForContact[0].ID != work.ID {
		t.Fatalf("ListTagsForContact = %#v, err=%v", tagsForContact, err)
	}
	if _, err := bob.ListTagsForContact(ctx, personalContact.ID); err == nil {
		t.Fatalf("cross user ListTagsForContact unexpectedly succeeded")
	}
	contactsByTag, err := alice.ListTagContacts(ctx, work.ID, 0, 0)
	if err != nil || contactsByTag.Total != 1 || len(contactsByTag.Items) != 1 || contactsByTag.Items[0].ID != personalContact.ID {
		t.Fatalf("ListTagContacts personal = %#v, err=%v", contactsByTag, err)
	}
	wsContactsByTag, err := aliceWS.ListTagContacts(ctx, work.ID, 0, 0)
	if err != nil || wsContactsByTag.Total != 1 || wsContactsByTag.Items[0].ID != wsContact.ID {
		t.Fatalf("ListTagContacts workspace = %#v, err=%v", wsContactsByTag, err)
	}
	if _, err := bob.ListTagContacts(ctx, work.ID, 0, 0); err == nil {
		t.Fatalf("cross user ListTagContacts unexpectedly succeeded")
	}

	tagID := work.ID
	taggedPersonal, err := alice.QueryContacts(ctx, store.QueryContactsParams{TagID: &tagID})
	if err != nil || taggedPersonal.Total != 1 || taggedPersonal.Items[0].ID != personalContact.ID {
		t.Fatalf("QueryContacts tag personal = %#v, err=%v", taggedPersonal, err)
	}
	taggedWS, err := aliceWS.QueryContacts(ctx, store.QueryContactsParams{TagID: &tagID})
	if err != nil || taggedWS.Total != 1 || taggedWS.Items[0].ID != wsContact.ID {
		t.Fatalf("QueryContacts tag workspace = %#v, err=%v", taggedWS, err)
	}

	if deleted, err := alice.UnassignContactTag(ctx, work.ID, personalContact.ID); err != nil || deleted != 1 {
		t.Fatalf("UnassignContactTag = %d, err=%v", deleted, err)
	}
	if deleted, err := alice.UnassignContactTag(ctx, work.ID, personalContact.ID); err != nil || deleted != 0 {
		t.Fatalf("UnassignContactTag repeat = %d, err=%v", deleted, err)
	}

	// Deleting a tag cascades its assignments; deleting a contact cascades too.
	if _, err := alice.AssignContactTag(ctx, work.ID, personalContact.ID); err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if deleted, err := alice.DeleteContactTag(ctx, work.ID); err != nil || deleted != 1 {
		t.Fatalf("DeleteContactTag = %d, err=%v", deleted, err)
	}
	var assignmentCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM user_contact_tag_assignments WHERE tag_id::text = $1`, work.ID).Scan(&assignmentCount); err != nil {
		t.Fatalf("count assignments after tag delete: %v", err)
	}
	if assignmentCount != 0 {
		t.Fatalf("assignments remained after tag delete: %d", assignmentCount)
	}
	secondTag, err := alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: "VIP"})
	if err != nil {
		t.Fatalf("create second tag: %v", err)
	}
	if _, err := alice.AssignContactTag(ctx, secondTag.ID, personalContact.ID); err != nil {
		t.Fatalf("assign second tag: %v", err)
	}
	if deleted, err := alice.DeleteContact(ctx, personalContact.ID); err != nil || deleted != 2 {
		t.Fatalf("delete contact = %d, err=%v", deleted, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM user_contact_tag_assignments WHERE contact_id::text = $1`, personalContact.ID).Scan(&assignmentCount); err != nil {
		t.Fatalf("count assignments after contact delete: %v", err)
	}
	if assignmentCount != 0 {
		t.Fatalf("assignments remained after contact delete: %d", assignmentCount)
	}
	if rec, err := alice.FindContactTag(ctx, secondTag.ID); err != nil || rec == nil {
		t.Fatalf("tag should survive contact delete: %#v, err=%v", rec, err)
	}
}
