package redis

// DomainInfo describes one exported domain from apps/server/src/services/redis/index.ts.
// Baseline commit 5270b46b30a exports 38 domains across 37 source files
// (managedCredentialCommand.ts exports both managedCredentialCommand and managedCredentialRun).
type DomainInfo struct {
	Name        string
	Package     string
	Scope       Scope
	Namespace   Namespace
	Implemented bool
	Notes       string
}

// BaselineDomains returns the full 38-domain catalog from baseline 5270b46b30a,
// marking the 16 Phase-1 domains as Implemented=true and the 22 remaining domains
// as Implemented=false for Phase 2.
func BaselineDomains() []DomainInfo {
	return []DomainInfo{
		{Name: "agentAvailability", Scope: ScopeAgentAvailability, Namespace: NamespaceAgentAvailability},
		{Name: "agentDocumentIndex", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub},
		{Name: "agentIdentity", Scope: ScopeAgentIdentity, Namespace: NamespaceAgentIdentity},
		{Name: "agentRunContext", Package: "agentruncontext", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "agentRunSlots", Package: "agentrunslots", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true, Notes: "no production callers in baseline"},
		{Name: "agentToolResults", Package: "agenttoolresults", Implemented: true, Notes: "uses unprefixed AgentRuntime Redis client (tool_result:*)"},
		{Name: "agentSignal", Scope: ScopeAgentSignal, Namespace: NamespaceAgentSignal},
		{Name: "agentStats", Scope: ScopeAgentStats, Namespace: NamespaceAgentStats},
		{Name: "botDeferred", Package: "botdeferred", Scope: ScopeBotDeferred, Namespace: NamespaceBotDeferred, Implemented: true},
		{Name: "botReply", Scope: ScopeBotReply, Namespace: NamespaceBotReply},
		{Name: "botWake", Package: "botwake", Scope: ScopeBotWake, Namespace: NamespaceBotWake, Implemented: true},
		{Name: "channelWatch", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Notes: "no production callers in baseline"},
		{Name: "connectorOAuth", Package: "connectoroauth", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations, Implemented: true},
		{Name: "contextReplay", Scope: ScopeContextReplay, Namespace: NamespaceAgentRun},
		{Name: "deviceSystemInfo", Package: "devicesysteminfo", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache, Implemented: true},
		{Name: "edgeConfig", Notes: "uses unprefixed INTERNAL_REDIS_URL client (edge-config:*)"},
		{Name: "ephemeralSandbox", Package: "ephemeralsandbox", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "gitHubRefs", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations},
		{Name: "heteroCallerTools", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Notes: "uses patient client"},
		{Name: "heteroControl", Package: "heterocontrol", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true},
		{Name: "heteroTraceLog", Scope: ScopeAgentTrace, Namespace: NamespaceAgentTrace, Notes: "uses patient client for finalize read"},
		{Name: "inboundWebhook", Package: "inboundwebhook", Scope: ScopeInboundWebhook, Namespace: NamespaceInboundWebhook, Implemented: true},
		{Name: "linear", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations},
		{Name: "managedCredentialCommand", Package: "managedcredentialcommand", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "managedCredentialRun", Package: "managedcredentialrun", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "mcpDeviceRelay", Package: "mcpdevicerelay", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache, Implemented: true},
		{Name: "openapi", Scope: ScopeOpenAPI, Namespace: NamespaceOpenAPI},
		{Name: "ownerBinding", Scope: ScopeOwnerBinding, Namespace: NamespaceBotOwnerBinding},
		{Name: "pageCollab", Package: "pagecollab", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "qqPassive", Scope: ScopeQQPassive, Namespace: NamespaceQQPassive},
		{Name: "sandboxContext", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub},
		{Name: "skillIndex", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub},
		{Name: "skillTools", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache},
		{Name: "steerQueue", Package: "steerqueue", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true},
		{Name: "taskRunDelivery", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun},
		{Name: "threadStartFence", Package: "threadstartfence", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true},
		{Name: "tweets", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations},
		{Name: "workspaceRescan", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache},
	}
}
