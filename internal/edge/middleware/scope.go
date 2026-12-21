package middleware

import (
	"strings"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

// ScopeRule describes the API key authorization requirement for a ConnectRPC
// service or procedure.
//
// Restricted API keys are checked with authn.RequireAPIKeyScopes semantics:
// a write scope implies its read twin, full access (nil or "*") satisfies
// normal scopes, and explicit scopes such as "device:operate" are never
// implied. Blocked matches the baseline tRPC "blocked" rule: restricted keys
// are refused while full-access keys pass. Unknown paths are blocked by
// default (fail closed).
type ScopeRule struct {
	// Open allows every API key without a scope check.
	Open bool
	// Blocked refuses restricted API keys; full-access keys are allowed.
	Blocked bool
	// Scopes are required for every RPC matched by this rule.
	Scopes []string
	// ReadScopes are required for read-like RPC names (Get*, List*, ...).
	ReadScopes []string
	// WriteScopes are required for non-read RPC names.
	WriteScopes []string
}

// ScopeRequirement is the resolved requirement for one request path.
type ScopeRequirement struct {
	Open    bool
	Blocked bool
	Scopes  []string
}

// ScopeRules maps ConnectRPC paths to scope requirements. A nil *ScopeRules
// uses DefaultScopeRules. The zero value is fail-closed (unknown paths require
// full-access keys).
type ScopeRules struct {
	Default    ScopeRule
	Services   map[string]ScopeRule
	Procedures map[string]ScopeRule
}

// Clone returns a deep copy so callers cannot mutate a shared rule set.
func (s *ScopeRules) Clone() *ScopeRules {
	if s == nil {
		return nil
	}
	out := &ScopeRules{
		Default:    cloneRule(s.Default),
		Services:   make(map[string]ScopeRule, len(s.Services)),
		Procedures: make(map[string]ScopeRule, len(s.Procedures)),
	}
	for key, rule := range s.Services {
		out.Services[key] = cloneRule(rule)
	}
	for key, rule := range s.Procedures {
		out.Procedures[key] = cloneRule(rule)
	}
	return out
}

func cloneRule(rule ScopeRule) ScopeRule {
	rule.Scopes = append([]string(nil), rule.Scopes...)
	rule.ReadScopes = append([]string(nil), rule.ReadScopes...)
	rule.WriteScopes = append([]string(nil), rule.WriteScopes...)
	return rule
}

func readWriteRule(read, write string) ScopeRule {
	return ScopeRule{
		ReadScopes:  []string{read},
		WriteScopes: []string{write},
	}
}

func blockedRule() ScopeRule { return ScopeRule{Blocked: true} }

// Resolve returns the scope requirement for a procedure path such as
// "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback".
func (s *ScopeRules) Resolve(rawPath string) ScopeRequirement {
	if s == nil {
		s = defaultScopeRulesValue()
	}
	cleanPath := rawPath
	if idx := strings.IndexByte(cleanPath, '?'); idx >= 0 {
		cleanPath = cleanPath[:idx]
	}
	if cleanPath == "" {
		cleanPath = "/"
	}

	method := ""
	serviceName := ""
	trimmed := strings.TrimPrefix(cleanPath, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) > 0 {
		serviceName = parts[0]
	}
	if len(parts) > 1 {
		method = parts[len(parts)-1]
	}

	if rule, ok := s.Procedures[cleanPath]; ok {
		return rule.toRequirement(method)
	}
	if rule, ok := s.Procedures[strings.TrimPrefix(cleanPath, "/")]; ok {
		return rule.toRequirement(method)
	}
	if rule, ok := s.Services[serviceName]; ok {
		return rule.toRequirement(method)
	}
	return s.Default.toRequirement(method)
}

func (r ScopeRule) toRequirement(method string) ScopeRequirement {
	if r.Open {
		return ScopeRequirement{Open: true}
	}
	if r.Blocked {
		return ScopeRequirement{Blocked: true}
	}
	scopes := append([]string(nil), r.Scopes...)
	if isReadRPC(method) {
		scopes = append(scopes, r.ReadScopes...)
	} else {
		scopes = append(scopes, r.WriteScopes...)
	}
	scopes = dedupeScopes(scopes)
	if len(scopes) == 0 {
		// An empty non-open rule is a configuration error; fail closed.
		return ScopeRequirement{Blocked: true}
	}
	return ScopeRequirement{Scopes: scopes}
}

// Authorize enforces the resolved requirement for outcome. Non-API-key
// outcomes (browser session, OIDC, internal) are untouched and return nil.
func AuthorizeAPIKey(outcome *authn.AuthOutcome, requirement ScopeRequirement) error {
	if outcome == nil || outcome.APIKey == nil {
		return nil
	}
	if requirement.Open {
		return nil
	}
	if requirement.Blocked {
		return outcome.RequireAPIKeyScopes(authn.APIFullAccessScope)
	}
	if len(requirement.Scopes) == 0 {
		return outcome.RequireAPIKeyScopes(authn.APIFullAccessScope)
	}
	return outcome.RequireAPIKeyScopes(requirement.Scopes...)
}

// Authorize resolves rawPath and enforces it against outcome. Non-API-key
// outcomes are unaffected.
func (s *ScopeRules) Authorize(outcome *authn.AuthOutcome, rawPath string) error {
	if outcome == nil || outcome.APIKey == nil {
		return nil
	}
	return AuthorizeAPIKey(outcome, s.Resolve(rawPath))
}

func dedupeScopes(scopes []string) []string {
	if len(scopes) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if _, exists := seen[scope]; exists {
			continue
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	return out
}

func isReadRPC(method string) bool {
	if method == "" {
		return false
	}
	lower := strings.ToLower(method)
	for _, prefix := range []string{
		"get", "list", "count", "find", "query", "search", "resolve",
		"check", "read", "describe", "validate", "compare", "preview",
		"lookup", "exists", "status", "inspect", "fetch", "has", "rank",
		"recent", "summary", "rule",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func defaultScopeRulesValue() *ScopeRules {
	return &ScopeRules{
		Default:    blockedRule(),
		Services:   defaultServiceScopeRules(),
		Procedures: defaultProcedureScopeRules(),
	}
}

// DefaultScopeRules returns a fresh default ConnectRPC service/method scope
// map. It mirrors the baseline tRPC namespace domains where they map cleanly
// (packages/const/src/apiKeyScope.ts TRPC_NAMESPACE_API_KEY_RULES) and fails
// closed for unknown services. Restricted keys are blocked on sensitive
// surfaces such as API key management, OAuth, connectors, bots, inbound
// webhooks, permissions, push tokens, trash, emoji packs and generation
// traces.
func DefaultScopeRules() *ScopeRules {
	return defaultScopeRulesValue()
}

func defaultServiceScopeRules() map[string]ScopeRule {
	agentRW := readWriteRule("agent:read", "agent:write")
	agentReadOnly := ScopeRule{ReadScopes: []string{"agent:read"}}
	chatRW := readWriteRule("chat:read", "chat:write")
	userRW := readWriteRule("user:read", "user:write")
	modelRW := readWriteRule("model:read", "model:write")
	modelInvoke := ScopeRule{Scopes: []string{"model:invoke"}}
	usageRead := ScopeRule{ReadScopes: []string{"usage:read"}, WriteScopes: []string{"usage:read"}}
	fileRW := readWriteRule("file:read", "file:write")
	knowledgeRW := readWriteRule("knowledge:read", "knowledge:write")
	workspaceRW := readWriteRule("workspace:read", "workspace:write")
	workspaceReadOnly := ScopeRule{ReadScopes: []string{"workspace:read"}}
	blocked := blockedRule()
	open := ScopeRule{Open: true}

	return map[string]ScopeRule{
		// agent
		"lobehub.v1.agent.AgentService":           agentRW,
		"lobehub.v1.agent.AgentEvalService":       blocked,
		"lobehub.v1.agent.OperationService":       agentRW,
		"lobehub.v1.agent.InterventionService":    agentRW,
		"lobehub.v1.agent.AgentQuotaService":      agentReadOnly,
		"lobehub.v1.agent.AgentCronJobService":    agentRW,
		"lobehub.v1.agent.AgentHistoryJobService": agentRW,
		"lobehub.v1.agent.AgentDocumentService":   knowledgeRW,
		"lobehub.v1.agent.AgentShareService":      blocked,
		"lobehub.v1.agent.AgentLabelService":      agentRW,

		// conversation
		"lobehub.v1.conversation.ChannelService":        blocked,
		"lobehub.v1.conversation.ChannelOpsService":     blocked,
		"lobehub.v1.conversation.ContactService":        blocked,
		"lobehub.v1.conversation.ContactRequestService": blocked,
		"lobehub.v1.conversation.ContactTagService":     blocked,
		"lobehub.v1.conversation.ConversationService":   chatRW,
		"lobehub.v1.conversation.EmojiPackService":      blocked,
		"lobehub.v1.conversation.MeetingService":        chatRW,
		"lobehub.v1.conversation.TrashService":          blocked,

		// identity
		"lobehub.v1.identity.ApiKeyService":       blocked,
		"lobehub.v1.identity.AuthService":         blocked,
		"lobehub.v1.identity.FavoriteService":     userRW,
		"lobehub.v1.identity.IdentityService":     chatRW,
		"lobehub.v1.identity.NotificationService": userRW,
		"lobehub.v1.identity.OauthAppService":     blocked,
		// The handoff service is deliberately public (unguessable id/client +
		// short TTL); restricted API keys are not narrowed further than an
		// anonymous caller.
		"lobehub.v1.identity.OauthHandoffService":            open,
		"lobehub.v1.identity.OauthServerService":             blocked,
		"lobehub.v1.identity.PushTokenService":               blocked,
		"lobehub.v1.identity.ResourcePermissionService":      blocked,
		"lobehub.v1.identity.ResourceTransferRequestService": blocked,

		// integration
		"lobehub.v1.integration.AgentBotProviderService": blocked,
		"lobehub.v1.integration.AgentInboxService":       blocked,
		// Baseline agentAccount.email / agentAccount.inbox inherit the
		// agentAccount namespace rule: rw(agent:read, agent:write).
		"lobehub.v1.integration.AgentMailService":             agentRW,
		"lobehub.v1.integration.ConnectorOAuthService":        blocked,
		"lobehub.v1.integration.ConnectorScopeService":        blocked,
		"lobehub.v1.integration.ConnectorService":             blocked,
		"lobehub.v1.integration.ConnectorToolService":         blocked,
		"lobehub.v1.integration.DeviceService":                blocked,
		"lobehub.v1.integration.InboundWebhookService":        blocked,
		"lobehub.v1.integration.IntegrationService":           blocked,
		"lobehub.v1.integration.MessengerAccountLinkService":  blocked,
		"lobehub.v1.integration.MessengerInstallationService": blocked,
		"lobehub.v1.integration.PluginService":                agentRW,
		"lobehub.v1.integration.SkillService":                 agentRW,
		"lobehub.v1.integration.SystemBotProviderService":     blocked,

		// knowledge
		"lobehub.v1.knowledge.DocumentCommentService": knowledgeRW,
		"lobehub.v1.knowledge.DocumentLikeService":    knowledgeRW,
		// Baseline pageShare (the document share router) is chat:read /
		// chat:write, unlike the document CRUD namespace which is knowledge:*.
		"lobehub.v1.knowledge.DocumentShareService":    chatRW,
		"lobehub.v1.knowledge.ExpertiseService":        agentRW,
		"lobehub.v1.knowledge.FileService":             fileRW,
		"lobehub.v1.knowledge.FileShareService":        fileRW,
		"lobehub.v1.knowledge.KnowledgeBaseOpsService": knowledgeRW,
		"lobehub.v1.knowledge.KnowledgeService":        knowledgeRW,
		"lobehub.v1.knowledge.UploadService":           fileRW,
		"lobehub.v1.knowledge.UserMemoryService":       userRW,

		// model
		// tRPC `llmGenerationTracing` is blocked: a trace snapshot is the whole
		// inside of a run and getSnapshotUrl hands back a presigned URL.
		"lobehub.v1.model.LLMGenerationTracingService": blocked,
		"lobehub.v1.model.ModelService":                modelRW,
		// Baseline generation/generationBatch/generationTopic require
		// model:invoke; topic mutations stack file:write via procedure overrides.
		"lobehub.v1.model.GenerationService": modelInvoke,
		"lobehub.v1.model.UsageService":      usageRead,

		// workspace
		"lobehub.v1.workspace.GoalService":                    agentRW,
		"lobehub.v1.workspace.ProjectAgentService":            agentRW,
		"lobehub.v1.workspace.ProjectChatGroupService":        agentRW,
		"lobehub.v1.workspace.ProjectReviewService":           blocked,
		"lobehub.v1.workspace.ProjectService":                 agentRW,
		"lobehub.v1.workspace.ProjectSiteService":             blocked,
		"lobehub.v1.workspace.ProjectWorkingDirectoryService": agentRW,
		"lobehub.v1.workspace.TaskActivityService":            agentRW,
		"lobehub.v1.workspace.TaskCommentService":             agentRW,
		"lobehub.v1.workspace.TaskService":                    agentRW,
		"lobehub.v1.workspace.WorkService":                    agentRW,
		"lobehub.v1.workspace.WorkspaceAuditService":          workspaceReadOnly,
		"lobehub.v1.workspace.WorkspaceService":               workspaceRW,
	}
}

func defaultProcedureScopeRules() map[string]ScopeRule {
	return map[string]ScopeRule{
		// Baseline generationTopic.updateTopic / setTopicVisibility stack
		// file:write on top of the generationTopic model:invoke rule.
		"/lobehub.v1.model.GenerationService/UpdateGenerationTopic": {
			Scopes: []string{"model:invoke", "file:write"},
		},
		"/lobehub.v1.model.GenerationService/SetGenerationTopicVisibility": {
			Scopes: []string{"model:invoke", "file:write"},
		},
		"/lobehub.v1.agent.AgentService/TransferAgent": {
			Scopes: []string{"agent:write", "agent:transfer"},
		},
		"/lobehub.v1.agent.AgentService/TransferAgents": {
			Scopes: []string{"agent:write", "agent:transfer"},
		},
		// Baseline agentAccount.setCredential stacks agent:credential:write
		// on top of the agent namespace write scope.
		"/lobehub.v1.agent.AgentService/SetAgentAccountCredential": {
			Scopes: []string{"agent:write", "agent:credential:write"},
		},
		// AuthService mixes the baseline user profile with Better Auth
		// account/session/passkey/2FA records. Only the public.users profile
		// RPCs inherit the baseline user namespace; the rest stays blocked.
		"/lobehub.v1.identity.AuthService/GetUserProfile": {
			Scopes: []string{"user:read"},
		},
		"/lobehub.v1.identity.AuthService/EnsureUserProfile": {
			Scopes: []string{"user:write"},
		},
		"/lobehub.v1.identity.AuthService/CreateUserProfile": {
			Scopes: []string{"user:write"},
		},
		"/lobehub.v1.identity.AuthService/UpdateUserProfile": {
			Scopes: []string{"user:write"},
		},
		// Baseline userMemory.requestMemoryFromChatTopic starts a model
		// extraction workflow, so it also requires model:invoke.
		"/lobehub.v1.knowledge.UserMemoryService/RequestMemoryFromChatTopic": {
			Scopes: []string{"user:write", "model:invoke"},
		},
		// Baseline device.listDevices is the one device procedure granted to
		// restricted keys; device:read is issuable, while the rest of the
		// device namespace stays closed.
		"/lobehub.v1.integration.DeviceService/ListDevices": {
			Scopes: []string{"device:read"},
		},
		// Baseline connector management is blocked, but mcp.callTool is
		// reachable with model:invoke + agent:write. ConnectorToolService
		// carries both surfaces: the catalog stays blocked at service level
		// and only the tools/call RPC inherits the MCP tool-call rule.
		"/lobehub.v1.integration.ConnectorToolService/CallConnectorTool": {
			Scopes: []string{"model:invoke", "agent:write"},
		},
		// Baseline goalShare is blocked for restricted keys, including the
		// public link view (publicProcedure still runs apiKeyScopeGuard when an
		// API key is present). Anonymous and session callers are unaffected.
		"/lobehub.v1.workspace.GoalService/CreateGoalShare":           blockedRule(),
		"/lobehub.v1.workspace.GoalService/GetGoalShare":              blockedRule(),
		"/lobehub.v1.workspace.GoalService/UpdateGoalShareVisibility": blockedRule(),
		"/lobehub.v1.workspace.GoalService/DeleteGoalShare":           blockedRule(),
		"/lobehub.v1.workspace.GoalService/GetSharedGoal":             blockedRule(),
		// Baseline workspaceMember grants reads (workspace:read), blocks
		// member writes, and grants only updateProfile (workspace:write).
		"/lobehub.v1.workspace.WorkspaceService/AddWorkspaceMember":           blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/UpdateWorkspaceMemberRole":    blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/RemoveWorkspaceMember":        blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/LeaveWorkspace":               blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/RestoreWorkspaceMember":       blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/PurgeWorkspaceMember":         blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/UpdateWorkspaceMemberProfile": {Scopes: []string{"workspace:write"}},
		// Baseline workspaceMember invitation writes are blocked; invitation
		// reads fall through to the workspace:read service rule.
		"/lobehub.v1.workspace.WorkspaceService/CreateWorkspaceInvitation":       blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/CreateWorkspaceLinkInvitation":   blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/RevokeWorkspaceInvitation":       blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/RevokeWorkspaceLinkInvitation":   blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/UpdateWorkspaceInvitationStatus": blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/AcceptWorkspaceInvitation":       blockedRule(),
		// Baseline workspaceTeam is absent from the scope table and therefore
		// fails closed for restricted keys.
		"/lobehub.v1.workspace.WorkspaceService/ListWorkspaceTeams":                    blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/GetWorkspaceTeam":                      blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/CreateWorkspaceTeam":                   blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/UpdateWorkspaceTeam":                   blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/DeleteWorkspaceTeam":                   blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/CheckWorkspaceTeamIdentifierAvailable": blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/ListWorkspaceTeamMembers":              blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/GetWorkspaceTeamMember":                blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/AddWorkspaceTeamMembers":               blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/RemoveWorkspaceTeamMember":             blockedRule(),
		"/lobehub.v1.workspace.WorkspaceService/UpdateWorkspaceTeamMemberRole":         blockedRule(),
	}
}
