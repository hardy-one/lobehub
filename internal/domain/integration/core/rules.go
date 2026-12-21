package core

import (
	"fmt"
	"net/url"
	"strings"
)

// ManagedCloudDeviceIdentitySource is the server-owned identity source of
// managed cloud devices (packages/types/src/managedDevice.ts). Clients may
// never claim it; registrations must not overwrite a row carrying it.
const ManagedCloudDeviceIdentitySource = "managed-cloud-device"

// Client-claimable device identity sources
// (apps/server/src/routers/lambda/device/guards.ts clientIdentitySourceSchema).
const (
	DeviceIdentitySourceMachineID = "machine-id"
	DeviceIdentitySourceFallback  = "fallback"
)

// DeviceVisibility mirrors devices.visibility.
const (
	DeviceVisibilityPrivate = "private"
	DeviceVisibilityPublic  = "public"
)

// WorkspaceMemberRole mirrors workspace_members.role.
const (
	WorkspaceRoleOwner  = "owner"
	WorkspaceRoleAdmin  = "admin"
	WorkspaceRoleMember = "member"
	WorkspaceRoleViewer = "viewer"
)

// Connector enum values mirror packages/database/src/schemas/connector.ts and
// packages/types/src/apiKey.ts.
const (
	ConnectorSourceTypeBuiltin     = "builtin"
	ConnectorSourceTypeCustom      = "custom"
	ConnectorSourceTypeMarketplace = "marketplace"

	ConnectorStatusConnected    = "connected"
	ConnectorStatusDisconnected = "disconnected"
	ConnectorStatusError        = "error"

	ConnectorMCPConnectionTypeHTTP  = "http"
	ConnectorMCPConnectionTypeStdio = "stdio"
	ConnectorMCPConnectionTypeCloud = "cloud"

	ConnectorVisibilityPrivate = "private"
	ConnectorVisibilityPublic  = "public"
)

// Inbound webhook enums mirror packages/types/src/inboundWebhook.ts.
const (
	WebhookKindGeneric   = "generic"
	WebhookKindMCPEvents = "mcp_events"

	WebhookStatusPending    = "pending"
	WebhookStatusActive     = "active"
	WebhookStatusError      = "error"
	WebhookStatusTerminated = "terminated"
	WebhookStatusDeleting   = "deleting"
	WebhookStatusPaused     = "paused"
)

// Column and validation limits mirror the baseline schema / Zod input limits.
const (
	MaxDeviceIDLength          = 64
	MaxDeviceColumnLength      = 20
	MaxDeviceHostnameLength    = 255
	MaxDeviceMetadataKeys      = 20
	MaxDeviceMetadataKeyLength = 64
	MaxDeviceMetadataValLength = 200
	MaxDeviceWorkingDirs       = 20
	MaxExecGrantNoteLength     = 500

	MaxConnectorIdentifierLength = 255
	MaxConnectorNameLength       = 255
	MaxConnectorURLLength        = 2048

	MaxWebhookNameLength         = 100
	MaxWebhookInstructionsLength = 4000
	MaxWebhookSecretLength       = 512
	MaxWebhookDedupeKeyLength    = 255
)

// ValidationError is a caller-safe validation failure. Field and Reason are
// fixed English fragments; they never contain SQL or bound values.
type ValidationError struct {
	Field  string
	Reason string
}

// Error implements error.
func (e *ValidationError) Error() string {
	if e == nil {
		return ""
	}
	if e.Field == "" {
		return e.Reason
	}
	return fmt.Sprintf("%s %s", e.Field, e.Reason)
}

func validationErr(field, reason string) error {
	return &ValidationError{Field: field, Reason: reason}
}

// IsManagedCloudIdentitySource reports whether identitySource names a managed
// cloud device.
func IsManagedCloudIdentitySource(identitySource string) bool {
	return identitySource == ManagedCloudDeviceIdentitySource
}

// IsClientIdentitySource reports whether a client may claim identitySource on
// registration. The managed cloud source is server-owned.
func IsClientIdentitySource(identitySource string) bool {
	switch identitySource {
	case DeviceIdentitySourceMachineID, DeviceIdentitySourceFallback:
		return true
	default:
		return false
	}
}

// ValidateDeviceID enforces the baseline z.string().min(1).max(64).
func ValidateDeviceID(deviceID string) error {
	if strings.TrimSpace(deviceID) == "" {
		return validationErr("deviceId", "is required")
	}
	if len(deviceID) > MaxDeviceIDLength {
		return validationErr("deviceId", fmt.Sprintf("must be at most %d characters", MaxDeviceIDLength))
	}
	return nil
}

// ValidateClientIdentitySource rejects the server-owned managed source and
// unknown values.
func ValidateClientIdentitySource(identitySource string) error {
	if !IsClientIdentitySource(identitySource) {
		return validationErr("identitySource", "must be machine-id or fallback")
	}
	return nil
}

// ValidateOptionalDeviceColumn enforces the varchar(20) limits of platform and
// architecture and the guarded hostname length.
func ValidateOptionalDeviceColumn(field string, value *string, maxLength int) error {
	if value == nil {
		return nil
	}
	if len(*value) > maxLength {
		return validationErr(field, fmt.Sprintf("must be at most %d characters", maxLength))
	}
	return nil
}

// ValidateDeviceMetadata enforces the baseline metadata bag limits: at most 20
// string entries, keys <=64 characters and values <=200 characters.
func ValidateDeviceMetadata(metadata map[string]string) error {
	if metadata == nil {
		return nil
	}
	if len(metadata) > MaxDeviceMetadataKeys {
		return validationErr("metadata", fmt.Sprintf("must have at most %d keys", MaxDeviceMetadataKeys))
	}
	for key, value := range metadata {
		if len(key) > MaxDeviceMetadataKeyLength {
			return validationErr("metadata", fmt.Sprintf("keys must be at most %d characters", MaxDeviceMetadataKeyLength))
		}
		if len(value) > MaxDeviceMetadataValLength {
			return validationErr("metadata", fmt.Sprintf("values must be at most %d characters", MaxDeviceMetadataValLength))
		}
	}
	return nil
}

// ValidateWorkingDirs validates the decoded devices.working_dirs JSON value:
// absent/empty allowed, otherwise a JSON array of objects each carrying a
// non-empty string path (mirrors workingDirConfigSchema required path field).
func ValidateWorkingDirs(value any) error {
	if value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return validationErr("workingDirs", "must be a JSON array")
	}
	if len(items) > MaxDeviceWorkingDirs {
		return validationErr("workingDirs", fmt.Sprintf("must have at most %d entries", MaxDeviceWorkingDirs))
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return validationErr("workingDirs", "entries must be JSON objects")
		}
		path, ok := entry["path"].(string)
		if !ok || strings.TrimSpace(path) == "" {
			return validationErr("workingDirs", "entries require a non-empty path")
		}
	}
	return nil
}

// ValidateDeviceVisibility validates private/public.
func ValidateDeviceVisibility(value string) error {
	switch value {
	case DeviceVisibilityPrivate, DeviceVisibilityPublic:
		return nil
	default:
		return validationErr("visibility", "must be private or public")
	}
}

// CanEditWorkspaceDevice mirrors canEditWorkspaceDevice in
// apps/server/src/routers/lambda/deviceWorkspaceGuard.ts: owners manage every
// device, the enrolling member manages their own enrollment, and admins may
// manage public devices.
func CanEditWorkspaceDevice(role, actorUserID, enrollerUserID, visibility string) bool {
	return role == WorkspaceRoleOwner ||
		actorUserID == enrollerUserID ||
		(role == WorkspaceRoleAdmin && visibility == DeviceVisibilityPublic)
}

// CanOperateWorkspaceDevice mirrors canOperateWorkspaceDevice: public devices
// are shared infrastructure for any non-viewer member; private devices stay
// limited to the enroller or a workspace owner (and admin-editable public
// rows).
func CanOperateWorkspaceDevice(role, actorUserID, enrollerUserID, visibility string) bool {
	if visibility == DeviceVisibilityPublic && CanWriteWorkspace(role) {
		return true
	}
	return CanEditWorkspaceDevice(role, actorUserID, enrollerUserID, visibility)
}

// IsActiveWorkspaceRole reports whether role is one of the four built-in roles.
func IsActiveWorkspaceRole(role string) bool {
	switch role {
	case WorkspaceRoleOwner, WorkspaceRoleAdmin, WorkspaceRoleMember, WorkspaceRoleViewer:
		return true
	default:
		return false
	}
}

// CanWriteWorkspace reports whether an active workspace member may perform
// member-level writes (every built-in role except viewer).
func CanWriteWorkspace(role string) bool {
	return IsActiveWorkspaceRole(role) && role != WorkspaceRoleViewer
}

// CanGrantExecTo reports whether a target role may receive an exec grant.
// Viewers cannot execute commands (baseline grantDeviceExec rejects viewer).
func CanGrantExecTo(role string) bool {
	return IsActiveWorkspaceRole(role) && role != WorkspaceRoleViewer
}

// ValidateExecGrantNote enforces the baseline note length cap.
func ValidateExecGrantNote(note *string) error {
	if note != nil && len(*note) > MaxExecGrantNoteLength {
		return validationErr("note", fmt.Sprintf("must be at most %d characters", MaxExecGrantNoteLength))
	}
	return nil
}

// ValidateConnectorIdentifier enforces the baseline min(1).max(255).
func ValidateConnectorIdentifier(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("identifier", "is required")
	}
	if len(value) > MaxConnectorIdentifierLength {
		return validationErr("identifier", fmt.Sprintf("must be at most %d characters", MaxConnectorIdentifierLength))
	}
	return nil
}

// ValidateConnectorName enforces the baseline min(1).max(255).
func ValidateConnectorName(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("name", "is required")
	}
	if len(value) > MaxConnectorNameLength {
		return validationErr("name", fmt.Sprintf("must be at most %d characters", MaxConnectorNameLength))
	}
	return nil
}

// ValidateConnectorSourceType validates builtin/custom/marketplace.
func ValidateConnectorSourceType(value string) error {
	switch value {
	case ConnectorSourceTypeBuiltin, ConnectorSourceTypeCustom, ConnectorSourceTypeMarketplace:
		return nil
	default:
		return validationErr("sourceType", "must be builtin, custom or marketplace")
	}
}

// ValidateConnectorStatus validates connected/disconnected/error.
func ValidateConnectorStatus(value string) error {
	switch value {
	case ConnectorStatusConnected, ConnectorStatusDisconnected, ConnectorStatusError:
		return nil
	default:
		return validationErr("status", "must be connected, disconnected or error")
	}
}

// ValidateConnectorMCPConnectionType validates http/stdio/cloud.
func ValidateConnectorMCPConnectionType(value string) error {
	switch value {
	case ConnectorMCPConnectionTypeHTTP, ConnectorMCPConnectionTypeStdio, ConnectorMCPConnectionTypeCloud:
		return nil
	default:
		return validationErr("mcpConnectionType", "must be http, stdio or cloud")
	}
}

// ValidateConnectorVisibility validates private/public.
func ValidateConnectorVisibility(value string) error {
	switch value {
	case ConnectorVisibilityPrivate, ConnectorVisibilityPublic:
		return nil
	default:
		return validationErr("visibility", "must be private or public")
	}
}

// ValidateConnectorMCPURL accepts only absolute http(s) URLs with a host.
func ValidateConnectorMCPURL(value string) error {
	if len(value) > MaxConnectorURLLength {
		return validationErr("mcpServerUrl", fmt.Sprintf("must be at most %d characters", MaxConnectorURLLength))
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return validationErr("mcpServerUrl", "must be an absolute URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return validationErr("mcpServerUrl", "must use http or https")
	}
	return nil
}

// SanitizeConnectorOIDCConfig returns a shallow copy with client secret
// fields removed so browser/API surfaces never receive them (mirrors the
// baseline list projection stripping clientSecret).
func SanitizeConnectorOIDCConfig(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	sanitized := make(map[string]any, len(config))
	for key, value := range config {
		if key == "clientSecret" || key == "client_secret" {
			continue
		}
		sanitized[key] = value
	}
	return sanitized
}

// CanMaintainConnector mirrors assertConnectorMaintainable's default member
// policy (workspace.config.connectorMemberManage defaults to all_members):
// shared/public connectors are co-maintained by any non-viewer member; private
// connectors belong to their creator or a workspace owner.
func CanMaintainConnector(role, actorUserID, creatorUserID, visibility string) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	if role == WorkspaceRoleOwner || role == WorkspaceRoleAdmin {
		if visibility == ConnectorVisibilityPrivate {
			return role == WorkspaceRoleOwner || actorUserID == creatorUserID
		}
		return true
	}
	if visibility == ConnectorVisibilityPrivate {
		return actorUserID == creatorUserID
	}
	return role == WorkspaceRoleMember
}

// CanManageConnectorCredentials mirrors assertConnectorCredentialsManageable:
// only the creator or a workspace owner may read/replace stored credentials or
// repoint the connection endpoint.
func CanManageConnectorCredentials(role, actorUserID, creatorUserID string) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	return role == WorkspaceRoleOwner || actorUserID == creatorUserID
}

// CanChangeConnectorVisibility mirrors resolveVisibilityChange: only the
// creator decides who a connector is shared with, and publishing requires the
// shared-connector member policy (non-viewer default).
func CanChangeConnectorVisibility(role, actorUserID, creatorUserID, requestedVisibility string) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	if actorUserID != creatorUserID {
		return false
	}
	if requestedVisibility == ConnectorVisibilityPublic {
		return CanWriteWorkspace(role)
	}
	return IsActiveWorkspaceRole(role)
}

// IsValidWebhookKind validates generic/mcp_events.
func IsValidWebhookKind(kind string) bool {
	return kind == WebhookKindGeneric || kind == WebhookKindMCPEvents
}

// IsValidWebhookStatus validates the baseline INBOUND_WEBHOOK_STATUSES.
func IsValidWebhookStatus(status string) bool {
	switch status {
	case WebhookStatusPending, WebhookStatusActive, WebhookStatusError,
		WebhookStatusTerminated, WebhookStatusDeleting, WebhookStatusPaused:
		return true
	default:
		return false
	}
}

// IsVisibleWebhookStatus mirrors InboundWebhookModel VISIBLE_STATUSES: pending
// and deleting rows are hidden from ordinary list reads.
func IsVisibleWebhookStatus(status string) bool {
	switch status {
	case WebhookStatusActive, WebhookStatusError, WebhookStatusTerminated, WebhookStatusPaused:
		return true
	default:
		return false
	}
}

// DefaultWebhookStatus mirrors the baseline create flows: generic webhooks are
// active immediately; MCP Events subscriptions start pending handshake.
func DefaultWebhookStatus(kind string) string {
	if kind == WebhookKindGeneric {
		return WebhookStatusActive
	}
	return WebhookStatusPending
}

// ValidateWebhookName enforces the baseline max(100) name cap.
func ValidateWebhookName(name *string) error {
	if name != nil && len(*name) > MaxWebhookNameLength {
		return validationErr("name", fmt.Sprintf("must be at most %d characters", MaxWebhookNameLength))
	}
	return nil
}

// ValidateWebhookInstructions enforces the baseline max(4000) cap.
func ValidateWebhookInstructions(instructions *string) error {
	if instructions != nil && len(*instructions) > MaxWebhookInstructionsLength {
		return validationErr("instructions", fmt.Sprintf("must be at most %d characters", MaxWebhookInstructionsLength))
	}
	return nil
}

// ValidateWebhookDedupeKey enforces a bounded dedupe key.
func ValidateWebhookDedupeKey(key *string) error {
	if key == nil {
		return nil
	}
	if strings.TrimSpace(*key) == "" {
		return validationErr("dedupeKey", "must not be empty when set")
	}
	if len(*key) > MaxWebhookDedupeKeyLength {
		return validationErr("dedupeKey", fmt.Sprintf("must be at most %d characters", MaxWebhookDedupeKeyLength))
	}
	return nil
}

// ValidateWebhookSecret validates a caller-supplied key before encryption.
func ValidateWebhookSecret(secret string) error {
	if strings.TrimSpace(secret) == "" {
		return validationErr("secret", "must not be empty")
	}
	if len(secret) > MaxWebhookSecretLength {
		return validationErr("secret", fmt.Sprintf("must be at most %d characters", MaxWebhookSecretLength))
	}
	return nil
}

// CanManageInboundWebhook mirrors canManageInboundWebhook: the creator or a
// workspace owner/admin can pause, update status or delete. Personal rows are
// managed by their creator only.
func CanManageInboundWebhook(role, actorUserID, creatorUserID string) bool {
	if actorUserID == creatorUserID {
		return true
	}
	return role == WorkspaceRoleOwner || role == WorkspaceRoleAdmin
}

// CanConfigureInboundWebhook mirrors canConfigureInboundWebhook: only the
// member who created the webhook can change what it runs or rotate its key.
func CanConfigureInboundWebhook(actorUserID, creatorUserID string) bool {
	return actorUserID == creatorUserID
}

// Connector member-manage policy values mirror workspace settings.connector.memberManage.
const (
	ConnectorMemberManageAllMembers = "all_members"
	ConnectorMemberManageAdminsOnly = "admins_only"
)

// ValidateConnectorMemberManage validates the workspace connector policy enum.
func ValidateConnectorMemberManage(value string) error {
	switch value {
	case ConnectorMemberManageAllMembers, ConnectorMemberManageAdminsOnly:
		return nil
	default:
		return validationErr("memberManage", "must be all_members or admins_only")
	}
}

// CanManageWorkspaceConnectors mirrors canManageWorkspaceConnectors: owners
// and admins always may, viewers never, and members unless the workspace
// restricted shared connector maintenance to admins_only.
func CanManageWorkspaceConnectors(role string, policy string) bool {
	if role == WorkspaceRoleOwner || role == WorkspaceRoleAdmin {
		return true
	}
	if role == WorkspaceRoleViewer || role == "" {
		return false
	}
	return role == WorkspaceRoleMember && policy != ConnectorMemberManageAdminsOnly
}

// CanMaintainConnectorWithPolicy is the policy-aware counterpart of
// CanMaintainConnector. Personal mode has no workspace policy; shared rows
// follow the admins_only/all_members member policy while private rows remain
// creator-or-owner.
func CanMaintainConnectorWithPolicy(
	role, actorUserID, creatorUserID, visibility, policy string,
) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	if role == WorkspaceRoleOwner {
		return true
	}
	if role == WorkspaceRoleAdmin {
		if visibility == ConnectorVisibilityPrivate {
			return actorUserID == creatorUserID
		}
		return true
	}
	if visibility == ConnectorVisibilityPrivate {
		return actorUserID == creatorUserID
	}
	if role != WorkspaceRoleMember {
		return false
	}
	return policy != ConnectorMemberManageAdminsOnly
}

// CanManageConnectorCredentialsWithPolicy mirrors
// assertConnectorCredentialsManageable: handing stored credentials to another
// control requires the shared-connector member policy plus creator-or-owner row
// management.
func CanManageConnectorCredentialsWithPolicy(
	role, actorUserID, creatorUserID, visibility, policy string,
) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	if role == WorkspaceRoleOwner {
		return true
	}
	if visibility != ConnectorVisibilityPrivate && !CanManageWorkspaceConnectors(role, policy) {
		return false
	}
	return actorUserID == creatorUserID
}

// CanChangeConnectorVisibilityWithPolicy mirrors resolveVisibilityChange:
// only the creator decides visibility; publishing to public also requires the
// member policy to allow shared connector maintenance.
func CanChangeConnectorVisibilityWithPolicy(
	role, actorUserID, creatorUserID, requestedVisibility, policy string,
) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	if actorUserID != creatorUserID {
		return false
	}
	if requestedVisibility == ConnectorVisibilityPublic {
		return CanManageWorkspaceConnectors(role, policy)
	}
	return IsActiveWorkspaceRole(role)
}

// CanBindPrivateConnectorTarget mirrors assertPrivateConnectorTarget: a
// private connector may only serve the creator's own private agents.
func CanBindPrivateConnectorTarget(
	actorUserID, creatorUserID, connectorVisibility, agentVisibility string,
) bool {
	if connectorVisibility != ConnectorVisibilityPrivate {
		return true
	}
	return actorUserID == creatorUserID && agentVisibility == ConnectorVisibilityPrivate
}
