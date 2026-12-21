package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *ChannelStore) channelJobByID(
	ctx context.Context,
	q dbTX,
	op, channelID, jobID string,
) (*ChannelJobRecord, error) {
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	idExpr := b.add(jobID)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_jobs WHERE channel_id = %s AND id::text = %s LIMIT 1`,
		channelJobColumns, channelExpr, idExpr,
	)
	rec, err := scanChannelJob(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) canManageJob(
	ctx context.Context,
	q dbTX,
	op, channelID, requesterMemberID string,
	callerMember *ChannelMemberRecord,
) error {
	role := ""
	if callerMember != nil && callerMember.Role != nil {
		role = *callerMember.Role
	}
	if core.CanManageChannel(role) {
		return nil
	}
	requester, err := s.channelMemberByID(ctx, q, op, channelID, requesterMemberID)
	if err != nil {
		return err
	}
	if requester == nil {
		return channelNotFoundError(op, ErrChannelJobNotFound, "requester member is missing")
	}
	if requester.UserID != nil && *requester.UserID == s.userID {
		return nil
	}
	return channelForbiddenError(op, "only the requester or a channel owner/admin may manage this job")
}

// CreateJob inserts one queued delivery job for a message and an Agent member
// without executing it. The delivery pair (message_id, member_id) and
// operation_id are unique; the job version tracks the bumped channel version.
func (s *ChannelStore) CreateJob(
	ctx context.Context,
	input CreateChannelJobInput,
) (*ChannelJobRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel job", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel job"); err != nil {
		return nil, err
	}
	channelID := strings.TrimSpace(input.ChannelID)
	memberID := strings.TrimSpace(input.MemberID)
	messageID := strings.TrimSpace(input.MessageID)
	if channelID == "" || memberID == "" || messageID == "" {
		return nil, invalidInputError("create channel job", "channel id, member id and message id are required")
	}
	threadID := normalizeChannelRef(input.ThreadID)
	requesterID := normalizeChannelRef(input.RequesterMemberID)
	topicID := normalizeChannelRef(input.TopicID)
	operationID := normalizeChannelRef(input.OperationID)
	deviceID := normalizeChannelRef(input.DeviceID)
	workingDirectory := normalizeChannelRef(input.WorkingDirectory)
	if deviceID != nil && len(*deviceID) > 64 {
		return nil, invalidInputError("create channel job", "device id exceeds 64 characters")
	}
	if workingDirectory != nil {
		normalized := normalizeWorkingDirectory(*workingDirectory)
		if normalized == "" {
			workingDirectory = nil
		} else {
			workingDirectory = &normalized
		}
	}
	manifestArg, err := encodeJSONObjectArg(input.Manifest)
	if err != nil {
		return nil, invalidInputError("create channel job", err.Error())
	}
	executionArg, err := encodeJSONObjectArg(input.ExecutionConfig)
	if err != nil {
		return nil, invalidInputError("create channel job", err.Error())
	}
	wakeArg, err := encodeJSONObjectArg(input.Wake)
	if err != nil {
		return nil, invalidInputError("create channel job", err.Error())
	}
	askArg, err := encodeJSONObjectArg(input.Ask)
	if err != nil {
		return nil, invalidInputError("create channel job", err.Error())
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel job transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "create channel job", channelID)
	if err != nil {
		return nil, err
	}
	target, err := s.channelMemberByID(ctx, tx, "create channel job", channelID, memberID)
	if err != nil {
		return nil, err
	}
	if target == nil || target.ActorType != "agent" {
		return nil, referenceError("create channel job", "target agent member is missing or belongs to another channel")
	}
	if requesterID == nil {
		requesterID = &callerMember.ID
	}
	requester, err := s.channelMemberByID(ctx, tx, "create channel job", channelID, *requesterID)
	if err != nil {
		return nil, err
	}
	if requester == nil {
		return nil, referenceError("create channel job", "requester member is missing or belongs to another channel")
	}
	if *requesterID != callerMember.ID {
		role := ""
		if callerMember.Role != nil {
			role = *callerMember.Role
		}
		if !core.CanManageChannel(role) {
			return nil, channelForbiddenError("create channel job", "only a channel owner/admin may create a job for another requester")
		}
	}
	message, err := s.channelMessageByID(ctx, tx, "create channel job", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, channelNotFoundError("create channel job", ErrChannelMessageNotFound, "channel message is missing")
	}
	if threadID != nil {
		thread, threadErr := s.channelThreadByID(ctx, tx, "create channel job", channelID, *threadID, false)
		if threadErr != nil {
			return nil, threadErr
		}
		if thread == nil {
			return nil, referenceError("create channel job", "thread reference is missing or belongs to another channel")
		}
	}
	if input.RequesterMemberID != nil && strings.TrimSpace(*input.RequesterMemberID) == "" {
		// Explicit empty requester means caller member.
		requesterID = &callerMember.ID
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "create channel job", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_jobs (
			channel_id, member_id, message_id, thread_id, requester_member_id,
			delivery_key, status, topic_id, operation_id, manifest,
			execution_config, device_id, working_directory, wake, ask,
			version, created_at, updated_at
		) VALUES (
			$1, $2::uuid, $3::uuid, $4, $5::uuid,
			'initial', 'queued', $6, $7, $8::jsonb,
			$9::jsonb, $10, $11, $12::jsonb, $13::jsonb,
			$14, $15, $15
		) RETURNING %s`, channelJobColumns),
		channelID, target.ID, messageID, nullableStringArg(threadID),
		requester.ID, nullableStringArg(topicID), nullableStringArg(operationID),
		manifestArg, executionArg, nullableStringArg(deviceID),
		nullableStringArg(workingDirectory), wakeArg, askArg, version, now,
	)
	rec, err := scanChannelJob(row)
	if err != nil {
		return nil, mapDBError("create channel job", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel job", ctx, err)
	}
	return rec, nil
}

// FindJob returns one job of a visible channel or (nil, nil).
func (s *ChannelStore) FindJob(ctx context.Context, channelID, jobID string) (*ChannelJobRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel job", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	jobID = strings.TrimSpace(jobID)
	if channelID == "" || jobID == "" {
		return nil, nil
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "find channel job", channelID); err != nil {
		return nil, err
	}
	return s.channelJobByID(ctx, s.db, "find channel job", channelID, jobID)
}

// QueryJobs lists jobs of a visible channel newest-first with optional
// status/member/requester filters and pagination.
func (s *ChannelStore) QueryJobs(
	ctx context.Context,
	params QueryChannelJobsParams,
) (QueryChannelJobsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelJobsResult{}, ErrNilDB
	}
	if err := contextError("query channel jobs", ctx); err != nil {
		return QueryChannelJobsResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelJobsResult{}, invalidInputError("query channel jobs", "channel id is required")
	}
	if params.Status != nil && !core.IsValidChannelJobStatus(*params.Status) {
		return QueryChannelJobsResult{}, invalidInputError("query channel jobs", "job status is not known")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelJobsResult{}, invalidInputError("query channel jobs", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelJobsResult{}, invalidInputError("query channel jobs", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel jobs", channelID); err != nil {
		return QueryChannelJobsResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID)}
	if params.Status != nil {
		conditions = append(conditions, "status = "+b.add(*params.Status))
	}
	if params.MemberID != nil && strings.TrimSpace(*params.MemberID) != "" {
		conditions = append(conditions, "member_id::text = "+b.add(strings.TrimSpace(*params.MemberID)))
	}
	if params.RequesterMemberID != nil && strings.TrimSpace(*params.RequesterMemberID) != "" {
		conditions = append(conditions, "requester_member_id::text = "+b.add(strings.TrimSpace(*params.RequesterMemberID)))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_jobs WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelJobsResult{}, mapDBError("count channel jobs", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_jobs WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelJobColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelJobsResult{}, mapDBError("query channel jobs", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelJobRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelJob(rows)
		if scanErr != nil {
			return QueryChannelJobsResult{}, mapDBError("scan channel job row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelJobsResult{}, mapDBError("iterate channel job rows", ctx, err)
	}
	return QueryChannelJobsResult{Items: items, Total: total}, nil
}

// UpdateJobStatus advances a non-terminal job status (queued -> running/
// failed/cancelled/merged; running -> completed/failed/cancelled/silent) and
// optionally updates blocked metadata. Terminal jobs reject transitions.
func (s *ChannelStore) UpdateJobStatus(
	ctx context.Context,
	channelID, jobID string,
	patch ChannelJobStatusUpdate,
) (*ChannelJobRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update channel job status", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "update channel job status"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	jobID = strings.TrimSpace(jobID)
	if channelID == "" || jobID == "" {
		return nil, invalidInputError("update channel job status", "channel id and job id are required")
	}
	if !core.IsValidChannelJobStatus(patch.Status) {
		return nil, invalidInputError("update channel job status", "job status is not known")
	}
	var blockedReason *string
	if patch.BlockedReason != nil {
		trimmed := strings.TrimSpace(*patch.BlockedReason)
		if trimmed != "" {
			blockedReason = &trimmed
		}
	}
	var blockedCode *string
	if patch.BlockedCode != nil {
		trimmed := strings.TrimSpace(*patch.BlockedCode)
		if trimmed != "" {
			if !core.IsValidChannelJobBlockCode(trimmed) {
				return nil, invalidInputError("update channel job status", "job block code is not known")
			}
			blockedCode = &trimmed
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update channel job status transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "update channel job status", channelID)
	if err != nil {
		return nil, err
	}
	target, err := s.channelJobByID(ctx, tx, "update channel job status", channelID, jobID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if err := s.canManageJob(ctx, tx, "update channel job status", channelID, target.RequesterMemberID, callerMember); err != nil {
		return nil, err
	}
	if core.IsChannelJobTerminal(target.Status) {
		return nil, channelStateError("update channel job status", ErrChannelJobTerminal, "channel job is in a terminal status")
	}
	if patch.Status != target.Status && !core.CanTransitionChannelJobStatus(target.Status, patch.Status) {
		return nil, channelStateError("update channel job status", ErrInvalidInput, "channel job status transition is not allowed")
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "update channel job status", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	b := &queryBuilder{}
	sets := []string{
		"status = " + b.add(patch.Status),
		"version = " + b.add(version),
		"updated_at = " + b.add(now),
	}
	if patch.BlockedReason != nil {
		sets = append(sets, "blocked_reason = "+b.add(nullableStringArg(blockedReason)))
	}
	if patch.BlockedCode != nil {
		sets = append(sets, "blocked_code = "+b.add(nullableStringArg(blockedCode)))
	}
	if patch.Status == string(core.ChannelJobStatusRunning) && target.ClaimedAt == nil {
		sets = append(sets, "claimed_at = "+b.add(now))
	}
	if patch.Status == string(core.ChannelJobStatusCancelled) || patch.Status == string(core.ChannelJobStatusFailed) {
		sets = append(sets, "publication_revoked = true")
	}
	idExpr := b.add(channelID)
	jobExpr := b.add(jobID)
	query := fmt.Sprintf(`
		UPDATE channel_jobs SET %s
		WHERE channel_id = %s AND id::text = %s
		RETURNING %s`,
		strings.Join(sets, ", "), idExpr, jobExpr, channelJobColumns,
	)
	updated, err := scanChannelJob(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError("update channel job status", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update channel job status", ctx, err)
	}
	return updated, nil
}

// CancelJob cancels a queued or running job and revokes publication. Requires
// the requester member's user or a channel owner/admin. Cancelling an already
// cancelled job returns it unchanged; other terminal jobs return
// ErrChannelJobTerminal.
func (s *ChannelStore) CancelJob(ctx context.Context, channelID, jobID string) (*ChannelJobRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("cancel channel job", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "cancel channel job"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	jobID = strings.TrimSpace(jobID)
	if channelID == "" || jobID == "" {
		return nil, invalidInputError("cancel channel job", "channel id and job id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin cancel channel job transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "cancel channel job", channelID)
	if err != nil {
		return nil, err
	}
	target, err := s.channelJobByID(ctx, tx, "cancel channel job", channelID, jobID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if err := s.canManageJob(ctx, tx, "cancel channel job", channelID, target.RequesterMemberID, callerMember); err != nil {
		return nil, err
	}
	if target.Status == string(core.ChannelJobStatusCancelled) {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit cancel channel job", ctx, err)
		}
		return target, nil
	}
	if core.IsChannelJobTerminal(target.Status) {
		return nil, channelStateError("cancel channel job", ErrChannelJobTerminal, "channel job is in a terminal status")
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "cancel channel job", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	updated, err := scanChannelJob(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_jobs
		SET status = 'cancelled', publication_revoked = true,
			version = $3, updated_at = $4
		WHERE channel_id = $1 AND id::text = $2
		RETURNING %s`, channelJobColumns),
		channelID, jobID, version, now,
	))
	if err != nil {
		return nil, mapDBError("cancel channel job", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit cancel channel job", ctx, err)
	}
	return updated, nil
}
