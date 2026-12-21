package store

import (
	"database/sql"
	"time"
)

const (
	// DefaultChannelOpsPageSize is used when a query omits page_size.
	DefaultChannelOpsPageSize = 50
)

// CreateChannelSectionInput is the writable payload for CreateSection.
// UserID/WorkspaceID/id/timestamps are owned by the store.
type CreateChannelSectionInput struct {
	Name      string
	Sort      *int
	Collapsed *bool
}

// ChannelSectionUpdate is the partial update payload for UpdateSection.
type ChannelSectionUpdate struct {
	Name      Optional[string]
	Sort      Optional[int]
	Collapsed Optional[bool]
}

// QueryChannelSectionsParams configures QuerySectionsPage.
type QueryChannelSectionsParams struct {
	Current  int
	PageSize int
}

// QueryChannelSectionsResult is a paginated section list.
type QueryChannelSectionsResult struct {
	Items []*ChannelSectionRecord
	Total int64
}

// QueryChannelMessageFilesResult is a paginated message-file list.
type QueryChannelMessageFilesResult struct {
	Items []*ChannelMessageFileRecord
	Total int64
}

// ChannelSectionRecord mirrors one row of public.channel_sections.
type ChannelSectionRecord struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Name        string
	Sort        *int
	Collapsed   bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AttachChannelMessageFileInput is the writable payload for
// AttachMessageFile.
type AttachChannelMessageFileInput struct {
	MessageID string
	FileID    string
	SortOrder *int
}

// ChannelMessageFileRecord mirrors public.channel_message_files joined with
// the referenced files metadata columns.
type ChannelMessageFileRecord struct {
	ID           string
	MessageID    string
	FileID       string
	SortOrder    int
	FileName     string
	FileType     string
	FileSize     int
	FileURL      string
	FileMetadata map[string]any
}

// CreateChannelMemberGrantInput is the writable payload for
// CreateMemberGrant. RequestedByMemberID is derived from the caller's active
// channel member row.
type CreateChannelMemberGrantInput struct {
	ChannelID        string
	MemberID         string
	DeviceOwnerID    string
	DeviceID         string
	WorkingDirectory string
	Metadata         map[string]any
}

// QueryChannelMemberGrantsParams configures QueryMemberGrants.
type QueryChannelMemberGrantsParams struct {
	ChannelID string
	Status    *string
	Current   int
	PageSize  int
}

// QueryChannelMemberGrantsResult is a paginated member grant list.
type QueryChannelMemberGrantsResult struct {
	Items []*ChannelMemberGrantRecord
	Total int64
}

// ChannelMemberGrantRecord mirrors one row of public.channel_member_grants.
type ChannelMemberGrantRecord struct {
	ID                  string
	ChannelID           string
	MemberID            string
	DeviceOwnerID       string
	DeviceID            string
	WorkingDirectory    string
	RequestedByMemberID string
	Status              string
	DecidedAt           *time.Time
	RevokedAt           *time.Time
	RevokeReason        *string
	Metadata            map[string]any
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreateChannelAgentGrantInput is the writable payload for
// CreateAgentGrant. OwnerID is derived from the agent's owner and
// RequestedByMemberID from the caller's active channel member row.
type CreateChannelAgentGrantInput struct {
	ChannelID       string
	MemberID        string
	GranteeMemberID *string
	ThreadID        *string
	Metadata        map[string]any
}

// QueryChannelAgentGrantsParams configures QueryAgentGrants.
type QueryChannelAgentGrantsParams struct {
	ChannelID string
	Status    *string
	Current   int
	PageSize  int
}

// QueryChannelAgentGrantsResult is a paginated agent grant list.
type QueryChannelAgentGrantsResult struct {
	Items []*ChannelAgentGrantRecord
	Total int64
}

// ChannelAgentGrantRecord mirrors one row of public.channel_agent_grants.
type ChannelAgentGrantRecord struct {
	ID                  string
	ChannelID           string
	MemberID            string
	OwnerID             string
	GranteeMemberID     *string
	ThreadID            *string
	RequestedByMemberID *string
	Status              string
	DecidedAt           *time.Time
	RevokedAt           *time.Time
	RevokeReason        *string
	Metadata            map[string]any
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreateChannelCredentialGrantInput is the writable payload for
// CreateCredentialGrant. GrantorID and WorkspaceID are derived from the
// store's caller context.
type CreateChannelCredentialGrantInput struct {
	AgentID           string
	Key               string
	CredentialID      int
	Scope             string
	ChannelID         *string
	ThreadID          *string
	SourceMessageID   *string
	RequesterID       *string
	ContinueMessageID *string
	ExpiresAt         *time.Time
}

// QueryChannelCredentialGrantsParams configures QueryCredentialGrants.
type QueryChannelCredentialGrantsParams struct {
	AgentID        *string
	Key            *string
	Scope          *string
	ChannelID      *string
	IncludeRevoked bool
	IncludeExpired bool
	Current        int
	PageSize       int
}

// QueryChannelCredentialGrantsResult is a paginated credential grant list.
type QueryChannelCredentialGrantsResult struct {
	Items []*ChannelCredentialGrantRecord
	Total int64
}

// ChannelCredentialGrantRecord mirrors one row of
// public.channel_credential_grants.
type ChannelCredentialGrantRecord struct {
	ID                string
	GrantorID         string
	WorkspaceID       *string
	AgentID           string
	Key               string
	CredentialID      int
	Scope             string
	ChannelID         *string
	ThreadID          *string
	SourceMessageID   *string
	RequesterID       *string
	ContinueMessageID *string
	ExpiresAt         *time.Time
	RevokedAt         *time.Time
	RevokeReason      *string
	LastUsedAt        *time.Time
	LastUsedBy        *string
	LastOperationID   *string
	UseCount          int
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Expired reports whether the grant carries a non-nil expires_at at or before
// now. Revocation is tracked separately.
func (r *ChannelCredentialGrantRecord) Expired(now time.Time) bool {
	return r != nil && r.ExpiresAt != nil && !r.ExpiresAt.After(now)
}

// CreateChannelJobInput is the writable payload for CreateJob. Requester is
// resolved by the store to the caller's active member when nil.
type CreateChannelJobInput struct {
	ChannelID         string
	MemberID          string
	MessageID         string
	ThreadID          *string
	RequesterMemberID *string
	TopicID           *string
	OperationID       *string
	DeviceID          *string
	WorkingDirectory  *string
	Manifest          map[string]any
	ExecutionConfig   map[string]any
	Wake              map[string]any
	Ask               map[string]any
}

// QueryChannelJobsParams configures QueryJobs.
type QueryChannelJobsParams struct {
	ChannelID         string
	Status            *string
	MemberID          *string
	RequesterMemberID *string
	Current           int
	PageSize          int
}

// QueryChannelJobsResult is a paginated job list.
type QueryChannelJobsResult struct {
	Items []*ChannelJobRecord
	Total int64
}

// ChannelJobStatusUpdate is the payload for UpdateJobStatus. Nil pointer
// fields leave the corresponding column unchanged; a pointer to "" clears it
// to NULL.
type ChannelJobStatusUpdate struct {
	Status        string
	BlockedReason *string
	BlockedCode   *string
}

// ChannelJobRecord mirrors one row of public.channel_jobs.
type ChannelJobRecord struct {
	ID                 string
	ChannelID          string
	MemberID           string
	MessageID          string
	ThreadID           *string
	RequesterMemberID  string
	DeliveryKey        string
	Status             string
	BlockedReason      *string
	BlockedCode        *string
	ClaimedAt          *time.Time
	TopicID            *string
	OperationID        *string
	Manifest           map[string]any
	ExecutionConfig    map[string]any
	DeviceID           *string
	WorkingDirectory   *string
	AcceptedAt         *time.Time
	LeaseOwner         *string
	LeaseExpiresAt     *time.Time
	WriterHeld         bool
	IsolatedAt         *time.Time
	Draft              *string
	PublicationRevoked bool
	PublishedMessageID *string
	Wake               map[string]any
	Ask                map[string]any
	Version            int64
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// AppendChannelAuditInput is the writable payload for AppendAudit.
type AppendChannelAuditInput struct {
	ChannelID string
	Event     string
	TargetID  string
	Details   map[string]any
}

// QueryChannelAuditParams configures QueryAudit.
type QueryChannelAuditParams struct {
	ChannelID string
	Event     *string
	TargetID  *string
	Current   int
	PageSize  int
}

// QueryChannelAuditResult is a paginated audit list.
type QueryChannelAuditResult struct {
	Items []*ChannelAuditRecord
	Total int64
}

// ChannelAuditRecord mirrors one row of public.channel_audit.
type ChannelAuditRecord struct {
	ID        string
	ChannelID string
	Event     string
	TargetID  string
	Details   map[string]any
	CreatedAt time.Time
}

const channelSectionColumns = `id::text, user_id, workspace_id, name, sort,
	collapsed, created_at, updated_at`

const channelMessageFileColumns = `cmf.id::text, cmf.message_id::text,
	cmf.file_id, cmf.sort_order, f.name, f.file_type, f.size, f.url, f.metadata`

const channelMemberGrantColumns = `id::text, channel_id, member_id::text,
	device_owner_id, device_id, working_directory, requested_by_member_id::text,
	status, decided_at, revoked_at, revoke_reason, metadata, created_at, updated_at`

const channelAgentGrantColumns = `id::text, channel_id, member_id::text,
	owner_id, grantee_member_id::text, thread_id, requested_by_member_id::text,
	status, decided_at, revoked_at, revoke_reason, metadata, created_at, updated_at`

const channelCredentialGrantColumns = `id::text, grantor_id, workspace_id,
	agent_id, key, credential_id, scope, channel_id, thread_id,
	source_message_id::text, requester_id, continue_message_id::text,
	expires_at, revoked_at, revoke_reason, last_used_at, last_used_by,
	last_operation_id, use_count, created_at, updated_at`

const channelJobColumns = `id::text, channel_id, member_id::text,
	message_id::text, thread_id, requester_member_id::text, delivery_key,
	status, blocked_reason, blocked_code, claimed_at, topic_id,
	operation_id, manifest, execution_config, device_id, working_directory,
	accepted_at, lease_owner, lease_expires_at, writer_held, isolated_at,
	draft, publication_revoked, published_message_id::text, wake, ask,
	version, created_at, updated_at`

const channelAuditColumns = `id::text, channel_id, event, target_id, details,
	created_at`

func scanChannelSection(row rowScanner) (*ChannelSectionRecord, error) {
	var (
		rec         ChannelSectionRecord
		workspaceID sql.NullString
		sort        sql.NullInt64
	)
	if err := row.Scan(&rec.ID, &rec.UserID, &workspaceID, &rec.Name, &sort,
		&rec.Collapsed, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Sort = nullableIntValue(sort)
	return &rec, nil
}

func scanChannelMessageFile(row rowScanner) (*ChannelMessageFileRecord, error) {
	var (
		rec         ChannelMessageFileRecord
		metadataRaw []byte
	)
	if err := row.Scan(&rec.ID, &rec.MessageID, &rec.FileID, &rec.SortOrder,
		&rec.FileName, &rec.FileType, &rec.FileSize, &rec.FileURL, &metadataRaw); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.FileMetadata = metadata
	return &rec, nil
}

func scanChannelMemberGrant(row rowScanner) (*ChannelMemberGrantRecord, error) {
	var (
		rec                  ChannelMemberGrantRecord
		decidedAt, revokedAt sql.NullTime
		revokeReason         sql.NullString
		metadataRaw          []byte
	)
	if err := row.Scan(&rec.ID, &rec.ChannelID, &rec.MemberID, &rec.DeviceOwnerID,
		&rec.DeviceID, &rec.WorkingDirectory, &rec.RequestedByMemberID, &rec.Status,
		&decidedAt, &revokedAt, &revokeReason, &metadataRaw, &rec.CreatedAt,
		&rec.UpdatedAt); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.DecidedAt = nullableTime(decidedAt)
	rec.RevokedAt = nullableTime(revokedAt)
	rec.RevokeReason = nullableString(revokeReason)
	rec.Metadata = metadata
	return &rec, nil
}

func scanChannelAgentGrant(row rowScanner) (*ChannelAgentGrantRecord, error) {
	var (
		rec                              ChannelAgentGrantRecord
		granteeID, threadID, requestedBy sql.NullString
		decidedAt, revokedAt             sql.NullTime
		revokeReason                     sql.NullString
		metadataRaw                      []byte
	)
	if err := row.Scan(&rec.ID, &rec.ChannelID, &rec.MemberID, &rec.OwnerID,
		&granteeID, &threadID, &requestedBy, &rec.Status, &decidedAt, &revokedAt,
		&revokeReason, &metadataRaw, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.GranteeMemberID = nullableString(granteeID)
	rec.ThreadID = nullableString(threadID)
	rec.RequestedByMemberID = nullableString(requestedBy)
	rec.DecidedAt = nullableTime(decidedAt)
	rec.RevokedAt = nullableTime(revokedAt)
	rec.RevokeReason = nullableString(revokeReason)
	rec.Metadata = metadata
	return &rec, nil
}

func scanChannelCredentialGrant(row rowScanner) (*ChannelCredentialGrantRecord, error) {
	var (
		rec                              ChannelCredentialGrantRecord
		workspaceID, channelID, threadID sql.NullString
		sourceMessageID, requesterID     sql.NullString
		continueMessageID                sql.NullString
		expiresAt, revokedAt, lastUsedAt sql.NullTime
		revokeReason, lastUsedBy         sql.NullString
		lastOperationID                  sql.NullString
	)
	if err := row.Scan(&rec.ID, &rec.GrantorID, &workspaceID, &rec.AgentID,
		&rec.Key, &rec.CredentialID, &rec.Scope, &channelID, &threadID,
		&sourceMessageID, &requesterID, &continueMessageID, &expiresAt,
		&revokedAt, &revokeReason, &lastUsedAt, &lastUsedBy, &lastOperationID,
		&rec.UseCount, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ChannelID = nullableString(channelID)
	rec.ThreadID = nullableString(threadID)
	rec.SourceMessageID = nullableString(sourceMessageID)
	rec.RequesterID = nullableString(requesterID)
	rec.ContinueMessageID = nullableString(continueMessageID)
	rec.ExpiresAt = nullableTime(expiresAt)
	rec.RevokedAt = nullableTime(revokedAt)
	rec.RevokeReason = nullableString(revokeReason)
	rec.LastUsedAt = nullableTime(lastUsedAt)
	rec.LastUsedBy = nullableString(lastUsedBy)
	rec.LastOperationID = nullableString(lastOperationID)
	return &rec, nil
}

func scanChannelJob(row rowScanner) (*ChannelJobRecord, error) {
	var (
		rec                                        ChannelJobRecord
		threadID, blockedReason, blockedCode       sql.NullString
		claimedAt                                  sql.NullTime
		topicID, operationID, deviceID             sql.NullString
		workingDirectory                           sql.NullString
		acceptedAt, leaseExpiresAt, isolatedAt     sql.NullTime
		leaseOwner, draft                          sql.NullString
		publishedMessageID                         sql.NullString
		manifestRaw, executionRaw, wakeRaw, askRaw []byte
	)
	if err := row.Scan(&rec.ID, &rec.ChannelID, &rec.MemberID, &rec.MessageID,
		&threadID, &rec.RequesterMemberID, &rec.DeliveryKey, &rec.Status,
		&blockedReason, &blockedCode, &claimedAt, &topicID, &operationID,
		&manifestRaw, &executionRaw, &deviceID, &workingDirectory, &acceptedAt,
		&leaseOwner, &leaseExpiresAt, &rec.WriterHeld, &isolatedAt, &draft,
		&rec.PublicationRevoked, &publishedMessageID, &wakeRaw, &askRaw,
		&rec.Version, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	manifest, err := decodeJSONObject(manifestRaw)
	if err != nil {
		return nil, err
	}
	execution, err := decodeJSONObject(executionRaw)
	if err != nil {
		return nil, err
	}
	wake, err := decodeJSONObject(wakeRaw)
	if err != nil {
		return nil, err
	}
	ask, err := decodeJSONObject(askRaw)
	if err != nil {
		return nil, err
	}
	rec.ThreadID = nullableString(threadID)
	rec.BlockedReason = nullableString(blockedReason)
	rec.BlockedCode = nullableString(blockedCode)
	rec.ClaimedAt = nullableTime(claimedAt)
	rec.TopicID = nullableString(topicID)
	rec.OperationID = nullableString(operationID)
	rec.Manifest = manifest
	rec.ExecutionConfig = execution
	rec.DeviceID = nullableString(deviceID)
	rec.WorkingDirectory = nullableString(workingDirectory)
	rec.AcceptedAt = nullableTime(acceptedAt)
	rec.LeaseOwner = nullableString(leaseOwner)
	rec.LeaseExpiresAt = nullableTime(leaseExpiresAt)
	rec.IsolatedAt = nullableTime(isolatedAt)
	rec.Draft = nullableString(draft)
	rec.PublishedMessageID = nullableString(publishedMessageID)
	rec.Wake = wake
	rec.Ask = ask
	return &rec, nil
}

func scanChannelAudit(row rowScanner) (*ChannelAuditRecord, error) {
	var (
		rec        ChannelAuditRecord
		detailsRaw []byte
	)
	if err := row.Scan(&rec.ID, &rec.ChannelID, &rec.Event, &rec.TargetID,
		&detailsRaw, &rec.CreatedAt); err != nil {
		return nil, err
	}
	details, err := decodeJSONObject(detailsRaw)
	if err != nil {
		return nil, err
	}
	rec.Details = details
	return &rec, nil
}
