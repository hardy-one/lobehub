package api

import (
	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

func agentVisibilityFromProto(value agentv1.AgentVisibility, required bool) (string, error) {
	switch value {
	case agentv1.AgentVisibility_AGENT_VISIBILITY_UNSPECIFIED:
		if required {
			return "", invalidArgument("visibility is required")
		}
		return "", nil
	case agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE:
		return core.AgentVisibilityPrivate, nil
	case agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC:
		return core.AgentVisibilityPublic, nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func agentVisibilityRecordToProto(value string) agentv1.AgentVisibility {
	switch value {
	case core.AgentVisibilityPrivate, core.AgentVisibilityOwner:
		return agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE
	case core.AgentVisibilityPublic:
		return agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC
	default:
		return agentv1.AgentVisibility_AGENT_VISIBILITY_UNSPECIFIED
	}
}

func agentAccountKindFromProto(value agentv1.AgentAccountKind) (string, error) {
	switch value {
	case agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_UNSPECIFIED:
		return "", nil
	case agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL:
		return core.AgentAccountKindMail, nil
	case agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_WALLET:
		return core.AgentAccountKindWallet, nil
	case agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_SERVICE:
		return core.AgentAccountKindService, nil
	case agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_PHONE:
		return core.AgentAccountKindPhone, nil
	default:
		return "", invalidArgument("kind must be mail, wallet, service or phone")
	}
}

func agentAccountKindRecordToProto(value string) agentv1.AgentAccountKind {
	switch value {
	case core.AgentAccountKindMail:
		return agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL
	case core.AgentAccountKindWallet:
		return agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_WALLET
	case core.AgentAccountKindService:
		return agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_SERVICE
	case core.AgentAccountKindPhone:
		return agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_PHONE
	default:
		return agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_UNSPECIFIED
	}
}

func agentAccountStatusRecordToProto(value string) agentv1.AgentAccountStatus {
	switch value {
	case core.AgentAccountStatusProvisioning:
		return agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_PROVISIONING
	case core.AgentAccountStatusActive:
		return agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_ACTIVE
	case core.AgentAccountStatusSuspended:
		return agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_SUSPENDED
	case core.AgentAccountStatusRevoked:
		return agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_REVOKED
	default:
		return agentv1.AgentAccountStatus_AGENT_ACCOUNT_STATUS_UNSPECIFIED
	}
}

func agentSlugUpdateReasonToProto(value string) agentv1.AgentSlugUpdateReason {
	switch value {
	case app.SlugUpdateReasonInvalid:
		return agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_INVALID
	case app.SlugUpdateReasonBuiltin:
		return agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_BUILTIN
	case app.SlugUpdateReasonReserved:
		return agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_RESERVED
	case app.SlugUpdateReasonTaken:
		return agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_TAKEN
	default:
		return agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_UNSPECIFIED
	}
}
