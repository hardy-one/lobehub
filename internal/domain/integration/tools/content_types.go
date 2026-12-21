package tools

// Builtin tool identifiers for the content, interaction and verification batch.
// They mirror packages/builtin-tool-* /src/types.ts and manifest identifiers.
const (
	NotebookIdentifier           = "lobe-notebook"
	PageAgentIdentifier          = "lobe-page-agent"
	BriefIdentifier              = "lobe-brief"
	VerifyIdentifier             = "lobe-verify"
	AcceptanceEvidenceIdentifier = "lobe-acceptance-evidence"
	SelfIterationIdentifier      = "lobe-self-feedback-intent"
	ActivatorIdentifier          = "lobe-activator"
	CredsIdentifier              = "lobe-creds"
	UserInteractionIdentifier    = "lobe-user-interaction"
)

// Permission names declared by the content/interaction/verification tool
// manifests. They are granted through Scope.Permissions, never tool arguments.
const (
	PermissionNotebookRead   = "notebook:read"
	PermissionNotebookWrite  = "notebook:write"
	PermissionPageAgentWrite = "page-agent:write"
	PermissionBriefWrite     = "brief:write"
	PermissionVerifySubmit   = "verify:submit"

	PermissionAcceptanceEvidenceRead  = "acceptance-evidence:read"
	PermissionAcceptanceEvidenceWrite = "acceptance-evidence:write"

	PermissionSelfIterationDeclare = "self-iteration:declare"
	PermissionActivatorActivate    = "activator:activate"

	PermissionCredsRead      = "creds:read"
	PermissionCredsAuthorize = "creds:authorize"
	PermissionCredsConnect   = "creds:connect"
	PermissionCredsInject    = "creds:inject"
	PermissionCredsRequest   = "creds:request"

	PermissionUserInteractionAsk     = "user-interaction:ask"
	PermissionUserInteractionRespond = "user-interaction:respond"
	PermissionUserInteractionRead    = "user-interaction:read"
)

// Intervention types declared for actions that pause for a human decision.
const (
	InterventionTypeBriefCheckpoint      = "brief_checkpoint"
	InterventionTypeActivatorAudit       = "activateToolsAudit"
	InterventionTypeCredsDeviceAuthorize = "device_credential_authorization"
	InterventionTypeCredsInput           = "creds_input"
	InterventionTypeUserInteractionAsk   = "user_interaction_question"
)

// ContentInteractionDependencies bundles the domain ports consumed by the
// content/interaction/verification tool batch. The composition root supplies
// adapters over the corresponding domain services; executors never reach into
// another domain's store directly.
type ContentInteractionDependencies struct {
	Notebook           NotebookPort
	PageAgent          PageAgentPort
	Brief              BriefPort
	Verify             VerifyPort
	AcceptanceEvidence AcceptanceEvidencePort
	SelfIteration      SelfIterationPort
	Activator          ActivatorPort
	Creds              CredsPort
	UserInteraction    UserInteractionPort
}
