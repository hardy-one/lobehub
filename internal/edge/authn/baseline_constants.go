// Code generated from the frozen Node baseline (5270b46b30a). DO NOT EDIT.

package authn

// Token purpose / audience constants mirrored from packages/trpc/src/utils/internalJwt.ts
// and packages/types/src/deviceGatewayToken.ts.

const (
	HeteroOperationIssuer         = "urn:lobehub:internal"
	HeteroOperationAudience       = "urn:lobehub:hetero-operation"
	HeteroOperationPurpose        = "hetero-operation"
	InternalCallJWTPurpose        = "lobe-internal-call"
	MCPDeviceCallbackAudience     = "urn:lobehub:mcp-device-callback"
	MCPDeviceCallbackPurpose      = "mcp-device-callback"
	ManagedDeviceJWTPurpose       = "managed-device"
	WorkspaceDeviceConnectPurpose = "workspace-device-connect"
	TunnelAccessJWTPurpose        = "tunnel-access"
	DeviceExecJWTPurpose          = "device-exec"
)

// APIKeyScopeCatalog mirrors API_KEY_SCOPES (selectable API key scopes).
var APIKeyScopeCatalog = []string{
	"agent:read",
	"agent:write",
	"agent:credential:write",
	"agent:transfer",
	"eval:read",
	"eval:write",
	"chat:read",
	"chat:write",
	"model:invoke",
	"model:read",
	"model:write",
	"file:read",
	"file:write",
	"knowledge:read",
	"knowledge:write",
	"generation:read",
	"generation:write",
	"project:read",
	"project:write",
	"widget:read",
	"widget:write",
	"widget:publish",
	"dashboard:read",
	"dashboard:write",
	"artifact:publish",
	"document:read",
	"document:write",
	"mcp:read",
	"mcp:write",
	"tool:invoke",
	"oauth_app:read",
	"oauth_app:write",
	"trash:read",
	"trash:write",
	"share:read",
	"share:write",
	"usage:read",
	"workspace:read",
	"workspace:write",
	"user:read",
	"user:write",
	"run:read",
	"run:write",
	"device:read",
	"device:operate",
	"bot:read",
	"bot:write",
}

// InternalAPIKeyScopes mirrors INTERNAL_API_KEY_SCOPES.
var InternalAPIKeyScopes = []string{
	"acceptance:read",
	"acceptance:write",
	"artboard:read",
	"artboard:write",
	"bot:message",
	"device:exec",
	"device:wake",
	"emoji:write",
	"trace:read",
}

// HeteroCallerScopes mirrors HETERO_CALLER_SCOPES.
var HeteroCallerScopes = []string{
	"acceptance:write",
	"agent:write",
	"artboard:write",
	"bot:message",
	"chat:write",
	"device:exec",
	"device:read",
	"device:wake",
	"emoji:write",
	"file:write",
	"knowledge:write",
	"model:invoke",
	"trace:read",
	"user:read",
	"workspace:read",
	"device:operate",
}

// ExplicitAPIKeyScopes mirrors API_KEY_EXPLICIT_SCOPES.
var ExplicitAPIKeyScopes = []string{
	"device:operate",
}
