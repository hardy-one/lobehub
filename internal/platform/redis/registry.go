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

// BaselineDomains returns the full 38-domain catalog from baseline 5270b46b30a in exact
// apps/server/src/services/redis/index.ts:40-79 export order, with all 38 domains implemented.
func BaselineDomains() []DomainInfo {
	return []DomainInfo{
		{Name: "agentAvailability", Package: "agentavailability", Scope: ScopeAgentAvailability, Namespace: NamespaceAgentAvailability, Implemented: true},
		{Name: "agentDocumentIndex", Package: "agentdocumentindex", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "agentIdentity", Package: "agentidentity", Scope: ScopeAgentIdentity, Namespace: NamespaceAgentIdentity, Implemented: true},
		{Name: "agentRunContext", Package: "agentruncontext", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "agentRunSlots", Package: "agentrunslots", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true, Notes: "no production callers in baseline"},
		{Name: "agentToolResults", Package: "agenttoolresults", Implemented: true, Notes: "uses unprefixed AgentRuntime Redis client (tool_result:*)"},
		{Name: "agentSignal", Package: "agentsignal", Scope: ScopeAgentSignal, Namespace: NamespaceAgentSignal, Implemented: true},
		{Name: "agentStats", Package: "agentstats", Scope: ScopeAgentStats, Namespace: NamespaceAgentStats, Implemented: true},
		{Name: "botDeferred", Package: "botdeferred", Scope: ScopeBotDeferred, Namespace: NamespaceBotDeferred, Implemented: true},
		{Name: "botReply", Package: "botreply", Scope: ScopeBotReply, Namespace: NamespaceBotReply, Implemented: true},
		{Name: "botWake", Package: "botwake", Scope: ScopeBotWake, Namespace: NamespaceBotWake, Implemented: true},
		{Name: "channelWatch", Package: "channelwatch", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true, Notes: "no production callers in baseline"},
		{Name: "connectorOAuth", Package: "connectoroauth", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations, Implemented: true},
		{Name: "contextReplay", Package: "contextreplay", Scope: ScopeContextReplay, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "deviceSystemInfo", Package: "devicesysteminfo", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache, Implemented: true},
		{Name: "edgeConfig", Package: "edgeconfig", Implemented: true, Notes: "uses unprefixed INTERNAL_REDIS_URL client (edge-config:*)"},
		{Name: "ephemeralSandbox", Package: "ephemeralsandbox", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "gitHubRefs", Package: "githubrefs", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations, Implemented: true},
		{Name: "heteroCallerTools", Package: "heterocallertools", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true, Notes: "uses patient client"},
		{Name: "heteroControl", Package: "heterocontrol", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true},
		{Name: "heteroTraceLog", Package: "heterotracelog", Scope: ScopeAgentTrace, Namespace: NamespaceAgentTrace, Implemented: true, Notes: "uses patient client for finalize read"},
		{Name: "inboundWebhook", Package: "inboundwebhook", Scope: ScopeInboundWebhook, Namespace: NamespaceInboundWebhook, Implemented: true},
		{Name: "linear", Package: "linear", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations, Implemented: true},
		{Name: "managedCredentialCommand", Package: "managedcredentialcommand", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "managedCredentialRun", Package: "managedcredentialrun", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "mcpDeviceRelay", Package: "mcpdevicerelay", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache, Implemented: true},
		{Name: "openapi", Package: "openapi", Scope: ScopeOpenAPI, Namespace: NamespaceOpenAPI, Implemented: true},
		{Name: "ownerBinding", Package: "ownerbinding", Scope: ScopeOwnerBinding, Namespace: NamespaceBotOwnerBinding, Implemented: true},
		{Name: "pageCollab", Package: "pagecollab", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "qqPassive", Package: "qqpassive", Scope: ScopeQQPassive, Namespace: NamespaceQQPassive, Implemented: true},
		{Name: "sandboxContext", Package: "sandboxcontext", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "skillIndex", Package: "skillindex", Scope: ScopeLobeHub, Namespace: NamespaceLobeHub, Implemented: true},
		{Name: "skillTools", Package: "skilltools", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache, Implemented: true},
		{Name: "steerQueue", Package: "steerqueue", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true},
		{Name: "taskRunDelivery", Package: "taskrundelivery", Scope: ScopeAgentRun, Namespace: NamespaceAgentRun, Implemented: true},
		{Name: "threadStartFence", Package: "threadstartfence", Scope: ScopeAgentSteer, Namespace: NamespaceAgentSteer, Implemented: true},
		{Name: "tweets", Package: "tweets", Scope: ScopeIntegrations, Namespace: NamespaceIntegrations, Implemented: true},
		{Name: "workspaceRescan", Package: "workspacerescan", Scope: ScopeSendPathCache, Namespace: NamespaceSendPathCache, Implemented: true},
	}
}
