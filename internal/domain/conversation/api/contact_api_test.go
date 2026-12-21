package api_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type contactTestServer struct {
	contacts conversationv1connect.ContactServiceClient
	requests conversationv1connect.ContactRequestServiceClient
	tags     conversationv1connect.ContactTagServiceClient
	emoji    conversationv1connect.EmojiPackServiceClient
}

func startContactServer(t *testing.T, db *sql.DB, actor *kernel.ActorContext, opts ...connect.ClientOption) contactTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewContactHandler(db).Mount(mux)
	api.NewContactRequestHandler(db).Mount(mux)
	api.NewContactTagHandler(db).Mount(mux)
	api.NewEmojiPackHandler(db).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTopicH2CClient(t)
	return contactTestServer{
		contacts: conversationv1connect.NewContactServiceClient(httpClient, server.URL, opts...),
		requests: conversationv1connect.NewContactRequestServiceClient(httpClient, server.URL, opts...),
		tags:     conversationv1connect.NewContactTagServiceClient(httpClient, server.URL, opts...),
		emoji:    conversationv1connect.NewEmojiPackServiceClient(httpClient, server.URL, opts...),
	}
}

func startContactServerForUser(t *testing.T, db *sql.DB, userID, workspaceID string, opts ...connect.ClientOption) contactTestServer {
	t.Helper()
	return startContactServer(t, db, testActor(t, userID, workspaceID), opts...)
}

func contactAPIContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func sqlNullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func sqlNullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

func insertAPIGlobalFile(t *testing.T, hash string) {
	t.Helper()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ($1, 'image/png', 64, $2) ON CONFLICT (hash_id) DO NOTHING`,
		hash, "https://files.example.test/"+hash)
}

func insertAPIPack(
	t *testing.T,
	id, scope string,
	userID, workspaceID *string,
	kind, title, visibility string,
	removedAt *time.Time,
) {
	t.Helper()
	execSQL(t, `INSERT INTO emoji_packs (
		id, scope, user_id, workspace_id, kind, title, removed_at, visibility,
		accessed_at, created_at, updated_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $9)`,
		id, scope, sqlNullableString(userID), sqlNullableString(workspaceID),
		kind, title, sqlNullableTime(removedAt), visibility,
		time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
}

func insertAPICustomEmoji(
	t *testing.T,
	id, packID string,
	userID *string,
	fileHash, name, keywords, bound string,
	animated bool,
	width int,
	hasWidth bool,
	sortOrder int,
	removedAt *time.Time,
) {
	t.Helper()
	var widthArg any
	if hasWidth {
		widthArg = width
	}
	execSQL(t, `INSERT INTO custom_emojis (
		id, pack_id, user_id, file_hash, name, keywords, bound_emojis, animated,
		width, height, sort_order, removed_at, accessed_at, created_at, updated_at
	) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, NULL, $10, $11, $12, $12, $12)`,
		id, packID, sqlNullableString(userID), fileHash, name, keywords, bound,
		animated, widthArg, sortOrder, sqlNullableTime(removedAt),
		time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
}

func TestContactAndRequestHandlersPGRoundTripScopeAndStateMachine(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws2", "alice", "owner")
	insertAgent(t, "agt_personal", "alice", nil, "private")

	ctx := contactAPIContext(t)
	alice := startContactServerForUser(t, testDB, "alice", "")
	bob := startContactServerForUser(t, testDB, "bob", "")
	carol := startContactServerForUser(t, testDB, "carol", "")
	aliceWS1 := startContactServerForUser(t, testDB, "alice", "ws1")
	bobWS1 := startContactServerForUser(t, testDB, "bob", "ws1")
	aliceWS2 := startContactServerForUser(t, testDB, "alice", "ws2")

	// Contact CRUD via API.
	createResp, err := alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
		Remark:        strPtr("  Buddy  "),
		Description:   strPtr("  teammate  "),
		Phones:        []string{"123", "456"},
		Metadata:      mustStruct(t, map[string]any{"source": "manual"}),
	}))
	if err != nil {
		t.Fatalf("CreateContact: %v", err)
	}
	created := createResp.Msg.GetContact()
	if created.GetId() == "" || created.GetUserId() != "alice" || created.GetWorkspaceId() != "" ||
		created.GetType() != conversationv1.ContactType_CONTACT_TYPE_USER ||
		created.GetContactUserId() != "bob" || created.GetRemark() != "Buddy" ||
		created.GetDescription() != "teammate" || len(created.GetPhones()) != 2 ||
		created.GetMetadata().AsMap()["source"] != "manual" || created.GetCreatedAt() == nil {
		t.Fatalf("unexpected created contact: %v", created)
	}
	_, err = alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("missing"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type: conversationv1.ContactType_CONTACT_TYPE_UNSPECIFIED,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	agentResp, err := alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:    conversationv1.ContactType_CONTACT_TYPE_AGENT,
		AgentId: strPtr("agt_personal"),
		Remark:  strPtr("My Agent"),
	}))
	if err != nil || agentResp.Msg.GetContact().GetAgentId() != "agt_personal" {
		t.Fatalf("CreateContact agent = %v, err=%v", agentResp, err)
	}
	_, err = alice.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:    conversationv1.ContactType_CONTACT_TYPE_AGENT,
		AgentId: strPtr("agt_personal"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	getResp, err := alice.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: created.GetId()}))
	if err != nil || getResp.Msg.GetContact().GetRemark() != "Buddy" {
		t.Fatalf("GetContact = %v, err=%v", getResp, err)
	}
	_, err = bob.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS1.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	listResp, err := alice.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{
		Type: conversationv1.ContactType_CONTACT_TYPE_USER.Enum(),
	}))
	if err != nil || listResp.Msg.GetTotal() != 1 || len(listResp.Msg.GetItems()) != 1 {
		t.Fatalf("ListContacts = %v, err=%v", listResp, err)
	}
	_, err = alice.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{
		PageSize: int32Ptr(101),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	updateResp, err := alice.contacts.UpdateContact(ctx, connect.NewRequest(&conversationv1.UpdateContactRequest{
		Id: created.GetId(),
		Remark: &conversationv1.ContactNullableString{
			Value: strPtr("  Bestie  "),
		},
		Description: &conversationv1.ContactNullableString{},
		Phones:      &conversationv1.ContactStringList{Values: []string{"789"}},
		Metadata: &conversationv1.ContactNullableStruct{
			Value: mustStruct(t, map[string]any{"source": "updated"}),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateContact: %v", err)
	}
	updated := updateResp.Msg.GetContact()
	if updated.GetRemark() != "Bestie" || updated.GetDescription() != "" ||
		len(updated.GetPhones()) != 1 || updated.GetPhones()[0] != "789" ||
		updated.GetMetadata().AsMap()["source"] != "updated" {
		t.Fatalf("unexpected updated contact: %v", updated)
	}
	_, err = bob.contacts.UpdateContact(ctx, connect.NewRequest(&conversationv1.UpdateContactRequest{
		Id:     created.GetId(),
		Remark: &conversationv1.ContactNullableString{Value: strPtr("hack")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	deleteResp, err := alice.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{Id: created.GetId()}))
	if err != nil || deleteResp.Msg.GetDeleted() != 2 {
		t.Fatalf("DeleteContact = %v, err=%v", deleteResp, err)
	}
	_, err = alice.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace-scoped contact isolation.
	wsCreate, err := aliceWS1.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
	}))
	if err != nil || wsCreate.Msg.GetContact().GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace CreateContact = %v, err=%v", wsCreate, err)
	}
	_, err = alice.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: wsCreate.Msg.GetContact().GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS2.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: wsCreate.Msg.GetContact().GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS1.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{Id: wsCreate.Msg.GetContact().GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := aliceWS1.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{Id: wsCreate.Msg.GetContact().GetId()})); err != nil {
		t.Fatalf("delete workspace contact: %v", err)
	}

	// Request send/repeat/cross-accept.
	sendResp, err := alice.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{
		AddresseeId: "bob",
		Message:     strPtr("  hi  "),
		Source:      mustStruct(t, map[string]any{"type": "card", "channelId": "chn_x"}),
	}))
	if err != nil {
		t.Fatalf("SendContactRequest: %v", err)
	}
	req := sendResp.Msg.GetRequest()
	if req.GetId() == "" || req.GetRequesterId() != "alice" || req.GetAddresseeId() != "bob" ||
		req.GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_PENDING ||
		req.GetMessage() != "hi" || req.GetSource().AsMap()["channelId"] != "chn_x" {
		t.Fatalf("unexpected request: %v", req)
	}
	repeatResp, err := alice.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "bob"}))
	if err != nil || repeatResp.Msg.GetRequest().GetId() != req.GetId() ||
		repeatResp.Msg.GetRequest().GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_PENDING {
		t.Fatalf("repeat request = %v, err=%v", repeatResp, err)
	}
	acceptResp, err := bob.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "alice"}))
	if err != nil || acceptResp.Msg.GetRequest().GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_ACCEPTED ||
		acceptResp.Msg.GetRequest().GetRespondedAt() == nil {
		t.Fatalf("crossing accept = %v, err=%v", acceptResp, err)
	}
	aliceContacts, err := alice.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{
		Type: conversationv1.ContactType_CONTACT_TYPE_USER.Enum(),
	}))
	if err != nil || aliceContacts.Msg.GetTotal() != 1 || aliceContacts.Msg.GetItems()[0].GetContactUserId() != "bob" {
		t.Fatalf("alice contacts after accept = %v, err=%v", aliceContacts, err)
	}
	bobContacts, err := bob.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	if err != nil || bobContacts.Msg.GetTotal() != 1 || bobContacts.Msg.GetItems()[0].GetContactUserId() != "alice" {
		t.Fatalf("bob contacts after accept = %v, err=%v", bobContacts, err)
	}
	_, err = alice.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "bob"}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = carol.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: req.GetId()}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Decline / cancel state machine.
	toCarolResp, err := bob.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{
		AddresseeId: "carol",
	}))
	if err != nil {
		t.Fatalf("bob->carol: %v", err)
	}
	toCarolID := toCarolResp.Msg.GetRequest().GetId()
	incoming, err := carol.requests.ListContactRequests(ctx, connect.NewRequest(&conversationv1.ListContactRequestsRequest{
		Direction: conversationv1.ContactRequestDirection_CONTACT_REQUEST_DIRECTION_INCOMING.Enum(),
	}))
	if err != nil || incoming.Msg.GetTotal() != 1 || incoming.Msg.GetItems()[0].GetId() != toCarolID {
		t.Fatalf("carol incoming = %v, err=%v", incoming, err)
	}
	_, err = alice.requests.GetContactRequest(ctx, connect.NewRequest(&conversationv1.GetContactRequestRequest{Id: toCarolID}))
	requireCode(t, err, connect.CodeNotFound)
	declineResp, err := carol.requests.DeclineContactRequest(ctx, connect.NewRequest(&conversationv1.DeclineContactRequestRequest{Id: toCarolID}))
	if err != nil || declineResp.Msg.GetRequest().GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_DECLINED {
		t.Fatalf("decline = %v, err=%v", declineResp, err)
	}
	_, err = carol.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: toCarolID}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	reReq, err := bob.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "carol"}))
	if err != nil || reReq.Msg.GetRequest().GetId() == toCarolID {
		t.Fatalf("re-request = %v, err=%v", reReq, err)
	}
	cancelResp, err := bob.requests.CancelContactRequest(ctx, connect.NewRequest(&conversationv1.CancelContactRequestRequest{Id: reReq.Msg.GetRequest().GetId()}))
	if err != nil || cancelResp.Msg.GetRequest().GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_CANCELLED {
		t.Fatalf("cancel = %v, err=%v", cancelResp, err)
	}
	_, err = carol.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: reReq.Msg.GetRequest().GetId()}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	carolReq, err := carol.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "bob"}))
	if err != nil {
		t.Fatalf("carol->bob: %v", err)
	}
	if _, err := bob.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: carolReq.Msg.GetRequest().GetId()})); err != nil {
		t.Fatalf("accept carol->bob: %v", err)
	}
	_, err = carol.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "bob"}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Workspace invitations are answered from the personal space and create
	// contacts in the request's workspace.
	wsReq, err := aliceWS1.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "bob"}))
	if err != nil || wsReq.Msg.GetRequest().GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace send = %v, err=%v", wsReq, err)
	}
	wsReqID := wsReq.Msg.GetRequest().GetId()
	_, err = alice.requests.GetContactRequest(ctx, connect.NewRequest(&conversationv1.GetContactRequestRequest{Id: wsReqID}))
	requireCode(t, err, connect.CodeNotFound)
	bobReq, err := bob.requests.GetContactRequest(ctx, connect.NewRequest(&conversationv1.GetContactRequestRequest{Id: wsReqID}))
	if err != nil || bobReq.Msg.GetRequest().GetWorkspaceId() != "ws1" {
		t.Fatalf("personal bob get workspace request = %v, err=%v", bobReq, err)
	}
	wsAcceptResp, err := bob.requests.AcceptContactRequest(ctx, connect.NewRequest(&conversationv1.AcceptContactRequestRequest{Id: wsReqID}))
	if err != nil || wsAcceptResp.Msg.GetRequest().GetStatus() != conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_ACCEPTED {
		t.Fatalf("personal accept workspace request = %v, err=%v", wsAcceptResp, err)
	}
	wsContacts, err := bobWS1.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	if err != nil || wsContacts.Msg.GetTotal() != 1 || wsContacts.Msg.GetItems()[0].GetWorkspaceId() != "ws1" {
		t.Fatalf("bob ws1 contacts = %v, err=%v", wsContacts, err)
	}
	personalBobContacts, err := bob.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	if err != nil || personalBobContacts.Msg.GetTotal() != 2 {
		t.Fatalf("bob personal contacts = %v, err=%v", personalBobContacts, err)
	}
	for _, item := range personalBobContacts.Msg.GetItems() {
		if item.GetWorkspaceId() != "" {
			t.Fatalf("personal bob contacts leaked workspace row: %v", item)
		}
	}
}

func TestContactTagHandlersPGUniqueAssignmentAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")

	ctx := contactAPIContext(t)
	alice := startContactServerForUser(t, testDB, "alice", "")
	bob := startContactServerForUser(t, testDB, "bob", "")
	aliceWS := startContactServerForUser(t, testDB, "alice", "ws1")

	createContact := func(client conversationv1connect.ContactServiceClient, userID string) *conversationv1.Contact {
		t.Helper()
		resp, err := client.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
			Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
			ContactUserId: strPtr(userID),
		}))
		if err != nil {
			t.Fatalf("CreateContact: %v", err)
		}
		return resp.Msg.GetContact()
	}
	aliceContact := createContact(alice.contacts, "bob")
	bobContact := createContact(bob.contacts, "carol")

	workResp, err := alice.tags.CreateContactTag(ctx, connect.NewRequest(&conversationv1.CreateContactTagRequest{
		Name:      "  Work  ",
		Color:     strPtr("  #fff  "),
		SortOrder: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("CreateContactTag work: %v", err)
	}
	work := workResp.Msg.GetTag()
	if work.GetId() == "" || work.GetUserId() != "alice" || work.GetName() != "Work" ||
		work.GetColor() != "#fff" || work.GetSortOrder() != 2 {
		t.Fatalf("unexpected tag: %v", work)
	}
	familyResp, err := alice.tags.CreateContactTag(ctx, connect.NewRequest(&conversationv1.CreateContactTagRequest{
		Name:      "Family",
		SortOrder: int32Ptr(1),
	}))
	if err != nil {
		t.Fatalf("CreateContactTag family: %v", err)
	}
	family := familyResp.Msg.GetTag()
	_, err = alice.tags.CreateContactTag(ctx, connect.NewRequest(&conversationv1.CreateContactTagRequest{Name: " Work "}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.tags.CreateContactTag(ctx, connect.NewRequest(&conversationv1.CreateContactTagRequest{Name: " "}))
	requireCode(t, err, connect.CodeInvalidArgument)
	if _, err := bob.tags.CreateContactTag(ctx, connect.NewRequest(&conversationv1.CreateContactTagRequest{Name: "Work"})); err != nil {
		t.Fatalf("bob same tag name: %v", err)
	}

	listResp, err := alice.tags.ListContactTags(ctx, connect.NewRequest(&conversationv1.ListContactTagsRequest{}))
	if err != nil || listResp.Msg.GetTotal() != 2 || listResp.Msg.GetItems()[0].GetId() != family.GetId() || listResp.Msg.GetItems()[1].GetId() != work.GetId() {
		t.Fatalf("ListContactTags = %v, err=%v", listResp, err)
	}
	_, err = bob.tags.GetContactTag(ctx, connect.NewRequest(&conversationv1.GetContactTagRequest{Id: work.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.tags.UpdateContactTag(ctx, connect.NewRequest(&conversationv1.UpdateContactTagRequest{
		Id:   work.GetId(),
		Name: &conversationv1.ContactNullableString{Value: strPtr("Hacked")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	updateResp, err := alice.tags.UpdateContactTag(ctx, connect.NewRequest(&conversationv1.UpdateContactTagRequest{
		Id:        work.GetId(),
		Name:      &conversationv1.ContactNullableString{Value: strPtr("Clients")},
		Color:     &conversationv1.ContactNullableString{},
		SortOrder: &conversationv1.ContactNullableInt32{Value: int32Ptr(0)},
	}))
	if err != nil {
		t.Fatalf("UpdateContactTag: %v", err)
	}
	if updateResp.Msg.GetTag().GetName() != "Clients" || updateResp.Msg.GetTag().GetColor() != "" || updateResp.Msg.GetTag().GetSortOrder() != 0 {
		t.Fatalf("unexpected updated tag: %v", updateResp.Msg.GetTag())
	}
	_, err = alice.tags.UpdateContactTag(ctx, connect.NewRequest(&conversationv1.UpdateContactTagRequest{
		Id:   work.GetId(),
		Name: &conversationv1.ContactNullableString{Value: strPtr("Family")},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	assignResp, err := alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: aliceContact.GetId(),
	}))
	if err != nil {
		t.Fatalf("AssignContactTag: %v", err)
	}
	if assignResp.Msg.GetAssignment().GetUserId() != "alice" || assignResp.Msg.GetAssignment().GetTagId() != work.GetId() ||
		assignResp.Msg.GetAssignment().GetContactId() != aliceContact.GetId() {
		t.Fatalf("unexpected assignment: %v", assignResp.Msg.GetAssignment())
	}
	_, err = alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: aliceContact.GetId(),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = bob.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: bobContact.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: bobContact.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: "00000000-0000-0000-0000-000000000001",
	}))
	requireCode(t, err, connect.CodeNotFound)

	tagsForContact, err := alice.tags.ListContactTagsForContact(ctx, connect.NewRequest(&conversationv1.ListContactTagsForContactRequest{
		ContactId: aliceContact.GetId(),
	}))
	if err != nil || len(tagsForContact.Msg.GetItems()) != 1 || tagsForContact.Msg.GetItems()[0].GetId() != work.GetId() {
		t.Fatalf("ListContactTagsForContact = %v, err=%v", tagsForContact, err)
	}
	contactsByTag, err := alice.tags.ListTagContacts(ctx, connect.NewRequest(&conversationv1.ListTagContactsRequest{
		TagId: work.GetId(),
	}))
	if err != nil || contactsByTag.Msg.GetTotal() != 1 || contactsByTag.Msg.GetItems()[0].GetId() != aliceContact.GetId() {
		t.Fatalf("ListTagContacts = %v, err=%v", contactsByTag, err)
	}
	// Tag filter on ListContacts.
	filtered, err := alice.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{
		TagId: strPtr(work.GetId()),
	}))
	if err != nil || filtered.Msg.GetTotal() != 1 || filtered.Msg.GetItems()[0].GetId() != aliceContact.GetId() {
		t.Fatalf("ListContacts tag filter = %v, err=%v", filtered, err)
	}
	unassignResp, err := alice.tags.UnassignContactTag(ctx, connect.NewRequest(&conversationv1.UnassignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: aliceContact.GetId(),
	}))
	if err != nil || unassignResp.Msg.GetDeleted() != 1 {
		t.Fatalf("UnassignContactTag = %v, err=%v", unassignResp, err)
	}
	unassignAgain, err := alice.tags.UnassignContactTag(ctx, connect.NewRequest(&conversationv1.UnassignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: aliceContact.GetId(),
	}))
	if err != nil || unassignAgain.Msg.GetDeleted() != 0 {
		t.Fatalf("repeat UnassignContactTag = %v, err=%v", unassignAgain, err)
	}

	// Workspace contact assignment and scope.
	wsContactResp, err := aliceWS.contacts.CreateContact(ctx, connect.NewRequest(&conversationv1.CreateContactRequest{
		Type:          conversationv1.ContactType_CONTACT_TYPE_USER,
		ContactUserId: strPtr("bob"),
	}))
	if err != nil {
		t.Fatalf("workspace CreateContact: %v", err)
	}
	if _, err := aliceWS.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: wsContactResp.Msg.GetContact().GetId(),
	})); err != nil {
		t.Fatalf("workspace assign: %v", err)
	}
	_, err = alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: wsContactResp.Msg.GetContact().GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	wsTagContacts, err := aliceWS.tags.ListTagContacts(ctx, connect.NewRequest(&conversationv1.ListTagContactsRequest{TagId: work.GetId()}))
	if err != nil || wsTagContacts.Msg.GetTotal() != 1 || wsTagContacts.Msg.GetItems()[0].GetId() != wsContactResp.Msg.GetContact().GetId() {
		t.Fatalf("workspace ListTagContacts = %v, err=%v", wsTagContacts, err)
	}
	personalTagContacts, err := alice.tags.ListTagContacts(ctx, connect.NewRequest(&conversationv1.ListTagContactsRequest{TagId: work.GetId()}))
	if err != nil || personalTagContacts.Msg.GetTotal() != 0 {
		t.Fatalf("personal ListTagContacts after workspace assign = %v, err=%v", personalTagContacts, err)
	}

	// Cascade: delete tag removes assignments; delete contact removes its assignments.
	if _, err := alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     work.GetId(),
		ContactId: aliceContact.GetId(),
	})); err != nil {
		t.Fatalf("reassign: %v", err)
	}
	delTagResp, err := alice.tags.DeleteContactTag(ctx, connect.NewRequest(&conversationv1.DeleteContactTagRequest{Id: work.GetId()}))
	if err != nil || delTagResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteContactTag = %v, err=%v", delTagResp, err)
	}
	tagsAfterDelete, err := alice.tags.ListContactTagsForContact(ctx, connect.NewRequest(&conversationv1.ListContactTagsForContactRequest{
		ContactId: aliceContact.GetId(),
	}))
	if err != nil || len(tagsAfterDelete.Msg.GetItems()) != 0 {
		t.Fatalf("tags after tag delete = %v, err=%v", tagsAfterDelete, err)
	}
	if _, err := alice.tags.AssignContactTag(ctx, connect.NewRequest(&conversationv1.AssignContactTagRequest{
		TagId:     family.GetId(),
		ContactId: aliceContact.GetId(),
	})); err != nil {
		t.Fatalf("assign family: %v", err)
	}
	if _, err := alice.contacts.DeleteContact(ctx, connect.NewRequest(&conversationv1.DeleteContactRequest{Id: aliceContact.GetId()})); err != nil {
		t.Fatalf("delete contact: %v", err)
	}
	familyContacts, err := alice.tags.ListTagContacts(ctx, connect.NewRequest(&conversationv1.ListTagContactsRequest{TagId: family.GetId()}))
	if err != nil || familyContacts.Msg.GetTotal() != 0 {
		t.Fatalf("ListTagContacts after contact delete = %v, err=%v", familyContacts, err)
	}
	_, err = alice.tags.GetContactTag(ctx, connect.NewRequest(&conversationv1.GetContactTagRequest{Id: family.GetId()}))
	if err != nil {
		t.Fatalf("family tag should survive contact delete: %v", err)
	}
}

func TestEmojiPackHandlersPGListMetadataAccessAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")

	removedAt := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	for _, hash := range []string{"api-emoji-hash-1", "api-emoji-hash-2", "api-emoji-hash-3"} {
		insertAPIGlobalFile(t, hash)
	}
	insertAPIPack(t, "epk_own", "user", strPtr("alice"), nil, "pack", "Mine", "private", nil)
	insertAPIPack(t, "epk_ws1", "workspace", nil, strPtr("ws1"), "pack", "Team", "private", nil)
	insertAPIPack(t, "epk_pub", "user", strPtr("bob"), nil, "pack", "Public", "public", nil)
	insertAPIPack(t, "epk_bobpriv", "user", strPtr("bob"), nil, "pack", "Secret", "private", nil)
	insertAPIPack(t, "epk_removed", "user", strPtr("alice"), nil, "pack", "Removed", "private", &removedAt)
	insertAPICustomEmoji(t, "emj_cat", "epk_own", strPtr("alice"), "api-emoji-hash-1", "cat",
		`["meow"]`, `["🐱"]`, true, 64, true, 1, nil)
	insertAPICustomEmoji(t, "emj_doge", "epk_own", strPtr("alice"), "api-emoji-hash-2", "doge",
		`[]`, `[]`, false, 0, false, 2, nil)
	insertAPICustomEmoji(t, "emj_gone", "epk_own", strPtr("alice"), "api-emoji-hash-1", "gone",
		`[]`, `[]`, false, 0, false, 0, &removedAt)
	insertAPICustomEmoji(t, "emj_ws", "epk_ws1", strPtr("alice"), "api-emoji-hash-3", "team",
		`["work"]`, `[]`, false, 0, false, 0, nil)

	ctx := contactAPIContext(t)
	alice := startContactServerForUser(t, testDB, "alice", "")
	aliceWS1 := startContactServerForUser(t, testDB, "alice", "ws1")
	aliceWS2 := startContactServerForUser(t, testDB, "alice", "ws2")
	bob := startContactServerForUser(t, testDB, "bob", "")

	empty, err := alice.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{}))
	if err != nil || empty.Msg.GetTotal() != 0 {
		t.Fatalf("initial list = %v, err=%v", empty, err)
	}
	detailResp, err := alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_own"}))
	if err != nil {
		t.Fatalf("GetEmojiPack: %v", err)
	}
	detail := detailResp.Msg
	if detail.GetPack().GetTitle() != "Mine" || detail.GetPack().GetScope() != conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_USER ||
		detail.GetPack().GetKind() != conversationv1.EmojiPackKind_EMOJI_PACK_KIND_PACK ||
		detail.GetPack().GetVisibility() != conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PRIVATE ||
		detail.GetTotalEmojis() != 2 || len(detail.GetEmojis()) != 2 ||
		detail.GetInUserPacks() || detail.SortOrder != nil {
		t.Fatalf("unexpected detail: %v", detail)
	}
	cat := detail.GetEmojis()[0]
	doge := detail.GetEmojis()[1]
	if cat.GetId() != "emj_cat" || cat.GetName() != "cat" || cat.GetFileHash() != "api-emoji-hash-1" ||
		!cat.GetAnimated() || cat.GetWidth() != 64 || cat.Height != nil ||
		len(cat.GetKeywords()) != 1 || cat.GetKeywords()[0] != "meow" ||
		len(cat.GetBoundEmojis()) != 1 || cat.GetBoundEmojis()[0] != "🐱" ||
		doge.GetId() != "emj_doge" || doge.GetName() != "doge" || doge.GetAnimated() || doge.Width != nil {
		t.Fatalf("unexpected emojis: %v / %v", cat, doge)
	}

	addResp, err := alice.emoji.AddUserEmojiPack(ctx, connect.NewRequest(&conversationv1.AddUserEmojiPackRequest{
		PackId:    "epk_own",
		SortOrder: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("AddUserEmojiPack: %v", err)
	}
	item := addResp.Msg.GetItem()
	if item.GetId() == "" || item.GetUserId() != "alice" || item.GetPackId() != "epk_own" ||
		item.GetSortOrder() != 2 || item.GetPack().GetTitle() != "Mine" {
		t.Fatalf("unexpected item: %v", item)
	}
	_, err = alice.emoji.AddUserEmojiPack(ctx, connect.NewRequest(&conversationv1.AddUserEmojiPackRequest{PackId: "epk_own"}))
	requireCode(t, err, connect.CodeAlreadyExists)
	if _, err := alice.emoji.AddUserEmojiPack(ctx, connect.NewRequest(&conversationv1.AddUserEmojiPackRequest{
		PackId:    "epk_pub",
		SortOrder: int32Ptr(1),
	})); err != nil {
		t.Fatalf("add public: %v", err)
	}
	for _, packID := range []string{"epk_bobpriv", "epk_ws1", "epk_removed", "missing"} {
		_, err = alice.emoji.AddUserEmojiPack(ctx, connect.NewRequest(&conversationv1.AddUserEmojiPackRequest{PackId: packID}))
		requireCode(t, err, connect.CodeNotFound)
	}
	listResp, err := alice.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{}))
	if err != nil || listResp.Msg.GetTotal() != 2 || listResp.Msg.GetItems()[0].GetPackId() != "epk_pub" || listResp.Msg.GetItems()[1].GetPackId() != "epk_own" {
		t.Fatalf("ListEmojiPacks = %v, err=%v", listResp, err)
	}
	_, err = alice.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{
		Scope: conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_UNSPECIFIED.Enum(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{
		PageSize: int32Ptr(101),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	afterAdd, err := alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_own"}))
	if err != nil || !afterAdd.Msg.GetInUserPacks() || afterAdd.Msg.SortOrder == nil || afterAdd.Msg.GetSortOrder() != 2 {
		t.Fatalf("detail after add = %v, err=%v", afterAdd, err)
	}
	_, err = alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_bobpriv"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_removed"}))
	requireCode(t, err, connect.CodeNotFound)

	updateResp, err := alice.emoji.UpdateUserEmojiPack(ctx, connect.NewRequest(&conversationv1.UpdateUserEmojiPackRequest{
		PackId:    "epk_own",
		SortOrder: -1,
	}))
	if err != nil || updateResp.Msg.GetItem().GetSortOrder() != -1 {
		t.Fatalf("UpdateUserEmojiPack = %v, err=%v", updateResp, err)
	}
	_, err = alice.emoji.UpdateUserEmojiPack(ctx, connect.NewRequest(&conversationv1.UpdateUserEmojiPackRequest{
		PackId:    "epk_bobpriv",
		SortOrder: 1,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.emoji.UpdateUserEmojiPack(ctx, connect.NewRequest(&conversationv1.UpdateUserEmojiPackRequest{
		PackId:    "epk_own",
		SortOrder: 1,
	}))
	requireCode(t, err, connect.CodeNotFound)
	removeResp, err := alice.emoji.RemoveUserEmojiPack(ctx, connect.NewRequest(&conversationv1.RemoveUserEmojiPackRequest{PackId: "epk_pub"}))
	if err != nil || removeResp.Msg.GetDeleted() != 1 {
		t.Fatalf("RemoveUserEmojiPack = %v, err=%v", removeResp, err)
	}
	_, err = alice.emoji.RemoveUserEmojiPack(ctx, connect.NewRequest(&conversationv1.RemoveUserEmojiPackRequest{PackId: "epk_pub"}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace pack access and cross-scope isolation.
	wsAdd, err := aliceWS1.emoji.AddUserEmojiPack(ctx, connect.NewRequest(&conversationv1.AddUserEmojiPackRequest{PackId: "epk_ws1"}))
	if err != nil || wsAdd.Msg.GetItem().GetPack().GetTitle() != "Team" {
		t.Fatalf("ws1 add = %v, err=%v", wsAdd, err)
	}
	wsDetail, err := aliceWS1.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_ws1"}))
	if err != nil || wsDetail.Msg.GetTotalEmojis() != 1 || wsDetail.Msg.GetEmojis()[0].GetName() != "team" {
		t.Fatalf("ws1 detail = %v, err=%v", wsDetail, err)
	}
	_, err = aliceWS2.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_ws1"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS2.emoji.AddUserEmojiPack(ctx, connect.NewRequest(&conversationv1.AddUserEmojiPackRequest{PackId: "epk_ws1"}))
	requireCode(t, err, connect.CodeNotFound)
	ws2List, err := aliceWS2.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{}))
	if err != nil {
		t.Fatalf("ws2 list: %v", err)
	}
	for _, item := range ws2List.Msg.GetItems() {
		if item.GetPackId() == "epk_ws1" {
			t.Fatalf("ws2 list leaked private ws1 pack: %v", item)
		}
	}
	// Removing the pack fixture cascades picker entries and custom emojis.
	execSQL(t, `DELETE FROM emoji_packs WHERE id = 'epk_own'`)
	_, err = alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_own"}))
	requireCode(t, err, connect.CodeNotFound)
	afterDelete, err := alice.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{}))
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	for _, item := range afterDelete.Msg.GetItems() {
		if item.GetPackId() == "epk_own" {
			t.Fatalf("picker entry remained after pack cascade: %v", item)
		}
	}
}

func TestContactHandlersAuthInvalidAndNilDB(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := contactAPIContext(t)

	// Missing actor => Unauthenticated on every new service.
	anon := startContactServer(t, testDB, nil)
	_, err := anon.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = anon.requests.ListContactRequests(ctx, connect.NewRequest(&conversationv1.ListContactRequestsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = anon.tags.ListContactTags(ctx, connect.NewRequest(&conversationv1.ListContactTagsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = anon.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)

	// Nil database => generic Internal without SQL details.
	nilDB := startContactServer(t, nil, testActor(t, "alice", ""))
	_, err = nilDB.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	requireGenericInternal(t, err)
	_, err = nilDB.requests.ListContactRequests(ctx, connect.NewRequest(&conversationv1.ListContactRequestsRequest{}))
	requireGenericInternal(t, err)
	_, err = nilDB.tags.ListContactTags(ctx, connect.NewRequest(&conversationv1.ListContactTagsRequest{}))
	requireGenericInternal(t, err)
	_, err = nilDB.emoji.ListEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListEmojiPacksRequest{}))
	requireGenericInternal(t, err)

	alice := startContactServerForUser(t, testDB, "alice", "")
	_, err = alice.contacts.GetContact(ctx, connect.NewRequest(&conversationv1.GetContactRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.contacts.UpdateContact(ctx, connect.NewRequest(&conversationv1.UpdateContactRequest{Id: "x"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.requests.SendContactRequest(ctx, connect.NewRequest(&conversationv1.SendContactRequestRequest{AddresseeId: "alice"}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.requests.ListContactRequests(ctx, connect.NewRequest(&conversationv1.ListContactRequestsRequest{
		Direction: conversationv1.ContactRequestDirection(99).Enum(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.tags.CreateContactTag(ctx, connect.NewRequest(&conversationv1.CreateContactTagRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.tags.UpdateContactTag(ctx, connect.NewRequest(&conversationv1.UpdateContactTagRequest{
		Id:   "00000000-0000-0000-0000-000000000001",
		Name: &conversationv1.ContactNullableString{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	// Client-side enum helpers cannot create arbitrary values in Go, use a raw var.
	badDir := conversationv1.ContactRequestDirection(99)
	_ = badDir

	// Forged identity headers do not override the verified actor.
	forged := startContactServerForUser(t, testDB, "alice", "", withRequestHeaders(map[string]string{
		"X-User-Id":      "bob",
		"X-Workspace-Id": "ws-forged",
	}))
	_, err = forged.contacts.ListContacts(ctx, connect.NewRequest(&conversationv1.ListContactsRequest{}))
	if err != nil {
		t.Fatalf("forged header list failed: %v", err)
	}
}
