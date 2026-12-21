package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
)

func TestOauthServerHandlerPGGrantsConsentsAndWorkspaceScope(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE oidc_interactions, oidc_sessions RESTART IDENTITY CASCADE`)
	insertUser(t, "oauth_grant_owner")
	insertUser(t, "oauth_grant_member")
	insertUser(t, "oauth_grant_outsider")
	insertWorkspace(t, "oauth_grant_ws1", "oauth_grant_owner")
	insertWorkspace(t, "oauth_grant_ws2", "oauth_grant_outsider")
	insertWorkspaceMember(t, "oauth_grant_ws1", "oauth_grant_owner", "owner", false)
	insertWorkspaceMember(t, "oauth_grant_ws1", "oauth_grant_member", "member", false)
	insertWorkspaceMember(t, "oauth_grant_ws2", "oauth_grant_outsider", "owner", false)
	insertOAuthAPIClient(t, "oauth_gc_personal", "oauth_grant_owner", nil, true, false)
	insertOAuthAPIClient(t, "oauth_gc_personal_b", "oauth_grant_owner", nil, true, false)
	insertOAuthAPIClient(t, "oauth_gc_other", "oauth_grant_outsider", nil, true, false)
	insertOAuthAPIClient(t, "oauth_gc_first_party", "oauth_grant_owner", nil, true, true)
	insertOAuthAPIClient(t, "oauth_gc_ws1", "oauth_grant_owner", "oauth_grant_ws1", true, false)
	insertOAuthAPIClient(t, "oauth_gc_ws2", "oauth_grant_outsider", "oauth_grant_ws2", true, false)
	insertOAuthAPIClient(t, "oauth_gc_disabled", "oauth_grant_owner", nil, false, false)

	clock := newMutableClock(time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC))
	svc := newOAuthAPIService(t, clock)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	owner := startOAuthAPIClient(t, svc, testActor(t, "oauth_grant_owner", ""))
	other := startOAuthAPIClient(t, svc, testActor(t, "oauth_grant_outsider", ""))
	wsAdmin := startOAuthAPIClient(t, svc, testActor(t, "oauth_grant_owner", "oauth_grant_ws1"))
	wsMember := startOAuthAPIClient(t, svc, testActor(t, "oauth_grant_member", "oauth_grant_ws1"))
	ws2Admin := startOAuthAPIClient(t, svc, testActor(t, "oauth_grant_outsider", "oauth_grant_ws2"))
	outsiderWs1 := startOAuthAPIClient(t, svc, testActor(t, "oauth_grant_outsider", "oauth_grant_ws1"))

	expires := oauthAPITimestamp(clock.Now().Add(time.Hour))

	// Grants: create, update, conflict and isolation.
	created, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId:  "oauth_gc_personal",
		Data:      mustStruct(t, map[string]any{"scope": "openid"}),
		ExpiresAt: expires,
	}))
	if err != nil {
		t.Fatalf("UpsertGrant create: %v", err)
	}
	grant := created.Msg.GetRecord()
	if !strings.HasPrefix(grant.GetId(), "lob_gr_") || grant.GetUserId() != "oauth_grant_owner" ||
		grant.GetClientId() != "oauth_gc_personal" || grant.GetData().AsMap()["scope"] != "openid" ||
		grant.GetConsumedAt() != nil {
		t.Fatalf("created grant = %+v", grant)
	}
	createdAt := grant.GetCreatedAt().AsTime()
	clock.Advance(time.Minute)
	updated, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		Id:        grant.GetId(),
		ClientId:  "oauth_gc_personal",
		Data:      mustStruct(t, map[string]any{"scope": "openid profile"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(2 * time.Hour)),
	}))
	if err != nil || updated.Msg.GetRecord().GetId() != grant.GetId() ||
		!updated.Msg.GetRecord().GetCreatedAt().AsTime().Equal(createdAt) ||
		updated.Msg.GetRecord().GetData().AsMap()["scope"] != "openid profile" {
		t.Fatalf("updated grant = %+v, %v", updated, err)
	}
	if _, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		Id: grant.GetId(), ClientId: "oauth_gc_personal_b", ExpiresAt: expires,
	})); err == nil {
		t.Fatal("same-user other-client grant conflict succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := other.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		Id: grant.GetId(), ClientId: "oauth_gc_other", ExpiresAt: expires,
	})); err == nil {
		t.Fatal("cross-user grant conflict succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := other.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{Id: grant.GetId()})); err == nil {
		t.Fatal("cross-user GetGrant succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	gotGrant, err := owner.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{Id: grant.GetId()}))
	if err != nil || gotGrant.Msg.GetRecord().GetData().AsMap()["scope"] != "openid profile" {
		t.Fatalf("GetGrant = %+v, %v", gotGrant, err)
	}
	secondGrant, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_gc_personal_b", ExpiresAt: expires,
	}))
	if err != nil {
		t.Fatalf("UpsertGrant second: %v", err)
	}
	filtered, err := owner.ListGrants(ctx, connect.NewRequest(&identityv1.ListGrantsRequest{
		ClientId: "oauth_gc_personal_b",
	}))
	if err != nil || len(filtered.Msg.GetItems()) != 1 ||
		filtered.Msg.GetItems()[0].GetId() != secondGrant.Msg.GetRecord().GetId() {
		t.Fatalf("filtered ListGrants = %+v, %v", filtered, err)
	}
	if _, err := owner.ListGrants(ctx, connect.NewRequest(&identityv1.ListGrantsRequest{
		ClientId: "oauth_gc_other",
	})); err == nil {
		t.Fatal("cross-user client ListGrants succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_gc_disabled", ExpiresAt: expires,
	})); err == nil {
		t.Fatal("disabled client grant succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "oauth client is disabled" {
			t.Fatalf("disabled client message = %q", got.Message())
		}
	}
	if _, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_gc_personal", ExpiresAt: oauthAPITimestamp(clock.Now().Add(-time.Second)),
	})); err == nil {
		t.Fatal("past grant expiry succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeInvalidArgument)
	}

	// Workspace grants: active members share the client but rows stay user scoped.
	wsGrant, err := wsAdmin.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_gc_ws1", ExpiresAt: expires,
	}))
	if err != nil {
		t.Fatalf("workspace UpsertGrant: %v", err)
	}
	wsMemberGrant, err := wsMember.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_gc_ws1", ExpiresAt: expires,
	}))
	if err != nil {
		t.Fatalf("workspace member UpsertGrant: %v", err)
	}
	if _, err := wsMember.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err == nil {
		t.Fatal("workspace member read another member's grant")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := ws2Admin.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err == nil {
		t.Fatal("cross-workspace GetGrant succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err == nil {
		t.Fatal("personal actor read workspace grant")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := wsMember.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_gc_ws2", ExpiresAt: expires,
	})); err == nil {
		t.Fatal("workspace member used another workspace's client")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	wsList, err := wsMember.ListGrants(ctx, connect.NewRequest(&identityv1.ListGrantsRequest{}))
	if err != nil || len(wsList.Msg.GetItems()) != 1 ||
		wsList.Msg.GetItems()[0].GetId() != wsMemberGrant.Msg.GetRecord().GetId() {
		t.Fatalf("workspace member ListGrants = %+v, %v", wsList, err)
	}
	if _, err := outsiderWs1.ListGrants(ctx, connect.NewRequest(&identityv1.ListGrantsRequest{})); err == nil {
		t.Fatal("non-member workspace ListGrants succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodePermissionDenied)
		if got.Message() != "workspace membership required" {
			t.Fatalf("non-member message = %q", got.Message())
		}
	}
	if _, err := outsiderWs1.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_ws1", Scopes: []string{"openid"},
	})); err == nil {
		t.Fatal("non-member workspace GrantConsent succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodePermissionDenied)
	}

	// RevokeGrant cascades dependent tokens and is scoped to the calling user.
	wsAccess, err := wsAdmin.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId: "oauth_gc_ws1", GrantId: wsGrant.Msg.GetRecord().GetId(),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("IssueAccessToken for workspace grant: %v", err)
	}
	if revoked, err := wsMember.RevokeGrant(ctx, connect.NewRequest(&identityv1.RevokeGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("workspace member RevokeGrant other row = %+v, %v", revoked, err)
	}
	if revoked, err := ws2Admin.RevokeGrant(ctx, connect.NewRequest(&identityv1.RevokeGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("cross-workspace RevokeGrant = %+v, %v", revoked, err)
	}
	if revoked, err := wsAdmin.RevokeGrant(ctx, connect.NewRequest(&identityv1.RevokeGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err != nil || !revoked.Msg.GetRevoked() {
		t.Fatalf("workspace RevokeGrant = %+v, %v", revoked, err)
	}
	if revoked, err := wsAdmin.RevokeGrant(ctx, connect.NewRequest(&identityv1.RevokeGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("second workspace RevokeGrant = %+v, %v", revoked, err)
	}
	if _, err := wsAdmin.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{
		Id: wsGrant.Msg.GetRecord().GetId(),
	})); err == nil {
		t.Fatal("revoked workspace grant still readable")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := wsAdmin.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: wsAccess.Msg.GetAccessToken(), ClientId: "oauth_gc_ws1",
	})); err == nil {
		t.Fatal("access token of revoked grant still valid")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}

	// Consents: normalization, upsert, per-user isolation and workspace scope.
	consentExpiry := oauthAPITimestamp(clock.Now().Add(2 * time.Hour))
	consent, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId:  "oauth_gc_personal",
		Scopes:    []string{" openid ", "profile", "openid"},
		ExpiresAt: consentExpiry,
	}))
	if err != nil {
		t.Fatalf("GrantConsent: %v", err)
	}
	cRec := consent.Msg.GetRecord()
	if cRec.GetUserId() != "oauth_grant_owner" || cRec.GetClientId() != "oauth_gc_personal" ||
		len(cRec.GetScopes()) != 2 || cRec.GetScopes()[0] != "openid" || cRec.GetScopes()[1] != "profile" ||
		cRec.GetExpiresAt() == nil {
		t.Fatalf("consent = %+v", cRec)
	}
	consentCreatedAt := cRec.GetCreatedAt().AsTime()
	clock.Advance(time.Minute)
	updatedConsent, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_personal", Scopes: []string{"email"},
	}))
	if err != nil || len(updatedConsent.Msg.GetRecord().GetScopes()) != 1 ||
		updatedConsent.Msg.GetRecord().GetScopes()[0] != "email" ||
		updatedConsent.Msg.GetRecord().GetExpiresAt() != nil ||
		!updatedConsent.Msg.GetRecord().GetCreatedAt().AsTime().Equal(consentCreatedAt) {
		t.Fatalf("updated consent = %+v, %v", updatedConsent, err)
	}
	gotConsent, err := owner.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_personal",
	}))
	if err != nil || len(gotConsent.Msg.GetRecord().GetScopes()) != 1 {
		t.Fatalf("GetConsent = %+v, %v", gotConsent, err)
	}
	if _, err := owner.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_other",
	})); err == nil {
		t.Fatal("cross-user client GetConsent succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_personal", Scopes: []string{"openid", " "},
	})); err == nil {
		t.Fatal("blank consent scope accepted")
	} else {
		requireOAuthAPICode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_personal",
	})); err == nil {
		t.Fatal("empty consent scopes accepted")
	} else {
		requireOAuthAPICode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_personal", Scopes: []string{"openid"},
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(-time.Second)),
	})); err == nil {
		t.Fatal("past consent expiry accepted")
	} else {
		requireOAuthAPICode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_disabled", Scopes: []string{"openid"},
	})); err == nil {
		t.Fatal("disabled client GrantConsent succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
	}

	// First-party client consent rows stay isolated per user.
	if _, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_first_party", Scopes: []string{"openid"},
	})); err != nil {
		t.Fatalf("owner first-party GrantConsent: %v", err)
	}
	if _, err := other.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_first_party", Scopes: []string{"profile"},
	})); err != nil {
		t.Fatalf("other first-party GrantConsent: %v", err)
	}
	otherConsent, err := other.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_first_party",
	}))
	if err != nil || len(otherConsent.Msg.GetRecord().GetScopes()) != 1 ||
		otherConsent.Msg.GetRecord().GetScopes()[0] != "profile" {
		t.Fatalf("other GetConsent = %+v, %v", otherConsent, err)
	}
	if revoked, err := other.RevokeConsent(ctx, connect.NewRequest(&identityv1.RevokeConsentRequest{
		ClientId: "oauth_gc_first_party",
	})); err != nil || !revoked.Msg.GetRevoked() {
		t.Fatalf("other RevokeConsent = %+v, %v", revoked, err)
	}
	if _, err := other.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_first_party",
	})); err == nil {
		t.Fatal("other revoked consent still readable")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_first_party",
	})); err != nil {
		t.Fatalf("owner consent disappeared after other revoke: %v", err)
	}
	listConsents, err := owner.ListConsents(ctx, connect.NewRequest(&identityv1.ListConsentsRequest{}))
	if err != nil || len(listConsents.Msg.GetItems()) != 2 {
		t.Fatalf("personal ListConsents = %+v, %v", listConsents, err)
	}
	if _, err := wsAdmin.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_gc_ws1", Scopes: []string{"openid"},
	})); err != nil {
		t.Fatalf("workspace GrantConsent: %v", err)
	}
	if _, err := wsMember.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_ws1",
	})); err == nil {
		t.Fatal("workspace member read admin consent")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := ws2Admin.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{
		ClientId: "oauth_gc_ws1",
	})); err == nil {
		t.Fatal("cross-workspace GetConsent succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	wsConsents, err := wsAdmin.ListConsents(ctx, connect.NewRequest(&identityv1.ListConsentsRequest{}))
	if err != nil || len(wsConsents.Msg.GetItems()) != 1 ||
		wsConsents.Msg.GetItems()[0].GetClientId() != "oauth_gc_ws1" {
		t.Fatalf("workspace ListConsents = %+v, %v", wsConsents, err)
	}
	if revoked, err := owner.RevokeConsent(ctx, connect.NewRequest(&identityv1.RevokeConsentRequest{
		ClientId: "oauth_gc_personal",
	})); err != nil || !revoked.Msg.GetRevoked() {
		t.Fatalf("RevokeConsent = %+v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeConsent(ctx, connect.NewRequest(&identityv1.RevokeConsentRequest{
		ClientId: "oauth_gc_personal",
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("second RevokeConsent = %+v, %v", revoked, err)
	}
	protoJSON, _ := protojson.Marshal(listConsents.Msg)
	if strings.Contains(string(protoJSON), "oauth_gc_ws1") {
		t.Fatal("personal ListConsents leaked workspace consent")
	}
}
