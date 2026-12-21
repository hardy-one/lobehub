package middleware_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func newAPIKeyOutcome(t *testing.T, scopes []string) *authn.AuthOutcome {
	t.Helper()
	actor := newAPIKeyActor(t, "user_1", scopes)
	var resultScopes []string
	if scopes != nil {
		resultScopes = make([]string, len(scopes))
		copy(resultScopes, scopes)
	}
	return &authn.AuthOutcome{
		Actor:         actor,
		PrincipalType: kernel.PrincipalAPIKey,
		Method:        "api_key",
		APIKey: &authn.APIKeyResult{
			Actor:    actor,
			APIKeyID: "key_1",
			UserID:   "user_1",
			Scopes:   resultScopes,
		},
	}
}

func newSessionOutcome(t *testing.T) *authn.AuthOutcome {
	t.Helper()
	return &authn.AuthOutcome{
		Actor:         newSessionActor(t, "user_1"),
		PrincipalType: kernel.PrincipalBrowserSession,
		Method:        "session",
	}
}

func TestDefaultScopeRules(t *testing.T) {
	rules := middleware.DefaultScopeRules()
	cases := []struct {
		name        string
		path        string
		wantOpen    bool
		wantBlocked bool
		wantScopes  []string
	}{
		{
			name:        "resource permission service is blocked",
			path:        "/lobehub.v1.identity.ResourcePermissionService/GetGeneralAccess",
			wantBlocked: true,
		},
		{
			name:        "resource permission write is blocked",
			path:        "/lobehub.v1.identity.ResourcePermissionService/SetGeneralAccess",
			wantBlocked: true,
		},
		{
			name:        "llm generation tracing is blocked like baseline",
			path:        "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback",
			wantBlocked: true,
		},
		{
			name:        "llm generation tracing read is also blocked",
			path:        "/lobehub.v1.model.LLMGenerationTracingService/GetTracing",
			wantBlocked: true,
		},
		{
			name:       "model service read",
			path:       "/lobehub.v1.model.ModelService/ListModels",
			wantScopes: []string{"model:read"},
		},
		{
			name:       "knowledge read",
			path:       "/lobehub.v1.knowledge.KnowledgeService/GetKnowledgeBase",
			wantScopes: []string{"knowledge:read"},
		},
		{
			name:       "knowledge query counts as read",
			path:       "/lobehub.v1.knowledge.KnowledgeService/QueryKnowledgeBases",
			wantScopes: []string{"knowledge:read"},
		},
		{
			name:       "knowledge write",
			path:       "/lobehub.v1.knowledge.KnowledgeService/CreateKnowledgeBase",
			wantScopes: []string{"knowledge:write"},
		},
		{
			name:       "file upload write",
			path:       "/lobehub.v1.knowledge.FileService/UploadFile",
			wantScopes: []string{"file:write"},
		},
		{
			name:       "conversation list read",
			path:       "/lobehub.v1.conversation.ConversationService/ListTopics",
			wantScopes: []string{"chat:read"},
		},
		{
			name:        "device service blocked",
			path:        "/lobehub.v1.integration.DeviceService/ListDevices",
			wantBlocked: true,
		},
		{
			name:       "agent quota read",
			path:       "/lobehub.v1.agent.AgentQuotaService/GetAgentQuota",
			wantScopes: []string{"agent:read"},
		},
		{
			name:        "agent quota write blocked",
			path:        "/lobehub.v1.agent.AgentQuotaService/UpdateAgentQuota",
			wantBlocked: true,
		},
		{
			name:       "workspace audit read",
			path:       "/lobehub.v1.workspace.WorkspaceAuditService/ListAuditLogs",
			wantScopes: []string{"workspace:read"},
		},
		{
			name:        "workspace audit write blocked",
			path:        "/lobehub.v1.workspace.WorkspaceAuditService/DeleteAuditLog",
			wantBlocked: true,
		},
		{
			name:       "agent read",
			path:       "/lobehub.v1.agent.AgentService/GetAgent",
			wantScopes: []string{"agent:read"},
		},
		{
			name:       "agent transfer requires extra scope",
			path:       "/lobehub.v1.agent.AgentService/TransferAgent",
			wantScopes: []string{"agent:write", "agent:transfer"},
		},
		{
			name:       "query string ignored",
			path:       "/lobehub.v1.agent.AgentService/TransferAgent?dryRun=1",
			wantScopes: []string{"agent:write", "agent:transfer"},
		},
		{
			name:        "agent share blocked",
			path:        "/lobehub.v1.agent.AgentShareService/EnableShare",
			wantBlocked: true,
		},
		{
			name:        "trash blocked",
			path:        "/lobehub.v1.conversation.TrashService/ListTrash",
			wantBlocked: true,
		},
		{
			name:        "unknown service fails closed",
			path:        "/lobehub.v1.unknown.FutureService/GetThing",
			wantBlocked: true,
		},
		{
			name:        "root path fails closed",
			path:        "/",
			wantBlocked: true,
		},
		{
			name:        "empty path fails closed",
			path:        "",
			wantBlocked: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rules.Resolve(tc.path)
			if got.Open != tc.wantOpen || got.Blocked != tc.wantBlocked {
				t.Fatalf("Resolve(%q) = %+v, want open=%v blocked=%v", tc.path, got, tc.wantOpen, tc.wantBlocked)
			}
			if !reflect.DeepEqual(got.Scopes, tc.wantScopes) {
				t.Fatalf("Resolve(%q) scopes = %#v, want %#v", tc.path, got.Scopes, tc.wantScopes)
			}
		})
	}
}

func TestScopeRulesCustomResolveAndClone(t *testing.T) {
	rules := &middleware.ScopeRules{
		Default: middleware.ScopeRule{Blocked: true},
		Services: map[string]middleware.ScopeRule{
			"pkg.ServiceA": {
				ReadScopes:  []string{"chat:read"},
				WriteScopes: []string{"chat:write"},
			},
		},
		Procedures: map[string]middleware.ScopeRule{
			"/pkg.ServiceA/SpecialRead": {
				Scopes: []string{"chat:read", "agent:read"},
			},
			"/pkg.ServiceA/OpenThing": {
				Open: true,
			},
			"/pkg.ServiceA/BlockedThing": {
				Blocked: true,
			},
		},
	}

	if got := rules.Resolve("/pkg.ServiceA/ListThings"); !reflect.DeepEqual(got.Scopes, []string{"chat:read"}) {
		t.Fatalf("ListThings = %+v", got)
	}
	if got := rules.Resolve("/pkg.ServiceA/CreateThing"); !reflect.DeepEqual(got.Scopes, []string{"chat:write"}) {
		t.Fatalf("CreateThing = %+v", got)
	}
	if got := rules.Resolve("/pkg.ServiceA/SpecialRead"); !reflect.DeepEqual(got.Scopes, []string{"chat:read", "agent:read"}) {
		t.Fatalf("procedure override = %+v", got)
	}
	if got := rules.Resolve("/pkg.ServiceA/OpenThing"); !got.Open {
		t.Fatalf("OpenThing = %+v, want open", got)
	}
	if got := rules.Resolve("/pkg.ServiceA/BlockedThing"); !got.Blocked {
		t.Fatalf("BlockedThing = %+v, want blocked", got)
	}
	if got := rules.Resolve("/pkg.ServiceB/Anything"); !got.Blocked {
		t.Fatalf("unknown service = %+v, want blocked", got)
	}

	clone := rules.Clone()
	serviceRule := rules.Services["pkg.ServiceA"]
	serviceRule.ReadScopes[0] = "mutated:read"
	rules.Services["pkg.ServiceA"] = serviceRule
	procedureRule := rules.Procedures["/pkg.ServiceA/SpecialRead"]
	procedureRule.Scopes[0] = "mutated:read"
	rules.Procedures["/pkg.ServiceA/SpecialRead"] = procedureRule
	rules.Default = middleware.ScopeRule{Open: true}

	if got := clone.Resolve("/pkg.ServiceA/ListThings"); !reflect.DeepEqual(got.Scopes, []string{"chat:read"}) {
		t.Fatalf("clone mutated through origin: %+v", got)
	}
	if got := clone.Resolve("/pkg.ServiceA/SpecialRead"); !reflect.DeepEqual(got.Scopes, []string{"chat:read", "agent:read"}) {
		t.Fatalf("clone procedure mutated through origin: %+v", got)
	}
	if got := clone.Resolve("/pkg.Other/Anything"); !got.Blocked {
		t.Fatalf("clone default mutated through origin: %+v", got)
	}

	var empty middleware.ScopeRules
	if got := empty.Resolve("/pkg.ServiceA/ListThings"); !got.Blocked {
		t.Fatalf("zero-value rules must fail closed, got %+v", got)
	}
}

func TestAuthorizeAPIKeySemantics(t *testing.T) {
	blocked := middleware.ScopeRequirement{Blocked: true}
	open := middleware.ScopeRequirement{Open: true}
	knowledgeRead := middleware.ScopeRequirement{Scopes: []string{"knowledge:read"}}
	knowledgeWrite := middleware.ScopeRequirement{Scopes: []string{"knowledge:write"}}
	deviceOperate := middleware.ScopeRequirement{Scopes: []string{"device:operate"}}

	if err := middleware.AuthorizeAPIKey(nil, blocked); err != nil {
		t.Fatalf("nil outcome must stay unaffected: %v", err)
	}
	if err := middleware.AuthorizeAPIKey(newSessionOutcome(t), blocked); err != nil {
		t.Fatalf("session outcome must stay unaffected: %v", err)
	}
	if err := middleware.AuthorizeAPIKey(&authn.AuthOutcome{Method: "oidc"}, blocked); err != nil {
		t.Fatalf("non-API-key outcome must stay unaffected: %v", err)
	}

	for _, fullAccess := range [][]string{nil, {authn.APIFullAccessScope}} {
		outcome := newAPIKeyOutcome(t, fullAccess)
		if err := middleware.AuthorizeAPIKey(outcome, blocked); err != nil {
			t.Fatalf("full access %v must pass blocked: %v", fullAccess, err)
		}
		if err := middleware.AuthorizeAPIKey(outcome, knowledgeWrite); err != nil {
			t.Fatalf("full access %v must pass scoped read/write: %v", fullAccess, err)
		}
		if err := middleware.AuthorizeAPIKey(outcome, deviceOperate); !errors.Is(err, authn.ErrForbidden) {
			t.Fatalf("explicit scope must not be implied by full access, got %v", err)
		}
	}

	restricted := newAPIKeyOutcome(t, []string{"knowledge:read"})
	if err := middleware.AuthorizeAPIKey(restricted, knowledgeRead); err != nil {
		t.Fatalf("matching scope rejected: %v", err)
	}
	if err := middleware.AuthorizeAPIKey(restricted, knowledgeWrite); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("missing scope error = %v, want ErrForbidden", err)
	}
	if err := middleware.AuthorizeAPIKey(restricted, blocked); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("blocked rule error = %v, want ErrForbidden", err)
	}
	if err := middleware.AuthorizeAPIKey(restricted, open); err != nil {
		t.Fatalf("open rule rejected restricted key: %v", err)
	}
	if err := middleware.AuthorizeAPIKey(restricted, middleware.ScopeRequirement{}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("empty requirement must fail closed, got %v", err)
	}

	writeKey := newAPIKeyOutcome(t, []string{"knowledge:write"})
	if err := middleware.AuthorizeAPIKey(writeKey, knowledgeRead); err != nil {
		t.Fatalf("write scope must imply read: %v", err)
	}

	deviceKey := newAPIKeyOutcome(t, []string{"device:operate"})
	if err := middleware.AuthorizeAPIKey(deviceKey, deviceOperate); err != nil {
		t.Fatalf("explicit scope named in key rejected: %v", err)
	}

	emptyScopes := newAPIKeyOutcome(t, []string{})
	if err := middleware.AuthorizeAPIKey(emptyScopes, knowledgeRead); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("restricted key with no scopes must fail, got %v", err)
	}
	if err := middleware.AuthorizeAPIKey(emptyScopes, blocked); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("restricted key with no scopes must fail blocked, got %v", err)
	}
}

func TestScopeRulesAuthorize(t *testing.T) {
	rules := middleware.DefaultScopeRules()
	restricted := newAPIKeyOutcome(t, []string{"knowledge:read"})
	fullAccess := newAPIKeyOutcome(t, nil)
	session := newSessionOutcome(t)

	if err := rules.Authorize(restricted, "/lobehub.v1.knowledge.KnowledgeService/GetKnowledgeBase"); err != nil {
		t.Fatalf("allowed read rejected: %v", err)
	}
	if err := rules.Authorize(restricted, "/lobehub.v1.knowledge.KnowledgeService/CreateKnowledgeBase"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("write with read-only key error = %v", err)
	}
	if err := rules.Authorize(restricted, "/lobehub.v1.identity.ResourcePermissionService/GetGeneralAccess"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("blocked service with restricted key error = %v", err)
	}
	if err := rules.Authorize(restricted, "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("tracing with restricted key error = %v", err)
	}
	if err := rules.Authorize(restricted, "/lobehub.v1.unknown.FutureService/GetThing"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("unknown service with restricted key error = %v", err)
	}
	if err := rules.Authorize(fullAccess, "/lobehub.v1.identity.ResourcePermissionService/GetGeneralAccess"); err != nil {
		t.Fatalf("full access rejected on blocked service: %v", err)
	}
	if err := rules.Authorize(session, "/lobehub.v1.identity.ResourcePermissionService/SetGeneralAccess"); err != nil {
		t.Fatalf("session user rejected on blocked service: %v", err)
	}
	if err := rules.Authorize(nil, "/lobehub.v1.identity.ResourcePermissionService/SetGeneralAccess"); err != nil {
		t.Fatalf("nil outcome rejected: %v", err)
	}

	var nilRules *middleware.ScopeRules
	if err := nilRules.Authorize(restricted, "/lobehub.v1.identity.ResourcePermissionService/GetGeneralAccess"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("nil rules must use fail-closed defaults, got %v", err)
	}
	if err := nilRules.Authorize(restricted, "/lobehub.v1.knowledge.KnowledgeService/GetKnowledgeBase"); err != nil {
		t.Fatalf("nil rules rejected allowed read: %v", err)
	}
}
