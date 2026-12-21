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

// FindMeetingMinutes returns the minutes of a readable meeting or (nil, nil).
func (s *MeetingStore) FindMeetingMinutes(
	ctx context.Context,
	meetingID string,
) (*MeetingMinutesRecord, error) {
	op := "find meeting minutes"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	meetingID = normalizeID(meetingID)
	if meetingID == "" || !isValidUUIDString(meetingID) {
		return nil, nil
	}
	b := &queryBuilder{}
	meetingExpr := b.add(meetingID)
	scope := s.readableScopeSQL(b)
	rec, err := scanMeetingMinutes(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_minutes
		 JOIN meetings ON meetings.id = meeting_minutes.meeting_id
		 WHERE meeting_minutes.meeting_id = %s::uuid AND %s LIMIT 1`,
		meetingMinutesColumns, meetingExpr, scope,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// QueryMeetingMinutes lists minutes of readable meetings ordered by
// updated_at DESC, id DESC.
func (s *MeetingStore) QueryMeetingMinutes(
	ctx context.Context,
	params QueryMeetingMinutesParams,
) (QueryMeetingMinutesResult, error) {
	op := "query meeting minutes"
	if err := s.ready(op); err != nil {
		return QueryMeetingMinutesResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return QueryMeetingMinutesResult{}, err
	}
	limit, offset, err := normalizeMeetingPagination(op, params.Limit, MaxMinutesPageSize, DefaultMinutesPageSize, params.Offset)
	if err != nil {
		return QueryMeetingMinutesResult{}, err
	}
	var meetingID *string
	if params.MeetingID != nil {
		trimmed := normalizeID(*params.MeetingID)
		if trimmed == "" || !isValidUUIDString(trimmed) {
			return QueryMeetingMinutesResult{}, invalidInputError(op, "meetingId must be a uuid")
		}
		meetingID = &trimmed
	}
	var documentID *string
	if params.DocumentID != nil {
		trimmed := strings.TrimSpace(*params.DocumentID)
		if trimmed == "" {
			return QueryMeetingMinutesResult{}, invalidInputError(op, "documentId cannot be empty")
		}
		documentID = &trimmed
	}
	b := &queryBuilder{}
	conditions := []string{s.readableScopeSQL(b)}
	if meetingID != nil {
		conditions = append(conditions, "meeting_minutes.meeting_id = "+b.add(*meetingID)+"::uuid")
	}
	if documentID != nil {
		conditions = append(conditions, "meeting_minutes.document_id = "+b.add(*documentID))
	}
	where := strings.Join(conditions, " AND ")
	base := `FROM meeting_minutes JOIN meetings ON meetings.id = meeting_minutes.meeting_id`
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) %s WHERE %s`, base, where), b.args...,
	).Scan(&total); err != nil {
		return QueryMeetingMinutesResult{}, mapDBError(op+" count", ctx, err)
	}
	limitExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(limit)
	offsetExpr := fmt.Sprintf("$%d", len(b.args)+1)
	b.add(offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s %s WHERE %s ORDER BY meeting_minutes.updated_at DESC, meeting_minutes.id DESC LIMIT %s OFFSET %s`,
		meetingMinutesColumns, base, where, limitExpr, offsetExpr,
	), b.args...)
	if err != nil {
		return QueryMeetingMinutesResult{}, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*MeetingMinutesRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMeetingMinutes(rows)
		if scanErr != nil {
			return QueryMeetingMinutesResult{}, mapDBError(op+" scan row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryMeetingMinutesResult{}, mapDBError(op+" rows", ctx, err)
	}
	return QueryMeetingMinutesResult{Items: items, Total: total}, nil
}

// SaveMeetingMinutes creates or patches minutes. Omitted patch fields keep
// their stored value. Saving minutes finishes a meeting waiting in summarizing.
func (s *MeetingStore) SaveMeetingMinutes(
	ctx context.Context,
	meetingID string,
	patch MeetingMinutesPatch,
) (*SaveMeetingMinutesResult, error) {
	op := "save meeting minutes"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if _, err := validateMinutesPatch(op, patch); err != nil {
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
	meeting, err := s.lockManageableMeeting(ctx, tx, op, meetingID)
	if err != nil || meeting == nil {
		return nil, err
	}
	now := s.now()
	minutes, err := s.applyMinutesPatchTx(ctx, tx, op, meeting.ID, patch, now)
	if err != nil {
		return nil, err
	}
	updated := meeting
	if meeting.Status == string(core.MeetingStatusSummarizing) {
		updated, err = s.updateMeetingStatusTx(ctx, tx, op, meeting.ID, string(core.MeetingStatusReady), nil, now)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return &SaveMeetingMinutesResult{Minutes: minutes, Meeting: s.forCaller(updated)}, nil
}

// UpdateMeetingMinutes updates existing minutes with an optional optimistic
// concurrency check against updated_at.
func (s *MeetingStore) UpdateMeetingMinutes(
	ctx context.Context,
	meetingID string,
	patch MeetingMinutesPatch,
	expectedUpdatedAt *time.Time,
) (*MeetingMinutesRecord, error) {
	op := "update meeting minutes"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := validateMinutesPatch(op, patch)
	if err != nil {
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
	meeting, err := s.lockManageableMeeting(ctx, tx, op, meetingID)
	if err != nil || meeting == nil {
		return nil, err
	}
	current, err := scanMeetingMinutes(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_minutes WHERE meeting_id = $1::uuid FOR UPDATE`,
		meetingMinutesColumns,
	), meeting.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" lock minutes", ctx, err)
	}
	if expectedUpdatedAt != nil &&
		!current.UpdatedAt.Truncate(time.Microsecond).Equal(expectedUpdatedAt.UTC().Truncate(time.Microsecond)) {
		return nil, meetingVersionConflictStoreError(op, "minutes were modified since expected_updated_at")
	}
	now := s.now()
	if err := s.validateMinutesReferences(ctx, tx, op, meeting.ID, normalized); err != nil {
		return nil, err
	}
	updated, err := s.writeMinutesPatchTx(ctx, tx, op, meeting.ID, current, normalized, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op+" commit", ctx, err)
	}
	return updated, nil
}

// DeleteMeetingMinutes deletes the minutes row of a creator-owned meeting.
func (s *MeetingStore) DeleteMeetingMinutes(ctx context.Context, meetingID string) (int64, error) {
	op := "delete meeting minutes"
	if err := s.ready(op); err != nil {
		return 0, err
	}
	if err := contextError(op, ctx); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError(op+" begin transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.requireWriteAccess(ctx, tx, op); err != nil {
		return 0, err
	}
	meeting, err := s.lockManageableMeeting(ctx, tx, op, meetingID)
	if err != nil {
		return 0, err
	}
	if meeting == nil {
		return 0, meetingNotFoundStoreError(op, ErrMeetingNotFound, "meeting is missing or outside caller scope")
	}
	result, err := tx.ExecContext(ctx,
		`DELETE FROM meeting_minutes WHERE meeting_id = $1::uuid`, meeting.ID)
	if err != nil {
		return 0, mapDBError(op, ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError(op+" rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError(op+" commit", ctx, err)
	}
	return deleted, nil
}

func validateMinutesPatch(op string, patch MeetingMinutesPatch) (MeetingMinutesPatch, error) {
	if patch.Summary.Set && patch.Summary.Value != nil {
		if len([]rune(*patch.Summary.Value)) > core.MaxMeetingSummaryLen {
			return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("summary exceeds %d characters", core.MaxMeetingSummaryLen))
		}
	}
	if patch.Chapters.Set {
		if len(patch.Chapters.Value) > core.MaxMeetingMinutesItems {
			return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("at most %d chapters are allowed", core.MaxMeetingMinutesItems))
		}
		items := make([]core.MeetingChapter, 0, len(patch.Chapters.Value))
		for _, item := range patch.Chapters.Value {
			normalized, err := core.ValidateMeetingChapter(item)
			if err != nil {
				return MeetingMinutesPatch{}, invalidInputError(op, err.Error())
			}
			items = append(items, normalized)
		}
		patch.Chapters.Value = items
	}
	if patch.Decisions.Set {
		if len(patch.Decisions.Value) > core.MaxMeetingMinutesItems {
			return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("at most %d decisions are allowed", core.MaxMeetingMinutesItems))
		}
		items := make([]core.MeetingDecision, 0, len(patch.Decisions.Value))
		for _, item := range patch.Decisions.Value {
			normalized, err := core.ValidateMeetingDecision(item)
			if err != nil {
				return MeetingMinutesPatch{}, invalidInputError(op, err.Error())
			}
			items = append(items, normalized)
		}
		patch.Decisions.Value = items
	}
	if patch.ActionItems.Set {
		if len(patch.ActionItems.Value) > core.MaxMeetingMinutesItems {
			return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("at most %d action items are allowed", core.MaxMeetingMinutesItems))
		}
		items := make([]core.MeetingActionItem, 0, len(patch.ActionItems.Value))
		for _, item := range patch.ActionItems.Value {
			normalized, err := core.ValidateMeetingActionItem(item)
			if err != nil {
				return MeetingMinutesPatch{}, invalidInputError(op, err.Error())
			}
			items = append(items, normalized)
		}
		patch.ActionItems.Value = items
	}
	if patch.Keywords.Set {
		if len(patch.Keywords.Value) > core.MaxMeetingKeywords {
			return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("at most %d keywords are allowed", core.MaxMeetingKeywords))
		}
		items := make([]string, 0, len(patch.Keywords.Value))
		for _, keyword := range patch.Keywords.Value {
			count := len([]rune(keyword))
			if count == 0 || count > core.MaxMeetingKeywordLen {
				return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("keyword must be 1..%d characters", core.MaxMeetingKeywordLen))
			}
			items = append(items, keyword)
		}
		patch.Keywords.Value = items
	}
	if patch.DocumentID.Set && patch.DocumentID.Value != nil {
		trimmed := strings.TrimSpace(*patch.DocumentID.Value)
		if trimmed == "" {
			return MeetingMinutesPatch{}, invalidInputError(op, "document id cannot be empty")
		}
		patch.DocumentID.Value = &trimmed
	}
	if patch.Model.Set && patch.Model.Value != nil {
		if len([]rune(*patch.Model.Value)) > core.MaxMeetingModelLen {
			return MeetingMinutesPatch{}, invalidInputError(op, fmt.Sprintf("model exceeds %d characters", core.MaxMeetingModelLen))
		}
	}
	return patch, nil
}

func (s *MeetingStore) validateMinutesReferences(
	ctx context.Context,
	tx dbTX,
	op, meetingID string,
	patch MeetingMinutesPatch,
) error {
	if patch.DocumentID.Set && patch.DocumentID.Value != nil {
		if err := s.validateDocumentVisible(ctx, tx, op, *patch.DocumentID.Value); err != nil {
			return err
		}
	}
	cited := make([]string, 0)
	if patch.Chapters.Set {
		for _, item := range patch.Chapters.Value {
			cited = append(cited, item.SegmentIDs...)
		}
	}
	if patch.Decisions.Set {
		for _, item := range patch.Decisions.Value {
			cited = append(cited, item.SegmentIDs...)
		}
	}
	if patch.ActionItems.Set {
		for _, item := range patch.ActionItems.Value {
			cited = append(cited, item.SegmentIDs...)
		}
	}
	if len(cited) > 0 {
		if err := s.validateCitedSegments(ctx, tx, op, meetingID, cited); err != nil {
			return err
		}
	}
	return nil
}

// applyMinutesPatchTx validates references and creates or patches the minutes
// row in the caller's transaction.
func (s *MeetingStore) applyMinutesPatchTx(
	ctx context.Context,
	tx dbTX,
	op, meetingID string,
	patch MeetingMinutesPatch,
	now time.Time,
) (*MeetingMinutesRecord, error) {
	normalized, err := validateMinutesPatch(op, patch)
	if err != nil {
		return nil, err
	}
	if err := s.validateMinutesReferences(ctx, tx, op, meetingID, normalized); err != nil {
		return nil, err
	}
	current, err := scanMeetingMinutes(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM meeting_minutes WHERE meeting_id = $1::uuid FOR UPDATE`,
		meetingMinutesColumns,
	), meetingID))
	if errors.Is(err, sql.ErrNoRows) {
		current = nil
	} else if err != nil {
		return nil, mapDBError(op+" lock minutes", ctx, err)
	}
	return s.writeMinutesPatchTx(ctx, tx, op, meetingID, current, normalized, now)
}

func (s *MeetingStore) writeMinutesPatchTx(
	ctx context.Context,
	tx dbTX,
	op, meetingID string,
	current *MeetingMinutesRecord,
	patch MeetingMinutesPatch,
	now time.Time,
) (*MeetingMinutesRecord, error) {
	summary := (*string)(nil)
	chapters := []core.MeetingChapter{}
	decisions := []core.MeetingDecision{}
	actionItems := []core.MeetingActionItem{}
	keywords := []string{}
	documentID := (*string)(nil)
	model := (*string)(nil)
	if current != nil {
		summary = current.Summary
		chapters = current.Chapters
		decisions = current.Decisions
		actionItems = current.ActionItems
		keywords = current.Keywords
		documentID = current.DocumentID
		model = current.Model
	}
	if patch.Summary.Set {
		summary = patch.Summary.Value
	}
	if patch.Chapters.Set {
		chapters = patch.Chapters.Value
		if chapters == nil {
			chapters = []core.MeetingChapter{}
		}
	}
	if patch.Decisions.Set {
		decisions = patch.Decisions.Value
		if decisions == nil {
			decisions = []core.MeetingDecision{}
		}
	}
	if patch.ActionItems.Set {
		actionItems = patch.ActionItems.Value
		if actionItems == nil {
			actionItems = []core.MeetingActionItem{}
		}
	}
	if patch.Keywords.Set {
		keywords = patch.Keywords.Value
		if keywords == nil {
			keywords = []string{}
		}
	}
	if patch.DocumentID.Set {
		documentID = patch.DocumentID.Value
	}
	if patch.Model.Set {
		model = patch.Model.Value
	}
	chaptersJSON, err := encodeMeetingJSON(chapters)
	if err != nil {
		return nil, invalidInputError(op, "encode chapters")
	}
	decisionsJSON, err := encodeMeetingJSON(decisions)
	if err != nil {
		return nil, invalidInputError(op, "encode decisions")
	}
	actionItemsJSON, err := encodeMeetingJSON(actionItems)
	if err != nil {
		return nil, invalidInputError(op, "encode action items")
	}
	keywordsJSON, err := encodeMeetingJSON(keywords)
	if err != nil {
		return nil, invalidInputError(op, "encode keywords")
	}
	if current == nil {
		rec, err := scanMeetingMinutes(tx.QueryRowContext(ctx, fmt.Sprintf(`
			INSERT INTO meeting_minutes (
				meeting_id, summary, chapters, decisions, action_items, keywords,
				document_id, model, accessed_at, created_at, updated_at
			) VALUES (
				$1::uuid, $2, $3::jsonb, $4::jsonb, $5::jsonb, $6::jsonb,
				$7, $8, $9, $9, $9
			) RETURNING %s`, meetingMinutesColumns),
			meetingID, nullableStringArg(summary), chaptersJSON, decisionsJSON,
			actionItemsJSON, keywordsJSON, nullableStringArg(documentID),
			nullableStringArg(model), now,
		))
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		return rec, nil
	}
	rec, err := scanMeetingMinutes(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE meeting_minutes SET
			summary = $2, chapters = $3::jsonb, decisions = $4::jsonb,
			action_items = $5::jsonb, keywords = $6::jsonb,
			document_id = $7, model = $8, updated_at = $9
		WHERE meeting_id = $1::uuid RETURNING %s`, meetingMinutesColumns),
		meetingID, nullableStringArg(summary), chaptersJSON, decisionsJSON,
		actionItemsJSON, keywordsJSON, nullableStringArg(documentID),
		nullableStringArg(model), now,
	))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}
