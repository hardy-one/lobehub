package core

import (
	"fmt"
	"strings"
)

// Column limits mirror the baseline schema for bot providers, messenger tables
// and agent inbox rows.
const (
	MaxPlatformLength       = 50
	MaxApplicationIDLength  = 255
	MaxTenantIDLength       = 255
	MaxAccountIDLength      = 255
	MaxConnectionModeLength = 20
	MaxInboxSourceTypeBytes = 64

	DefaultInboxListLimit = 20
	MaxInboxListLimit     = 100
	MaxInboxMarkReadIDs   = 200
)

func validateRequiredBounded(field, value string, maxLength int) error {
	if strings.TrimSpace(value) == "" {
		return validationErr(field, "is required")
	}
	if len(value) > maxLength {
		return validationErr(field, fmt.Sprintf("must be at most %d characters", maxLength))
	}
	return nil
}

func validateOptionalBounded(field string, value *string, maxLength int) error {
	if value == nil {
		return nil
	}
	if len(*value) > maxLength {
		return validationErr(field, fmt.Sprintf("must be at most %d characters", maxLength))
	}
	return nil
}

// ValidatePlatform enforces the varchar(50) platform identifier shared by bot
// providers and messenger rows.
func ValidatePlatform(platform string) error {
	return validateRequiredBounded("platform", platform, MaxPlatformLength)
}

// ValidateApplicationID enforces the varchar(255) application id.
func ValidateApplicationID(applicationID string) error {
	return validateRequiredBounded("applicationId", applicationID, MaxApplicationIDLength)
}

// ValidateOptionalApplicationID enforces the varchar(255) limit for nullable
// account-link application ids.
func ValidateOptionalApplicationID(applicationID *string) error {
	return validateOptionalBounded("applicationId", applicationID, MaxApplicationIDLength)
}

// ValidateAgentBotProviderFields validates a provider binding before the store
// checks agent scope.
func ValidateAgentBotProviderFields(agentID, platform, applicationID string) error {
	if strings.TrimSpace(agentID) == "" {
		return validationErr("agentId", "is required")
	}
	if err := ValidatePlatform(platform); err != nil {
		return err
	}
	return ValidateApplicationID(applicationID)
}

// ValidateSystemBotProviderFields validates deployment-wide provider fields.
func ValidateSystemBotProviderFields(platform string, applicationID, connectionMode *string) error {
	if err := ValidatePlatform(platform); err != nil {
		return err
	}
	if err := ValidateOptionalApplicationID(applicationID); err != nil {
		return err
	}
	return validateOptionalBounded("connectionMode", connectionMode, MaxConnectionModeLength)
}

// ValidateMessengerInstallationFields enforces the NOT NULL varchar fields of
// public.messenger_installations.
func ValidateMessengerInstallationFields(platform, tenantID, applicationID string, accountID *string) error {
	if err := ValidatePlatform(platform); err != nil {
		return err
	}
	if err := validateRequiredBounded("tenantId", tenantID, MaxTenantIDLength); err != nil {
		return err
	}
	if err := ValidateApplicationID(applicationID); err != nil {
		return err
	}
	return validateOptionalBounded("accountId", accountID, MaxAccountIDLength)
}

// ValidateMessengerAccountLinkFields enforces the account-link columns.
// tenantID may be empty for global-bot platforms but is bounded to varchar(255).
func ValidateMessengerAccountLinkFields(
	platform, tenantID, platformUserID string,
	applicationID *string,
) error {
	if err := ValidatePlatform(platform); err != nil {
		return err
	}
	if err := validateOptionalBounded("tenantId", &tenantID, MaxTenantIDLength); err != nil {
		return err
	}
	if err := validateRequiredBounded("platformUserId", platformUserID, MaxAccountIDLength); err != nil {
		return err
	}
	return ValidateOptionalApplicationID(applicationID)
}

// ValidateInboxDeliverFields validates the inbox row's identity and summary
// fields before persistence.
func ValidateInboxDeliverFields(agentID, sourceType, sourceID, sender string) error {
	if strings.TrimSpace(agentID) == "" {
		return validationErr("agentId", "is required")
	}
	if err := validateRequiredBounded("sourceType", sourceType, MaxInboxSourceTypeBytes); err != nil {
		return err
	}
	if err := validateRequiredBounded("sourceId", sourceID, 64); err != nil {
		return err
	}
	if strings.TrimSpace(sender) == "" {
		return validationErr("sender", "is required")
	}
	return nil
}

// ValidateInboxListLimit normalizes and validates the page size: zero means
// the baseline default of 20, and values outside 1..100 are rejected.
func ValidateInboxListLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultInboxListLimit, nil
	}
	if limit < 1 || limit > MaxInboxListLimit {
		return 0, validationErr(
			"limit",
			fmt.Sprintf("must be between 1 and %d", MaxInboxListLimit),
		)
	}
	return limit, nil
}

// CanManageAgentBotProvider mirrors assertWorkspaceRowManageable: in a
// workspace only the creator or a workspace owner may mutate a binding;
// members and admins cannot manage another member's bot. Personal rows are
// already scoped to their creator.
func CanManageAgentBotProvider(role, actorUserID, creatorUserID string) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	if !CanWriteWorkspace(role) {
		return false
	}
	return role == WorkspaceRoleOwner || actorUserID == creatorUserID
}

// CanManageMessengerInstallation mirrors the baseline disconnect guard: only
// the LobeHub user who installed the messenger connection can read or manage
// it. The row itself records the installer during Upsert.
func CanManageMessengerInstallation(actorUserID, installerUserID string) bool {
	return actorUserID != "" && actorUserID == installerUserID
}

// CanUseAgent reports whether an agent row is usable by the caller in the
// given scope. Personal agents require ownership and no workspace. Workspace
// agents require the same workspace and public visibility or ownership.
func CanUseAgent(actorUserID string, actorWorkspaceID *string, agentUserID string, agentWorkspaceID *string, visibility string) bool {
	scope := ""
	if actorWorkspaceID != nil {
		scope = strings.TrimSpace(*actorWorkspaceID)
	}
	if scope == "" {
		return agentWorkspaceID == nil && agentUserID == actorUserID
	}
	if agentWorkspaceID == nil || strings.TrimSpace(*agentWorkspaceID) != scope {
		return false
	}
	return visibility == "" || visibility == "public" || agentUserID == actorUserID
}
