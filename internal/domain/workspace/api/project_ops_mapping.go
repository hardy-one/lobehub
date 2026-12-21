package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func completionDecisionToProto(
	decision string,
) (workspacev1.ProjectCompletionDecision, error) {
	switch decision {
	case "accepted":
		return workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_ACCEPTED, nil
	case "rejected":
		return workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_REJECTED, nil
	default:
		return workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_UNSPECIFIED,
			fmt.Errorf("unsupported completion decision %q", decision)
	}
}

func completionDecisionFromProto(
	decision workspacev1.ProjectCompletionDecision,
) (string, error) {
	switch decision {
	case workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_ACCEPTED:
		return "accepted", nil
	case workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_REJECTED:
		return "rejected", nil
	default:
		return "", invalidArgument("decision must be accepted or rejected")
	}
}

func toProtoProjectCompletionReview(
	record *store.ProjectCompletionReviewRecord,
) (*workspacev1.ProjectCompletionReview, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project completion review record")
	}
	decision, err := completionDecisionToProto(record.Decision)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.ProjectCompletionReview{
		Id:             record.ID,
		ProjectId:      record.ProjectID,
		ReviewerUserId: optionalString(record.ReviewerUserID),
		WorkspaceId:    optionalString(record.WorkspaceID),
		Round:          record.Round,
		Decision:       decision,
		Comment:        optionalString(record.Comment),
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func toProtoProjectSite(
	record *store.ProjectSiteRecord,
) (*workspacev1.ProjectSite, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project site record")
	}
	lastSeenAt, err := toProtoOptionalTimestamp(record.LastSeenAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	origins := make([]string, len(record.Origins))
	copy(origins, record.Origins)
	return &workspacev1.ProjectSite{
		Id:              record.ID,
		ProjectId:       record.ProjectID,
		WorkspaceId:     optionalString(record.WorkspaceID),
		CreatedByUserId: optionalString(record.CreatedByUserID),
		Name:            record.Name,
		Origins:         origins,
		AcceptanceId:    optionalString(record.AcceptanceID),
		LastSeenAt:      lastSeenAt,
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func toProtoProjectAgent(
	record *store.ProjectAgentRecord,
) (*workspacev1.ProjectAgent, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project agent record")
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.ProjectAgent{
		Id:             record.ID,
		ProjectId:      record.ProjectID,
		AgentId:        record.AgentID,
		AddedByUserId:  optionalString(record.AddedByUserID),
		WorkspaceId:    optionalString(record.WorkspaceID),
		Role:           optionalString(record.Role),
		Responsibility: optionalString(record.Responsibility),
		Enabled:        record.Enabled,
		SortOrder:      record.SortOrder,
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func toProtoProjectChatGroup(
	record *store.ProjectChatGroupRecord,
) (*workspacev1.ProjectChatGroup, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project chat group record")
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.ProjectChatGroup{
		Id:             record.ID,
		ProjectId:      record.ProjectID,
		ChatGroupId:    record.ChatGroupID,
		AddedByUserId:  optionalString(record.AddedByUserID),
		WorkspaceId:    optionalString(record.WorkspaceID),
		Role:           optionalString(record.Role),
		Responsibility: optionalString(record.Responsibility),
		Enabled:        record.Enabled,
		SortOrder:      record.SortOrder,
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}
