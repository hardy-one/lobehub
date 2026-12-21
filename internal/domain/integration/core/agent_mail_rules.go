package core

import (
	"fmt"
	"strings"
	"time"
)

// Agent mail enums and pagination limits mirror
// packages/types/src/agentMail.ts and AgentMailModel.listThread.
const (
	AgentMailDirectionInbound  = "inbound"
	AgentMailDirectionOutbound = "outbound"

	DefaultAgentMailListLimit = 20
	MaxAgentMailListLimit     = 100
)

// ValidateAgentMailRecordFields validates the required non-null identity and
// content fields of public.agent_mails before persistence.
func ValidateAgentMailRecordFields(
	agentID, accountID, direction, provider, providerMessageID, fromAddress string,
	deliveredAt time.Time,
) error {
	if strings.TrimSpace(agentID) == "" {
		return validationErr("agentId", "is required")
	}
	if strings.TrimSpace(accountID) == "" {
		return validationErr("accountId", "is required")
	}
	if err := ValidateAgentMailDirection(direction); err != nil {
		return err
	}
	if strings.TrimSpace(provider) == "" {
		return validationErr("provider", "is required")
	}
	if strings.TrimSpace(providerMessageID) == "" {
		return validationErr("providerMessageId", "is required")
	}
	if strings.TrimSpace(fromAddress) == "" {
		return validationErr("fromAddress", "is required")
	}
	if deliveredAt.IsZero() {
		return validationErr("deliveredAt", "is required")
	}
	return nil
}

// ValidateAgentMailDirection enforces the two stored directions.
func ValidateAgentMailDirection(direction string) error {
	switch direction {
	case AgentMailDirectionInbound, AgentMailDirectionOutbound:
		return nil
	default:
		return validationErr("direction", "must be inbound or outbound")
	}
}

// ValidateAgentMailOptionalDirection allows an empty list filter meaning all
// directions, otherwise requires inbound or outbound.
func ValidateAgentMailOptionalDirection(direction *string) error {
	if direction == nil || strings.TrimSpace(*direction) == "" {
		return nil
	}
	return ValidateAgentMailDirection(*direction)
}

// ValidateAgentMailListLimit normalizes and validates the page size: zero means
// the default of 20, and values outside 1..100 are rejected.
func ValidateAgentMailListLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultAgentMailListLimit, nil
	}
	if limit < 1 || limit > MaxAgentMailListLimit {
		return 0, validationErr(
			"limit",
			fmt.Sprintf("must be between 1 and %d", MaxAgentMailListLimit),
		)
	}
	return limit, nil
}

// ValidateAgentMailThreadKey requires the thread selector used by ListThread.
func ValidateAgentMailThreadKey(accountID, threadKey string) error {
	if strings.TrimSpace(accountID) == "" {
		return validationErr("accountId", "is required")
	}
	if strings.TrimSpace(threadKey) == "" {
		return validationErr("threadKey", "is required")
	}
	return nil
}
