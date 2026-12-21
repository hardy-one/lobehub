package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ChannelOpsService orchestrates the Channel persistence surface beyond the
// core channel/member/message/thread operations: sidebar sections, message
// files, grants, jobs and audit. The PostgreSQL store enforces scope,
// membership/role permissions and schema constraints; this layer owns the
// service entry points shared by API callers.
type ChannelOpsService struct {
	repo ChannelOpsRepository
}

// NewChannelOpsService builds a service over the injected repository port.
func NewChannelOpsService(repo ChannelOpsRepository) *ChannelOpsService {
	return &ChannelOpsService{repo: repo}
}

func (s *ChannelOpsService) repository() (ChannelOpsRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *ChannelOpsService) CreateSection(ctx context.Context, input store.CreateChannelSectionInput) (*store.ChannelSectionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateSection(ctx, input)
}

func (s *ChannelOpsService) FindSection(ctx context.Context, sectionID string) (*store.ChannelSectionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindSection(ctx, sectionID)
}

func (s *ChannelOpsService) QuerySections(ctx context.Context) ([]*store.ChannelSectionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.QuerySections(ctx)
}

func (s *ChannelOpsService) QuerySectionsPage(ctx context.Context, params store.QueryChannelSectionsParams) (store.QueryChannelSectionsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelSectionsResult{}, err
	}
	return repo.QuerySectionsPage(ctx, params)
}

func (s *ChannelOpsService) UpdateSection(ctx context.Context, sectionID string, patch store.ChannelSectionUpdate) (*store.ChannelSectionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateSection(ctx, sectionID, patch)
}

func (s *ChannelOpsService) DeleteSection(ctx context.Context, sectionID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteSection(ctx, sectionID)
}

func (s *ChannelOpsService) ReorderSections(ctx context.Context, ids []string) ([]*store.ChannelSectionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ReorderSections(ctx, ids)
}

func (s *ChannelOpsService) AttachMessageFile(ctx context.Context, channelID string, input store.AttachChannelMessageFileInput) (*store.ChannelMessageFileRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AttachMessageFile(ctx, channelID, input)
}

func (s *ChannelOpsService) DetachMessageFile(ctx context.Context, channelID, messageID, fileID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DetachMessageFile(ctx, channelID, messageID, fileID)
}

func (s *ChannelOpsService) QueryMessageFiles(ctx context.Context, channelID, messageID string) ([]*store.ChannelMessageFileRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.QueryMessageFiles(ctx, channelID, messageID)
}

func (s *ChannelOpsService) QueryMessageFilesPage(ctx context.Context, channelID, messageID string, current, pageSize int) (store.QueryChannelMessageFilesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelMessageFilesResult{}, err
	}
	return repo.QueryMessageFilesPage(ctx, channelID, messageID, current, pageSize)
}

func (s *ChannelOpsService) CreateMemberGrant(ctx context.Context, input store.CreateChannelMemberGrantInput) (*store.ChannelMemberGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateMemberGrant(ctx, input)
}

func (s *ChannelOpsService) FindMemberGrant(ctx context.Context, channelID, grantID string) (*store.ChannelMemberGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindMemberGrant(ctx, channelID, grantID)
}

func (s *ChannelOpsService) QueryMemberGrants(ctx context.Context, params store.QueryChannelMemberGrantsParams) (store.QueryChannelMemberGrantsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelMemberGrantsResult{}, err
	}
	return repo.QueryMemberGrants(ctx, params)
}

func (s *ChannelOpsService) DecideMemberGrant(ctx context.Context, channelID, grantID string, approved bool) (*store.ChannelMemberGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.DecideMemberGrant(ctx, channelID, grantID, approved)
}

func (s *ChannelOpsService) RevokeMemberGrant(ctx context.Context, channelID, grantID string, reason *string) (*store.ChannelMemberGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.RevokeMemberGrant(ctx, channelID, grantID, reason)
}

func (s *ChannelOpsService) CreateAgentGrant(ctx context.Context, input store.CreateChannelAgentGrantInput) (*store.ChannelAgentGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateAgentGrant(ctx, input)
}

func (s *ChannelOpsService) FindAgentGrant(ctx context.Context, channelID, grantID string) (*store.ChannelAgentGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindAgentGrant(ctx, channelID, grantID)
}

func (s *ChannelOpsService) QueryAgentGrants(ctx context.Context, params store.QueryChannelAgentGrantsParams) (store.QueryChannelAgentGrantsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelAgentGrantsResult{}, err
	}
	return repo.QueryAgentGrants(ctx, params)
}

func (s *ChannelOpsService) DecideAgentGrant(ctx context.Context, channelID, grantID string, approved bool) (*store.ChannelAgentGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.DecideAgentGrant(ctx, channelID, grantID, approved)
}

func (s *ChannelOpsService) RevokeAgentGrant(ctx context.Context, channelID, grantID string, reason *string) (*store.ChannelAgentGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.RevokeAgentGrant(ctx, channelID, grantID, reason)
}

func (s *ChannelOpsService) CreateCredentialGrant(ctx context.Context, input store.CreateChannelCredentialGrantInput) (*store.ChannelCredentialGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateCredentialGrant(ctx, input)
}

func (s *ChannelOpsService) FindCredentialGrant(ctx context.Context, grantID string) (*store.ChannelCredentialGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindCredentialGrant(ctx, grantID)
}

func (s *ChannelOpsService) QueryCredentialGrants(ctx context.Context, params store.QueryChannelCredentialGrantsParams) (store.QueryChannelCredentialGrantsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelCredentialGrantsResult{}, err
	}
	return repo.QueryCredentialGrants(ctx, params)
}

func (s *ChannelOpsService) RevokeCredentialGrant(ctx context.Context, grantID string, reason *string) (*store.ChannelCredentialGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.RevokeCredentialGrant(ctx, grantID, reason)
}

func (s *ChannelOpsService) ResolveCredentialGrant(ctx context.Context, grantID string, operationID *string) (*store.ChannelCredentialGrantRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ResolveCredentialGrant(ctx, grantID, operationID)
}

func (s *ChannelOpsService) CreateJob(ctx context.Context, input store.CreateChannelJobInput) (*store.ChannelJobRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateJob(ctx, input)
}

func (s *ChannelOpsService) FindJob(ctx context.Context, channelID, jobID string) (*store.ChannelJobRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindJob(ctx, channelID, jobID)
}

func (s *ChannelOpsService) QueryJobs(ctx context.Context, params store.QueryChannelJobsParams) (store.QueryChannelJobsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelJobsResult{}, err
	}
	return repo.QueryJobs(ctx, params)
}

func (s *ChannelOpsService) UpdateJobStatus(ctx context.Context, channelID, jobID string, patch store.ChannelJobStatusUpdate) (*store.ChannelJobRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateJobStatus(ctx, channelID, jobID, patch)
}

func (s *ChannelOpsService) CancelJob(ctx context.Context, channelID, jobID string) (*store.ChannelJobRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CancelJob(ctx, channelID, jobID)
}

func (s *ChannelOpsService) AppendAudit(ctx context.Context, input store.AppendChannelAuditInput) (*store.ChannelAuditRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AppendAudit(ctx, input)
}

func (s *ChannelOpsService) QueryAudit(ctx context.Context, params store.QueryChannelAuditParams) (store.QueryChannelAuditResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelAuditResult{}, err
	}
	return repo.QueryAudit(ctx, params)
}
