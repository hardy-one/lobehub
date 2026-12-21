package api_test

import (
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

const (
	apiCarolShareID = "55555555-5555-4555-8555-555555555555"
	apiAliceShareID = "66666666-6666-4666-8666-666666666666"
)

func insertAPIAgentShare(t *testing.T, id, agentID, visibility, slug string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_shares (id, agent_id, visibility, share_config)
		VALUES ($1::uuid, $2, $3, jsonb_build_object('slug', $4::text))`,
		id, agentID, visibility, slug)
}

func TestContactRelationshipHandlersPGRolesProfilesSearchAndExternal(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	execSQL(t, `UPDATE users SET username = id, full_name = initcap(id) || ' User', avatar = id || '.png'`)
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertWorkspaceMember(t, "ws1", "carol", "viewer")
	insertAgent(t, "agt_carol", "carol", nil, "private")
	insertAgent(t, "agt_alice", "alice", nil, "private")
	insertAPIAgentShare(t, apiCarolShareID, "agt_carol", "link", "carol-agent")
	insertAPIAgentShare(t, apiAliceShareID, "agt_alice", "link", "alice-agent")

	ctx := contactAPIContext(t)
	alice := startContactServerForUser(t, testDB, "alice", "")
	bob := startContactServerForUser(t, testDB, "bob", "")
	carol := startContactServerForUser(t, testDB, "carol", "")
	dave := startContactServerForUser(t, testDB, "dave", "")
	aliceWS := startContactServerForUser(t, testDB, "alice", "ws1")
	bobWS := startContactServerForUser(t, testDB, "bob", "ws1")
	daveWS := startContactServerForUser(t, testDB, "dave", "ws1")

	// Scope role RPC.
	roleResp, err := alice.contacts.GetContactScopeRole(ctx, connect.NewRequest(&conversationv1.GetContactScopeRoleRequest{}))
	if err != nil || roleResp.Msg.GetRole() != conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_PERSONAL {
		t.Fatalf("personal scope role = %v err=%v", roleResp, err)
	}
	roleResp, err = aliceWS.contacts.GetContactScopeRole(ctx, connect.NewRequest(&conversationv1.GetContactScopeRoleRequest{}))
	if err != nil || roleResp.Msg.GetRole() != conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_MEMBER ||
		roleResp.Msg.GetMemberRole() != "owner" {
		t.Fatalf("alice ws scope role = %v err=%v", roleResp, err)
	}
	_, err = daveWS.contacts.GetContactScopeRole(ctx, connect.NewRequest(&conversationv1.GetContactScopeRoleRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)

	// CreateContact user writes both directions; DeleteContact removes both.
	createResp, err := alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
		Remark:        strPtr("Buddy"),
	}))
	if err != nil {
		t.Fatalf("CreateContact user: %v", err)
	}
	created := createResp.Msg.GetContact()
	if created.GetId() == "" || created.GetUserProfile() == nil || created.GetUserProfile().GetUsername() != "bob" ||
		created.GetUserProfile().GetFullName() != "Bob User" {
		t.Fatalf("created contact profile = %v", created)
	}
	bobList, err := bob.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 1 || bobList.Msg.GetItems()[0].GetContactUserId() != "alice" ||
		bobList.Msg.GetItems()[0].GetRemark() != "" {
		t.Fatalf("reverse contact list = %v err=%v", bobList, err)
	}
	_, err = alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = aliceWS.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	deleteResp, err := alice.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{Id: created.GetId()}))
	if err != nil || deleteResp.Msg.GetDeleted() != 2 {
		t.Fatalf("DeleteContact pair = %v err=%v", deleteResp, err)
	}
	repeatDelete, err := alice.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{Id: created.GetId()}))
	if err != nil || repeatDelete.Msg.GetDeleted() != 0 {
		t.Fatalf("repeat DeleteContact = %v err=%v", repeatDelete, err)
	}
	if _, err := bob.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{})); err != nil {
		t.Fatalf("bob list after delete: %v", err)
	} else {
		list, _ := bob.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
		if list.Msg.GetTotal() != 0 {
			t.Fatalf("reverse row remained after delete: %v", list)
		}
	}

	// Workspace invitation answered from personal space; external role.
	sendResp, err := bobWS.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{
		AddresseeId: "dave",
	}))
	if err != nil || sendResp.Msg.GetRequest().GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace invite = %v err=%v", sendResp, err)
	}
	inviteID := sendResp.Msg.GetRequest().GetId()
	getResp, err := dave.requests.GetContactRequest(ctx, connect.NewRequest(&conversationv1.GetContactRequestRequest{Id: inviteID}))
	if err != nil || getResp.Msg.GetRequest().GetWorkspaceId() != "ws1" {
		t.Fatalf("dave personal get workspace invite = %v err=%v", getResp, err)
	}
	pending := conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_PENDING
	listReq, err := dave.requests.ListContactRequests(ctx, connect.NewRequest(&conversationv1.ListContactRequestsRequest{
		Direction: conversationv1.ContactRequestDirection_CONTACT_REQUEST_DIRECTION_INCOMING.Enum(),
		Status:    &pending,
	}))
	if err != nil || listReq.Msg.GetTotal() != 1 || listReq.Msg.GetItems()[0].GetId() != inviteID {
		t.Fatalf("dave personal incoming = %v err=%v", listReq, err)
	}
	acceptResp, err := dave.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: inviteID}))
	if err != nil || acceptResp.Msg.GetRequest().GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_ACCEPTED {
		t.Fatalf("dave accept workspace invite = %v err=%v", acceptResp, err)
	}
	roleResp, err = daveWS.contacts.GetContactScopeRole(ctx, connect.NewRequest(&conversationv1.GetContactScopeRoleRequest{}))
	if err != nil || roleResp.Msg.GetRole() != conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_EXTERNAL {
		t.Fatalf("dave external role = %v err=%v", roleResp, err)
	}
	daveBook, err := daveWS.contacts.ListAddressBook(ctx, connect.NewRequest(&conversationv1.ListAddressBookRequest{}))
	if err != nil || len(daveBook.Msg.GetItems()) != 1 || daveBook.Msg.GetItems()[0].GetUser().GetId() != "bob" ||
		daveBook.Msg.GetItems()[0].GetExternal() {
		t.Fatalf("dave ws address book = %v err=%v", daveBook, err)
	}
	searchResp, err := daveWS.contacts.SearchContacts(ctx, connect.NewRequest(&conversationv1.SearchContactsRequest{Query: "@alice"}))
	if err != nil || len(searchResp.Msg.GetResults()) != 0 {
		t.Fatalf("external search = %v err=%v", searchResp, err)
	}
	_, err = daveWS.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "carol"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.contacts.OpenToExternal(ctx, connect.NewRequest(&conversationv1.OpenToExternalRequest{UserId: "alice"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("alice"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Member address book, openToExternal and profile aggregation.
	aliceBook, err := aliceWS.contacts.ListAddressBook(ctx, connect.NewRequest(&conversationv1.ListAddressBookRequest{}))
	if err != nil || len(aliceBook.Msg.GetItems()) != 1 || aliceBook.Msg.GetItems()[0].GetUser().GetId() != "dave" ||
		!aliceBook.Msg.GetItems()[0].GetExternal() || aliceBook.Msg.GetItems()[0].GetOpenedToMe() {
		t.Fatalf("alice ws address book = %v err=%v", aliceBook, err)
	}
	openResp, err := aliceWS.contacts.OpenToExternal(ctx, connect.NewRequest(&conversationv1.OpenToExternalRequest{UserId: "dave"}))
	if err != nil || !openResp.Msg.GetSuccess() {
		t.Fatalf("OpenToExternal = %v err=%v", openResp, err)
	}
	aliceBook, err = aliceWS.contacts.ListAddressBook(ctx, connect.NewRequest(&conversationv1.ListAddressBookRequest{}))
	if err != nil || !aliceBook.Msg.GetItems()[0].GetOpenedToMe() {
		t.Fatalf("alice ws book after open = %v err=%v", aliceBook, err)
	}
	_, err = aliceWS.contacts.OpenToExternal(ctx, connect.NewRequest(&conversationv1.OpenToExternalRequest{UserId: "carol"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carol.contacts.OpenToExternal(ctx, connect.NewRequest(&conversationv1.OpenToExternalRequest{UserId: "dave"}))
	requireCode(t, err, connect.CodePermissionDenied)
	extWorkspaces, err := dave.contacts.ListExternalWorkspaces(ctx, connect.NewRequest(&conversationv1.ListExternalWorkspacesRequest{}))
	if err != nil || len(extWorkspaces.Msg.GetWorkspaces()) != 1 ||
		extWorkspaces.Msg.GetWorkspaces()[0].GetId() != "ws1" {
		t.Fatalf("ListExternalWorkspaces = %v err=%v", extWorkspaces, err)
	}

	// Agent share link resolution, search, relation, people and profile.
	resolveResp, err := alice.contacts.ResolveAgentShare(ctx, connect.NewRequest(&conversationv1.ResolveAgentShareRequest{
		Share: "https://app.example/a/carol-agent",
	}))
	if err != nil || resolveResp.Msg.GetAgent().GetAgentId() != "agt_carol" ||
		resolveResp.Msg.GetAgent().GetShareId() != apiCarolShareID ||
		resolveResp.Msg.GetRelation() != conversationv1.ContactRelation_CONTACT_RELATION_NONE {
		t.Fatalf("ResolveAgentShare = %v err=%v", resolveResp, err)
	}
	searchResp, err = alice.contacts.SearchContacts(ctx, connect.NewRequest(&conversationv1.SearchContactsRequest{Query: "@carol"}))
	if err != nil || len(searchResp.Msg.GetResults()) != 1 || searchResp.Msg.GetResults()[0].GetType() != conversationv1.ContactType_CONTACT_TYPE_USER ||
		searchResp.Msg.GetResults()[0].GetUser().GetId() != "carol" {
		t.Fatalf("SearchContacts user = %v err=%v", searchResp, err)
	}
	searchResp, err = alice.contacts.SearchContacts(ctx, connect.NewRequest(&conversationv1.SearchContactsRequest{Query: "carol-agent"}))
	if err != nil || len(searchResp.Msg.GetResults()) != 1 || searchResp.Msg.GetResults()[0].GetType() != conversationv1.ContactType_CONTACT_TYPE_AGENT ||
		searchResp.Msg.GetResults()[0].GetAgent().GetAgentId() != "agt_carol" {
		t.Fatalf("SearchContacts agent = %v err=%v", searchResp, err)
	}
	agentResp, err := alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:       conversationv1.ContactType_CONTACT_TYPE_AGENT,
		AgentShare: strPtr("carol-agent"),
		Remark:     strPtr("Carol Agent"),
	}))
	if err != nil || agentResp.Msg.GetContact().GetAgentId() != "agt_carol" ||
		agentResp.Msg.GetContact().GetAgentProfile() == nil || !agentResp.Msg.GetContact().GetAgentAvailable() {
		t.Fatalf("CreateContact agent share = %v err=%v", agentResp, err)
	}
	searchResp, err = alice.contacts.SearchContacts(ctx, connect.NewRequest(&conversationv1.SearchContactsRequest{Query: apiCarolShareID}))
	if err != nil || len(searchResp.Msg.GetResults()) != 1 ||
		searchResp.Msg.GetResults()[0].GetRelation() != conversationv1.ContactRelation_CONTACT_RELATION_CONTACT {
		t.Fatalf("SearchContacts agent relation = %v err=%v", searchResp, err)
	}
	relationResp, err := aliceWS.contacts.GetContactRelation(ctx, connect.NewRequest(&conversationv1.GetContactRelationRequest{UserId: "bob"}))
	if err != nil || relationResp.Msg.GetRelation() != conversationv1.ContactRelation_CONTACT_RELATION_MEMBER {
		t.Fatalf("relation member = %v err=%v", relationResp, err)
	}
	relationResp, err = aliceWS.contacts.GetContactRelation(ctx, connect.NewRequest(&conversationv1.GetContactRelationRequest{UserId: "dave"}))
	if err != nil || relationResp.Msg.GetRelation() != conversationv1.ContactRelation_CONTACT_RELATION_CONTACT {
		t.Fatalf("relation contact = %v err=%v", relationResp, err)
	}
	relationResp, err = alice.contacts.GetContactRelation(ctx, connect.NewRequest(&conversationv1.GetContactRelationRequest{UserId: "alice"}))
	if err != nil || relationResp.Msg.GetRelation() != conversationv1.ContactRelation_CONTACT_RELATION_SELF {
		t.Fatalf("relation self = %v err=%v", relationResp, err)
	}
	peopleResp, err := aliceWS.contacts.ListPeople(ctx, connect.NewRequest(&conversationv1.ListPeopleRequest{
		Limit: int32Ptr(1),
	}))
	if err != nil || !peopleResp.Msg.GetHasMore() || len(peopleResp.Msg.GetPeople()) != 1 {
		t.Fatalf("ListPeople = %v err=%v", peopleResp, err)
	}
	peopleResp, err = aliceWS.contacts.ListPeople(ctx, connect.NewRequest(&conversationv1.ListPeopleRequest{
		Limit: int32Ptr(10), Query: strPtr("@dave"),
	}))
	if err != nil || peopleResp.Msg.GetHasMore() || len(peopleResp.Msg.GetPeople()) != 1 ||
		peopleResp.Msg.GetPeople()[0].GetId() != "dave" {
		t.Fatalf("ListPeople query = %v err=%v", peopleResp, err)
	}
	profileResp, err := alice.contacts.GetContactProfile(ctx, connect.NewRequest(&conversationv1.GetContactProfileRequest{UserId: "carol"}))
	if err != nil || profileResp.Msg.GetUser().GetId() != "carol" ||
		profileResp.Msg.GetUser().GetUsername() != "carol" || len(profileResp.Msg.GetSharedAgents()) != 1 ||
		profileResp.Msg.GetSharedAgents()[0].GetAgentId() != "agt_carol" {
		t.Fatalf("GetContactProfile = %v err=%v", profileResp, err)
	}
	_, err = alice.contacts.GetContactProfile(ctx, connect.NewRequest(&conversationv1.GetContactProfileRequest{UserId: "missing"}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace member adds an agent; external dave sees neither in ListContacts
	// nor ListAddressBook.
	bobAgent, err := bobWS.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:       conversationv1.ContactType_CONTACT_TYPE_AGENT,
		AgentShare: strPtr("carol-agent"),
	}))
	if err != nil {
		t.Fatalf("bobWS agent: %v", err)
	}
	daveAgents, err := daveWS.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{
		Type: conversationv1.ContactType_CONTACT_TYPE_AGENT.Enum(),
	}))
	if err != nil || daveAgents.Msg.GetTotal() != 0 {
		t.Fatalf("external agent list = %v err=%v", daveAgents, err)
	}
	daveBook, err = daveWS.contacts.ListAddressBook(ctx, connect.NewRequest(&conversationv1.ListAddressBookRequest{}))
	if err != nil {
		t.Fatalf("dave ws book with agent: %v", err)
	}
	for _, item := range daveBook.Msg.GetItems() {
		if item.GetType() == conversationv1.ContactType_CONTACT_TYPE_AGENT {
			t.Fatalf("external dave saw agent: %v", item)
		}
	}
	aliceBook, err = aliceWS.contacts.ListAddressBook(ctx, connect.NewRequest(&conversationv1.ListAddressBookRequest{}))
	if err != nil {
		t.Fatalf("alice ws book with agent: %v", err)
	}
	var agentItem *conversationv1.AddressBookItem
	for _, item := range aliceBook.Msg.GetItems() {
		if item.GetType() == conversationv1.ContactType_CONTACT_TYPE_AGENT {
			agentItem = item
		}
	}
	if agentItem == nil || !agentItem.GetAvailable() || agentItem.GetAgent().GetAgentId() != "agt_carol" {
		t.Fatalf("workspace agent item = %v", agentItem)
	}
	// A member may remove the shared workspace agent entry.
	if _, err := aliceWS.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{
		Id: bobAgent.Msg.GetContact().GetId(),
	})); err != nil {
		t.Fatalf("delete shared workspace agent: %v", err)
	}

	// RemoveExternal permissions and effects.
	_, err = bobWS.contacts.RemoveExternal(ctx, connect.NewRequest(&conversationv1.RemoveExternalRequest{UserId: "dave"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.contacts.RemoveExternal(ctx, connect.NewRequest(&conversationv1.RemoveExternalRequest{UserId: "carol"}))
	requireCode(t, err, connect.CodeNotFound)
	removeResp, err := aliceWS.contacts.RemoveExternal(ctx, connect.NewRequest(&conversationv1.RemoveExternalRequest{UserId: "dave"}))
	if err != nil || !removeResp.Msg.GetSuccess() {
		t.Fatalf("RemoveExternal = %v err=%v", removeResp, err)
	}
	extWorkspaces, err = dave.contacts.ListExternalWorkspaces(ctx, connect.NewRequest(&conversationv1.ListExternalWorkspacesRequest{}))
	if err != nil || len(extWorkspaces.Msg.GetWorkspaces()) != 0 {
		t.Fatalf("external workspaces after remove = %v err=%v", extWorkspaces, err)
	}
	_, err = daveWS.contacts.GetContactScopeRole(ctx, connect.NewRequest(&conversationv1.GetContactScopeRoleRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Validation and auth/nil DB errors.
	_, err = alice.contacts.SearchContacts(ctx, connect.NewRequest(&conversationv1.SearchContactsRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.contacts.ResolveAgentShare(ctx, connect.NewRequest(&conversationv1.ResolveAgentShareRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.contacts.ResolveAgentShare(ctx, connect.NewRequest(&conversationv1.ResolveAgentShareRequest{Share: "missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.contacts.GetContactRelation(ctx, connect.NewRequest(&conversationv1.GetContactRelationRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.contacts.ListPeople(ctx, connect.NewRequest(&conversationv1.ListPeopleRequest{Limit: int32Ptr(101)}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.contacts.OpenToExternal(ctx, connect.NewRequest(&conversationv1.OpenToExternalRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.contacts.RemoveExternal(ctx, connect.NewRequest(&conversationv1.RemoveExternalRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)

	anon := startContactServer(t, testDB, nil)
	_, err = anon.contacts.ListAddressBook(ctx, connect.NewRequest(&conversationv1.ListAddressBookRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = anon.contacts.OpenToExternal(ctx, connect.NewRequest(&conversationv1.OpenToExternalRequest{UserId: "bob"}))
	requireCode(t, err, connect.CodeUnauthenticated)
	nilDB := startContactServer(t, nil, testActor(t, "alice", ""))
	_, err = nilDB.contacts.GetContactScopeRole(ctx, connect.NewRequest(&conversationv1.GetContactScopeRoleRequest{}))
	requireGenericInternal(t, err)
	_, err = nilDB.contacts.ListExternalWorkspaces(ctx, connect.NewRequest(&conversationv1.ListExternalWorkspacesRequest{}))
	requireGenericInternal(t, err)
}
