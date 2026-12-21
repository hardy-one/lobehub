package store_test

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const (
	carolLinkShareID = "11111111-1111-4111-8111-111111111111"
	carolCardShareID = "22222222-2222-4222-8222-222222222222"
	aliceLinkShareID = "33333333-3333-4333-8333-333333333333"
)

func insertAgentShareFixture(t *testing.T, id, agentID, visibility, slug string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_shares (id, agent_id, visibility, share_config)
		VALUES ($1::uuid, $2, $3, jsonb_build_object('slug', $4::text))`,
		id, agentID, visibility, slug)
}

func insertAgentShareGrantFixture(t *testing.T, shareID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_share_grants (share_id, user_id, source)
		VALUES ($1::uuid, $2, '{}'::jsonb)`, shareID, userID)
}

func setContactUserProfile(t *testing.T, id, username, fullName, avatar string) {
	t.Helper()
	execSQL(t, `UPDATE users SET username = $2, full_name = $3, avatar = $4 WHERE id = $1`,
		id, username, fullName, avatar)
}

func requireContactForbidden(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, store.ErrContactForbidden) || !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("error = %v, want ErrContactForbidden/ErrPermissionDenied", err)
	}
}

func TestContactRelationshipStoreRolesAddressBookProfilesAndExternal(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertUser(t, "erin")
	setContactUserProfile(t, "alice", "alice", "Alice Owner", "a.png")
	setContactUserProfile(t, "bob", "bob", "Bob Member", "b.png")
	setContactUserProfile(t, "carol", "carol", "Carol Viewer", "c.png")
	setContactUserProfile(t, "dave", "dave", "Dave External", "d.png")
	setContactUserProfile(t, "erin", "erin", "Erin Outsider", "e.png")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws1", "bob", "member")
	insertWorkspaceMemberRole(t, "ws1", "carol", "viewer")
	insertWorkspaceMemberRole(t, "ws2", "alice", "owner")
	insertAgent(t, "agt_carol", "carol", nil, "private")
	insertAgent(t, "agt_card", "carol", nil, "private")
	insertAgent(t, "agt_private", "carol", nil, "private")
	insertAgent(t, "agt_alice", "alice", nil, "private")
	insertAgentShareFixture(t, carolLinkShareID, "agt_carol", "link", "carol-agent")
	insertAgentShareFixture(t, carolCardShareID, "agt_card", "card", "card-agent")
	insertAgentShareFixture(t, aliceLinkShareID, "agt_alice", "link", "alice-agent")

	ctx := testContext(t)
	alice := newContactStoreFor("alice", nil)
	bob := newContactStoreFor("bob", nil)
	carol := newContactStoreFor("carol", nil)
	dave := newContactStoreFor("dave", nil)
	erin := newContactStoreFor("erin", nil)
	aliceWS := newContactStoreFor("alice", strRef("ws1"))
	bobWS := newContactStoreFor("bob", strRef("ws1"))
	carolWS := newContactStoreFor("carol", strRef("ws1"))
	daveWS := newContactStoreFor("dave", strRef("ws1"))
	aliceWS2 := newContactStoreFor("alice", strRef("ws2"))

	// Scope roles: personal, active member with raw role, external after a
	// workspace pairing, and forbidden for an unrelated user.
	if role, memberRole, err := alice.ScopeRole(ctx); err != nil || role != "personal" || memberRole != "" {
		t.Fatalf("personal role = %q/%q err=%v", role, memberRole, err)
	}
	if role, memberRole, err := aliceWS.ScopeRole(ctx); err != nil || role != "member" || memberRole != "owner" {
		t.Fatalf("alice ws role = %q/%q err=%v", role, memberRole, err)
	}
	if role, memberRole, err := bobWS.ScopeRole(ctx); err != nil || role != "member" || memberRole != "member" {
		t.Fatalf("bob ws role = %q/%q err=%v", role, memberRole, err)
	}
	if role, memberRole, err := carolWS.ScopeRole(ctx); err != nil || role != "member" || memberRole != "viewer" {
		t.Fatalf("carol ws role = %q/%q err=%v", role, memberRole, err)
	}
	if _, _, err := daveWS.ScopeRole(ctx); err == nil {
		t.Fatal("unrelated user scope role unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if _, err := daveWS.ListAddressBook(ctx); err == nil {
		t.Fatal("unrelated user ListAddressBook unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}

	// Bob invites Dave to be an external contact of ws1; Alice also sends a
	// pending invitation. Dave answers Bob's invitation from his personal
	// space and becomes an external contact of ws1.
	bobInvite, err := bobWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "dave"})
	if err != nil || bobInvite.WorkspaceID == nil || *bobInvite.WorkspaceID != "ws1" {
		t.Fatalf("bob invite dave = %#v err=%v", bobInvite, err)
	}
	aliceInvite, err := aliceWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "dave"})
	if err != nil || aliceInvite.WorkspaceID == nil || *aliceInvite.WorkspaceID != "ws1" {
		t.Fatalf("alice invite dave = %#v err=%v", aliceInvite, err)
	}
	if rec, err := dave.FindContactRequest(ctx, bobInvite.ID); err != nil || rec == nil || rec.ID != bobInvite.ID {
		t.Fatalf("dave personal find workspace invite = %#v err=%v", rec, err)
	}
	pending := "pending"
	incoming, err := dave.QueryContactRequests(ctx, store.QueryContactRequestsParams{
		Direction: "incoming", Status: &pending,
	})
	if err != nil || incoming.Total != 2 {
		t.Fatalf("dave personal incoming invitations = %#v err=%v", incoming, err)
	}
	accepted, err := dave.AcceptContactRequest(ctx, bobInvite.ID)
	if err != nil || accepted.Status != "accepted" || accepted.WorkspaceID == nil || *accepted.WorkspaceID != "ws1" {
		t.Fatalf("dave accept workspace invite = %#v err=%v", accepted, err)
	}
	if role, _, err := daveWS.ScopeRole(ctx); err != nil || role != "external" {
		t.Fatalf("dave ws role = %q err=%v", role, err)
	}
	// External dave sees only the paired member in ws1.
	daveBook, err := daveWS.ListAddressBook(ctx)
	if err != nil || len(daveBook) != 1 || daveBook[0].Type != "user" || daveBook[0].User == nil ||
		daveBook[0].User.ID != "bob" || daveBook[0].External {
		t.Fatalf("dave address book = %#v err=%v", daveBook, err)
	}
	if _, err := daveWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "erin"}); err == nil {
		t.Fatal("external dave send request unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if _, err := daveWS.SearchContacts(ctx, "@alice"); err != nil {
		t.Fatalf("external search error = %v", err)
	} else if results, _ := daveWS.SearchContacts(ctx, "@alice"); len(results) != 0 {
		t.Fatalf("external search leaked results: %#v", results)
	}

	// Member address book: Dave is an external contact; only Bob opened to him.
	aliceBook, err := aliceWS.ListAddressBook(ctx)
	if err != nil || len(aliceBook) != 1 || aliceBook[0].User == nil || aliceBook[0].User.ID != "dave" ||
		!aliceBook[0].External || aliceBook[0].OpenedToMe {
		t.Fatalf("alice ws address book = %#v err=%v", aliceBook, err)
	}
	bobBook, err := bobWS.ListAddressBook(ctx)
	if err != nil || len(bobBook) != 1 || bobBook[0].User == nil || bobBook[0].User.ID != "dave" ||
		!bobBook[0].External || !bobBook[0].OpenedToMe {
		t.Fatalf("bob ws address book = %#v err=%v", bobBook, err)
	}

	// Open to external: member opens themselves, pairing both directions and
	// idempotently; viewer/external/personal/non-external/self are refused.
	if err := aliceWS.OpenToExternal(ctx, "dave"); err != nil {
		t.Fatalf("alice open to dave: %v", err)
	}
	if err := aliceWS.OpenToExternal(ctx, "dave"); err != nil {
		t.Fatalf("alice open to dave repeat: %v", err)
	}
	aliceBook, err = aliceWS.ListAddressBook(ctx)
	if err != nil || len(aliceBook) != 1 || !aliceBook[0].OpenedToMe {
		t.Fatalf("alice ws address book after open = %#v err=%v", aliceBook, err)
	}
	daveBook, err = daveWS.ListAddressBook(ctx)
	if err != nil || len(daveBook) != 2 {
		t.Fatalf("dave ws address book after alice open = %#v err=%v", daveBook, err)
	}
	if err := bobWS.OpenToExternal(ctx, "alice"); err == nil {
		t.Fatal("open to member unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactNotFound)
	}
	if err := aliceWS.OpenToExternal(ctx, "carol"); err == nil {
		t.Fatal("open to member carol unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactNotFound)
	}
	if err := aliceWS.OpenToExternal(ctx, "alice"); err == nil {
		t.Fatal("open to self unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactNotFound)
	}
	if err := carolWS.OpenToExternal(ctx, "dave"); err == nil {
		t.Fatal("viewer open to external unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if err := alice.OpenToExternal(ctx, "dave"); err == nil {
		t.Fatal("personal open to external unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if err := daveWS.OpenToExternal(ctx, "alice"); err == nil {
		t.Fatal("external open to member unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}

	// Agent link share resolution: CreateContact accepts a pasted /a/<slug>
	// link, a slug or a share id; card/private shares do not resolve.
	byLink, err := alice.CreateContact(ctx, store.CreateContactInput{
		Type:       "agent",
		AgentShare: ptr("https://app.example/a/Carol-Agent"),
		Remark:     ptr("Carol's Agent"),
	})
	if err != nil || byLink.AgentID == nil || *byLink.AgentID != "agt_carol" || byLink.WorkspaceID != nil {
		t.Fatalf("create agent by link = %#v err=%v", byLink, err)
	}
	if _, err := alice.CreateContact(ctx, store.CreateContactInput{
		Type:       "agent",
		AgentShare: ptr("carol-agent"),
	}); err == nil {
		t.Fatal("duplicate agent share contact unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactAgentConflict)
	}
	byShareID, err := bob.CreateContact(ctx, store.CreateContactInput{
		Type:    "agent",
		AgentID: ptr(carolLinkShareID),
	})
	if err != nil || byShareID.AgentID == nil || *byShareID.AgentID != "agt_carol" {
		t.Fatalf("create agent by share id = %#v err=%v", byShareID, err)
	}
	if _, err := alice.CreateContact(ctx, store.CreateContactInput{
		Type:       "agent",
		AgentShare: ptr(carolCardShareID),
	}); err == nil {
		t.Fatal("card share unexpectedly resolved as link share")
	} else {
		requireStoreError(t, err, store.ErrContactShareNotFound)
	}
	if _, err := carol.CreateContact(ctx, store.CreateContactInput{
		Type:       "agent",
		AgentShare: ptr("carol-agent"),
	}); err == nil {
		t.Fatal("own agent share unexpectedly added")
	} else {
		requireStoreError(t, err, store.ErrInvalidInput)
	}

	// Card share availability follows the live grant.
	execSQL(t, `INSERT INTO user_contacts (user_id, workspace_id, type, agent_id, remark)
		VALUES ('alice', NULL, 'agent', 'agt_card', 'Card Agent')`)
	aliceBook, err = alice.ListAddressBook(ctx)
	if err != nil || len(aliceBook) != 2 {
		t.Fatalf("alice personal book = %#v err=%v", aliceBook, err)
	}
	var cardItem *store.AddressBookItemRecord
	for _, item := range aliceBook {
		if item.Type == "agent" && item.Agent != nil && item.Agent.AgentID == "agt_card" {
			cardItem = item
		}
	}
	if cardItem == nil || cardItem.Available || cardItem.Agent.ShareID != carolCardShareID ||
		cardItem.Agent.Owner == nil || cardItem.Agent.Owner.ID != "carol" {
		t.Fatalf("card agent item = %#v", cardItem)
	}
	insertAgentShareGrantFixture(t, carolCardShareID, "alice")
	aliceBook, err = alice.ListAddressBook(ctx)
	if err != nil {
		t.Fatalf("alice personal book after grant: %v", err)
	}
	for _, item := range aliceBook {
		if item.Type == "agent" && item.Agent != nil && item.Agent.AgentID == "agt_card" {
			if !item.Available {
				t.Fatalf("granted card agent unavailable: %#v", item)
			}
		}
		if item.Type == "agent" && item.Agent != nil && item.Agent.AgentID == "agt_carol" {
			if !item.Available || item.Remark == nil || *item.Remark != "Carol's Agent" ||
				item.Agent.Slug == nil || *item.Agent.Slug != "carol-agent" ||
				item.Agent.Owner == nil || item.Agent.Owner.Username == nil ||
				*item.Agent.Owner.Username != "carol" {
				t.Fatalf("link agent item = %#v", item)
			}
		}
	}
	// Workspace member sees the shared workspace agent; external dave does not.
	if _, err := bobWS.CreateContact(ctx, store.CreateContactInput{
		Type: "agent", AgentShare: ptr("carol-agent"),
	}); err != nil {
		t.Fatalf("bob ws add agent share: %v", err)
	}
	bobBook, err = bobWS.ListAddressBook(ctx)
	if err != nil || len(bobBook) != 2 {
		t.Fatalf("bob ws book with agent = %#v err=%v", bobBook, err)
	}
	daveBook, err = daveWS.ListAddressBook(ctx)
	if err != nil {
		t.Fatalf("dave ws book: %v", err)
	}
	for _, item := range daveBook {
		if item.Type == "agent" {
			t.Fatalf("external dave saw agent: %#v", item)
		}
	}

	// SearchContacts: exact username and link share handles, no fuzzy search.
	results, err := alice.SearchContacts(ctx, "@Carol")
	if err != nil || len(results) != 1 || results[0].Type != "user" || results[0].User == nil ||
		results[0].User.ID != "carol" || results[0].Relation != "none" {
		t.Fatalf("search @Carol = %#v err=%v", results, err)
	}
	results, err = bobWS.SearchContacts(ctx, "@alice")
	if err != nil || len(results) != 1 || results[0].Type != "user" || results[0].Relation != "member" {
		t.Fatalf("search @alice in ws1 = %#v err=%v", results, err)
	}
	results, err = bobWS.SearchContacts(ctx, "dave")
	if err != nil || len(results) != 1 || results[0].Type != "user" || results[0].Relation != "contact" {
		t.Fatalf("search dave in ws1 = %#v err=%v", results, err)
	}
	results, err = alice.SearchContacts(ctx, "https://app.example/a/Carol-Agent?ref=1")
	if err != nil || len(results) != 1 || results[0].Type != "agent" || results[0].Agent == nil ||
		results[0].Agent.AgentID != "agt_carol" || results[0].Relation != "contact" {
		t.Fatalf("search agent URL = %#v err=%v", results, err)
	}
	results, err = carol.SearchContacts(ctx, carolLinkShareID)
	if err != nil || len(results) != 1 || results[0].Type != "agent" || results[0].Relation != "self" {
		t.Fatalf("search agent share id = %#v err=%v", results, err)
	}
	results, err = alice.SearchContacts(ctx, "card-agent")
	if err != nil || len(results) != 0 {
		t.Fatalf("search card share = %#v err=%v", results, err)
	}
	results, err = alice.SearchContacts(ctx, "missing-handle")
	if err != nil || len(results) != 0 {
		t.Fatalf("search missing = %#v err=%v", results, err)
	}

	// ResolveAgentShare mirrors the link share lookup.
	agentProfile, relation, err := alice.ResolveAgentShare(ctx, "https://app.example/a/Carol-Agent")
	if err != nil || agentProfile.AgentID != "agt_carol" || agentProfile.ShareID != carolLinkShareID ||
		relation != "contact" {
		t.Fatalf("resolve agent share = %#v/%q err=%v", agentProfile, relation, err)
	}
	if _, relation, err := alice.ResolveAgentShare(ctx, "alice-agent"); err != nil || relation != "self" {
		t.Fatalf("resolve own share relation = %q err=%v", relation, err)
	}
	if _, _, err := alice.ResolveAgentShare(ctx, "card-agent"); err == nil {
		t.Fatal("resolve card share unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactShareNotFound)
	}
	if _, _, err := alice.ResolveAgentShare(ctx, "missing-share"); err == nil {
		t.Fatal("resolve missing share unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactShareNotFound)
	}

	// Relation: self, member, contact, request_sent/received and none.
	cases := []struct {
		store *store.ContactStore
		other string
		want  string
	}{
		{aliceWS, "alice", "self"},
		{aliceWS, "bob", "member"},
		{aliceWS, "dave", "contact"},
		{aliceWS, "erin", "none"},
		{daveWS, "bob", "contact"},
		{daveWS, "carol", "none"},
	}
	for _, tc := range cases {
		got, err := tc.store.ContactRelation(ctx, tc.other)
		if err != nil || got != tc.want {
			t.Fatalf("relation %s -> %q err=%v", tc.other, got, err)
		}
	}
	personalReq, err := alice.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "erin"})
	if err != nil {
		t.Fatalf("personal request to erin: %v", err)
	}
	if got, err := alice.ContactRelation(ctx, "erin"); err != nil || got != "request_sent" {
		t.Fatalf("personal request_sent relation = %q err=%v", got, err)
	}
	if got, err := erin.ContactRelation(ctx, "alice"); err != nil || got != "request_received" {
		t.Fatalf("personal request_received relation = %q err=%v", got, err)
	}
	if _, err := erin.DeclineContactRequest(ctx, personalReq.ID); err != nil {
		t.Fatalf("decline personal request: %v", err)
	}

	// ListPeople: members plus opened externals for a member; paired members
	// for an external; query filtering and limit/hasMore.
	people, err := aliceWS.ListPeople(ctx, 10, nil)
	if err != nil || people.HasMore || len(people.People) != 3 {
		t.Fatalf("alice ws people = %#v err=%v", people, err)
	}
	people, err = aliceWS.ListPeople(ctx, 2, nil)
	if err != nil || !people.HasMore || len(people.People) != 2 {
		t.Fatalf("alice ws people limit 2 = %#v err=%v", people, err)
	}
	query := "@dave"
	people, err = aliceWS.ListPeople(ctx, 10, &query)
	if err != nil || people.HasMore || len(people.People) != 1 || people.People[0].ID != "dave" {
		t.Fatalf("alice ws people query = %#v err=%v", people, err)
	}
	people, err = daveWS.ListPeople(ctx, 10, nil)
	if err != nil || people.HasMore || len(people.People) != 2 {
		t.Fatalf("dave ws people = %#v err=%v", people, err)
	}
	if _, err := aliceWS.ListPeople(ctx, 101, nil); err == nil {
		t.Fatal("limit 101 unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrInvalidInput)
	}

	// Profile aggregation: public profile, relation and link shares only.
	profile, err := alice.ContactProfile(ctx, "carol")
	if err != nil || profile.User == nil || profile.User.ID != "carol" ||
		profile.User.Username == nil || *profile.User.Username != "carol" ||
		profile.Relation != "none" || len(profile.SharedAgents) != 1 ||
		profile.SharedAgents[0].AgentID != "agt_carol" || profile.SharedAgents[0].ShareID != carolLinkShareID {
		t.Fatalf("carol profile = %#v err=%v", profile, err)
	}
	if _, err := alice.ContactProfile(ctx, "missing"); err == nil {
		t.Fatal("missing profile unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactUserNotFound)
	}

	// External workspaces: independent of active scope, only while paired with
	// an active member and not a member oneself.
	workspaces, err := dave.ListExternalWorkspaces(ctx)
	if err != nil || len(workspaces) != 1 || workspaces[0].ID != "ws1" || workspaces[0].Name != "ws1" {
		t.Fatalf("dave external workspaces = %#v err=%v", workspaces, err)
	}
	workspaces, err = aliceWS2.ListExternalWorkspaces(ctx)
	if err != nil || len(workspaces) != 0 {
		t.Fatalf("alice ws2 external workspaces = %#v err=%v", workspaces, err)
	}

	// RemoveExternal: member (non-manager) is refused, unknown is NotFound,
	// owner deletes all pairings and cancels pending workspace invitations.
	if err := bobWS.RemoveExternal(ctx, "dave"); err == nil {
		t.Fatal("member RemoveExternal unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if err := aliceWS.RemoveExternal(ctx, "erin"); err == nil {
		t.Fatal("RemoveExternal non-external unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactNotFound)
	}
	if err := aliceWS.RemoveExternal(ctx, "dave"); err != nil {
		t.Fatalf("owner RemoveExternal dave: %v", err)
	}
	if workspaces, err := dave.ListExternalWorkspaces(ctx); err != nil || len(workspaces) != 0 {
		t.Fatalf("dave external workspaces after remove = %#v err=%v", workspaces, err)
	}
	if _, _, err := daveWS.ScopeRole(ctx); err == nil {
		t.Fatal("removed external still has workspace scope role")
	} else {
		requireContactForbidden(t, err)
	}
	var cancelledStatus string
	if err := testDB.QueryRowContext(ctx,
		`SELECT status FROM user_contact_requests WHERE id = $1::uuid`, aliceInvite.ID).Scan(&cancelledStatus); err != nil {
		t.Fatalf("query cancelled invite: %v", err)
	}
	if cancelledStatus != "cancelled" {
		t.Fatalf("pending invite status = %q, want cancelled", cancelledStatus)
	}
	var pairCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM user_contacts WHERE workspace_id = 'ws1' AND (user_id = 'dave' OR contact_user_id = 'dave')`).Scan(&pairCount); err != nil {
		t.Fatalf("count dave pairings: %v", err)
	}
	if pairCount != 0 {
		t.Fatalf("dave workspace pairings remained: %d", pairCount)
	}
}

func TestContactStoreBidirectionalDeleteAndWorkspaceInvitationSemantics(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertUser(t, "erin")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws1", "bob", "member")
	insertWorkspaceMemberRole(t, "ws1", "carol", "viewer")

	ctx := testContext(t)
	alice := newContactStoreFor("alice", nil)
	bob := newContactStoreFor("bob", nil)
	erin := newContactStoreFor("erin", nil)
	aliceWS := newContactStoreFor("alice", strRef("ws1"))
	bobWS := newContactStoreFor("bob", strRef("ws1"))
	carolWS := newContactStoreFor("carol", strRef("ws1"))

	// CreateContact user writes both directions, keeping the caller's notes on
	// their own row and defaults on the reverse row.
	contact, err := alice.CreateContact(ctx, store.CreateContactInput{
		Type:          "user",
		ContactUserID: ptr("bob"),
		Remark:        ptr("Buddy"),
		Description:   ptr("friend"),
		Phones:        []string{"123"},
		Metadata:      map[string]any{"source": "manual"},
	})
	if err != nil || contact.Remark == nil || *contact.Remark != "Buddy" {
		t.Fatalf("create personal contact = %#v err=%v", contact, err)
	}
	bobContacts, err := bob.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || bobContacts.Total != 1 || bobContacts.Items[0].ContactUserID == nil ||
		*bobContacts.Items[0].ContactUserID != "alice" || bobContacts.Items[0].Remark != nil ||
		bobContacts.Items[0].Description != nil || bobContacts.Items[0].Phones != nil ||
		bobContacts.Items[0].Metadata != nil {
		t.Fatalf("reverse contact = %#v err=%v", bobContacts, err)
	}
	if _, err := bob.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("alice")}); err == nil {
		t.Fatal("reverse duplicate create unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactUserConflict)
	}
	if _, err := alice.CreateContact(ctx, store.CreateContactInput{Type: "user", ContactUserID: ptr("bob")}); err == nil {
		t.Fatal("duplicate create unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactUserConflict)
	}
	// Tag assignment cascades when either side is deleted.
	tag, err := alice.CreateContactTag(ctx, store.CreateContactTagInput{Name: "Friends"})
	if err != nil {
		t.Fatalf("create tag: %v", err)
	}
	if _, err := alice.AssignContactTag(ctx, tag.ID, contact.ID); err != nil {
		t.Fatalf("assign tag: %v", err)
	}
	if deleted, err := alice.DeleteContact(ctx, contact.ID); err != nil || deleted != 2 {
		t.Fatalf("delete personal pair = %d err=%v", deleted, err)
	}
	if rec, err := bob.FindContact(ctx, contact.ID); err != nil || rec != nil {
		t.Fatalf("reverse row after delete = %#v err=%v", rec, err)
	}
	if recs, err := bob.QueryContacts(ctx, store.QueryContactsParams{}); err != nil || recs.Total != 0 {
		t.Fatalf("bob contacts after delete = %#v err=%v", recs, err)
	}
	var assignments int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM user_contact_tag_assignments WHERE tag_id::text = $1`, tag.ID).Scan(&assignments); err != nil {
		t.Fatalf("count assignments: %v", err)
	}
	if assignments != 0 {
		t.Fatalf("tag assignments remained: %d", assignments)
	}

	// Workspace member adds an external pair; the target must not be a member,
	// and a viewer/external cannot create.
	if _, err := aliceWS.CreateContact(ctx, store.CreateContactInput{
		Type: "user", ContactUserID: ptr("bob"),
	}); err == nil {
		t.Fatal("workspace member contact for member unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactMemberConflict)
	}
	wsPair, err := aliceWS.CreateContact(ctx, store.CreateContactInput{
		Type: "user", ContactUserID: ptr("dave"), Remark: ptr("External Dave"),
	})
	if err != nil || wsPair.WorkspaceID == nil || *wsPair.WorkspaceID != "ws1" {
		t.Fatalf("workspace external create = %#v err=%v", wsPair, err)
	}
	daveWS := newContactStoreFor("dave", strRef("ws1"))
	daveContacts, err := daveWS.QueryContacts(ctx, store.QueryContactsParams{})
	if err != nil || daveContacts.Total != 1 || daveContacts.Items[0].ContactUserID == nil ||
		*daveContacts.Items[0].ContactUserID != "alice" {
		t.Fatalf("dave external reverse = %#v err=%v", daveContacts, err)
	}
	if _, err := carolWS.CreateContact(ctx, store.CreateContactInput{
		Type: "user", ContactUserID: ptr("erin"),
	}); err == nil {
		t.Fatal("viewer create contact unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if _, err := daveWS.CreateContact(ctx, store.CreateContactInput{
		Type: "user", ContactUserID: ptr("alice"),
	}); err == nil {
		t.Fatal("external create contact unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	if deleted, err := aliceWS.DeleteContact(ctx, wsPair.ID); err != nil || deleted != 2 {
		t.Fatalf("delete workspace pair = %d err=%v", deleted, err)
	}

	// Workspace invitation: active-member addressee is refused; requester must
	// still be a member at accept time; an existing member addressee conflicts.
	if _, err := aliceWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "bob"}); err == nil {
		t.Fatal("workspace request to member unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactMemberConflict)
	}
	if _, err := carolWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "erin"}); err == nil {
		t.Fatal("viewer workspace request unexpectedly succeeded")
	} else {
		requireContactForbidden(t, err)
	}
	leftInvite, err := bobWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "erin"})
	if err != nil {
		t.Fatalf("bob invite erin: %v", err)
	}
	if _, err := testDB.ExecContext(ctx,
		`UPDATE workspace_members SET deleted_at = now() WHERE workspace_id = 'ws1' AND user_id = 'bob'`); err != nil {
		t.Fatalf("soft delete bob membership: %v", err)
	}
	if _, err := erin.AcceptContactRequest(ctx, leftInvite.ID); err == nil {
		t.Fatal("accept after requester left unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactRequestNotFound)
	}
	if _, err := testDB.ExecContext(ctx,
		`UPDATE workspace_members SET deleted_at = NULL WHERE workspace_id = 'ws1' AND user_id = 'bob'`); err != nil {
		t.Fatalf("restore bob membership: %v", err)
	}

	// A request addressed to a person who joined the workspace before
	// answering conflicts on accept.
	execSQL(t, `INSERT INTO user_contact_requests (requester_id, addressee_id, workspace_id, status)
		VALUES ('bob', 'alice', 'ws1', 'pending')`)
	var directReqID string
	if err := testDB.QueryRowContext(ctx,
		`SELECT id::text FROM user_contact_requests WHERE requester_id = 'bob' AND addressee_id = 'alice' AND workspace_id = 'ws1'`).
		Scan(&directReqID); err != nil {
		t.Fatalf("query direct request: %v", err)
	}
	if _, err := aliceWS.AcceptContactRequest(ctx, directReqID); err == nil {
		t.Fatal("accept when addressee already member unexpectedly succeeded")
	} else {
		requireStoreError(t, err, store.ErrContactMemberConflict)
	}

	// Personal addressee can read, decline, cancel, and accept workspace
	// invitations; accept writes workspace-scoped contacts.
	dave := newContactStoreFor("dave", nil)
	declineInvite, err := bobWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "dave"})
	if err != nil {
		t.Fatalf("bob invite dave: %v", err)
	}
	if rec, err := dave.FindContactRequest(ctx, declineInvite.ID); err != nil || rec == nil {
		t.Fatalf("dave personal find invite = %#v err=%v", rec, err)
	}
	if declined, err := dave.DeclineContactRequest(ctx, declineInvite.ID); err != nil || declined.Status != "declined" {
		t.Fatalf("dave decline workspace invite = %#v err=%v", declined, err)
	}
	cancelInvite, err := bobWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "dave"})
	if err != nil {
		t.Fatalf("bob re-invite dave: %v", err)
	}
	if cancelled, err := bob.CancelContactRequest(ctx, cancelInvite.ID); err != nil || cancelled.Status != "cancelled" {
		t.Fatalf("bob cancel workspace invite from personal = %#v err=%v", cancelled, err)
	}
	acceptInvite, err := bobWS.SendContactRequest(ctx, store.SendContactRequestInput{AddresseeID: "erin"})
	if err != nil {
		t.Fatalf("bob invite erin accept: %v", err)
	}
	if accepted, err := erin.AcceptContactRequest(ctx, acceptInvite.ID); err != nil || accepted.Status != "accepted" {
		t.Fatalf("erin accept workspace invite = %#v err=%v", accepted, err)
	}
	erinWS := newContactStoreFor("erin", strRef("ws1"))
	if contacts, err := erinWS.QueryContacts(ctx, store.QueryContactsParams{}); err != nil || contacts.Total != 1 ||
		contacts.Items[0].WorkspaceID == nil || *contacts.Items[0].WorkspaceID != "ws1" ||
		contacts.Items[0].ContactUserID == nil || *contacts.Items[0].ContactUserID != "bob" {
		t.Fatalf("erin workspace contacts after accept = %#v err=%v", contacts, err)
	}
	if contacts, err := erin.QueryContacts(ctx, store.QueryContactsParams{}); err != nil || contacts.Total != 0 {
		t.Fatalf("erin personal contacts leaked workspace rows: %#v err=%v", contacts, err)
	}
	// External erin sees no requests in the workspace scope and cannot create.
	if reqs, err := erinWS.QueryContactRequests(ctx, store.QueryContactRequestsParams{}); err != nil || reqs.Total != 0 {
		t.Fatalf("external erin workspace requests = %#v err=%v", reqs, err)
	}
	// Workspace agent entry is removable by any member; deleting it removes the
	// shared workspace entry.
	insertAgent(t, "agt_ws", "carol", strRef("ws1"), "private")
	insertAgentShareFixture(t, "44444444-4444-4444-8444-444444444444", "agt_ws", "link", "ws-agent")
	bobAgent, err := bobWS.CreateContact(ctx, store.CreateContactInput{
		Type: "agent", AgentShare: ptr("ws-agent"),
	})
	if err != nil {
		t.Fatalf("bob add workspace agent: %v", err)
	}
	if deleted, err := aliceWS.DeleteContact(ctx, bobAgent.ID); err != nil || deleted != 1 {
		t.Fatalf("alice delete workspace agent = %d err=%v", deleted, err)
	}
	if book, err := aliceWS.ListAddressBook(ctx); err != nil {
		t.Fatalf("alice ws book after agent delete: %v", err)
	} else {
		for _, item := range book {
			if item.Type == "agent" {
				t.Fatalf("workspace agent remained: %#v", item)
			}
		}
	}
}
