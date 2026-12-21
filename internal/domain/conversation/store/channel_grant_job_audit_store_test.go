package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestChannelStoreMemberAndAgentGrantsPermissionsAndConflicts(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertAgent(t, "agt_alice", "alice", nil, "private")
	insertAgent(t, "agt_carol", "carol", nil, "private")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	carol := newChannelStoreFor("carol", nil)
	ch := mustCreateChannel(t, alice, "Grants")
	aliceOwner := opsUserMemberByID(t, alice, ch.ID, "alice")
	bobMember := addOpsUserMember(t, alice, ch.ID, "bob", "member")
	aliceAgent := addOpsAgentMember(t, alice, ch.ID, "agt_alice", "AliceBot")
	msg := mustOpsMessage(t, alice, ch.ID, "root")
	thread, err := alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{
		RootMessageID: msg.ID, FollowerMemberIDs: []string{bobMember.ID},
	})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}

	// ---- member grants ----
	grant, err := alice.CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID:        ch.ID,
		MemberID:         aliceAgent.ID,
		DeviceOwnerID:    "alice",
		DeviceID:         "dev_1",
		WorkingDirectory: "/repo/",
		Metadata:         map[string]any{"reason": "login"},
	})
	if err != nil {
		t.Fatalf("CreateMemberGrant: %v", err)
	}
	if grant.ID == "" || grant.ChannelID != ch.ID || grant.MemberID != aliceAgent.ID ||
		grant.DeviceOwnerID != "alice" || grant.DeviceID != "dev_1" ||
		grant.WorkingDirectory != "/repo" || grant.RequestedByMemberID != aliceOwner.ID ||
		grant.Status != "pending" || grant.DecidedAt != nil || grant.RevokedAt != nil ||
		grant.Metadata["reason"] != "login" {
		t.Fatalf("unexpected member grant: %#v", grant)
	}
	if _, err := alice.CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID, DeviceOwnerID: "alice",
		DeviceID: "dev_2", WorkingDirectory: "/repo2",
	}); !errors.Is(err, store.ErrConflict) || !errors.Is(err, store.ErrChannelMemberGrantConflict) {
		t.Fatalf("duplicate member grant error = %v", err)
	}
	if _, err := alice.CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID, DeviceOwnerID: "carol",
		DeviceID: "dev_2", WorkingDirectory: "/repo2",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("non-member device owner error = %v", err)
	}
	if _, err := alice.CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID: ch.ID, MemberID: bobMember.ID, DeviceOwnerID: "alice",
		DeviceID: "dev_2", WorkingDirectory: "/repo2",
	}); err != nil {
		t.Fatalf("member grant on user member: %v", err)
	}
	if _, err := alice.CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID: ch.ID, MemberID: "00000000-0000-0000-0000-000000000099", DeviceOwnerID: "alice",
		DeviceID: "dev_2", WorkingDirectory: "/repo2",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing member error = %v", err)
	}
	if _, err := alice.CreateMemberGrant(ctx, store.CreateChannelMemberGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID, DeviceOwnerID: "bob",
		DeviceID: "dev_3", WorkingDirectory: "   ",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty workdir error = %v", err)
	}
	if found, err := carol.FindMemberGrant(ctx, ch.ID, grant.ID); !errors.Is(err, store.ErrChannelNotFound) || found != nil {
		t.Fatalf("carol FindMemberGrant = %#v, %v", found, err)
	}
	if listed, err := carol.QueryMemberGrants(ctx, store.QueryChannelMemberGrantsParams{ChannelID: ch.ID}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("carol QueryMemberGrants = %#v, %v", listed, err)
	}
	if found, err := bob.FindMemberGrant(ctx, ch.ID, grant.ID); err != nil || found == nil || found.ID != grant.ID {
		t.Fatalf("bob FindMemberGrant = %#v, %v", found, err)
	}
	if _, err := bob.DecideMemberGrant(ctx, ch.ID, grant.ID, true); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("bob decide member grant error = %v", err)
	}
	if _, err := bob.RevokeMemberGrant(ctx, ch.ID, grant.ID, nil); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("bob revoke member grant error = %v", err)
	}
	approved, err := alice.DecideMemberGrant(ctx, ch.ID, grant.ID, true)
	if err != nil || approved == nil || approved.Status != "approved" || approved.DecidedAt == nil {
		t.Fatalf("DecideMemberGrant approve = %#v, %v", approved, err)
	}
	if _, err := alice.DecideMemberGrant(ctx, ch.ID, grant.ID, false); !errors.Is(err, store.ErrChannelGrantNotDecidable) {
		t.Fatalf("decide twice error = %v", err)
	}
	revoked, err := alice.RevokeMemberGrant(ctx, ch.ID, grant.ID, strRef("revoked_by_owner"))
	if err != nil || revoked == nil || revoked.Status != "revoked" || revoked.RevokedAt == nil ||
		revoked.RevokeReason == nil || *revoked.RevokeReason != "revoked_by_owner" {
		t.Fatalf("RevokeMemberGrant = %#v, %v", revoked, err)
	}
	revokedAgain, err := alice.RevokeMemberGrant(ctx, ch.ID, grant.ID, nil)
	if err != nil || revokedAgain == nil || revokedAgain.Status != "revoked" {
		t.Fatalf("RevokeMemberGrant idempotent = %#v, %v", revokedAgain, err)
	}
	if _, err := alice.RevokeMemberGrant(ctx, ch.ID, grant.ID, strRef("bogus")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid revoke reason error = %v", err)
	}
	// Rejected grant cannot be revoked; status filter and separation by channel.
	listedAll, err := alice.QueryMemberGrants(ctx, store.QueryChannelMemberGrantsParams{ChannelID: ch.ID})
	if err != nil || listedAll.Total != 2 {
		t.Fatalf("QueryMemberGrants all = %#v, %v", listedAll, err)
	}
	listedRevoked, err := alice.QueryMemberGrants(ctx, store.QueryChannelMemberGrantsParams{
		ChannelID: ch.ID, Status: strRef("revoked"),
	})
	if err != nil || listedRevoked.Total != 1 || listedRevoked.Items[0].ID != grant.ID {
		t.Fatalf("QueryMemberGrants revoked = %#v, %v", listedRevoked, err)
	}
	if page, err := alice.QueryMemberGrants(ctx, store.QueryChannelMemberGrantsParams{
		ChannelID: ch.ID, Current: 1, PageSize: 1,
	}); err != nil || len(page.Items) != 1 || page.Total != 2 {
		t.Fatalf("QueryMemberGrants page = %#v, %v", page, err)
	}
	other := mustCreateChannel(t, alice, "Other")
	if found, err := alice.FindMemberGrant(ctx, other.ID, grant.ID); err != nil || found != nil {
		t.Fatalf("cross-channel FindMemberGrant = %#v, %v", found, err)
	}

	// ---- agent grants ----
	agentGrant, err := alice.CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID:       ch.ID,
		MemberID:        aliceAgent.ID,
		GranteeMemberID: strRef(bobMember.ID),
		ThreadID:        strRef(thread.ID),
		Metadata:        map[string]any{"note": "cover"},
	})
	if err != nil {
		t.Fatalf("CreateAgentGrant: %v", err)
	}
	if agentGrant.ID == "" || agentGrant.ChannelID != ch.ID || agentGrant.MemberID != aliceAgent.ID ||
		agentGrant.OwnerID != "alice" || agentGrant.GranteeMemberID == nil ||
		*agentGrant.GranteeMemberID != bobMember.ID || agentGrant.ThreadID == nil ||
		*agentGrant.ThreadID != thread.ID || agentGrant.RequestedByMemberID == nil ||
		*agentGrant.RequestedByMemberID != aliceOwner.ID || agentGrant.Status != "pending" {
		t.Fatalf("unexpected agent grant: %#v", agentGrant)
	}
	if _, err := alice.CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID, GranteeMemberID: strRef(bobMember.ID),
		ThreadID: strRef(thread.ID),
	}); !errors.Is(err, store.ErrConflict) || !errors.Is(err, store.ErrChannelAgentGrantConflict) {
		t.Fatalf("duplicate live agent grant error = %v", err)
	}
	if _, err := alice.CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID: ch.ID, MemberID: bobMember.ID,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("agent grant on user member error = %v", err)
	}
	if _, err := alice.CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID,
		GranteeMemberID: strRef("00000000-0000-0000-0000-000000000099"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing grantee error = %v", err)
	}
	if _, err := alice.CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID, ThreadID: strRef("cht_missing"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing thread error = %v", err)
	}
	if found, err := carol.FindAgentGrant(ctx, ch.ID, agentGrant.ID); !errors.Is(err, store.ErrChannelNotFound) || found != nil {
		t.Fatalf("carol FindAgentGrant = %#v, %v", found, err)
	}
	if _, err := bob.DecideAgentGrant(ctx, ch.ID, agentGrant.ID, true); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("non-owner decide agent grant error = %v", err)
	}
	approvedAgent, err := alice.DecideAgentGrant(ctx, ch.ID, agentGrant.ID, true)
	if err != nil || approvedAgent == nil || approvedAgent.Status != "approved" || approvedAgent.DecidedAt == nil {
		t.Fatalf("DecideAgentGrant = %#v, %v", approvedAgent, err)
	}
	if _, err := alice.DecideAgentGrant(ctx, ch.ID, agentGrant.ID, true); !errors.Is(err, store.ErrChannelGrantNotDecidable) {
		t.Fatalf("decide agent grant twice error = %v", err)
	}
	if _, err := bob.RevokeAgentGrant(ctx, ch.ID, agentGrant.ID, nil); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("non-owner revoke agent grant error = %v", err)
	}
	revokedAgent, err := alice.RevokeAgentGrant(ctx, ch.ID, agentGrant.ID, strRef("owner_left"))
	if err != nil || revokedAgent == nil || revokedAgent.Status != "revoked" ||
		revokedAgent.RevokedAt == nil || revokedAgent.RevokeReason == nil || *revokedAgent.RevokeReason != "owner_left" {
		t.Fatalf("RevokeAgentGrant = %#v, %v", revokedAgent, err)
	}
	if _, err := alice.RevokeAgentGrant(ctx, ch.ID, agentGrant.ID, strRef("bogus")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid agent revoke reason error = %v", err)
	}
	// Revoked rows free the live scope for a new grant.
	agentGrant2, err := alice.CreateAgentGrant(ctx, store.CreateChannelAgentGrantInput{
		ChannelID: ch.ID, MemberID: aliceAgent.ID, GranteeMemberID: strRef(bobMember.ID),
		ThreadID: strRef(thread.ID),
	})
	if err != nil || agentGrant2.ID == agentGrant.ID {
		t.Fatalf("recreate agent grant after revoke = %#v, %v", agentGrant2, err)
	}
	if listed, err := bob.QueryAgentGrants(ctx, store.QueryChannelAgentGrantsParams{
		ChannelID: ch.ID, Status: strRef("pending"),
	}); err != nil || listed.Total != 1 || listed.Items[0].ID != agentGrant2.ID {
		t.Fatalf("bob QueryAgentGrants pending = %#v, %v", listed, err)
	}
}

func TestChannelStoreCredentialGrantsScopeRevokeExpiryAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertChannelTestWorkspaceMember(t, "ws1", "alice", "owner")
	insertChannelTestWorkspaceMember(t, "ws1", "bob", "member")
	insertAgent(t, "agt_alice", "alice", nil, "private")
	insertAgent(t, "agt_ws", "alice", strRef("ws1"), "public")
	insertAgent(t, "agt_carol", "carol", nil, "private")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	carol := newChannelStoreFor("carol", nil)
	ch := mustCreateChannel(t, alice, "Creds")
	addOpsUserMember(t, alice, ch.ID, "bob", "member")
	msg := mustOpsMessage(t, alice, ch.ID, "credential card")

	once, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID:           "agt_alice",
		Key:               "OPENAI_API_KEY",
		CredentialID:      42,
		Scope:             "once",
		ChannelID:         strRef(ch.ID),
		SourceMessageID:   strRef(msg.ID),
		RequesterID:       strRef("bob"),
		ContinueMessageID: strRef(msg.ID),
	})
	if err != nil {
		t.Fatalf("CreateCredentialGrant once: %v", err)
	}
	if once.ID == "" || once.GrantorID != "alice" || once.WorkspaceID != nil ||
		once.AgentID != "agt_alice" || once.Key != "OPENAI_API_KEY" || once.CredentialID != 42 ||
		once.Scope != "once" || once.ChannelID == nil || *once.ChannelID != ch.ID ||
		once.SourceMessageID == nil || *once.SourceMessageID != msg.ID ||
		once.RequesterID == nil || *once.RequesterID != "bob" ||
		once.ContinueMessageID == nil || *once.ContinueMessageID != msg.ID ||
		once.ExpiresAt != nil || once.UseCount != 0 || once.Expired(time.Now()) {
		t.Fatalf("unexpected once grant: %#v", once)
	}
	if _, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "OPENAI_API_KEY", CredentialID: 42, Scope: "once",
		ChannelID: strRef(ch.ID), SourceMessageID: strRef(msg.ID),
	}); err != nil {
		t.Fatalf("once grants are not live-scope unique: %v", err)
	}

	expires := time.Now().Add(time.Hour).Truncate(time.Second)
	channelGrant, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "ANTHROPIC_API_KEY", CredentialID: 7,
		Scope: "channel", ChannelID: strRef(ch.ID), ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatalf("CreateCredentialGrant channel: %v", err)
	}
	if channelGrant.Scope != "channel" || channelGrant.ExpiresAt == nil || !channelGrant.ExpiresAt.Equal(expires) {
		t.Fatalf("unexpected channel grant: %#v", channelGrant)
	}
	if _, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "ANTHROPIC_API_KEY", CredentialID: 7,
		Scope: "channel", ChannelID: strRef(ch.ID),
	}); !errors.Is(err, store.ErrConflict) || !errors.Is(err, store.ErrChannelCredentialGrantConflict) {
		t.Fatalf("duplicate live grant error = %v", err)
	}
	invalidInputs := []struct {
		name  string
		input store.CreateChannelCredentialGrantInput
	}{
		{"once with expiry", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K1", CredentialID: 1, Scope: "once", ExpiresAt: &expires,
		}},
		{"channel without channel id", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K2", CredentialID: 1, Scope: "channel",
		}},
		{"channel with thread id", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K3", CredentialID: 1, Scope: "channel",
			ChannelID: strRef(ch.ID), ThreadID: strRef("cht_x"),
		}},
		{"agent with channel id", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K4", CredentialID: 1, Scope: "agent",
			ChannelID: strRef(ch.ID),
		}},
		{"thread without thread id", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K5", CredentialID: 1, Scope: "thread",
			ChannelID: strRef(ch.ID),
		}},
		{"thread without channel id", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K6", CredentialID: 1, Scope: "thread",
			ThreadID: strRef("cht_x"),
		}},
		{"past expiry", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K7", CredentialID: 1, Scope: "channel",
			ChannelID: strRef(ch.ID), ExpiresAt: timePtr(time.Now().Add(-time.Minute)),
		}},
		{"unknown scope", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K8", CredentialID: 1, Scope: "workspace",
		}},
		{"zero credential id", store.CreateChannelCredentialGrantInput{
			AgentID: "agt_alice", Key: "K9", CredentialID: 0, Scope: "agent",
		}},
	}
	for _, tc := range invalidInputs {
		if _, err := alice.CreateCredentialGrant(ctx, tc.input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s error = %v", tc.name, err)
		}
	}
	if _, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_missing", Key: "K", CredentialID: 1, Scope: "agent",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing agent error = %v", err)
	}
	if _, err := carol.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_carol", Key: "K", CredentialID: 1, Scope: "channel",
		ChannelID: strRef(ch.ID),
	}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("non-member channel grant error = %v", err)
	}
	thread := &store.CreateChannelThreadInput{RootMessageID: msg.ID}
	createdThread, err := alice.CreateThread(ctx, ch.ID, *thread)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	threadGrant, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "THREAD_KEY", CredentialID: 3, Scope: "thread",
		ChannelID: strRef(ch.ID), ThreadID: strRef(createdThread.ID),
	})
	if err != nil || threadGrant.ThreadID == nil || *threadGrant.ThreadID != createdThread.ID {
		t.Fatalf("thread grant = %#v, %v", threadGrant, err)
	}
	if _, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "BAD_THREAD", CredentialID: 3, Scope: "thread",
		ChannelID: strRef(ch.ID), ThreadID: strRef("cht_missing"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing thread error = %v", err)
	}

	// Resolve: grantor or active channel member for channel-bound grants.
	resolved, err := alice.ResolveCredentialGrant(ctx, channelGrant.ID, strRef("op_1"))
	if err != nil || resolved == nil || resolved.UseCount != 1 || resolved.LastUsedAt == nil ||
		resolved.LastUsedBy == nil || *resolved.LastUsedBy != "alice" ||
		resolved.LastOperationID == nil || *resolved.LastOperationID != "op_1" {
		t.Fatalf("alice ResolveCredentialGrant = %#v, %v", resolved, err)
	}
	resolvedByBob, err := bob.ResolveCredentialGrant(ctx, channelGrant.ID, strRef("op_2"))
	if err != nil || resolvedByBob == nil || resolvedByBob.UseCount != 2 ||
		resolvedByBob.LastUsedBy == nil || *resolvedByBob.LastUsedBy != "bob" ||
		resolvedByBob.LastOperationID == nil || *resolvedByBob.LastOperationID != "op_2" {
		t.Fatalf("bob ResolveCredentialGrant = %#v, %v", resolvedByBob, err)
	}
	if got, err := carol.ResolveCredentialGrant(ctx, channelGrant.ID, nil); err != nil || got != nil {
		t.Fatalf("carol ResolveCredentialGrant = %#v, %v", got, err)
	}
	if got, err := alice.ResolveCredentialGrant(ctx, "00000000-0000-0000-0000-000000000099", nil); err != nil || got != nil {
		t.Fatalf("missing ResolveCredentialGrant = %#v, %v", got, err)
	}
	if found, err := alice.FindCredentialGrant(ctx, once.ID); err != nil || found == nil || found.ID != once.ID {
		t.Fatalf("FindCredentialGrant = %#v, %v", found, err)
	}
	if found, err := carol.FindCredentialGrant(ctx, channelGrant.ID); err != nil || found != nil {
		t.Fatalf("carol FindCredentialGrant = %#v, %v", found, err)
	}

	// Query filters + revocation + resolving a revoked grant.
	listed, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{})
	if err != nil || listed.Total != 4 {
		t.Fatalf("QueryCredentialGrants all = %#v, %v", listed, err)
	}
	filtered, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{
		AgentID: strRef("agt_alice"), Key: strRef("ANTHROPIC_API_KEY"), Scope: strRef("channel"),
		ChannelID: strRef(ch.ID),
	})
	if err != nil || filtered.Total != 1 || filtered.Items[0].ID != channelGrant.ID {
		t.Fatalf("QueryCredentialGrants filtered = %#v, %v", filtered, err)
	}
	if page, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{
		Current: 1, PageSize: 2,
	}); err != nil || page.Total != 4 || len(page.Items) != 2 {
		t.Fatalf("QueryCredentialGrants page = %#v, %v", page, err)
	}
	revoked, err := alice.RevokeCredentialGrant(ctx, channelGrant.ID, strRef("credential_rotated"))
	if err != nil || revoked == nil || revoked.RevokedAt == nil || revoked.RevokeReason == nil ||
		*revoked.RevokeReason != "credential_rotated" {
		t.Fatalf("RevokeCredentialGrant = %#v, %v", revoked, err)
	}
	if again, err := alice.RevokeCredentialGrant(ctx, channelGrant.ID, nil); err != nil || again == nil || again.RevokedAt == nil {
		t.Fatalf("RevokeCredentialGrant idempotent = %#v, %v", again, err)
	}
	if _, err := alice.RevokeCredentialGrant(ctx, channelGrant.ID, strRef("bogus")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid credential revoke reason error = %v", err)
	}
	if _, err := alice.ResolveCredentialGrant(ctx, channelGrant.ID, nil); !errors.Is(err, store.ErrChannelCredentialGrantRevoked) {
		t.Fatalf("resolve revoked error = %v", err)
	}
	if activeList, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{}); err != nil || activeList.Total != 3 {
		t.Fatalf("QueryCredentialGrants active = %#v, %v", activeList, err)
	}
	if allList, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{
		IncludeRevoked: true,
	}); err != nil || allList.Total != 4 {
		t.Fatalf("QueryCredentialGrants includeRevoked = %#v, %v", allList, err)
	}
	// A revoked row frees the live scope.
	if _, err := alice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "ANTHROPIC_API_KEY", CredentialID: 7, Scope: "channel",
		ChannelID: strRef(ch.ID),
	}); err != nil {
		t.Fatalf("recreate after revoke: %v", err)
	}

	// Expiry: use a controllable clock to cross expires_at.
	clockNow := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	clocked := store.NewChannelStore(testDB, store.ChannelStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return clockNow },
	})
	expiresAt := clockNow.Add(time.Hour)
	expiring, err := clocked.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_alice", Key: "EXPIRING", CredentialID: 9, Scope: "channel",
		ChannelID: strRef(ch.ID), ExpiresAt: &expiresAt,
	})
	if err != nil {
		t.Fatalf("create expiring grant: %v", err)
	}
	if _, err := clocked.ResolveCredentialGrant(ctx, expiring.ID, nil); err != nil {
		t.Fatalf("resolve unexpired: %v", err)
	}
	clockNow = expiresAt.Add(time.Minute)
	if _, err := clocked.ResolveCredentialGrant(ctx, expiring.ID, nil); !errors.Is(err, store.ErrChannelCredentialGrantExpired) {
		t.Fatalf("resolve expired error = %v", err)
	}
	if found, err := clocked.FindCredentialGrant(ctx, expiring.ID); err != nil || found == nil || !found.Expired(clockNow) {
		t.Fatalf("Find expired grant = %#v, %v", found, err)
	}
	active, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{Key: strRef("EXPIRING")})
	if err != nil || active.Total != 0 {
		t.Fatalf("Query active excludes expired = %#v, %v", active, err)
	}
	all, err := alice.QueryCredentialGrants(ctx, store.QueryChannelCredentialGrantsParams{
		Key: strRef("EXPIRING"), IncludeExpired: true,
	})
	if err != nil || all.Total != 1 || all.Items[0].ID != expiring.ID {
		t.Fatalf("Query includeExpired = %#v, %v", all, err)
	}

	// Workspace scope isolation.
	wsAlice := newChannelStoreFor("alice", strRef("ws1"))
	wsBob := newChannelStoreFor("bob", strRef("ws1"))
	wsGrant, err := wsAlice.CreateCredentialGrant(ctx, store.CreateChannelCredentialGrantInput{
		AgentID: "agt_ws", Key: "WS_KEY", CredentialID: 11, Scope: "agent",
	})
	if err != nil || wsGrant.WorkspaceID == nil || *wsGrant.WorkspaceID != "ws1" {
		t.Fatalf("wsAlice CreateCredentialGrant = %#v, %v", wsGrant, err)
	}
	if found, err := alice.FindCredentialGrant(ctx, wsGrant.ID); err != nil || found != nil {
		t.Fatalf("personal alice reads ws grant = %#v, %v", found, err)
	}
	if found, err := wsBob.FindCredentialGrant(ctx, wsGrant.ID); err != nil || found != nil {
		t.Fatalf("wsBob reads alice grant = %#v, %v", found, err)
	}
	if found, err := wsAlice.FindCredentialGrant(ctx, wsGrant.ID); err != nil || found == nil || found.ID != wsGrant.ID {
		t.Fatalf("wsAlice reads own grant = %#v, %v", found, err)
	}
}

func TestChannelStoreJobsAuditLifecycleCascadeAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertAgent(t, "agt_alice", "alice", nil, "private")
	insertAgent(t, "agt_carol", "carol", nil, "private")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	carol := newChannelStoreFor("carol", nil)
	ch := mustCreateChannel(t, alice, "Jobs")
	aliceMember := opsUserMemberByID(t, alice, ch.ID, "alice")
	bobMember := addOpsUserMember(t, alice, ch.ID, "bob", "member")
	agentMember := addOpsAgentMember(t, alice, ch.ID, "agt_alice", "AliceBot")
	msg1 := mustOpsMessage(t, alice, ch.ID, "first")
	msg2 := mustOpsMessage(t, alice, ch.ID, "second")
	msg3 := mustOpsMessage(t, alice, ch.ID, "third")
	thread, err := alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{RootMessageID: msg1.ID})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}

	job1, err := alice.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID:        ch.ID,
		MemberID:         agentMember.ID,
		MessageID:        msg1.ID,
		ThreadID:         strRef(thread.ID),
		DeviceID:         strRef("dev_1"),
		WorkingDirectory: strRef("/work/repo/"),
		Manifest:         map[string]any{"requestMessageIds": []any{msg1.ID}},
		ExecutionConfig:  map[string]any{"model": "gpt"},
		Wake:             map[string]any{"kind": "mention"},
		Ask:              map[string]any{"question": "ok?"},
	})
	if err != nil {
		t.Fatalf("CreateJob job1: %v", err)
	}
	if job1.ID == "" || job1.ChannelID != ch.ID || job1.MemberID != agentMember.ID ||
		job1.MessageID != msg1.ID || job1.ThreadID == nil || *job1.ThreadID != thread.ID ||
		job1.RequesterMemberID != aliceMember.ID || job1.DeliveryKey != "initial" ||
		job1.Status != "queued" || job1.WorkingDirectory == nil || *job1.WorkingDirectory != "/work/repo" ||
		job1.DeviceID == nil || *job1.DeviceID != "dev_1" ||
		job1.Manifest == nil || job1.ExecutionConfig["model"] != "gpt" ||
		job1.Wake["kind"] != "mention" || job1.Ask["question"] != "ok?" ||
		job1.Version <= 0 || job1.WriterHeld || job1.PublicationRevoked {
		t.Fatalf("unexpected job1: %#v", job1)
	}
	if _, err := alice.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: msg1.ID,
	}); !errors.Is(err, store.ErrConflict) || !errors.Is(err, store.ErrChannelJobDeliveryConflict) {
		t.Fatalf("duplicate delivery error = %v", err)
	}
	if _, err := alice.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: bobMember.ID, MessageID: msg1.ID,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("job targeting user member error = %v", err)
	}
	if _, err := alice.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: "00000000-0000-0000-0000-000000000099",
	}); !errors.Is(err, store.ErrChannelMessageNotFound) {
		t.Fatalf("job missing message error = %v", err)
	}
	if _, err := alice.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: msg1.ID, ThreadID: strRef("cht_missing"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("job missing thread error = %v", err)
	}
	if _, err := carol.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: msg1.ID,
	}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("non-member create job error = %v", err)
	}
	job2, err := bob.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: msg2.ID,
	})
	if err != nil || job2.RequesterMemberID != bobMember.ID {
		t.Fatalf("bob CreateJob job2 = %#v, %v", job2, err)
	}
	if _, err := bob.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: msg3.ID,
		RequesterMemberID: strRef(aliceMember.ID),
	}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("member create job for other requester error = %v", err)
	}
	job3, err := alice.CreateJob(ctx, store.CreateChannelJobInput{
		ChannelID: ch.ID, MemberID: agentMember.ID, MessageID: msg3.ID,
	})
	if err != nil {
		t.Fatalf("CreateJob job3: %v", err)
	}

	if found, err := carol.FindJob(ctx, ch.ID, job1.ID); !errors.Is(err, store.ErrChannelNotFound) || found != nil {
		t.Fatalf("carol FindJob = %#v, %v", found, err)
	}
	if _, err := carol.QueryJobs(ctx, store.QueryChannelJobsParams{ChannelID: ch.ID}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("carol QueryJobs error = %v", err)
	}
	listed, err := bob.QueryJobs(ctx, store.QueryChannelJobsParams{ChannelID: ch.ID})
	if err != nil || listed.Total != 3 {
		t.Fatalf("QueryJobs = %#v, %v", listed, err)
	}
	filtered, err := bob.QueryJobs(ctx, store.QueryChannelJobsParams{
		ChannelID: ch.ID, Status: strRef("queued"), MemberID: strRef(agentMember.ID),
		RequesterMemberID: strRef(bobMember.ID),
	})
	if err != nil || filtered.Total != 1 || filtered.Items[0].ID != job2.ID {
		t.Fatalf("QueryJobs filtered = %#v, %v", filtered, err)
	}
	if page, err := bob.QueryJobs(ctx, store.QueryChannelJobsParams{
		ChannelID: ch.ID, Current: 1, PageSize: 2,
	}); err != nil || page.Total != 3 || len(page.Items) != 1 {
		t.Fatalf("QueryJobs page = %#v, %v", page, err)
	}

	// Transitions, blocked metadata and permissions.
	running, err := alice.UpdateJobStatus(ctx, ch.ID, job1.ID, store.ChannelJobStatusUpdate{
		Status: "running", BlockedReason: strRef("device offline"), BlockedCode: strRef("device_offline"),
	})
	if err != nil || running == nil || running.Status != "running" || running.ClaimedAt == nil ||
		running.BlockedReason == nil || *running.BlockedReason != "device offline" ||
		running.BlockedCode == nil || *running.BlockedCode != "device_offline" ||
		running.Version == job1.Version {
		t.Fatalf("UpdateJobStatus running = %#v, %v", running, err)
	}
	completed, err := alice.UpdateJobStatus(ctx, ch.ID, job1.ID, store.ChannelJobStatusUpdate{Status: "completed"})
	if err != nil || completed == nil || completed.Status != "completed" ||
		completed.ClaimedAt == nil || completed.BlockedReason == nil {
		t.Fatalf("UpdateJobStatus completed = %#v, %v", completed, err)
	}
	if _, err := alice.UpdateJobStatus(ctx, ch.ID, job1.ID, store.ChannelJobStatusUpdate{Status: "running"}); !errors.Is(err, store.ErrChannelJobTerminal) {
		t.Fatalf("terminal transition error = %v", err)
	}
	if _, err := alice.CancelJob(ctx, ch.ID, job1.ID); !errors.Is(err, store.ErrChannelJobTerminal) {
		t.Fatalf("cancel completed error = %v", err)
	}
	if _, err := alice.UpdateJobStatus(ctx, ch.ID, job2.ID, store.ChannelJobStatusUpdate{Status: "completed"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid transition error = %v", err)
	}
	if _, err := bob.UpdateJobStatus(ctx, ch.ID, job3.ID, store.ChannelJobStatusUpdate{Status: "running"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("member update other's job error = %v", err)
	}
	if _, err := bob.UpdateJobStatus(ctx, ch.ID, job2.ID, store.ChannelJobStatusUpdate{
		Status: "merged", BlockedReason: strRef(""), BlockedCode: strRef("nope"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid block code error = %v", err)
	}
	merged, err := bob.UpdateJobStatus(ctx, ch.ID, job2.ID, store.ChannelJobStatusUpdate{
		Status: "merged", BlockedReason: strRef("await"), BlockedCode: strRef("awaiting_primary"),
	})
	if err != nil || merged == nil || merged.Status != "merged" || merged.BlockedReason == nil ||
		*merged.BlockedReason != "await" || merged.BlockedCode == nil || *merged.BlockedCode != "awaiting_primary" {
		t.Fatalf("UpdateJobStatus merged = %#v, %v", merged, err)
	}
	if _, err := bob.UpdateJobStatus(ctx, ch.ID, job2.ID, store.ChannelJobStatusUpdate{Status: "running"}); !errors.Is(err, store.ErrChannelJobTerminal) {
		t.Fatalf("merged terminal error = %v", err)
	}

	if _, err := bob.CancelJob(ctx, ch.ID, job3.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("member cancel other's job error = %v", err)
	}
	cancelled, err := alice.CancelJob(ctx, ch.ID, job3.ID)
	if err != nil || cancelled == nil || cancelled.Status != "cancelled" || !cancelled.PublicationRevoked {
		t.Fatalf("CancelJob = %#v, %v", cancelled, err)
	}
	cancelledAgain, err := alice.CancelJob(ctx, ch.ID, job3.ID)
	if err != nil || cancelledAgain == nil || cancelledAgain.Status != "cancelled" ||
		cancelledAgain.Version != cancelled.Version {
		t.Fatalf("CancelJob idempotent = %#v, %v", cancelledAgain, err)
	}
	if _, err := alice.UpdateJobStatus(ctx, ch.ID, job3.ID, store.ChannelJobStatusUpdate{Status: "running"}); !errors.Is(err, store.ErrChannelJobTerminal) {
		t.Fatalf("update cancelled error = %v", err)
	}
	if missing, err := alice.CancelJob(ctx, ch.ID, "00000000-0000-0000-0000-000000000099"); err != nil || missing != nil {
		t.Fatalf("cancel missing job = %#v, %v", missing, err)
	}
	if missing, err := alice.FindJob(ctx, ch.ID, "00000000-0000-0000-0000-000000000099"); err != nil || missing != nil {
		t.Fatalf("find missing job = %#v, %v", missing, err)
	}

	// Audit: append-only owner/admin events, visible to active members.
	audit1, err := alice.AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: ch.ID,
		Event:     "routing_decided",
		TargetID:  msg1.ID,
		Details:   map[string]any{"rule": "mention", "score": 1.0, "flags": []any{"named"}},
	})
	if err != nil {
		t.Fatalf("AppendAudit: %v", err)
	}
	if audit1.ID == "" || audit1.ChannelID != ch.ID || audit1.Event != "routing_decided" ||
		audit1.TargetID != msg1.ID || audit1.Details["rule"] != "mention" || audit1.CreatedAt.IsZero() {
		t.Fatalf("unexpected audit: %#v", audit1)
	}
	audit2, err := alice.AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: ch.ID, Event: "run_claimed", TargetID: job1.ID,
	})
	if err != nil || audit2.Details == nil || len(audit2.Details) != 0 {
		t.Fatalf("AppendAudit default details = %#v, %v", audit2, err)
	}
	if _, err := bob.AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: ch.ID, Event: "hack", TargetID: msg1.ID,
	}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("member append audit error = %v", err)
	}
	if _, err := carol.AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: ch.ID, Event: "hack", TargetID: msg1.ID,
	}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("non-member append audit error = %v", err)
	}
	if _, err := alice.AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: ch.ID, Event: " ", TargetID: msg1.ID,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty event error = %v", err)
	}
	if _, err := alice.AppendAudit(ctx, store.AppendChannelAuditInput{
		ChannelID: ch.ID, Event: "x", TargetID: " ",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty target error = %v", err)
	}
	if listedAudit, err := bob.QueryAudit(ctx, store.QueryChannelAuditParams{ChannelID: ch.ID}); err != nil ||
		listedAudit.Total != 2 || len(listedAudit.Items) != 2 {
		t.Fatalf("QueryAudit = %#v, %v", listedAudit, err)
	}
	if eventAudit, err := bob.QueryAudit(ctx, store.QueryChannelAuditParams{
		ChannelID: ch.ID, Event: strRef("routing_decided"),
	}); err != nil || eventAudit.Total != 1 || eventAudit.Items[0].ID != audit1.ID {
		t.Fatalf("QueryAudit event filter = %#v, %v", eventAudit, err)
	}
	if targetAudit, err := bob.QueryAudit(ctx, store.QueryChannelAuditParams{
		ChannelID: ch.ID, TargetID: strRef(job1.ID),
	}); err != nil || targetAudit.Total != 1 || targetAudit.Items[0].ID != audit2.ID {
		t.Fatalf("QueryAudit target filter = %#v, %v", targetAudit, err)
	}
	if pageAudit, err := bob.QueryAudit(ctx, store.QueryChannelAuditParams{
		ChannelID: ch.ID, Current: 1, PageSize: 1,
	}); err != nil || len(pageAudit.Items) != 1 || pageAudit.Total != 2 {
		t.Fatalf("QueryAudit page = %#v, %v", pageAudit, err)
	}
	if _, err := carol.QueryAudit(ctx, store.QueryChannelAuditParams{ChannelID: ch.ID}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("non-member query audit error = %v", err)
	}
	// Purge cascades jobs, grants and audit while keeping favorites.
	if _, err := alice.Purge(ctx, ch.ID); err != nil {
		t.Fatalf("Purge channel: %v", err)
	}
	for _, table := range []string{"channel_jobs", "channel_audit", "channel_member_grants", "channel_agent_grants"} {
		var count int
		if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
			t.Fatalf("count %s after purge: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s rows after purge = %d", table, count)
		}
	}
	var messageFileCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM channel_message_files WHERE message_id::text IN ($1, $2, $3)`,
		msg1.ID, msg2.ID, msg3.ID,
	).Scan(&messageFileCount); err != nil {
		t.Fatalf("count message files after purge: %v", err)
	}
	if messageFileCount != 0 {
		t.Fatalf("channel_message_files rows after purge = %d", messageFileCount)
	}
}
