package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// CreateMeetingSpeaker inserts one speaker for a creator-owned meeting.
func (s *MeetingStore) CreateMeetingSpeaker(
	ctx context.Context,
	input CreateMeetingSpeakerInput,
) (*MeetingSpeakerRecord, error) {
	op := "create meeting speaker"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	label, err := core.ValidateMeetingSpeakerLabel(input.Label)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	displayName, err := core.ValidateMeetingSpeakerDisplayName(input.DisplayName)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, input.MeetingID)
	if err != nil {
		return nil, err
	}
	if meeting == nil {
		return nil, nil
	}
	now := s.now()
	rec, err := scanMeetingSpeaker(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO meeting_speakers (
			meeting_id, label, display_name, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2, $3, $4, $4, $4)
		RETURNING %s`, meetingSpeakerColumns),
		meeting.ID, label, nullableStringArg(displayName), now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}

// FindMeetingSpeaker returns one speaker reached through a readable meeting.
func (s *MeetingStore) FindMeetingSpeaker(
	ctx context.Context,
	meetingID, speakerID string,
) (*MeetingSpeakerRecord, error) {
	op := "find meeting speaker"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meetingID = normalizeID(meetingID)
	speakerID = normalizeID(speakerID)
	if meetingID == "" || speakerID == "" || !isValidUUIDString(meetingID) || !isValidUUIDString(speakerID) {
		return nil, nil
	}
	b := &queryBuilder{}
	speakerExpr := b.add(speakerID)
	meetingExpr := b.add(meetingID)
	scope := s.readableScopeSQL(b)
	rec, err := scanMeetingSpeaker(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_speakers
		 WHERE meeting_speakers.id = %s::uuid AND meeting_speakers.meeting_id = %s::uuid
		   AND EXISTS (SELECT 1 FROM meetings WHERE meetings.id = meeting_speakers.meeting_id AND %s)
		 LIMIT 1`,
		meetingSpeakerColumns, speakerExpr, meetingExpr, scope,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// QueryMeetingSpeakers lists speakers of a readable meeting ordered by
// created_at then label.
func (s *MeetingStore) QueryMeetingSpeakers(
	ctx context.Context,
	params QueryMeetingSpeakersParams,
) (QueryMeetingSpeakersResult, error) {
	op := "query meeting speakers"
	if err := s.ready(op); err != nil {
		return QueryMeetingSpeakersResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return QueryMeetingSpeakersResult{}, err
	}
	limit, offset, err := normalizeMeetingPagination(op, params.Limit, MaxSpeakerPageSize, DefaultSpeakerPageSize, params.Offset)
	if err != nil {
		return QueryMeetingSpeakersResult{}, err
	}
	if err := s.requireVisibleMeeting(ctx, s.db, op, params.MeetingID); err != nil {
		return QueryMeetingSpeakersResult{}, err
	}
	meetingID := normalizeID(params.MeetingID)
	b := &queryBuilder{}
	meetingExpr := b.add(meetingID)
	where := fmt.Sprintf("meeting_id = %s::uuid", meetingExpr)
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM meeting_speakers WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryMeetingSpeakersResult{}, mapDBError(op+" count", ctx, err)
	}
	limitExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(limit)
	offsetExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_speakers WHERE %s
		 ORDER BY created_at ASC, label ASC, id ASC LIMIT %s OFFSET %s`,
		meetingSpeakerColumns, where, limitExpr, offsetExpr,
	), b.args...)
	if err != nil {
		return QueryMeetingSpeakersResult{}, mapDBError(op, ctx, err)
	}
	items, err := scanMeetingSpeakers(rows)
	if err != nil {
		return QueryMeetingSpeakersResult{}, mapDBError(op+" scan rows", ctx, err)
	}
	return QueryMeetingSpeakersResult{Items: items, Total: total}, nil
}

// UpdateMeetingSpeaker patches label and/or display_name on one speaker.
func (s *MeetingStore) UpdateMeetingSpeaker(
	ctx context.Context,
	meetingID, speakerID string,
	patch MeetingSpeakerUpdate,
) (*MeetingSpeakerRecord, error) {
	op := "update meeting speaker"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	var labelValue *string
	if patch.Label.Set {
		label, err := core.ValidateMeetingSpeakerLabel(patch.Label.Value)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		labelValue = &label
	}
	var displayNameValue *string
	if patch.DisplayName.Set {
		displayName, err := core.ValidateMeetingSpeakerDisplayName(patch.DisplayName.Value)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		displayNameValue = displayName
	}
	meetingID = normalizeID(meetingID)
	speakerID = normalizeID(speakerID)
	if meetingID == "" || speakerID == "" || !isValidUUIDString(meetingID) || !isValidUUIDString(speakerID) {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, meetingID)
	if err != nil {
		return nil, err
	}
	if meeting == nil {
		return nil, nil
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 3)
	if labelValue != nil {
		sets = append(sets, "label = "+b.add(*labelValue))
	}
	if patch.DisplayName.Set {
		sets = append(sets, "display_name = "+b.add(nullableStringArg(displayNameValue)))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	speakerExpr := b.add(speakerID)
	meetingExpr := b.add(meeting.ID)
	rec, err := scanMeetingSpeaker(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE meeting_speakers SET %s
		 WHERE meeting_speakers.id = %s::uuid AND meeting_speakers.meeting_id = %s::uuid
		 RETURNING %s`,
		strings.Join(sets, ", "), speakerExpr, meetingExpr, meetingSpeakerColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}

// DeleteMeetingSpeaker deletes one speaker; meeting_segments.speaker_id is
// cleared by the foreign key.
func (s *MeetingStore) DeleteMeetingSpeaker(
	ctx context.Context,
	meetingID, speakerID string,
) (*MeetingSpeakerRecord, error) {
	op := "delete meeting speaker"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meetingID = normalizeID(meetingID)
	speakerID = normalizeID(speakerID)
	if meetingID == "" || speakerID == "" || !isValidUUIDString(meetingID) || !isValidUUIDString(speakerID) {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, meetingID)
	if err != nil {
		return nil, err
	}
	if meeting == nil {
		return nil, nil
	}
	rec, err := scanMeetingSpeaker(tx.QueryRowContext(ctx, fmt.Sprintf(
		`DELETE FROM meeting_speakers
		 WHERE meeting_speakers.id = $1::uuid AND meeting_speakers.meeting_id = $2::uuid
		 RETURNING %s`, meetingSpeakerColumns),
		speakerID, meeting.ID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}
