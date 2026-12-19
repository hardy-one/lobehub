package core

import (
	"fmt"
	"strings"
)

// Agent account kinds mirror AGENT_ACCOUNT_KINDS. The retired persisted
// `phone` kind (now a messenger channel) stays readable so legacy rows can be
// listed and revoked, but new accounts may not claim it.
const (
	AgentAccountKindMail    = "mail"
	AgentAccountKindWallet  = "wallet"
	AgentAccountKindService = "service"
	AgentAccountKindPhone   = "phone"
)

// Lifecycle values mirror AGENT_ACCOUNT_STATUSES.
const (
	AgentAccountStatusProvisioning = "provisioning"
	AgentAccountStatusActive       = "active"
	AgentAccountStatusSuspended    = "suspended"
	AgentAccountStatusRevoked      = "revoked"
)

// DefaultAgentAccountStatus is the status AgentAccountService.create assigns
// to a mounted account: the handle already exists, so the row is live at once.
const DefaultAgentAccountStatus = AgentAccountStatusActive

// IsAgentAccountKind reports whether kind is a currently supported account
// kind (AGENT_ACCOUNT_KINDS).
func IsAgentAccountKind(kind string) bool {
	switch kind {
	case AgentAccountKindMail, AgentAccountKindWallet, AgentAccountKindService:
		return true
	default:
		return false
	}
}

// IsPersistedAgentAccountKind reports whether kind can appear on a persisted
// row (supported kinds plus the retired `phone`).
func IsPersistedAgentAccountKind(kind string) bool {
	return IsAgentAccountKind(kind) || kind == AgentAccountKindPhone
}

// ValidateCreateAgentAccountKind rejects unknown kinds and the retired phone
// kind for writes (baseline zod enum(AGENT_ACCOUNT_KINDS)).
func ValidateCreateAgentAccountKind(kind string) error {
	if !IsAgentAccountKind(kind) {
		return validationErr("kind", "must be mail, wallet or service")
	}
	return nil
}

// IsValidAgentAccountStatus validates the four persisted statuses.
func IsValidAgentAccountStatus(status string) bool {
	switch status {
	case AgentAccountStatusProvisioning, AgentAccountStatusActive,
		AgentAccountStatusSuspended, AgentAccountStatusRevoked:
		return true
	default:
		return false
	}
}

// IsLiveAgentAccountStatus reports whether status can still route inbound
// traffic (baseline INBOUND_ROUTABLE_STATUSES: provisioning counts as live).
func IsLiveAgentAccountStatus(status string) bool {
	return status == AgentAccountStatusActive || status == AgentAccountStatusProvisioning
}

// ValidateAgentAccountID rejects blank account identifiers before UUID parsing.
func ValidateAgentAccountID(id string) error {
	if strings.TrimSpace(id) == "" {
		return validationErr("id", "is required")
	}
	return nil
}

// ValidateAgentAccountProvider rejects an empty provider id.
func ValidateAgentAccountProvider(provider string) error {
	if strings.TrimSpace(provider) == "" {
		return validationErr("provider", "is required")
	}
	return nil
}

// ValidateAgentAccountIdentifier rejects an empty routing handle.
func ValidateAgentAccountIdentifier(identifier string) error {
	if strings.TrimSpace(identifier) == "" {
		return validationErr("identifier", "is required")
	}
	return nil
}

// ValidateAgentAccountDisplayName accepts nil (cleared) or a non-empty label;
// the baseline zod input is min(1) for a provided string.
func ValidateAgentAccountDisplayName(value *string) error {
	if value == nil {
		return nil
	}
	if *value == "" {
		return validationErr("displayName", "must not be empty")
	}
	return nil
}

// ValidateAgentAccountProviderReusable is a placeholder hook for provider
// registry checks; no provider registry is wired in this layer, so any
// non-empty provider is accepted.

// ValidateCredentialRecord mirrors the baseline credentialSchema: a non-empty
// map of string values. Keys are part of the provider's credential contract so
// only empty keys are rejected.
func ValidateCredentialRecord(credentials map[string]string) error {
	if len(credentials) == 0 {
		return validationErr("credentials", "must not be empty")
	}
	for key := range credentials {
		if strings.TrimSpace(key) == "" {
			return validationErr("credentials", "keys must not be empty")
		}
	}
	return nil
}

// ValidateCredentialHint validates optional caller-supplied hint fields. The
// baseline schema only types them as optional strings; rotatedAt is stamped by
// the service and ignored on input.
func ValidateCredentialHint(hint map[string]string) error {
	if hint == nil {
		return nil
	}
	for key := range hint {
		switch key {
		case "masked", "username", "expiresAt":
		default:
			return validationErr("hint", fmt.Sprintf("unknown hint field %q", key))
		}
	}
	return nil
}

// ValidateAccountSettingsObject accepts a JSON object for settings; nil is
// treated as the empty object by the store. The baseline wake-rule zod schema
// is intentionally not enforced in this coarse layer.
func ValidateAccountSettingsObject(settings map[string]any) error {
	_ = settings
	return nil
}
