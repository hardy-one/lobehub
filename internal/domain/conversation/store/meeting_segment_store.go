package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *MeetingStore) touchMeetingTx(ctx context.Context, tx dbTX, op, meetingID string, now time.Time) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE meetings SET updated_at = $2 WHERE meetings.id = $1::uuid`,
		meetingID, now,
	); err != nil {
		return mapDBError(op+" touch meeting", ctx, err)
	}
	return nil
}

// CreateMeetingSegment inserts one transcript segment.
func (s *MeetingStore) CreateMeetingSegment(
	ctx context.Context,
	input CreateMeetingSegmentInput,
) (*MeetingSegmentRecord, error) {
	op := "create meeting segment"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if err := core.ValidateMeetingSegmentFields(input.Source, input.Seq, input.StartMs, input.EndMs, input.Text); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	id := normalizeID(input.ID)
	if id != "" && !isValidUUIDString(id) {
		return nil, invalidInputError(op, "segment id must be a uuid")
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
	speakerID, err := s.resolveSpeakerRef(ctx, tx, op, meeting.ID, input.SpeakerID, input.SpeakerLabel, now)
	if err != nil {
		return nil, err
	}
	rec, err := scanMeetingSegment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO meeting_segments (
			id, meeting_id, speaker_id, source, seq, start_ms, end_ms, text,
			accessed_at, created_at, updated_at
		) VALUES (
			COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2::uuid, $3::uuid,
			$4, $5, $6, $7, $8, $9, $9, $9
		) RETURNING %s`, meetingSegmentColumns),
		id, meeting.ID, nullableStringArg(speakerID), input.Source, input.Seq,
		input.StartMs, input.EndMs, input.Text, now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := s.touchMeetingTx(ctx, tx, op, meeting.ID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}

// AppendMeetingSegments inserts or replaces transcript segments keyed by
// (source, seq), creating speakers on first use of a label.
func (s *MeetingStore) AppendMeetingSegments(
	ctx context.Context,
	meetingID string,
	segments []AppendMeetingSegmentInput,
) ([]*MeetingSegmentRecord, error) {
	op := "append meeting segments"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(segments) > core.MaxMeetingSegmentsPerAppend {
		return nil, invalidInputError(op, fmt.Sprintf("at most %d segments are allowed per call", core.MaxMeetingSegmentsPerAppend))
	}
	for _, seg := range segments {
		if err := core.ValidateMeetingSegmentFields(seg.Source, seg.Seq, seg.StartMs, seg.EndMs, seg.Text); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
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
	if len(segments) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op+" commit", ctx, err)
		}
		return []*MeetingSegmentRecord{}, nil
	}
	now := s.now()
	byKey, err := s.upsertMeetingSegmentsTx(ctx, tx, op, meeting.ID, segments, now)
	if err != nil {
		return nil, err
	}
	if err := s.touchMeetingTx(ctx, tx, op, meeting.ID, now); err != nil {
		return nil, err
	}
	items := make([]*MeetingSegmentRecord, len(segments))
	for i, seg := range segments {
		key := segmentKey(seg.Source, seg.Seq)
		rec := byKey[key]
		if rec == nil {
			return nil, mapDBError(op+" resolve stored segment", ctx, fmt.Errorf("stored segment missing for %s", key))
		}
		items[i] = rec
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return items, nil
}

func segmentKey(source string, seq int) string {
	return fmt.Sprintf("%s:%d", source, seq)
}

// upsertMeetingSegmentsTx upserts the batch deduplicated by (source, seq), last
// copy wins (baseline appendSegments behavior), and returns stored rows by key.
func (s *MeetingStore) upsertMeetingSegmentsTx(
	ctx context.Context,
	tx dbTX,
	op, meetingID string,
	segments []AppendMeetingSegmentInput,
	now time.Time,
) (map[string]*MeetingSegmentRecord, error) {
	deduped := make([]AppendMeetingSegmentInput, 0, len(segments))
	indexByKey := make(map[string]int, len(segments))
	for _, seg := range segments {
		if err := core.ValidateMeetingSegmentFields(seg.Source, seg.Seq, seg.StartMs, seg.EndMs, seg.Text); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		key := segmentKey(seg.Source, seg.Seq)
		if idx, ok := indexByKey[key]; ok {
			deduped[idx] = seg
			continue
		}
		indexByKey[key] = len(deduped)
		deduped = append(deduped, seg)
	}
	byKey := make(map[string]*MeetingSegmentRecord, len(deduped))
	for _, seg := range deduped {
		speakerID, err := s.resolveSpeakerRef(ctx, tx, op, meetingID, seg.SpeakerID, seg.SpeakerLabel, now)
		if err != nil {
			return nil, err
		}
		rec, err := scanMeetingSegment(tx.QueryRowContext(ctx, fmt.Sprintf(`
			INSERT INTO meeting_segments (
				meeting_id, speaker_id, source, seq, start_ms, end_ms, text,
				accessed_at, created_at, updated_at
			) VALUES (
				$1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $8, $8
			)
			ON CONFLICT (meeting_id, source, seq) DO UPDATE SET
				speaker_id = EXCLUDED.speaker_id,
				start_ms = EXCLUDED.start_ms,
				end_ms = EXCLUDED.end_ms,
				text = EXCLUDED.text,
				updated_at = EXCLUDED.updated_at
			RETURNING %s`, meetingSegmentColumns),
			meetingID, nullableStringArg(speakerID), seg.Source, seg.Seq,
			seg.StartMs, seg.EndMs, seg.Text, now,
		))
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		byKey[segmentKey(seg.Source, seg.Seq)] = rec
	}
	return byKey, nil
}

// FindMeetingSegment returns one segment reached through a readable meeting.
func (s *MeetingStore) FindMeetingSegment(
	ctx context.Context,
	meetingID, segmentID string,
) (*MeetingSegmentRecord, error) {
	op := "find meeting segment"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meetingID = normalizeID(meetingID)
	segmentID = normalizeID(segmentID)
	if meetingID == "" || segmentID == "" || !isValidUUIDString(meetingID) || !isValidUUIDString(segmentID) {
		return nil, nil
	}
	b := &queryBuilder{}
	segmentExpr := b.add(segmentID)
	meetingExpr := b.add(meetingID)
	scope := s.readableScopeSQL(b)
	rec, err := scanMeetingSegment(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_segments
		 WHERE meeting_segments.id = %s::uuid AND meeting_segments.meeting_id = %s::uuid
		   AND EXISTS (SELECT 1 FROM meetings WHERE meetings.id = meeting_segments.meeting_id AND %s)
		 LIMIT 1`,
		meetingSegmentColumns, segmentExpr, meetingExpr, scope,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// QueryMeetingSegments lists segments of a readable meeting ordered by start_ms
// then seq.
func (s *MeetingStore) QueryMeetingSegments(
	ctx context.Context,
	params QueryMeetingSegmentsParams,
) (QueryMeetingSegmentsResult, error) {
	op := "query meeting segments"
	if err := s.ready(op); err != nil {
		return QueryMeetingSegmentsResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return QueryMeetingSegmentsResult{}, err
	}
	limit, offset, err := normalizeMeetingPagination(op, params.Limit, MaxSegmentPageSize, DefaultSegmentPageSize, params.Offset)
	if err != nil {
		return QueryMeetingSegmentsResult{}, err
	}
	source, err := normalizeEnumFilter(op, "source", params.Source, core.IsValidMeetingSegmentSource)
	if err != nil {
		return QueryMeetingSegmentsResult{}, err
	}
	var speakerID *string
	if params.SpeakerID != nil {
		trimmed := normalizeID(*params.SpeakerID)
		if trimmed == "" || !isValidUUIDString(trimmed) {
			return QueryMeetingSegmentsResult{}, invalidInputError(op, "speakerId must be a uuid")
		}
		speakerID = &trimmed
	}
	if err := s.requireVisibleMeeting(ctx, s.db, op, params.MeetingID); err != nil {
		return QueryMeetingSegmentsResult{}, err
	}
	meetingID := normalizeID(params.MeetingID)
	b := &queryBuilder{}
	conditions := []string{"meeting_id = " + b.add(meetingID) + "::uuid"}
	if source != nil {
		conditions = append(conditions, "source = "+b.add(*source))
	}
	if speakerID != nil {
		conditions = append(conditions, "speaker_id = "+b.add(*speakerID)+"::uuid")
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM meeting_segments WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryMeetingSegmentsResult{}, mapDBError(op+" count", ctx, err)
	}
	limitExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(limit)
	offsetExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_segments WHERE %s
		 ORDER BY start_ms ASC, seq ASC, id ASC LIMIT %s OFFSET %s`,
		meetingSegmentColumns, where, limitExpr, offsetExpr,
	), b.args...)
	if err != nil {
		return QueryMeetingSegmentsResult{}, mapDBError(op, ctx, err)
	}
	items, err := scanMeetingSegments(rows)
	if err != nil {
		return QueryMeetingSegmentsResult{}, mapDBError(op+" scan rows", ctx, err)
	}
	return QueryMeetingSegmentsResult{Items: items, Total: total}, nil
}

// UpdateMeetingSegment patches speaker, timing or text on one segment.
func (s *MeetingStore) UpdateMeetingSegment(
	ctx context.Context,
	meetingID, segmentID string,
	patch MeetingSegmentUpdate,
) (*MeetingSegmentRecord, error) {
	op := "update meeting segment"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meetingID = normalizeID(meetingID)
	segmentID = normalizeID(segmentID)
	if meetingID == "" || segmentID == "" || !isValidUUIDString(meetingID) || !isValidUUIDString(segmentID) {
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
	existing, err := scanMeetingSegment(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_segments
		 WHERE meeting_segments.id = $1::uuid AND meeting_segments.meeting_id = $2::uuid
		 FOR UPDATE`, meetingSegmentColumns),
		segmentID, meeting.ID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" lock segment", ctx, err)
	}
	now := s.now()
	speakerID := existing.SpeakerID
	if patch.SpeakerID.Set {
		if patch.SpeakerID.Value == nil {
			speakerID = nil
		} else {
			resolved, resolveErr := s.resolveSpeakerRef(ctx, tx, op, meeting.ID, patch.SpeakerID.Value, nil, now)
			if resolveErr != nil {
				return nil, resolveErr
			}
			speakerID = resolved
		}
	}
	startMs := existing.StartMs
	if patch.StartMs.Set {
		startMs = patch.StartMs.Value
	}
	endMs := existing.EndMs
	if patch.EndMs.Set {
		endMs = patch.EndMs.Value
	}
	text := existing.Text
	if patch.Text.Set {
		text = patch.Text.Value
	}
	if err := core.ValidateMeetingSegmentFields(existing.Source, existing.Seq, startMs, endMs, text); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	rec, err := scanMeetingSegment(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE meeting_segments
		 SET speaker_id = $3::uuid, start_ms = $4, end_ms = $5, text = $6, updated_at = $7
		 WHERE meeting_segments.id = $1::uuid AND meeting_segments.meeting_id = $2::uuid
		 RETURNING %s`, meetingSegmentColumns),
		segmentID, meeting.ID, nullableStringArg(speakerID), startMs, endMs, text, now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := s.touchMeetingTx(ctx, tx, op, meeting.ID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}

// DeleteMeetingSegment deletes one segment.
func (s *MeetingStore) DeleteMeetingSegment(
	ctx context.Context,
	meetingID, segmentID string,
) (*MeetingSegmentRecord, error) {
	op := "delete meeting segment"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meetingID = normalizeID(meetingID)
	segmentID = normalizeID(segmentID)
	if meetingID == "" || segmentID == "" || !isValidUUIDString(meetingID) || !isValidUUIDString(segmentID) {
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
	now := s.now()
	rec, err := scanMeetingSegment(tx.QueryRowContext(ctx, fmt.Sprintf(
		`DELETE FROM meeting_segments
		 WHERE meeting_segments.id = $1::uuid AND meeting_segments.meeting_id = $2::uuid
		 RETURNING %s`, meetingSegmentColumns),
		segmentID, meeting.ID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := s.touchMeetingTx(ctx, tx, op, meeting.ID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return rec, nil
}
