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

// CreateMeeting inserts one meeting in caller scope, starting in `recording`.
func (s *MeetingStore) CreateMeeting(
	ctx context.Context,
	input CreateMeetingInput,
) (*MeetingRecord, error) {
	op := "create meeting"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	title, err := core.ValidateMeetingTitle(input.Title)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if !core.IsValidMeetingPlatform(input.Platform) {
		return nil, invalidInputError(op, "platform must be web or desktop")
	}
	if !core.IsValidMeetingRealtimeProvider(input.RealtimeProvider) {
		return nil, invalidInputError(op, "realtime provider is not known")
	}
	if !core.IsValidMeetingRefineProvider(input.RefineProvider) {
		return nil, invalidInputError(op, "refine provider is not known")
	}
	language := string(core.MeetingLanguageAuto)
	if input.Language != nil {
		if !core.IsValidMeetingLanguage(*input.Language) {
			return nil, invalidInputError(op, "language is not known")
		}
		language = *input.Language
	}
	visibility := string(core.MeetingVisibilityPrivate)
	if input.Visibility != nil {
		if !core.IsValidMeetingVisibility(*input.Visibility) {
			return nil, invalidInputError(op, "visibility must be private or public")
		}
		visibility = *input.Visibility
	}
	id := normalizeID(input.ID)
	if id != "" && !isValidUUIDString(id) {
		return nil, invalidInputError(op, "meeting id must be a uuid")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}

	now := s.now()
	startedAt := now
	if input.StartedAt != nil {
		startedAt = *input.StartedAt
	}
	rec, err := scanMeeting(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO meetings (
			id, user_id, workspace_id, title, status, platform, realtime_provider,
			refine_provider, language, started_at, visibility, accessed_at,
			created_at, updated_at
		) VALUES (
			COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()),
			$2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12, $12
		) RETURNING %s`, meetingColumns),
		id, s.userID, nullableStringArg(s.workspaceIDOrNil()), title,
		string(core.MeetingStatusRecording), input.Platform, input.RealtimeProvider,
		input.RefineProvider, language, startedAt, visibility, now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// FindMeetingByID returns one readable meeting or (nil, nil).
func (s *MeetingStore) FindMeetingByID(ctx context.Context, id string) (*MeetingRecord, error) {
	op := "find meeting"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	return s.findMeetingByID(ctx, s.db, op, id)
}

// GetMeetingDetail returns a readable meeting with its speakers, one
// transcript source and its minutes.
func (s *MeetingStore) GetMeetingDetail(
	ctx context.Context,
	id string,
	source *string,
) (*MeetingDetailRecord, error) {
	op := "get meeting detail"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meeting, err := s.findMeetingByID(ctx, s.db, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	segmentSource := core.PreferredMeetingSegmentSource(meeting.Status)
	if source != nil {
		trimmed := strings.TrimSpace(*source)
		if !core.IsValidMeetingSegmentSource(trimmed) {
			return nil, invalidInputError(op, "source must be realtime or refine")
		}
		segmentSource = trimmed
	}

	speakerBuilder := &queryBuilder{}
	meetingExpr := speakerBuilder.add(meeting.ID)
	speakerRows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_speakers WHERE meeting_id = %s::uuid
		 ORDER BY created_at ASC, label ASC, id ASC`,
		meetingSpeakerColumns, meetingExpr,
	), speakerBuilder.args...)
	if err != nil {
		return nil, mapDBError(op+" query speakers", ctx, err)
	}
	speakers, err := scanMeetingSpeakers(speakerRows)
	if err != nil {
		return nil, mapDBError(op+" scan speakers", ctx, err)
	}

	segmentBuilder := &queryBuilder{}
	meetingExpr = segmentBuilder.add(meeting.ID)
	sourceExpr := segmentBuilder.add(segmentSource)
	segmentRows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_segments
		 WHERE meeting_id = %s::uuid AND source = %s
		 ORDER BY start_ms ASC, seq ASC, id ASC`,
		meetingSegmentColumns, meetingExpr, sourceExpr,
	), segmentBuilder.args...)
	if err != nil {
		return nil, mapDBError(op+" query segments", ctx, err)
	}
	segments, err := scanMeetingSegments(segmentRows)
	if err != nil {
		return nil, mapDBError(op+" scan segments", ctx, err)
	}

	minutesBuilder := &queryBuilder{}
	minutesExpr := minutesBuilder.add(meeting.ID)
	minutes, err := scanMeetingMinutes(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_minutes WHERE meeting_id = %s::uuid LIMIT 1`,
		meetingMinutesColumns, minutesExpr,
	), minutesBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		minutes = nil
	} else if err != nil {
		return nil, mapDBError(op+" query minutes", ctx, err)
	}

	return &MeetingDetailRecord{
		Meeting:       meeting,
		Speakers:      speakers,
		Segments:      segments,
		Minutes:       minutes,
		SegmentSource: segmentSource,
	}, nil
}

func scanMeetingSpeakers(rows *sql.Rows) ([]*MeetingSpeakerRecord, error) {
	defer rows.Close()
	items := make([]*MeetingSpeakerRecord, 0)
	for rows.Next() {
		rec, err := scanMeetingSpeaker(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func scanMeetingSegments(rows *sql.Rows) ([]*MeetingSegmentRecord, error) {
	defer rows.Close()
	items := make([]*MeetingSegmentRecord, 0)
	for rows.Next() {
		rec, err := scanMeetingSegment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// QueryMeetings lists readable meetings ordered by created_at DESC, id DESC.
func (s *MeetingStore) QueryMeetings(
	ctx context.Context,
	params QueryMeetingsParams,
) (QueryMeetingsResult, error) {
	op := "query meetings"
	if err := s.ready(op); err != nil {
		return QueryMeetingsResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return QueryMeetingsResult{}, err
	}
	limit, offset, err := normalizeMeetingPagination(op, params.Limit, MaxMeetingPageSize, DefaultMeetingPageSize, params.Offset)
	if err != nil {
		return QueryMeetingsResult{}, err
	}
	status, err := normalizeEnumFilter(op, "status", params.Status, core.IsValidMeetingStatus)
	if err != nil {
		return QueryMeetingsResult{}, err
	}
	platform, err := normalizeEnumFilter(op, "platform", params.Platform, core.IsValidMeetingPlatform)
	if err != nil {
		return QueryMeetingsResult{}, err
	}
	visibility, err := normalizeEnumFilter(op, "visibility", params.Visibility, core.IsValidMeetingVisibility)
	if err != nil {
		return QueryMeetingsResult{}, err
	}

	b := &queryBuilder{}
	conditions := []string{s.readableScopeSQL(b)}
	if status != nil {
		conditions = append(conditions, "meetings.status = "+b.add(*status))
	}
	if platform != nil {
		conditions = append(conditions, "meetings.platform = "+b.add(*platform))
	}
	if visibility != nil {
		conditions = append(conditions, "meetings.visibility = "+b.add(*visibility))
	}
	where := strings.Join(conditions, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM meetings WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryMeetingsResult{}, mapDBError(op+" count", ctx, err)
	}

	limitExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(limit)
	offsetExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meetings WHERE %s ORDER BY meetings.created_at DESC, meetings.id DESC LIMIT %s OFFSET %s`,
		meetingColumns, where, limitExpr, offsetExpr,
	), b.args...)
	if err != nil {
		return QueryMeetingsResult{}, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*MeetingRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMeeting(rows)
		if scanErr != nil {
			return QueryMeetingsResult{}, mapDBError(op+" scan row", ctx, scanErr)
		}
		items = append(items, s.forCaller(rec))
	}
	if err := rows.Err(); err != nil {
		return QueryMeetingsResult{}, mapDBError(op+" rows", ctx, err)
	}
	return QueryMeetingsResult{Items: items, Total: total}, nil
}

func normalizeEnumFilter(
	op, field string,
	value *string,
	validate func(string) bool,
) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" || !validate(trimmed) {
		return nil, invalidInputError(op, field+" is not a known value")
	}
	return &trimmed, nil
}

// UpdateMeeting patches title and/or visibility on one creator-owned meeting.
func (s *MeetingStore) UpdateMeeting(
	ctx context.Context,
	id string,
	patch MeetingUpdate,
) (*MeetingRecord, error) {
	op := "update meeting"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	var titleValue *string
	if patch.Title.Set {
		title, err := core.ValidateMeetingTitle(patch.Title.Value)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		titleValue = &title
	}
	var visibilityValue *string
	if patch.Visibility.Set {
		visibility := strings.TrimSpace(patch.Visibility.Value)
		if !core.IsValidMeetingVisibility(visibility) {
			return nil, invalidInputError(op, "visibility must be private or public")
		}
		visibilityValue = &visibility
	}
	id = normalizeID(id)
	if id == "" || !isValidUUIDString(id) {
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
	b := &queryBuilder{}
	sets := make([]string, 0, 3)
	if titleValue != nil {
		sets = append(sets, "title = "+b.add(*titleValue))
	}
	if visibilityValue != nil {
		sets = append(sets, "visibility = "+b.add(*visibilityValue))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	idExpr := b.add(id)
	scope := s.manageableScopeSQL(b)
	rec, err := scanMeeting(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE meetings SET %s WHERE meetings.id = %s::uuid AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, meetingColumns,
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
	return s.forCaller(rec), nil
}

// DeleteMeeting hard-deletes one creator-owned meeting; children cascade.
func (s *MeetingStore) DeleteMeeting(ctx context.Context, id string) (*MeetingRecord, error) {
	op := "delete meeting"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	id = normalizeID(id)
	if id == "" || !isValidUUIDString(id) {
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
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.manageableScopeSQL(b)
	rec, err := scanMeeting(tx.QueryRowContext(ctx, fmt.Sprintf(
		`DELETE FROM meetings WHERE meetings.id = %s::uuid AND %s RETURNING %s`,
		idExpr, scope, meetingColumns,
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

// PauseMeeting transitions recording -> paused.
func (s *MeetingStore) PauseMeeting(ctx context.Context, id string) (*MeetingRecord, error) {
	return s.simpleMeetingTransition(ctx, "pause meeting", id, core.CanPauseMeeting, string(core.MeetingStatusPaused))
}

// ResumeMeeting transitions paused -> recording.
func (s *MeetingStore) ResumeMeeting(ctx context.Context, id string) (*MeetingRecord, error) {
	return s.simpleMeetingTransition(ctx, "resume meeting", id, core.CanResumeMeeting, string(core.MeetingStatusRecording))
}

func (s *MeetingStore) simpleMeetingTransition(
	ctx context.Context,
	op, id string,
	canTransition func(string) bool,
	nextStatus string,
) (*MeetingRecord, error) {
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !canTransition(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot apply transition to a meeting in status %q", meeting.Status))
	}
	updated, err := s.updateMeetingStatusTx(ctx, tx, op, meeting.ID, nextStatus, nil, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return updated, nil
}

// updateMeetingStatusTx updates status, optional error jsonb, and updated_at.
// A nil error means the error column is left untouched; use clearError to null it.
func (s *MeetingStore) updateMeetingStatusTx(
	ctx context.Context,
	tx dbTX,
	op, meetingID, status string,
	meetingErr *core.MeetingError,
	now time.Time,
) (*MeetingRecord, error) {
	return s.updateMeetingStatusWithErrorTx(ctx, tx, op, meetingID, status, meetingErr, false, now)
}

func (s *MeetingStore) updateMeetingStatusWithErrorTx(
	ctx context.Context,
	tx dbTX,
	op, meetingID, status string,
	meetingErr *core.MeetingError,
	clearError bool,
	now time.Time,
) (*MeetingRecord, error) {
	b := &queryBuilder{}
	statusExpr := b.add(status)
	updatedExpr := b.add(now)
	var errorExpr string
	if clearError {
		errorExpr = ", error = NULL"
	} else if meetingErr != nil {
		encoded, err := encodeMeetingJSON(meetingErr)
		if err != nil {
			return nil, invalidInputError(op, "encode meeting error")
		}
		errorExpr = ", error = " + b.add(encoded) + "::jsonb"
	}
	idExpr := b.add(meetingID)
	rec, err := scanMeeting(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE meetings SET status = %s, updated_at = %s%s WHERE meetings.id = %s::uuid RETURNING %s`,
		statusExpr, updatedExpr, errorExpr, idExpr, meetingColumns,
	), b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// FinishMeeting stops a live meeting.
func (s *MeetingStore) FinishMeeting(
	ctx context.Context,
	id string,
	input FinishMeetingInput,
) (*MeetingRecord, error) {
	op := "finish meeting"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if input.DurationMs != nil {
		if *input.DurationMs < 0 || *input.DurationMs > core.MaxMeetingOffsetMs {
			return nil, invalidInputError(op, fmt.Sprintf("durationMs must be between 0 and %d", core.MaxMeetingOffsetMs))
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
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.IsLiveMeetingStatus(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot finish a meeting in status %q", meeting.Status))
	}
	now := s.now()
	duration := meeting.DurationMs
	if input.DurationMs != nil {
		duration = input.DurationMs
	}
	endedAt := now
	if input.EndedAt != nil {
		endedAt = *input.EndedAt
	}
	nextStatus := string(core.MeetingStatusUploading)
	if meeting.AudioFileID != nil || meeting.LocalAudioPath != nil {
		nextStatus = string(core.MeetingStatusTranscribing)
	}
	rec, err := scanMeeting(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE meetings
		 SET duration_ms = $2, ended_at = $3, status = $4, updated_at = $5
		 WHERE meetings.id = $1::uuid RETURNING %s`, meetingColumns),
		meeting.ID, nullableIntArgPtr(duration), endedAt, nextStatus, now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// AttachMeetingAudio records exactly one audio location and clears the other.
func (s *MeetingStore) AttachMeetingAudio(
	ctx context.Context,
	id string,
	input AttachMeetingAudioInput,
) (*MeetingRecord, error) {
	op := "attach meeting audio"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	hasAudioFile := input.AudioFileID != nil && strings.TrimSpace(*input.AudioFileID) != ""
	hasLocalPath := input.LocalAudioPath != nil && strings.TrimSpace(*input.LocalAudioPath) != ""
	if hasAudioFile == hasLocalPath {
		return nil, invalidInputError(op, "exactly one of audioFileId or localAudioPath is required")
	}
	var audioFileID, localAudioPath *string
	if hasAudioFile {
		trimmed := strings.TrimSpace(*input.AudioFileID)
		audioFileID = &trimmed
	} else {
		trimmed := strings.TrimSpace(*input.LocalAudioPath)
		if len([]rune(trimmed)) > core.MaxMeetingLocalAudioPathLen {
			return nil, invalidInputError(op, "localAudioPath exceeds maximum length")
		}
		localAudioPath = &trimmed
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	if audioFileID != nil {
		if err := s.validateAudioFile(ctx, tx, op, *audioFileID); err != nil {
			return nil, err
		}
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	nextStatus := meeting.Status
	if nextStatus == string(core.MeetingStatusUploading) {
		nextStatus = string(core.MeetingStatusTranscribing)
	}
	now := s.now()
	rec, err := scanMeeting(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE meetings
		 SET audio_file_id = $2, local_audio_path = $3, status = $4, updated_at = $5
		 WHERE meetings.id = $1::uuid RETURNING %s`, meetingColumns),
		meeting.ID, nullableStringArg(audioFileID), nullableStringArg(localAudioPath), nextStatus, now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// CompleteMeetingRefinement transitions transcribing -> summarizing.
func (s *MeetingStore) CompleteMeetingRefinement(ctx context.Context, id string) (*MeetingRecord, error) {
	op := "complete meeting refinement"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.CanCompleteMeetingRefinement(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot complete refinement of a meeting in status %q", meeting.Status))
	}
	rec, err := s.updateMeetingStatusTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusSummarizing), nil, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// StartMeetingRefine enters transcribing from failed/ready/transcribing and
// clears the previous failure.
func (s *MeetingStore) StartMeetingRefine(ctx context.Context, id string) (*MeetingRecord, error) {
	op := "start meeting refine"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.IsRefinableMeetingStatus(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot refine a meeting in status %q", meeting.Status))
	}
	rec, err := s.updateMeetingStatusWithErrorTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusTranscribing), nil, true, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// CompleteMeetingRefine replaces the whole refined transcript and advances
// transcribing to ready (default) or summarizing.
func (s *MeetingStore) CompleteMeetingRefine(
	ctx context.Context,
	id string,
	segments []AppendMeetingSegmentInput,
	nextStatus *string,
) (*MeetingRecord, error) {
	op := "complete meeting refine"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	next := string(core.MeetingStatusReady)
	if nextStatus != nil {
		trimmed := strings.TrimSpace(*nextStatus)
		if trimmed != string(core.MeetingStatusReady) && trimmed != string(core.MeetingStatusSummarizing) {
			return nil, invalidInputError(op, "nextStatus must be ready or summarizing")
		}
		next = trimmed
	}
	if len(segments) > core.MaxMeetingSegmentsPerAppend {
		return nil, invalidInputError(op, fmt.Sprintf("at most %d segments are allowed per call", core.MaxMeetingSegmentsPerAppend))
	}
	refineSegments := make([]AppendMeetingSegmentInput, len(segments))
	for i, seg := range segments {
		refineSegments[i] = seg
		refineSegments[i].Source = string(core.MeetingSegmentSourceRefine)
		if err := core.ValidateMeetingSegmentFields(refineSegments[i].Source, seg.Seq, seg.StartMs, seg.EndMs, seg.Text); err != nil {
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
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.CanCompleteMeetingRefine(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot complete refine of a meeting in status %q", meeting.Status))
	}
	now := s.now()
	deleteBuilder := &queryBuilder{}
	delMeetingExpr := deleteBuilder.add(meeting.ID)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM meeting_segments WHERE meeting_id = %s::uuid AND source = 'refine'`,
		delMeetingExpr,
	), deleteBuilder.args...); err != nil {
		return nil, mapDBError(op+" clear previous refine segments", ctx, err)
	}
	if len(refineSegments) > 0 {
		if _, err := s.upsertMeetingSegmentsTx(ctx, tx, op, meeting.ID, refineSegments, now); err != nil {
			return nil, err
		}
	}
	rec, err := s.updateMeetingStatusWithErrorTx(ctx, tx, op, meeting.ID, next, nil, true, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// FailMeetingRefine records a refine failure and moves transcribing to failed.
func (s *MeetingStore) FailMeetingRefine(ctx context.Context, id string, meetingErr *core.MeetingError) (*MeetingRecord, error) {
	op := "fail meeting refine"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if err := core.ValidateMeetingError(meetingErr); err != nil {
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
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.CanFailMeetingRefine(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot fail the refine of a meeting in status %q", meeting.Status))
	}
	rec, err := s.updateMeetingStatusTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusFailed), meetingErr, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// StartMeetingMinutes enters summarizing from ready/summarizing and clears the
// previous failure.
func (s *MeetingStore) StartMeetingMinutes(ctx context.Context, id string) (*MeetingRecord, error) {
	op := "start meeting minutes"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.IsSummarizableMeetingStatus(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot summarize a meeting in status %q", meeting.Status))
	}
	rec, err := s.updateMeetingStatusWithErrorTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusSummarizing), nil, true, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}

// CompleteMeetingMinutes saves generated minutes and marks the meeting ready in
// one transaction.
func (s *MeetingStore) CompleteMeetingMinutes(
	ctx context.Context,
	id string,
	patch MeetingMinutesPatch,
) (*SaveMeetingMinutesResult, error) {
	op := "complete meeting minutes"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return nil, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.IsSummarizableMeetingStatus(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot complete minutes of a meeting in status %q", meeting.Status))
	}
	now := s.now()
	minutes, err := s.applyMinutesPatchTx(ctx, tx, op, meeting.ID, patch, now)
	if err != nil {
		return nil, err
	}
	updated, err := s.updateMeetingStatusWithErrorTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusReady), nil, true, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return &SaveMeetingMinutesResult{Minutes: minutes, Meeting: s.forCaller(updated)}, nil
}

// FailMeetingMinutes records a minutes failure while keeping the meeting ready.
func (s *MeetingStore) FailMeetingMinutes(ctx context.Context, id string, meetingErr *core.MeetingError) (*MeetingRecord, error) {
	op := "fail meeting minutes"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if err := core.ValidateMeetingError(meetingErr); err != nil {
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
	meeting, err := s.lockManageableMeeting(ctx, tx, op, id)
	if err != nil || meeting == nil {
		return nil, err
	}
	if !core.IsSummarizableMeetingStatus(meeting.Status) {
		return nil, meetingStateStoreError(op, fmt.Sprintf("cannot fail minutes of a meeting in status %q", meeting.Status))
	}
	rec, err := s.updateMeetingStatusTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusReady), meetingErr, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return s.forCaller(rec), nil
}
