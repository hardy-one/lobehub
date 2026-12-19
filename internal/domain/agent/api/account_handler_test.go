package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentAccountHandlerPersonalLifecycleAndSecrets(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clockFn := func() time.Time { return clock }
	cipher := testCipher(t)
	opts := []api.HandlerOption{api.WithClock(clockFn), api.WithSecretCipher(cipher)}
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	agentResp, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Alice Agent"),
	}))
	if err != nil {
		t.Fatalf("alice CreateAgent: %v", err)
	}
	agentID := agentResp.Msg.GetAgent().GetId()
	bobAgentResp, err := bob.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Bob Agent"),
	}))
	if err != nil {
		t.Fatalf("bob CreateAgent: %v", err)
	}
	bobAgentID := bobAgentResp.Msg.GetAgent().GetId()

	created, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId:      agentID,
		Kind:         agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider:     "agent-mail",
		Identifier:   "alice@mail.test",
		DisplayName:  strPtr("Work"),
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: false, Login: boolPtr(false)},
		Metadata:     mustStruct(t, map[string]any{"inboxId": "in-1"}),
		Settings:     mustStruct(t, map[string]any{"wake": map[string]any{"mode": "on"}}),
	}))
	if err != nil {
		t.Fatalf("CreateAgentAccount: %v", err)
	}
	account := created.Msg.GetAccount()
	if account.GetId() == "" || account.GetAgentId() != agentID || account.GetUserId() != "alice" ||
		account.WorkspaceId != nil || account.GetKind() != agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL ||
		account.GetProvider() != "agent-mail" || account.GetIdentifier() != "alice@mail.test" ||
		account.GetDisplayName() != "Work" ||
		account.GetStatus() != agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_ACTIVE ||
		account.GetHasCredential() || account.CredentialHint != nil || account.GetRevokedAt() != nil ||
		account.GetCapabilities().GetReceive() != true || account.GetCapabilities().GetSend() != false ||
		account.GetCapabilities().Login == nil || *account.GetCapabilities().Login != false ||
		account.GetCapabilities().Sign != nil {
		t.Fatalf("created account = %#v", account)
	}
	if account.GetMetadata().AsMap()["inboxId"] != "in-1" ||
		account.GetSettings().AsMap()["wake"].(map[string]any)["mode"] != "on" {
		t.Fatalf("created json = %#v", account)
	}
	if account.GetCreatedAt() == nil || !account.GetCreatedAt().AsTime().Equal(clock) ||
		account.GetUpdatedAt() == nil || !account.GetUpdatedAt().AsTime().Equal(clock) ||
		account.GetAccessedAt() == nil || !account.GetAccessedAt().AsTime().Equal(clock) {
		t.Fatalf("created timestamps = %#v", account)
	}
	accountID := account.GetId()

	// Validation and scope checks.
	_, err = alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "p", Identifier: "i",
	}))
	if verr := requireCode(t, err, connect.CodeInvalidArgument); verr.Message() != "capabilities is required" {
		t.Fatalf("missing capabilities message = %q", verr.Message())
	}
	_, err = alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agentID, Provider: "p", Identifier: "i",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true},
	}))
	if verr := requireCode(t, err, connect.CodeInvalidArgument); verr.Message() != "kind is required" {
		t.Fatalf("missing kind message = %q", verr.Message())
	}
	for name, request := range map[string]*agentv1.CreateAgentAccountRequest{
		"phone kind": {
			AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_PHONE,
			Provider: "p", Identifier: "i", Capabilities: &agentv1.AgentAccountCapabilities{},
		},
		"empty provider": {
			AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
			Identifier: "i", Capabilities: &agentv1.AgentAccountCapabilities{},
		},
		"empty identifier": {
			AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
			Provider: "p", Capabilities: &agentv1.AgentAccountCapabilities{},
		},
		"empty display name": {
			AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
			Provider: "p", Identifier: "i", DisplayName: strPtr(""),
			Capabilities: &agentv1.AgentAccountCapabilities{},
		},
	} {
		if _, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(request)); err == nil {
			t.Fatalf("%s accepted", name)
		} else {
			requireCode(t, err, connect.CodeInvalidArgument)
		}
	}
	_, err = alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: "agt_missing", Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "p", Identifier: "i", Capabilities: &agentv1.AgentAccountCapabilities{},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "p", Identifier: "bob-mount", Capabilities: &agentv1.AgentAccountCapabilities{},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: bobAgentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "p", Identifier: "alice-mount", Capabilities: &agentv1.AgentAccountCapabilities{},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Lists, filters, counts, cross-user isolation.
	listed, err := alice.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{
		AgentId: strPtr(agentID), Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: strPtr("agent-mail"), LiveOnly: true,
	}))
	if err != nil || listed.Msg.GetTotal() != 1 || len(listed.Msg.GetItems()) != 1 ||
		listed.Msg.GetItems()[0].GetId() != accountID {
		t.Fatalf("ListAgentAccounts = %v, %v", listed, err)
	}
	if bobList, err := bob.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{})); err != nil || bobList.Msg.GetTotal() != 0 {
		t.Fatalf("bob ListAgentAccounts = %v, %v", bobList, err)
	}
	_, err = alice.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{Limit: 101}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = bob.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: accountID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: "bad"}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Update non-secret fields and clear display_name.
	clock = clock.Add(time.Minute)
	updated, err := alice.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id:           accountID,
		DisplayName:  &agentv1.NullableString{},
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: false, Send: true, Sign: boolPtr(true)},
		Metadata:     mustStruct(t, map[string]any{"replaced": true}),
		Settings:     mustStruct(t, map[string]any{}),
	}))
	if err != nil {
		t.Fatalf("UpdateAgentAccount: %v", err)
	}
	updatedAccount := updated.Msg.GetAccount()
	if updatedAccount.DisplayName != nil ||
		updatedAccount.GetCapabilities().GetReceive() != false ||
		updatedAccount.GetCapabilities().GetSend() != true ||
		updatedAccount.GetCapabilities().Sign == nil || *updatedAccount.GetCapabilities().Sign != true ||
		updatedAccount.GetCapabilities().Login != nil ||
		updatedAccount.GetMetadata().AsMap()["replaced"] != true ||
		len(updatedAccount.GetSettings().AsMap()) != 0 ||
		updatedAccount.GetUpdatedAt() == nil || !updatedAccount.GetUpdatedAt().AsTime().Equal(clock) {
		t.Fatalf("updated account = %#v", updatedAccount)
	}
	_, err = alice.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{Id: accountID}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id: accountID, DisplayName: &agentv1.NullableString{Value: strPtr("")},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	for _, name := range []string{"bob update", "bob credential", "bob revoke"} {
		switch name {
		case "bob update":
			_, err = bob.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
				Id: accountID, DisplayName: &agentv1.NullableString{Value: strPtr("stolen")},
			}))
		case "bob credential":
			_, err = bob.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
				Id: accountID, Credentials: mustStruct(t, map[string]any{"token": "stolen"}),
			}))
		case "bob revoke":
			_, err = bob.client.RevokeAgentAccount(ctx, connect.NewRequest(&agentv1.RevokeAgentAccountRequest{Id: accountID}))
		}
		requireCode(t, err, connect.CodeNotFound)
	}

	// Credential install, rotation timestamp, ciphertext storage and no leak.
	clock = clock.Add(time.Minute)
	rotated, err := alice.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id:          accountID,
		Credentials: mustStruct(t, map[string]any{"apiKey": "secret-key-1"}),
		Hint: &agentv1.AgentAccountCredentialHint{
			Masked:    strPtr("•••• 1"),
			Username:  strPtr("alice"),
			ExpiresAt: strPtr("2027-01-01T00:00:00.000Z"),
		},
	}))
	if err != nil {
		t.Fatalf("SetAgentAccountCredential: %v", err)
	}
	rotatedAccount := rotated.Msg.GetAccount()
	wantRotatedAt := "2026-12-20T12:02:00.000Z"
	hint := rotatedAccount.GetCredentialHint()
	if !rotatedAccount.GetHasCredential() || hint == nil ||
		hint.GetMasked() != "•••• 1" || hint.GetUsername() != "alice" ||
		hint.GetExpiresAt() != "2027-01-01T00:00:00.000Z" || hint.GetRotatedAt() != wantRotatedAt {
		t.Fatalf("rotated account hint = %#v (account %#v)", hint, rotatedAccount)
	}
	rotatedJSON := marshalProtoString(t, rotated.Msg)
	if strings.Contains(rotatedJSON, "secret-key-1") {
		t.Fatalf("SetCredential response leaked secret: %s", rotatedJSON)
	}
	rawCredential := queryString(t, `SELECT credentials FROM agent_accounts WHERE id = $1::uuid`, accountID)
	if strings.Contains(rawCredential, "secret-key-1") {
		t.Fatalf("credentials stored in plaintext: %q", rawCredential)
	}
	decrypted, err := cipher.Decrypt(rawCredential)
	if err != nil || decrypted != `{"apiKey":"secret-key-1"}` {
		t.Fatalf("decrypted credentials = %q, %v", decrypted, err)
	}
	storedHint := queryString(t, `SELECT credential_hint->>'rotatedAt' FROM agent_accounts WHERE id = $1::uuid`, accountID)
	if storedHint != wantRotatedAt {
		t.Fatalf("stored rotatedAt = %q, want %q", storedHint, wantRotatedAt)
	}
	readBack, err := alice.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: accountID}))
	if err != nil || !readBack.Msg.GetAccount().GetHasCredential() ||
		readBack.Msg.GetAccount().GetCredentialHint().GetRotatedAt() != wantRotatedAt {
		t.Fatalf("GetAgentAccount after credential = %v, %v", readBack, err)
	}
	if JSON := marshalProtoString(t, readBack.Msg); strings.Contains(JSON, "secret-key-1") {
		t.Fatalf("GetAgentAccount leaked secret: %s", JSON)
	}
	_, err = alice.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id: accountID, Credentials: mustStruct(t, map[string]any{}),
	}))
	if verr := requireCode(t, err, connect.CodeInvalidArgument); verr.Message() != "credentials must not be empty" {
		t.Fatalf("empty credentials message = %q", verr.Message())
	}
	_, err = alice.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id: accountID, Credentials: mustStruct(t, map[string]any{"apiKey": 42}),
	}))
	if verr := requireCode(t, err, connect.CodeInvalidArgument); verr.Message() != "credentials values must be strings" {
		t.Fatalf("non-string credentials message = %q", verr.Message())
	}

	// A handler without a cipher refuses credential writes but still serves
	// metadata operations and reads.
	noCipher := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""), api.WithClock(clockFn))
	_, err = noCipher.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id: accountID, Credentials: mustStruct(t, map[string]any{"apiKey": "x"}),
	}))
	if preErr := requireCode(t, err, connect.CodeFailedPrecondition); preErr.Message() != "secure credential storage is unavailable" {
		t.Fatalf("no cipher message = %q", preErr.Message())
	}
	if read, err := noCipher.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: accountID})); err != nil || !read.Msg.GetAccount().GetHasCredential() {
		t.Fatalf("noCipher read = %v, %v", read, err)
	}
	if patched, err := noCipher.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id: accountID, Metadata: mustStruct(t, map[string]any{"noCipher": true}),
	})); err != nil || patched.Msg.GetAccount().GetMetadata().AsMap()["noCipher"] != true {
		t.Fatalf("noCipher metadata update = %v, %v", patched, err)
	}

	// Revoke: preserve credentials when asked, purge by default.
	second, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_SERVICE,
		Provider: "user", Identifier: "login-alice",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: false, Send: false, Login: boolPtr(true)},
	}))
	if err != nil {
		t.Fatalf("create second account: %v", err)
	}
	secondID := second.Msg.GetAccount().GetId()
	if _, err := alice.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id: secondID, Credentials: mustStruct(t, map[string]any{"password": "pw"}),
	})); err != nil {
		t.Fatalf("set second credential: %v", err)
	}
	keepRevoke, err := alice.client.RevokeAgentAccount(ctx, connect.NewRequest(&agentv1.RevokeAgentAccountRequest{
		Id: secondID, PurgeCredential: boolPtr(false),
	}))
	if err != nil {
		t.Fatalf("RevokeAgentAccount keep: %v", err)
	}
	keepAccount := keepRevoke.Msg.GetAccount()
	if keepAccount.GetStatus() != agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_REVOKED ||
		keepAccount.GetRevokedAt() == nil || !keepAccount.GetHasCredential() ||
		keepAccount.CredentialHint == nil {
		t.Fatalf("kept revoke = %#v", keepAccount)
	}
	if keptCipher := queryString(t, `SELECT credentials FROM agent_accounts WHERE id = $1::uuid`, secondID); keptCipher == "" {
		t.Fatal("purge=false cleared credentials")
	}
	purgeRevoke, err := alice.client.RevokeAgentAccount(ctx, connect.NewRequest(&agentv1.RevokeAgentAccountRequest{Id: accountID}))
	if err != nil {
		t.Fatalf("RevokeAgentAccount purge: %v", err)
	}
	purgeAccount := purgeRevoke.Msg.GetAccount()
	if purgeAccount.GetStatus() != agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_REVOKED ||
		purgeAccount.GetRevokedAt() == nil || purgeAccount.GetHasCredential() ||
		purgeAccount.CredentialHint != nil {
		t.Fatalf("purged revoke = %#v", purgeAccount)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_accounts WHERE id = $1::uuid AND credentials IS NULL`, accountID); got != 1 {
		t.Fatal("purge=true did not clear credentials column")
	}
	if liveList, err := alice.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{LiveOnly: true})); err != nil || liveList.Msg.GetTotal() != 0 {
		t.Fatalf("liveOnly list after revoke = %v, %v", liveList, err)
	}

	// Account unique conflicts and revoked routing-key reuse through the API.
	clock = clock.Add(time.Minute)
	first, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "provider-x", Identifier: "handle-x",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	if err != nil {
		t.Fatalf("create conflict fixture: %v", err)
	}
	firstID := first.Msg.GetAccount().GetId()
	_, err = alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "provider-x", Identifier: "handle-x",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	agent2Resp, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{Title: strPtr("Alice Agent 2")}))
	if err != nil {
		t.Fatalf("create second agent: %v", err)
	}
	agent2ID := agent2Resp.Msg.GetAgent().GetId()
	_, err = alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agent2ID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_WALLET,
		Provider: "provider-x", Identifier: "handle-x",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: false, Send: true},
	}))
	conflictErr := requireCode(t, err, connect.CodeAlreadyExists)
	if conflictErr.Message() != "agent account routing key already exists" {
		t.Fatalf("routing conflict message = %q", conflictErr.Message())
	}
	if _, err := alice.client.RevokeAgentAccount(ctx, connect.NewRequest(&agentv1.RevokeAgentAccountRequest{Id: firstID})); err != nil {
		t.Fatalf("revoke conflict holder: %v", err)
	}
	reused, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: agent2ID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_WALLET,
		Provider: "provider-x", Identifier: "handle-x",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: false, Send: true},
	}))
	if err != nil || reused.Msg.GetAccount().GetId() == firstID {
		t.Fatalf("reuse after revoke = %v, %v", reused, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_accounts WHERE provider = 'provider-x' AND identifier = 'handle-x'`); got != 2 {
		t.Fatalf("rows after routing-key reuse = %d, want 2", got)
	}
}

func TestAgentAccountHandlerWorkspacePermissionsAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave", "erin", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsOne, "erin", "admin")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{
		api.WithClock(func() time.Time { return clock }),
		api.WithSecretCipher(testCipher(t)),
	}
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startAgentServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startAgentServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	erin := startAgentServer(t, pgtest.DB, testActor(t, "erin", wsOne), opts...)
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne), opts...)
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	privResp, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Private Agent"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private agent: %v", err)
	}
	privID := privResp.Msg.GetAgent().GetId()
	pubResp, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Public Agent"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create public agent: %v", err)
	}
	pubID := pubResp.Msg.GetAgent().GetId()
	bobAgentResp, err := bob.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Bob Agent"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create bob agent: %v", err)
	}
	bobAgentID := bobAgentResp.Msg.GetAgent().GetId()

	pubAccountResp, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: pubID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "agent-mail", Identifier: "pub@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	if err != nil {
		t.Fatalf("create public account: %v", err)
	}
	pubAccountID := pubAccountResp.Msg.GetAccount().GetId()
	privAccountResp, err := alice.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: privID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "agent-mail", Identifier: "priv@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	if err != nil {
		t.Fatalf("create private account: %v", err)
	}
	privAccountID := privAccountResp.Msg.GetAccount().GetId()
	bobAccountResp, err := bob.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: bobAgentID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_SERVICE,
		Provider: "user", Identifier: "bob-login",
		Capabilities: &agentv1.AgentAccountCapabilities{Login: boolPtr(true)},
	}))
	if err != nil {
		t.Fatalf("create bob account: %v", err)
	}
	bobAccountID := bobAccountResp.Msg.GetAccount().GetId()

	// Workspace reads: public agent accounts visible to every member; private
	// agent accounts hidden; cross-workspace isolated; outsider has no scope.
	bobList, err := bob.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 2 || len(bobList.Msg.GetItems()) != 2 {
		t.Fatalf("bob ListAgentAccounts = %v, %v", bobList, err)
	}
	for _, item := range bobList.Msg.GetItems() {
		if item.GetId() == privAccountID {
			t.Fatal("bob listed private agent account")
		}
	}
	if seen, err := bob.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: pubAccountID})); err != nil || seen.Msg.GetAccount().GetId() != pubAccountID {
		t.Fatalf("bob GetAgentAccount public = %v, %v", seen, err)
	}
	if daveGet, err := dave.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: pubAccountID})); err != nil || daveGet.Msg.GetAccount().GetId() != pubAccountID {
		t.Fatalf("viewer GetAgentAccount public = %v, %v", daveGet, err)
	}
	_, err = carol.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: privAccountID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carol.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id: privAccountID, DisplayName: &agentv1.NullableString{Value: strPtr("stolen")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{}))
	if mrErr := requireCode(t, err, connect.CodePermissionDenied); mrErr.Message() != "workspace membership required" {
		t.Fatalf("outsider list message = %q", mrErr.Message())
	}
	if otherList, err := aliceOther.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{})); err != nil || otherList.Msg.GetTotal() != 0 {
		t.Fatalf("other workspace list = %v, %v", otherList, err)
	}
	_, err = aliceOther.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: pubAccountID}))
	requireCode(t, err, connect.CodeNotFound)

	// Write authority: viewer rejected; members denied on others' accounts;
	// creator and workspace admins allowed; hidden private agent is NotFound.
	_, err = dave.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: pubID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "viewer-mail", Identifier: "viewer@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	if verr := requireCode(t, err, connect.CodePermissionDenied); verr.Message() != "workspace viewers cannot perform this action" {
		t.Fatalf("viewer create message = %q", verr.Message())
	}
	_, err = dave.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id: pubAccountID, DisplayName: &agentv1.NullableString{Value: strPtr("Viewer Edit")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: privID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "p", Identifier: "hidden@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: pubID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "member-mail", Identifier: "member@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id: pubAccountID, DisplayName: &agentv1.NullableString{Value: strPtr("Member Edit")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id: pubAccountID, Credentials: mustStruct(t, map[string]any{"token": "member"}),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.RevokeAgentAccount(ctx, connect.NewRequest(&agentv1.RevokeAgentAccountRequest{Id: pubAccountID}))
	requireCode(t, err, connect.CodePermissionDenied)

	adminCreated, err := erin.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: pubID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "admin-mail", Identifier: "admin@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	if err != nil {
		t.Fatalf("admin CreateAgentAccount = %v", err)
	}
	if adminCreated.Msg.GetAccount().GetUserId() != "erin" {
		t.Fatalf("admin account owner = %q", adminCreated.Msg.GetAccount().GetUserId())
	}
	curated, err := erin.client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
		Id: pubAccountID, DisplayName: &agentv1.NullableString{Value: strPtr("Curated")},
	}))
	if err != nil || curated.Msg.GetAccount().GetDisplayName() != "Curated" {
		t.Fatalf("admin UpdateAgentAccount = %v, %v", curated, err)
	}
	credentialed, err := erin.client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
		Id: pubAccountID, Credentials: mustStruct(t, map[string]any{"token": "admin-token"}),
	}))
	if err != nil || !credentialed.Msg.GetAccount().GetHasCredential() {
		t.Fatalf("admin SetAgentAccountCredential = %v, %v", credentialed, err)
	}
	// Another member's public-agent account is readable by the workspace owner.
	if ownerRead, err := alice.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: bobAccountID})); err != nil || ownerRead.Msg.GetAccount().GetUserId() != "bob" {
		t.Fatalf("owner read bob account = %v, %v", ownerRead, err)
	}
	// Cross-workspace writes cannot see the agent.
	_, err = aliceOther.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: pubID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "other-mail", Identifier: "other@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Trashing the owning public agent hides its accounts until restored.
	if _, err := alice.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: pubID})); err != nil {
		t.Fatalf("delete public agent: %v", err)
	}
	bobAfterDelete, err := bob.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{}))
	if err != nil || bobAfterDelete.Msg.GetTotal() != 1 || len(bobAfterDelete.Msg.GetItems()) != 1 ||
		bobAfterDelete.Msg.GetItems()[0].GetId() != bobAccountID {
		t.Fatalf("bob accounts after agent trash = %v, %v", bobAfterDelete, err)
	}
	_, err = bob.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: pubAccountID}))
	requireCode(t, err, connect.CodeNotFound)
	aliceAfterDelete, err := alice.client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{}))
	if err != nil || aliceAfterDelete.Msg.GetTotal() != 2 || len(aliceAfterDelete.Msg.GetItems()) != 2 {
		t.Fatalf("alice accounts after trash = %d items, total=%d, err=%v",
			len(aliceAfterDelete.Msg.GetItems()), aliceAfterDelete.Msg.GetTotal(), err)
	}
	for _, item := range aliceAfterDelete.Msg.GetItems() {
		if item.GetAgentId() == pubID {
			t.Fatalf("trashed agent account still listed: %#v", item)
		}
	}
	if _, err := alice.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: pubID})); err != nil {
		t.Fatalf("restore public agent: %v", err)
	}
	if seen, err := bob.client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{Id: pubAccountID})); err != nil || seen.Msg.GetAccount().GetId() != pubAccountID {
		t.Fatalf("bob GetAgentAccount after restore = %v, %v", seen, err)
	}
}

