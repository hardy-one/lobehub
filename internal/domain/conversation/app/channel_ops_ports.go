package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ChannelOpsRepository is the persistence port consumed by ChannelOpsService.
// The PostgreSQL implementation is store.ChannelStore; tests may substitute
// fakes.
type ChannelOpsRepository interface {
	CreateSection(ctx context.Context, input store.CreateChannelSectionInput) (*store.ChannelSectionRecord, error)
	FindSection(ctx context.Context, sectionID string) (*store.ChannelSectionRecord, error)
	QuerySections(ctx context.Context) ([]*store.ChannelSectionRecord, error)
	QuerySectionsPage(ctx context.Context, params store.QueryChannelSectionsParams) (store.QueryChannelSectionsResult, error)
	UpdateSection(ctx context.Context, sectionID string, patch store.ChannelSectionUpdate) (*store.ChannelSectionRecord, error)
	DeleteSection(ctx context.Context, sectionID string) (int64, error)
	ReorderSections(ctx context.Context, ids []string) ([]*store.ChannelSectionRecord, error)

	AttachMessageFile(ctx context.Context, channelID string, input store.AttachChannelMessageFileInput) (*store.ChannelMessageFileRecord, error)
	DetachMessageFile(ctx context.Context, channelID, messageID, fileID string) (int64, error)
	QueryMessageFiles(ctx context.Context, channelID, messageID string) ([]*store.ChannelMessageFileRecord, error)
	QueryMessageFilesPage(ctx context.Context, channelID, messageID string, current, pageSize int) (store.QueryChannelMessageFilesResult, error)

	CreateMemberGrant(ctx context.Context, input store.CreateChannelMemberGrantInput) (*store.ChannelMemberGrantRecord, error)
	FindMemberGrant(ctx context.Context, channelID, grantID string) (*store.ChannelMemberGrantRecord, error)
	QueryMemberGrants(ctx context.Context, params store.QueryChannelMemberGrantsParams) (store.QueryChannelMemberGrantsResult, error)
	DecideMemberGrant(ctx context.Context, channelID, grantID string, approved bool) (*store.ChannelMemberGrantRecord, error)
	RevokeMemberGrant(ctx context.Context, channelID, grantID string, reason *string) (*store.ChannelMemberGrantRecord, error)

	CreateAgentGrant(ctx context.Context, input store.CreateChannelAgentGrantInput) (*store.ChannelAgentGrantRecord, error)
	FindAgentGrant(ctx context.Context, channelID, grantID string) (*store.ChannelAgentGrantRecord, error)
	QueryAgentGrants(ctx context.Context, params store.QueryChannelAgentGrantsParams) (store.QueryChannelAgentGrantsResult, error)
	DecideAgentGrant(ctx context.Context, channelID, grantID string, approved bool) (*store.ChannelAgentGrantRecord, error)
	RevokeAgentGrant(ctx context.Context, channelID, grantID string, reason *string) (*store.ChannelAgentGrantRecord, error)

	CreateCredentialGrant(ctx context.Context, input store.CreateChannelCredentialGrantInput) (*store.ChannelCredentialGrantRecord, error)
	FindCredentialGrant(ctx context.Context, grantID string) (*store.ChannelCredentialGrantRecord, error)
	QueryCredentialGrants(ctx context.Context, params store.QueryChannelCredentialGrantsParams) (store.QueryChannelCredentialGrantsResult, error)
	RevokeCredentialGrant(ctx context.Context, grantID string, reason *string) (*store.ChannelCredentialGrantRecord, error)
	ResolveCredentialGrant(ctx context.Context, grantID string, operationID *string) (*store.ChannelCredentialGrantRecord, error)

	CreateJob(ctx context.Context, input store.CreateChannelJobInput) (*store.ChannelJobRecord, error)
	FindJob(ctx context.Context, channelID, jobID string) (*store.ChannelJobRecord, error)
	QueryJobs(ctx context.Context, params store.QueryChannelJobsParams) (store.QueryChannelJobsResult, error)
	UpdateJobStatus(ctx context.Context, channelID, jobID string, patch store.ChannelJobStatusUpdate) (*store.ChannelJobRecord, error)
	CancelJob(ctx context.Context, channelID, jobID string) (*store.ChannelJobRecord, error)

	AppendAudit(ctx context.Context, input store.AppendChannelAuditInput) (*store.ChannelAuditRecord, error)
	QueryAudit(ctx context.Context, params store.QueryChannelAuditParams) (store.QueryChannelAuditResult, error)
}
