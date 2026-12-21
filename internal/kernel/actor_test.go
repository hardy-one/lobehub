package kernel_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestActorContextPrincipalAccessors(t *testing.T) {
	principal, err := kernel.NewAPIKeyPrincipal("user_1", "ws_1", []string{"topic:read", "topic:write"})
	if err != nil {
		t.Fatalf("NewAPIKeyPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal,
		kernel.WithEdgeClientInfo("203.0.113.7", &kernel.ClientGeo{Country: "jp", Region: "JP-13", City: "Tokyo"}),
	)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	if actor.PrincipalType() != kernel.PrincipalAPIKey {
		t.Fatalf("principal = %q", actor.PrincipalType())
	}
	if actor.UserID() != "user_1" || actor.WorkspaceID() != "ws_1" || !actor.HasWorkspace() {
		t.Fatalf("identity mismatch: user=%q ws=%q", actor.UserID(), actor.WorkspaceID())
	}
	if actor.ActingAgentID() != "" || actor.SpendOrigin() != nil || actor.HeteroOperationCapabilities() != nil {
		t.Fatal("request actor must not carry server-only attribution by default")
	}
	if actor.ClientIP() != "203.0.113.7" {
		t.Fatalf("client ip = %q", actor.ClientIP())
	}
	geo := actor.ClientGeo()
	if geo == nil || geo.Country != "JP" || geo.Region != "JP-13" || geo.City != "Tokyo" {
		t.Fatalf("geo = %+v", geo)
	}
	// Getters return copies; mutating them must not affect the context.
	geo.Country = "US"
	if actor.ClientGeo().Country != "JP" {
		t.Fatal("ClientGeo returned a mutable internal pointer")
	}
	scopes := actor.APIKeyScopes()
	scopes[0] = "changed"
	if actor.APIKeyScopes()[0] != "topic:read" {
		t.Fatal("APIKeyScopes returned a mutable internal slice")
	}
}

func TestActorContextServerAttribution(t *testing.T) {
	principal, err := kernel.NewInternalPrincipal("user_1", "ws_1")
	if err != nil {
		t.Fatalf("NewInternalPrincipal: %v", err)
	}
	share := &kernel.AgentShareVisitorIDs{AgentID: "agt_1", ShareID: "share_1", VisitorUserID: "user_2"}
	origin := &kernel.SpendOrigin{
		Trigger:        "agent_share",
		BillingAgentID: "agt_1",
		AgentShare:     share,
	}
	actor, err := kernel.NewActorContext(principal,
		kernel.WithServerAttribution("agt_1", origin),
		kernel.WithHeteroCapabilities(kernel.CapWorkWrite, kernel.CapAcceptanceEvidence, kernel.CapWorkWrite),
		kernel.WithHeteroOperationID("op_1"),
	)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	if actor.ActingAgentID() != "agt_1" {
		t.Fatalf("acting agent = %q", actor.ActingAgentID())
	}
	if actor.HeteroOperationID() != "op_1" {
		t.Fatalf("operation id = %q", actor.HeteroOperationID())
	}
	gotOrigin := actor.SpendOrigin()
	if gotOrigin == nil || gotOrigin.Trigger != "agent_share" || gotOrigin.BillingAgentID != "agt_1" {
		t.Fatalf("spend origin = %+v", gotOrigin)
	}
	if gotOrigin.AgentShare == nil || gotOrigin.AgentShare.ShareID != "share_1" {
		t.Fatalf("agent share = %+v", gotOrigin.AgentShare)
	}
	// Copies should isolate internal state.
	gotOrigin.AgentShare.VisitorUserID = "mutated"
	if actor.SpendOrigin().AgentShare.VisitorUserID != "user_2" {
		t.Fatal("SpendOrigin returned mutable internal state")
	}
	gotOrigin.AgentShare = nil
	_ = origin
	caps := actor.HeteroOperationCapabilities()
	if len(caps) != 2 || caps[0] != kernel.CapAcceptanceEvidence || caps[1] != kernel.CapWorkWrite {
		t.Fatalf("capabilities = %v", caps)
	}
	if !actor.HasHeteroCapability(kernel.CapWorkWrite) || actor.HasHeteroCapability(kernel.CapToolsExec) {
		t.Fatal("HasHeteroCapability mismatch")
	}
	caps[0] = kernel.CapCallerAct
	if actor.HeteroOperationCapabilities()[0] != kernel.CapAcceptanceEvidence {
		t.Fatal("capabilities slice not copied")
	}
	// Original input slices/structs must not alias actor state.
	origin.Trigger = "mutated"
	share.ShareID = "mutated"
	if actor.SpendOrigin().Trigger != "agent_share" || actor.SpendOrigin().AgentShare.ShareID != "share_1" {
		t.Fatal("actor aliased caller-owned spend origin")
	}
}

func TestActorContextRejectsInvalidConstruction(t *testing.T) {
	if _, err := kernel.NewBrowserSessionPrincipal("", ""); err == nil {
		t.Fatal("browser session requires user id")
	}
	if _, err := kernel.NewOIDCPrincipal("", "ws"); err == nil {
		t.Fatal("oidc requires user id")
	}
	if _, err := kernel.NewAPIKeyPrincipal("u", "", nil); err != nil {
		t.Fatalf("full access API key (nil scopes) should be accepted: %v", err)
	}
	if _, err := kernel.NewWebhookPrincipal(); err != nil {
		t.Fatalf("webhook principal: %v", err)
	}
	anon, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("anonymous principal: %v", err)
	}
	if _, err := kernel.NewActorContext(anon, kernel.WithServerAttribution("agt_1", &kernel.SpendOrigin{Trigger: "chat"})); err == nil {
		t.Fatal("anonymous principal must not carry spend attribution")
	}
	if _, err := kernel.NewActorContext(anon, kernel.WithHeteroCapabilities(kernel.CapWorkWrite)); err == nil {
		t.Fatal("anonymous principal must not carry capabilities")
	}
	if _, err := kernel.NewActorContext(kernel.AuthenticatedPrincipal{}); err == nil {
		t.Fatal("zero principal must be rejected")
	}
	principal, _ := kernel.NewOIDCPrincipal("u", "")
	if _, err := kernel.NewActorContext(principal, kernel.WithHeteroCapabilities("unknown:cap")); err == nil {
		t.Fatal("unknown capability must be rejected")
	}
	if _, err := kernel.NewActorContext(principal, kernel.WithEdgeClientInfo("not-an-ip", nil)); err == nil {
		t.Fatal("invalid client IP must be rejected")
	}
	if _, err := kernel.NewActorContext(principal, kernel.WithEdgeClientInfo("", &kernel.ClientGeo{City: "Tokyo"})); err == nil {
		t.Fatal("geo without country must be rejected")
	}
	if _, err := kernel.NewActorContext(principal, kernel.WithServerAttribution("not-an-agent", nil)); err == nil {
		t.Fatal("non-agt acting agent id must be rejected")
	}
	if _, err := kernel.NewActorContext(principal, kernel.WithServerAttribution("", &kernel.SpendOrigin{})); err == nil {
		t.Fatal("empty spend origin must be rejected")
	}
	if _, err := kernel.NewActorContext(principal, kernel.WithServerAttribution("", &kernel.SpendOrigin{
		Trigger:    "agent_share",
		AgentShare: &kernel.AgentShareVisitorIDs{AgentID: "agt_1"},
	})); err == nil {
		t.Fatal("incomplete agent share must be rejected")
	}
	if _, err := kernel.NewActorContext(principal, kernel.WithHeteroOperationID(" ")); err == nil {
		t.Fatal("blank operation id must be rejected")
	}
	nonInternal, _ := kernel.NewAPIKeyPrincipal("user_1", "", nil)
	if _, err := kernel.NewActorContext(nonInternal, kernel.WithHeteroOperationID("op_1")); err == nil {
		t.Fatal("non-internal principal must not carry an operation id")
	}
}

func TestActorContextNilReceiverSafe(t *testing.T) {
	var actor *kernel.ActorContext
	if actor.UserID() != "" || actor.WorkspaceID() != "" || actor.PrincipalType() != "" ||
		actor.ClientIP() != "" || actor.ClientGeo() != nil || actor.SpendOrigin() != nil ||
		actor.HeteroOperationCapabilities() != nil || actor.APIKeyScopes() != nil ||
		actor.HeteroOperationID() != "" || actor.HasWorkspace() || actor.HasHeteroCapability(kernel.CapWorkWrite) {
		t.Fatal("nil ActorContext getters must return zero values")
	}
}

func TestClock(t *testing.T) {
	sys := kernel.NewSystemClock()
	before := kernel.DefaultClock.Now()
	now := sys.Now()
	if now.Location().String() != "UTC" {
		t.Fatalf("system clock location = %v, want UTC", now.Location())
	}
	if now.IsZero() {
		t.Fatal("system clock returned zero time")
	}
	_ = before

	fixed := kernel.NewFixedClock(time.Date(2026, 12, 19, 1, 2, 3, 0, time.FixedZone("CST", 8*3600)))
	want := time.Date(2026, 12, 18, 17, 2, 3, 0, time.UTC)
	if got := fixed.Now(); !got.Equal(want) || got.Location().String() != "UTC" {
		t.Fatalf("fixed clock = %v, want %v UTC", got, want)
	}
	fixed.Advance(90 * time.Second)
	if got := fixed.Now(); !got.Equal(want.Add(90 * time.Second)) {
		t.Fatalf("after Advance = %v", got)
	}
	fixed.Set(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if got := fixed.Now(); !got.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("after Set = %v", got)
	}
}
