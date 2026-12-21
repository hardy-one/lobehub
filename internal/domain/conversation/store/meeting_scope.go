package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// MeetingStore is the PostgreSQL store for public.meetings,
// public.meeting_speakers, public.meeting_segments and public.meeting_minutes.
// It is immutable after construction and safe for concurrent use; construct one
// per request so UserID/WorkspaceID never leak across requests.
type MeetingStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewMeetingStore creates a per-request meeting store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewMeetingStore(db *sql.DB, opts MeetingStoreOptions) *MeetingStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &MeetingStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *MeetingStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *MeetingStore) workspaceIDOrNil() *string {
	if s == nil || s.workspaceID == "" {
		return nil
	}
	ws := s.workspaceID
	return &ws
}

func isValidUUIDString(value string) bool {
	_, err := uuid.Parse(strings.TrimSpace(value))
	return err == nil
}

func normalizeID(value string) string {
	return strings.TrimSpace(value)
}

// readableScopeSQL renders the baseline MeetingModel.readable predicate:
// buildWorkspaceWhere({userId, workspaceId}, meetings) with visibility. In
// workspace mode it additionally requires an active workspace membership row so
// a caller cannot read a workspace's public meetings without being a member.
func (s *MeetingStore) readableScopeSQL(b *queryBuilder) string {
	scope := b.workspaceScopeQualified("meetings", s.userID, s.workspaceID, true, false, true)
	if s.workspaceID == "" {
		return scope
	}
	wsExpr := b.add(s.workspaceID)
	userExpr := b.add(s.userID)
	return fmt.Sprintf(
		"(%s AND EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.workspace_id = %s AND wm.user_id = %s AND wm.deleted_at IS NULL))",
		scope, wsExpr, userExpr,
	)
}

// manageableScopeSQL mirrors MeetingModel.manageable: readable AND creator.
func (s *MeetingStore) manageableScopeSQL(b *queryBuilder) string {
	scope := s.readableScopeSQL(b)
	return fmt.Sprintf("(%s AND meetings.user_id = %s)", scope, b.add(s.userID))
}

func (s *MeetingStore) forCaller(rec *MeetingRecord) *MeetingRecord {
	if rec == nil {
		return nil
	}
	if rec.UserID != s.userID {
		rec.LocalAudioPath = nil
	}
	return rec
}

type workspaceRole string

const (
	workspaceRoleViewer workspaceRole = "viewer"
	workspaceRoleMember workspaceRole = "member"
	workspaceRoleAdmin  workspaceRole = "admin"
	workspaceRoleOwner  workspaceRole = "owner"
)

func workspaceRoleAtLeastMember(role string) bool {
	switch workspaceRole(role) {
	case workspaceRoleMember, workspaceRoleAdmin, workspaceRoleOwner:
		return true
	default:
		return false
	}
}

// requireWriteAccess mirrors requireWorkspaceRoleWhenScoped('member'): personal
// requests pass through, workspace requests need an active workspace_members
// row with at least the member role (viewer cannot write).
func (s *MeetingStore) requireWriteAccess(ctx context.Context, q dbTX, op string) error {
	if s.workspaceID == "" {
		return nil
	}
	b := &queryBuilder{}
	wsExpr := b.add(s.workspaceID)
	userExpr := b.add(s.userID)
	var role string
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT role FROM workspace_members
		 WHERE workspace_id = %s AND user_id = %s AND deleted_at IS NULL LIMIT 1`,
		wsExpr, userExpr,
	), b.args...).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return meetingForbiddenStoreError(op, "caller is not an active workspace member")
	}
	if err != nil {
		return mapDBError(op+" resolve workspace role", ctx, err)
	}
	if !workspaceRoleAtLeastMember(role) {
		return meetingForbiddenStoreError(op, "workspace role cannot modify meetings")
	}
	return nil
}

func (s *MeetingStore) findMeetingByID(ctx context.Context, q dbTX, op, id string) (*MeetingRecord, error) {
	id = normalizeID(id)
	if id == "" || !isValidUUIDString(id) {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.readableScopeSQL(b)
	query := fmt.Sprintf(
		`SELECT %s FROM meetings WHERE meetings.id = %s::uuid AND %s LIMIT 1`,
		meetingColumns, idExpr, scope,
	)
	rec, err := scanMeeting(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return s.forCaller(rec), nil
}

func (s *MeetingStore) requireVisibleMeeting(ctx context.Context, q dbTX, op, meetingID string) error {
	meetingID = normalizeID(meetingID)
	if meetingID == "" || !isValidUUIDString(meetingID) {
		return meetingNotFoundStoreError(op, ErrMeetingNotFound, "meeting is missing or outside caller scope")
	}
	b := &queryBuilder{}
	idExpr := b.add(meetingID)
	scope := s.readableScopeSQL(b)
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM meetings WHERE meetings.id = %s::uuid AND %s LIMIT 1`,
		idExpr, scope,
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return meetingNotFoundStoreError(op, ErrMeetingNotFound, "meeting is missing or outside caller scope")
	}
	if err != nil {
		return mapDBError(op+" check meeting visibility", ctx, err)
	}
	return nil
}

func (s *MeetingStore) lockManageableMeeting(ctx context.Context, tx dbTX, op, id string) (*MeetingRecord, error) {
	id = normalizeID(id)
	if id == "" || !isValidUUIDString(id) {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.manageableScopeSQL(b)
	query := fmt.Sprintf(
		`SELECT %s FROM meetings WHERE meetings.id = %s::uuid AND %s LIMIT 1 FOR UPDATE`,
		meetingColumns, idExpr, scope,
	)
	rec, err := scanMeeting(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" lock meeting", ctx, err)
	}
	return rec, nil
}

func normalizeMeetingPagination(op string, limit, max, def, offset int) (int, int, error) {
	if limit == 0 {
		limit = def
	}
	if limit < 0 || limit > max {
		return 0, 0, invalidInputError(op, fmt.Sprintf("limit must be between 1 and %d", max))
	}
	if offset < 0 {
		return 0, 0, invalidInputError(op, "offset must be non-negative")
	}
	return limit, offset, nil
}

func validateMeetingEnumFilter(op, field, value string, validate func(string) bool) error {
	if value != "" && !validate(value) {
		return invalidInputError(op, field+" is not a known value")
	}
	return nil
}

// validateAudioFile checks that audioFileID is a readable files row in caller
// scope with an audio file type (browsers may label WebM audio as video/webm).
func (s *MeetingStore) validateAudioFile(ctx context.Context, q dbTX, op, audioFileID string) error {
	audioFileID = strings.TrimSpace(audioFileID)
	if audioFileID == "" {
		return invalidInputError(op, "audio file id cannot be empty")
	}
	b := &queryBuilder{}
	idExpr := b.add(audioFileID)
	scope := b.workspaceScopeQualified("files", s.userID, s.workspaceID, true, true, false)
	var fileType string
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT files.file_type FROM files WHERE files.id = %s AND %s LIMIT 1`,
		idExpr, scope,
	), b.args...).Scan(&fileType)
	if errors.Is(err, sql.ErrNoRows) {
		return meetingNotFoundStoreError(op, ErrMeetingAudioNotFound, "audio file is missing or outside caller scope")
	}
	if err != nil {
		return mapDBError(op+" validate audio file", ctx, err)
	}
	if !strings.HasPrefix(fileType, "audio/") && fileType != "video/webm" {
		return invalidInputError(op, "file is not an audio recording")
	}
	return nil
}

// validateDocumentVisible checks that documentID refers to a readable live
// documents row in caller scope, excluding agent-share documents.
func (s *MeetingStore) validateDocumentVisible(ctx context.Context, q dbTX, op, documentID string) error {
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return invalidInputError(op, "document id cannot be empty")
	}
	b := &queryBuilder{}
	idExpr := b.add(documentID)
	scope := b.workspaceScopeQualified("documents", s.userID, s.workspaceID, true, true, false)
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM documents
		 WHERE documents.id = %s AND %s AND NOT COALESCE(documents.metadata ? 'agentShare', false)
		 LIMIT 1`,
		idExpr, scope,
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return documentNotFoundStoreError(op)
	}
	if err != nil {
		return mapDBError(op+" validate minutes document", ctx, err)
	}
	return nil
}

// resolveSpeakerRef resolves the optional speaker_id / speaker_label pair for a
// segment inside one meeting. At most one may be set. A label creates a speaker
// on first use; an id must belong to the same meeting.
func (s *MeetingStore) resolveSpeakerRef(
	ctx context.Context,
	tx dbTX,
	op, meetingID string,
	speakerID, speakerLabel *string,
	now time.Time,
) (*string, error) {
	if speakerID != nil && speakerLabel != nil {
		return nil, invalidInputError(op, "speaker id and speaker label are mutually exclusive")
	}
	if speakerID != nil {
		id := normalizeID(*speakerID)
		if id == "" {
			return nil, invalidInputError(op, "speaker id cannot be empty")
		}
		if !isValidUUIDString(id) {
			return nil, referenceError(op, "speaker reference is missing or belongs to another meeting")
		}
		b := &queryBuilder{}
		idExpr := b.add(id)
		meetingExpr := b.add(meetingID)
		var found int
		err := tx.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT 1 FROM meeting_speakers
			 WHERE meeting_speakers.id = %s::uuid AND meeting_speakers.meeting_id = %s::uuid LIMIT 1`,
			idExpr, meetingExpr,
		), b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, referenceError(op, "speaker reference is missing or belongs to another meeting")
		}
		if err != nil {
			return nil, mapDBError(op+" validate speaker reference", ctx, err)
		}
		return &id, nil
	}
	if speakerLabel != nil {
		label, err := core.ValidateMeetingSpeakerLabel(*speakerLabel)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		b := &queryBuilder{}
		meetingExpr := b.add(meetingID)
		labelExpr := b.add(label)
		nowExpr := b.add(now)
		var id string
		err = tx.QueryRowContext(ctx, fmt.Sprintf(`
			WITH ins AS (
				INSERT INTO meeting_speakers (meeting_id, label, accessed_at, created_at, updated_at)
				VALUES (%s::uuid, %s, %s, %s, %s)
				ON CONFLICT (meeting_id, label) DO NOTHING
				RETURNING meeting_speakers.id::text
			)
			SELECT id FROM ins
			UNION ALL
			SELECT meeting_speakers.id::text FROM meeting_speakers
			WHERE meeting_speakers.meeting_id = %s::uuid AND meeting_speakers.label = %s
			LIMIT 1`,
			meetingExpr, labelExpr, nowExpr, nowExpr, nowExpr,
			meetingExpr, labelExpr,
		), b.args...).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, mapDBError(op+" resolve speaker label", ctx, err)
		}
		if err != nil {
			return nil, mapDBError(op+" resolve speaker label", ctx, err)
		}
		return &id, nil
	}
	return nil, nil
}

// validateCitedSegments verifies that every segment id cited by minutes belongs
// to the same meeting.
func (s *MeetingStore) validateCitedSegments(
	ctx context.Context,
	tx dbTX,
	op, meetingID string,
	ids []string,
) error {
	if len(ids) == 0 {
		return nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		unique = append(unique, trimmed)
	}
	if len(unique) == 0 {
		return nil
	}
	b := &queryBuilder{}
	meetingExpr := b.add(meetingID)
	idsExpr := b.add(unique)
	var count int
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM meeting_segments
		 WHERE meeting_segments.meeting_id = %s::uuid AND meeting_segments.id::text = ANY(%s::text[])`,
		meetingExpr, idsExpr,
	), b.args...).Scan(&count)
	if err != nil {
		return mapDBError(op+" validate cited segments", ctx, err)
	}
	if count != len(unique) {
		return referenceError(op, "minutes cite a segment that does not belong to this meeting")
	}
	return nil
}
