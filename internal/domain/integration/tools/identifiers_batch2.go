package tools

// Builtin tool identifiers for the second Tier 1 batch. They mirror
// packages/builtin-tool-* and the persisted identifiers in the baseline.
const (
	WorkIdentifier                  = "lobe-work"
	AgentBuilderIdentifier          = "lobe-agent-builder"
	AgentDocumentsIdentifier        = "lobe-agent-documents"
	AgentManagementIdentifier       = "lobe-agent-management"
	AgentSignalReviewIdentifier     = "agent-signal-review"
	AgentSignalReflectionIdentifier = "agent-signal-reflection"
	AgentSignalFeedbackIdentifier   = "agent-signal-feedback-intent"
	AgentSignalSkillMgrIdentifier   = "agent-signal-skill-management"
	GroupAgentBuilderIdentifier     = "lobe-group-agent-builder"
	GroupManagementIdentifier       = "lobe-group-management"
	LobeAgentIdentifier             = "lobe-agent"
	SkillsIdentifier                = "builtin-skills"
	LegacySkillsIdentifier          = "lobe-skills"
	SkillStoreIdentifier            = "lobe-skill-store"
	SkillMaintainerIdentifier       = "lobe-skill-maintainer"
	ProjectIdentifier               = "builtin-project"
)

// Permission names declared by second-batch action manifests and granted
// through Scope.
const (
	PermissionWorkWrite              = "work:write"
	PermissionAgentBuilderRead       = "agent-builder:read"
	PermissionAgentBuilderWrite      = "agent-builder:write"
	PermissionAgentDocumentsRead     = "agent-documents:read"
	PermissionAgentDocumentsWrite    = "agent-documents:write"
	PermissionAgentManagementRead    = "agent-management:read"
	PermissionAgentManagementWrite   = "agent-management:write"
	PermissionAgentManagementCall    = "agent-management:call"
	PermissionAgentSignalRead        = "agent-signal:read"
	PermissionAgentSignalWrite       = "agent-signal:write"
	PermissionGroupAgentBuilderRead  = "group-agent-builder:read"
	PermissionGroupAgentBuilderWrite = "group-agent-builder:write"
	PermissionGroupManagementOrch    = "group-management:orchestrate"
	PermissionGroupManagementExec    = "group-management:execute"
	PermissionLobeAgentRead          = "lobe-agent:read"
	PermissionLobeAgentWrite         = "lobe-agent:write"
	PermissionSkillsRead             = "skills:read"
	PermissionSkillsExecute          = "skills:execute"
	PermissionSkillsWrite            = "skills:write"
	PermissionSkillStoreRead         = "skill-store:read"
	PermissionSkillStoreWrite        = "skill-store:write"
	PermissionSkillMaintainerRead    = "skill-maintainer:read"
	PermissionSkillMaintainerWrite   = "skill-maintainer:write"
	PermissionProjectRead            = "project:read"
	PermissionProjectWrite           = "project:write"
)
