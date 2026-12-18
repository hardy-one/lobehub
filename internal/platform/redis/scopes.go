package redis

// Namespace is a Redis keyspace prefix mirroring RedisKeyNamespace in
// apps/server/src/modules/Redis/keys.ts.
type Namespace string

const (
	NamespaceAgentAvailability Namespace = "agent-availability"
	NamespaceAgentSignal       Namespace = "agent-signal"
	NamespaceAgentStats        Namespace = "agentStats"
	NamespaceAgentRun          Namespace = "agentRun"
	NamespaceAgentTrace        Namespace = "agentTrace"
	NamespaceAgentSteer        Namespace = "agentSteer"
	NamespaceAgentIdentity     Namespace = "agent-identity"
	NamespaceInboundWebhook    Namespace = "inbound-webhook"
	NamespaceBotWake           Namespace = "bot-wake"
	NamespaceBotOwnerBinding   Namespace = "bot"
	NamespaceBotDeferred       Namespace = "bot-deferred"
	NamespaceBotReply          Namespace = "bot-reply"
	NamespaceQQPassive         Namespace = "qq-passive"
	NamespaceAIGeneration      Namespace = "aiGeneration"
	NamespaceIntegrations      Namespace = "integrations"
	NamespaceLobeHub           Namespace = "lobechat"
	NamespaceOpenAPI           Namespace = "openapi"
	NamespaceSendPathCache     Namespace = "sendPathCache"
)

// Scope identifies an isolated Redis service client & circuit-breaker scope,
// mirroring RedisKeyScopeNamespace in apps/server/src/modules/Redis/keys.ts:540-563.
type Scope string

const (
	ScopeAgentAvailability Scope = "agentAvailability"
	ScopeInboundWebhook    Scope = "inboundWebhook"
	ScopeAgentIdentity     Scope = "agentIdentity"
	ScopeAgentRun          Scope = "agentRun"
	// ScopeContextReplay shares the agentRun key namespace while keeping its own circuit breaker.
	ScopeContextReplay Scope = "contextReplay"
	ScopeAgentSignal   Scope = "agentSignal"
	ScopeAgentStats    Scope = "agentStats"
	ScopeAgentSteer    Scope = "agentSteer"
	ScopeAgentTrace    Scope = "agentTrace"
	ScopeAIGeneration  Scope = "aiGeneration"
	ScopeBotDeferred   Scope = "botDeferred"
	ScopeBotReply      Scope = "botReply"
	ScopeBotWake       Scope = "botWake"
	ScopeIntegrations  Scope = "integrations"
	ScopeOwnerBinding  Scope = "ownerBinding"
	ScopeLobeHub       Scope = "lobechat"
	ScopeOpenAPI       Scope = "openapi"
	ScopeQQPassive     Scope = "qqPassive"
	ScopeSendPathCache Scope = "sendPathCache"
)

var scopeNamespaces = map[Scope]Namespace{
	ScopeAgentAvailability: NamespaceAgentAvailability,
	ScopeInboundWebhook:    NamespaceInboundWebhook,
	ScopeAgentIdentity:     NamespaceAgentIdentity,
	ScopeAgentRun:          NamespaceAgentRun,
	ScopeContextReplay:     NamespaceAgentRun,
	ScopeAgentSignal:       NamespaceAgentSignal,
	ScopeAgentStats:        NamespaceAgentStats,
	ScopeAgentSteer:        NamespaceAgentSteer,
	ScopeAgentTrace:        NamespaceAgentTrace,
	ScopeAIGeneration:      NamespaceAIGeneration,
	ScopeBotDeferred:       NamespaceBotDeferred,
	ScopeBotReply:          NamespaceBotReply,
	ScopeBotWake:           NamespaceBotWake,
	ScopeIntegrations:      NamespaceIntegrations,
	ScopeOwnerBinding:      NamespaceBotOwnerBinding,
	ScopeLobeHub:           NamespaceLobeHub,
	ScopeOpenAPI:           NamespaceOpenAPI,
	ScopeQQPassive:         NamespaceQQPassive,
	ScopeSendPathCache:     NamespaceSendPathCache,
}

// ScopeNamespace returns the key namespace mapped to scope.
func ScopeNamespace(scope Scope) (Namespace, bool) {
	ns, ok := scopeNamespaces[scope]
	return ns, ok
}

// AllScopes returns all 19 baseline RedisKeyScope values in deterministic order.
func AllScopes() []Scope {
	return []Scope{
		ScopeAgentAvailability,
		ScopeInboundWebhook,
		ScopeAgentIdentity,
		ScopeAgentRun,
		ScopeContextReplay,
		ScopeAgentSignal,
		ScopeAgentStats,
		ScopeAgentSteer,
		ScopeAgentTrace,
		ScopeAIGeneration,
		ScopeBotDeferred,
		ScopeBotReply,
		ScopeBotWake,
		ScopeIntegrations,
		ScopeOwnerBinding,
		ScopeLobeHub,
		ScopeOpenAPI,
		ScopeQQPassive,
		ScopeSendPathCache,
	}
}

// ScopePrefix composes globalPrefix (REDIS_PREFIX) and scope's namespace with ":",
// matching client.ts:94 (`config.prefix ? `${config.prefix}:${namespace}` : namespace`).
func ScopePrefix(globalPrefix string, scope Scope) string {
	ns, ok := scopeNamespaces[scope]
	if !ok {
		ns = Namespace(scope)
	}
	if globalPrefix == "" {
		return string(ns)
	}
	return globalPrefix + ":" + string(ns)
}
