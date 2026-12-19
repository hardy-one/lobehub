package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrUserMemoryNotFound reports a missing, trashed or out-of-scope parent
	// memory for operations that require an existing row.
	ErrUserMemoryNotFound = fmt.Errorf("%w: user memory", ErrNotFound)
	// ErrUserMemoryChildNotFound reports a missing or out-of-scope child row.
	ErrUserMemoryChildNotFound = fmt.Errorf("%w: user memory child", ErrNotFound)
	// ErrPersonaVersionNotFound mirrors UserPersonaVersionNotFoundError.
	ErrPersonaVersionNotFound = fmt.Errorf("%w: persona version", ErrNotFound)
	// ErrPersonaSnapshotMissing mirrors UserPersonaVersionSnapshotMissingError.
	ErrPersonaSnapshotMissing = errors.New("knowledge/store: persona version snapshot unavailable")
)

// UserMemoryStoreOptions configures one request-scoped user memory store.
type UserMemoryStoreOptions struct {
	// UserID is the authenticated caller. All tables always filter on user_id.
	UserID string
	// WorkspaceID and AgentID are applied to tables that actually carry those
	// columns (dossiers and entities). Empty values select rows whose column is
	// SQL NULL, keeping personal/agent/workspace scopes isolated.
	WorkspaceID *string
	AgentID     *string
	// Clock supplies timestamps written by store methods. It defaults to time.Now.
	Clock func() time.Time
}

// UserMemoryStore owns scoped PostgreSQL access to user_memories and its direct
// child tables. It is immutable after construction and safe for concurrent use.
type UserMemoryStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	agentID     string
	clock       func() time.Time
}

// NewUserMemoryStore creates a per-request user memory store. A nil db is
// accepted so callers can build a store unconditionally; all operations then
// return ErrNilDB.
func NewUserMemoryStore(db *sql.DB, opts UserMemoryStoreOptions) *UserMemoryStore {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	return &UserMemoryStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: trimmedPtrValue(opts.WorkspaceID),
		agentID:     trimmedPtrValue(opts.AgentID),
		clock:       clock,
	}
}

// UserMemoryRecord mirrors the non-vector columns of public.user_memories.
type UserMemoryRecord struct {
	ID             string
	UserID         *string
	MemoryCategory *string
	MemoryLayer    *string
	MemoryType     *string
	Title          *string
	Summary        *string
	Details        *string
	Status         *string
	State          *string
	UserLocked     *bool
	AccessedCount  *int64
	LastAccessedAt time.Time
	CapturedAt     time.Time
	Metadata       map[string]any
	Tags           []string
	IsDeleted      *bool
	DeletedAt      *time.Time
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// UserMemoryContextRecord mirrors public.user_memories_contexts without vectors.
type UserMemoryContextRecord struct {
	ID                 string
	UserID             *string
	UserMemoryID       *string
	UserMemoryIDs      []string
	Metadata           map[string]any
	Tags               []string
	AssociatedObjects  []map[string]any
	AssociatedSubjects []map[string]any
	Title              *string
	Description        *string
	Type               *string
	CurrentStatus      *string
	ScoreImpact        *float64
	ScoreUrgency       *float64
	Now                *string
	NextSteps          []string
	OpenQuestions      []string
	FirstSeenAt        *time.Time
	LastEvidenceAt     *time.Time
	SynthesizedAt      *time.Time
	CapturedAt         time.Time
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// UserMemoryActivityRecord mirrors public.user_memories_activities without vectors.
type UserMemoryActivityRecord struct {
	ID                  string
	UserID              *string
	UserMemoryID        *string
	Metadata            map[string]any
	Tags                []string
	Type                string
	Status              string
	Timezone            *string
	StartsAt            *time.Time
	EndsAt              *time.Time
	AssociatedObjects   []map[string]any
	AssociatedSubjects  []map[string]any
	AssociatedLocations []map[string]any
	Notes               *string
	Narrative           *string
	Feedback            *string
	DossierID           *string
	Injectable          bool
	CapturedAt          time.Time
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// UserMemoryIdentityRecord mirrors public.user_memories_identities without vectors.
type UserMemoryIdentityRecord struct {
	ID           string
	UserID       *string
	UserMemoryID *string
	Metadata     map[string]any
	Tags         []string
	Type         *string
	Description  *string
	EpisodicDate *time.Time
	Relationship *string
	Role         *string
	EntityID     *string
	CapturedAt   time.Time
	AccessedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// UserMemoryPreferenceRecord mirrors public.user_memories_preferences without vectors.
type UserMemoryPreferenceRecord struct {
	ID                   string
	UserID               *string
	UserMemoryID         *string
	Metadata             map[string]any
	Tags                 []string
	ConclusionDirectives *string
	Type                 *string
	Suggestions          *string
	ScorePriority        *float64
	HolderEntityID       *string
	AppliesToEntityID    *string
	Scope                *string
	EvidenceSource       *string
	EvidenceCount        int
	LastEvidenceAt       *time.Time
	CapturedAt           time.Time
	AccessedAt           time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// UserMemoryExperienceRecord mirrors public.user_memories_experiences without vectors.
type UserMemoryExperienceRecord struct {
	ID              string
	UserID          *string
	UserMemoryID    *string
	Metadata        map[string]any
	Tags            []string
	Type            *string
	Situation       *string
	Reasoning       *string
	PossibleOutcome *string
	Action          *string
	KeyLearning     *string
	ScoreConfidence *float64
	CapturedAt      time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// UserMemorySourceRecord is the optional source topic resolved from metadata.sourceId.
type UserMemorySourceRecord struct {
	ID        string
	Title     *string
	AgentID   *string
	SessionID *string
}

// UserMemoryDetailRecord is a parent memory paired with one child row.
type UserMemoryDetailRecord struct {
	Memory     *UserMemoryRecord
	Context    *UserMemoryContextRecord
	Activity   *UserMemoryActivityRecord
	Identity   *UserMemoryIdentityRecord
	Preference *UserMemoryPreferenceRecord
	Experience *UserMemoryExperienceRecord
	Source     *UserMemorySourceRecord
	SourceType *string
}

// CreateUserMemoryInput is the parent row payload. Ownership and scope always
// come from UserMemoryStoreOptions.
type CreateUserMemoryInput struct {
	ID             string
	MemoryCategory *string
	MemoryLayer    *string
	MemoryType     *string
	Title          *string
	Summary        *string
	Details        *string
	Status         *string
	State          *string
	UserLocked     *bool
	AccessedCount  *int64
	LastAccessedAt *time.Time
	CapturedAt     *time.Time
	Metadata       map[string]any
	Tags           []string
	AccessedAt     *time.Time
	CreatedAt      *time.Time
	UpdatedAt      *time.Time
}

// UserMemoryUpdate is a partial parent-row patch. Optional distinguishes an
// absent field from an explicit SQL NULL/clear.
type UserMemoryUpdate struct {
	MemoryCategory Optional[*string]
	MemoryLayer    Optional[*string]
	MemoryType     Optional[*string]
	Title          Optional[*string]
	Summary        Optional[*string]
	Details        Optional[*string]
	Status         Optional[*string]
	State          Optional[*string]
	UserLocked     Optional[*bool]
	AccessedCount  Optional[*int64]
	LastAccessedAt Optional[*time.Time]
	CapturedAt     Optional[*time.Time]
	Metadata       Optional[map[string]any]
	Tags           Optional[[]string]
}

// UserMemoryQuery describes one layer query with baseline-aligned filters,
// sorting and offset pagination.
type UserMemoryQuery struct {
	Layer         string
	Categories    []string
	Types         []string
	Statuses      []string
	Tags          []string
	Query         string
	States        []string
	Relationships []string
	Sort          string
	Order         string
	Page          int
	PageSize      int
}

// UserMemoryQueryResult is one page of parent+child detail rows.
type UserMemoryQueryResult struct {
	Items    []UserMemoryDetailRecord
	Page     int
	PageSize int
	Total    int64
}

// CreateUserMemoryContextInput is the child payload for a context memory.
type CreateUserMemoryContextInput struct {
	Base               CreateUserMemoryInput
	AssociatedObjects  []map[string]any
	AssociatedSubjects []map[string]any
	Title              *string
	Description        *string
	Type               *string
	CurrentStatus      *string
	ScoreImpact        *float64
	ScoreUrgency       *float64
	Now                *string
	NextSteps          []string
	OpenQuestions      []string
	FirstSeenAt        *time.Time
	LastEvidenceAt     *time.Time
	SynthesizedAt      *time.Time
	CapturedAt         *time.Time
	Metadata           map[string]any
	Tags               []string
	UserMemoryIDs      []string
}

// CreateUserMemoryActivityInput is the child payload for an activity memory.
type CreateUserMemoryActivityInput struct {
	Base                CreateUserMemoryInput
	AssociatedObjects   []map[string]any
	AssociatedSubjects  []map[string]any
	AssociatedLocations []map[string]any
	Type                string
	Status              string
	Timezone            *string
	StartsAt            *time.Time
	EndsAt              *time.Time
	Notes               *string
	Narrative           *string
	Feedback            *string
	DossierID           *string
	Injectable          *bool
	CapturedAt          *time.Time
	Metadata            map[string]any
	Tags                []string
}

// CreateUserMemoryIdentityInput is the child payload for an identity memory.
type CreateUserMemoryIdentityInput struct {
	Base         CreateUserMemoryInput
	Description  *string
	EpisodicDate *time.Time
	Relationship *string
	Role         *string
	Type         *string
	EntityID     *string
	Metadata     map[string]any
	Tags         []string
	CapturedAt   *time.Time
}

// CreateUserMemoryPreferenceInput is the child payload for a preference memory.
type CreateUserMemoryPreferenceInput struct {
	Base                 CreateUserMemoryInput
	ConclusionDirectives *string
	Type                 *string
	Suggestions          *string
	ScorePriority        *float64
	HolderEntityID       *string
	AppliesToEntityID    *string
	Scope                *string
	EvidenceSource       *string
	EvidenceCount        *int
	LastEvidenceAt       *time.Time
	Metadata             map[string]any
	Tags                 []string
	CapturedAt           *time.Time
}

// CreateUserMemoryExperienceInput is the legacy experience child payload.
type CreateUserMemoryExperienceInput struct {
	Base            CreateUserMemoryInput
	Type            *string
	Situation       *string
	Reasoning       *string
	PossibleOutcome *string
	Action          *string
	KeyLearning     *string
	ScoreConfidence *float64
	Metadata        map[string]any
	Tags            []string
	CapturedAt      *time.Time
}

// UserMemoryActivityUpdate patches mutable activity fields.
type UserMemoryActivityUpdate struct {
	Narrative Optional[*string]
	Notes     Optional[*string]
	Status    Optional[*string]
}

// UserMemoryContextUpdate patches mutable context fields.
type UserMemoryContextUpdate struct {
	CurrentStatus Optional[*string]
	Description   Optional[*string]
	Title         Optional[*string]
}

// UserMemoryIdentityUpdate patches identity fields.
type UserMemoryIdentityUpdate struct {
	Description  Optional[*string]
	EpisodicDate Optional[*time.Time]
	Relationship Optional[*string]
	Role         Optional[*string]
	Type         Optional[*string]
	Tags         Optional[[]string]
	Metadata     Optional[map[string]any]
	EntityID     Optional[*string]
}

// UserMemoryPreferenceUpdate patches preference fields.
type UserMemoryPreferenceUpdate struct {
	ConclusionDirectives Optional[*string]
	Suggestions          Optional[*string]
}

// UserMemoryExperienceUpdate patches legacy experience fields.
type UserMemoryExperienceUpdate struct {
	Type            Optional[*string]
	Situation       Optional[*string]
	Reasoning       Optional[*string]
	PossibleOutcome Optional[*string]
	Action          Optional[*string]
	KeyLearning     Optional[*string]
	ScoreConfidence Optional[*float64]
	Tags            Optional[[]string]
	Metadata        Optional[map[string]any]
}

// UserPersonaDocumentRecord mirrors public.user_memory_persona_documents.
type UserPersonaDocumentRecord struct {
	ID         string
	UserID     *string
	Profile    string
	Tagline    *string
	Persona    *string
	MemoryIDs  []string
	SourceIDs  []string
	Metadata   map[string]any
	Version    int
	CapturedAt time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// UserPersonaDocumentHistoryRecord mirrors public.user_memory_persona_document_histories.
type UserPersonaDocumentHistoryRecord struct {
	ID              string
	UserID          *string
	PersonaID       *string
	Profile         string
	SnapshotPersona *string
	SnapshotTagline *string
	Reasoning       *string
	DiffPersona     *string
	DiffTagline     *string
	Snapshot        *string
	Summary         *string
	EditedBy        *string
	MemoryIDs       []string
	SourceIDs       []string
	Metadata        map[string]any
	PreviousVersion *int
	NextVersion     *int
	CapturedAt      time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// UpsertPersonaParams mirrors UpsertUserPersonaParams. Optional fields preserve
// the distinction between omitted and explicit null/empty values.
type UpsertPersonaParams struct {
	CapturedAt    *time.Time
	DiffPersona   *string
	DiffTagline   *string
	EditedBy      string
	MemoryIDs     Optional[[]string]
	Metadata      Optional[map[string]any]
	MetadataPatch map[string]any
	Persona       string
	Profile       string
	Reasoning     *string
	Snapshot      *string
	SourceIDs     Optional[[]string]
	Tagline       Optional[*string]
}

// UserPersonaUpsertResult contains the current document and optional new history.
type UserPersonaUpsertResult struct {
	Document *UserPersonaDocumentRecord
	History  *UserPersonaDocumentHistoryRecord
}

// UserMemoryContextStorySummary mirrors MemoryContextStorySummary.
type UserMemoryContextStorySummary struct {
	ID             string
	Title          *string
	Status         string
	Now            *string
	NextSteps      []string
	OpenQuestions  []string
	FirstSeenAt    *time.Time
	LastEvidenceAt *time.Time
	DossierCount   int
	EvidenceCount  int
}

// UserMemoryContextStoryEvidence mirrors MemoryContextStoryEvidence.
type UserMemoryContextStoryEvidence struct {
	ID               string
	DossierID        string
	Title            *string
	Narrative        *string
	CapturedAt       time.Time
	SourceTopicID    *string
	SourceTopicTitle *string
	SourceAgentID    *string
}

// UserMemoryContextStoryDossier mirrors MemoryContextStoryDossier.
type UserMemoryContextStoryDossier struct {
	ID             string
	Title          *string
	Now            *string
	Status         string
	FirstSeenAt    *time.Time
	LastEvidenceAt *time.Time
	ActivityCount  int
	Evidence       []UserMemoryContextStoryEvidence
}

// UserMemoryContextStoryList is the GetContextStories response projection.
type UserMemoryContextStoryList struct {
	Stories     []UserMemoryContextStorySummary
	LegacyCount int
	LegacyCap   int
}

// UserMemoryContextStory is the GetContextStory response projection.
type UserMemoryContextStory struct {
	Summary  UserMemoryContextStorySummary
	Dossiers []UserMemoryContextStoryDossier
}

const (
	userMemoryStoryLimit     = 500
	userMemoryEvidenceLimit  = 1000
	userMemoryLegacyCountCap = 100
)

type userMemoryArgBuilder struct {
	args []any
}

func (b *userMemoryArgBuilder) add(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

func (b *userMemoryArgBuilder) addAll(values ...any) []string {
	placeholders := make([]string, len(values))
	for i, value := range values {
		placeholders[i] = b.add(value)
	}
	return placeholders
}

func (b *userMemoryArgBuilder) argsSlice() []any {
	return append([]any(nil), b.args...)
}

func trimmedPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func userMemoryTextArrayArg(values []string) any {
	if values == nil {
		return nil
	}
	return values
}

func userMemoryJSONArrayArg(field string, values []string) (any, error) {
	return encodeJSONArg(field, values)
}

func userMemoryJSONObjectArrayArg(field string, values []map[string]any) (any, error) {
	return encodeJSONArg(field, values)
}

func decodeStringArrayJSON(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func decodeObjectArrayJSON(raw []byte) []map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var values []map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func nullBoolPtr(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	copied := value.Bool
	return &copied
}

func nullInt64Ptr(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	copied := value.Int64
	return &copied
}

func nullIntPtr(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	copied := int(value.Int64)
	return &copied
}

func nullFloat64Ptr(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	copied := value.Float64
	return &copied
}

func nullTimePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	copied := value.Time.UTC()
	return &copied
}

func userMemoryColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"memory_category",
		"memory_layer",
		"memory_type",
		"title",
		"summary",
		"details",
		"status",
		"state",
		"user_locked",
		"accessed_count",
		"last_accessed_at",
		"captured_at",
		"metadata",
		"to_jsonb(tags) AS tags",
		"is_deleted",
		"deleted_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

type userMemoryRaw struct {
	ID             string
	UserID         sql.NullString
	MemoryCategory sql.NullString
	MemoryLayer    sql.NullString
	MemoryType     sql.NullString
	Title          sql.NullString
	Summary        sql.NullString
	Details        sql.NullString
	Status         sql.NullString
	State          sql.NullString
	UserLocked     sql.NullBool
	AccessedCount  sql.NullInt64
	LastAccessedAt time.Time
	CapturedAt     time.Time
	Metadata       []byte
	Tags           []byte
	IsDeleted      sql.NullBool
	DeletedAt      sql.NullTime
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (r *userMemoryRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.MemoryCategory,
		&r.MemoryLayer,
		&r.MemoryType,
		&r.Title,
		&r.Summary,
		&r.Details,
		&r.Status,
		&r.State,
		&r.UserLocked,
		&r.AccessedCount,
		&r.LastAccessedAt,
		&r.CapturedAt,
		&r.Metadata,
		&r.Tags,
		&r.IsDeleted,
		&r.DeletedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userMemoryRaw) record() *UserMemoryRecord {
	return &UserMemoryRecord{
		ID:             r.ID,
		UserID:         nullableStringPtr(r.UserID),
		MemoryCategory: nullableStringPtr(r.MemoryCategory),
		MemoryLayer:    nullableStringPtr(r.MemoryLayer),
		MemoryType:     nullableStringPtr(r.MemoryType),
		Title:          nullableStringPtr(r.Title),
		Summary:        nullableStringPtr(r.Summary),
		Details:        nullableStringPtr(r.Details),
		Status:         nullableStringPtr(r.Status),
		State:          nullableStringPtr(r.State),
		UserLocked:     nullBoolPtr(r.UserLocked),
		AccessedCount:  nullInt64Ptr(r.AccessedCount),
		LastAccessedAt: r.LastAccessedAt.UTC(),
		CapturedAt:     r.CapturedAt.UTC(),
		Metadata:       decodeMetadata(r.Metadata),
		Tags:           decodeStringArrayJSON(r.Tags),
		IsDeleted:      nullBoolPtr(r.IsDeleted),
		DeletedAt:      nullTimePtr(r.DeletedAt),
		AccessedAt:     r.AccessedAt.UTC(),
		CreatedAt:      r.CreatedAt.UTC(),
		UpdatedAt:      r.UpdatedAt.UTC(),
	}
}

func scanUserMemory(row rowScanner) (*UserMemoryRecord, error) {
	var raw userMemoryRaw
	if err := row.Scan(raw.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return raw.record(), nil
}

type userMemoryContextRaw struct {
	ID                 string
	UserID             sql.NullString
	UserMemoryID       sql.NullString
	UserMemoryIDs      []byte
	Metadata           []byte
	Tags               []byte
	AssociatedObjects  []byte
	AssociatedSubjects []byte
	Title              sql.NullString
	Description        sql.NullString
	Type               sql.NullString
	CurrentStatus      sql.NullString
	ScoreImpact        sql.NullFloat64
	ScoreUrgency       sql.NullFloat64
	Now                sql.NullString
	NextSteps          []byte
	OpenQuestions      []byte
	FirstSeenAt        sql.NullTime
	LastEvidenceAt     sql.NullTime
	SynthesizedAt      sql.NullTime
	CapturedAt         time.Time
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (r *userMemoryContextRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.UserMemoryID,
		&r.UserMemoryIDs,
		&r.Metadata,
		&r.Tags,
		&r.AssociatedObjects,
		&r.AssociatedSubjects,
		&r.Title,
		&r.Description,
		&r.Type,
		&r.CurrentStatus,
		&r.ScoreImpact,
		&r.ScoreUrgency,
		&r.Now,
		&r.NextSteps,
		&r.OpenQuestions,
		&r.FirstSeenAt,
		&r.LastEvidenceAt,
		&r.SynthesizedAt,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userMemoryContextRaw) record() *UserMemoryContextRecord {
	return &UserMemoryContextRecord{
		ID:                 r.ID,
		UserID:             nullableStringPtr(r.UserID),
		UserMemoryID:       nullableStringPtr(r.UserMemoryID),
		UserMemoryIDs:      decodeStringArrayJSON(r.UserMemoryIDs),
		Metadata:           decodeMetadata(r.Metadata),
		Tags:               decodeStringArrayJSON(r.Tags),
		AssociatedObjects:  decodeObjectArrayJSON(r.AssociatedObjects),
		AssociatedSubjects: decodeObjectArrayJSON(r.AssociatedSubjects),
		Title:              nullableStringPtr(r.Title),
		Description:        nullableStringPtr(r.Description),
		Type:               nullableStringPtr(r.Type),
		CurrentStatus:      nullableStringPtr(r.CurrentStatus),
		ScoreImpact:        nullFloat64Ptr(r.ScoreImpact),
		ScoreUrgency:       nullFloat64Ptr(r.ScoreUrgency),
		Now:                nullableStringPtr(r.Now),
		NextSteps:          decodeStringArrayJSON(r.NextSteps),
		OpenQuestions:      decodeStringArrayJSON(r.OpenQuestions),
		FirstSeenAt:        nullTimePtr(r.FirstSeenAt),
		LastEvidenceAt:     nullTimePtr(r.LastEvidenceAt),
		SynthesizedAt:      nullTimePtr(r.SynthesizedAt),
		CapturedAt:         r.CapturedAt.UTC(),
		AccessedAt:         r.AccessedAt.UTC(),
		CreatedAt:          r.CreatedAt.UTC(),
		UpdatedAt:          r.UpdatedAt.UTC(),
	}
}

type userMemoryActivityRaw struct {
	ID                  string
	UserID              sql.NullString
	UserMemoryID        sql.NullString
	Metadata            []byte
	Tags                []byte
	Type                string
	Status              string
	Timezone            sql.NullString
	StartsAt            sql.NullTime
	EndsAt              sql.NullTime
	AssociatedObjects   []byte
	AssociatedSubjects  []byte
	AssociatedLocations []byte
	Notes               sql.NullString
	Narrative           sql.NullString
	Feedback            sql.NullString
	DossierID           sql.NullString
	Injectable          bool
	CapturedAt          time.Time
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (r *userMemoryActivityRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.UserMemoryID,
		&r.Metadata,
		&r.Tags,
		&r.Type,
		&r.Status,
		&r.Timezone,
		&r.StartsAt,
		&r.EndsAt,
		&r.AssociatedObjects,
		&r.AssociatedSubjects,
		&r.AssociatedLocations,
		&r.Notes,
		&r.Narrative,
		&r.Feedback,
		&r.DossierID,
		&r.Injectable,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userMemoryActivityRaw) record() *UserMemoryActivityRecord {
	return &UserMemoryActivityRecord{
		ID:                  r.ID,
		UserID:              nullableStringPtr(r.UserID),
		UserMemoryID:        nullableStringPtr(r.UserMemoryID),
		Metadata:            decodeMetadata(r.Metadata),
		Tags:                decodeStringArrayJSON(r.Tags),
		Type:                r.Type,
		Status:              r.Status,
		Timezone:            nullableStringPtr(r.Timezone),
		StartsAt:            nullTimePtr(r.StartsAt),
		EndsAt:              nullTimePtr(r.EndsAt),
		AssociatedObjects:   decodeObjectArrayJSON(r.AssociatedObjects),
		AssociatedSubjects:  decodeObjectArrayJSON(r.AssociatedSubjects),
		AssociatedLocations: decodeObjectArrayJSON(r.AssociatedLocations),
		Notes:               nullableStringPtr(r.Notes),
		Narrative:           nullableStringPtr(r.Narrative),
		Feedback:            nullableStringPtr(r.Feedback),
		DossierID:           nullableStringPtr(r.DossierID),
		Injectable:          r.Injectable,
		CapturedAt:          r.CapturedAt.UTC(),
		AccessedAt:          r.AccessedAt.UTC(),
		CreatedAt:           r.CreatedAt.UTC(),
		UpdatedAt:           r.UpdatedAt.UTC(),
	}
}

type userMemoryIdentityRaw struct {
	ID           string
	UserID       sql.NullString
	UserMemoryID sql.NullString
	Metadata     []byte
	Tags         []byte
	Type         sql.NullString
	Description  sql.NullString
	EpisodicDate sql.NullTime
	Relationship sql.NullString
	Role         sql.NullString
	EntityID     sql.NullString
	CapturedAt   time.Time
	AccessedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (r *userMemoryIdentityRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.UserMemoryID,
		&r.Metadata,
		&r.Tags,
		&r.Type,
		&r.Description,
		&r.EpisodicDate,
		&r.Relationship,
		&r.Role,
		&r.EntityID,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userMemoryIdentityRaw) record() *UserMemoryIdentityRecord {
	return &UserMemoryIdentityRecord{
		ID:           r.ID,
		UserID:       nullableStringPtr(r.UserID),
		UserMemoryID: nullableStringPtr(r.UserMemoryID),
		Metadata:     decodeMetadata(r.Metadata),
		Tags:         decodeStringArrayJSON(r.Tags),
		Type:         nullableStringPtr(r.Type),
		Description:  nullableStringPtr(r.Description),
		EpisodicDate: nullTimePtr(r.EpisodicDate),
		Relationship: nullableStringPtr(r.Relationship),
		Role:         nullableStringPtr(r.Role),
		EntityID:     nullableStringPtr(r.EntityID),
		CapturedAt:   r.CapturedAt.UTC(),
		AccessedAt:   r.AccessedAt.UTC(),
		CreatedAt:    r.CreatedAt.UTC(),
		UpdatedAt:    r.UpdatedAt.UTC(),
	}
}

type userMemoryPreferenceRaw struct {
	ID                   string
	UserID               sql.NullString
	UserMemoryID         sql.NullString
	Metadata             []byte
	Tags                 []byte
	ConclusionDirectives sql.NullString
	Type                 sql.NullString
	Suggestions          sql.NullString
	ScorePriority        sql.NullFloat64
	HolderEntityID       sql.NullString
	AppliesToEntityID    sql.NullString
	Scope                sql.NullString
	EvidenceSource       sql.NullString
	EvidenceCount        int
	LastEvidenceAt       sql.NullTime
	CapturedAt           time.Time
	AccessedAt           time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (r *userMemoryPreferenceRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.UserMemoryID,
		&r.Metadata,
		&r.Tags,
		&r.ConclusionDirectives,
		&r.Type,
		&r.Suggestions,
		&r.ScorePriority,
		&r.HolderEntityID,
		&r.AppliesToEntityID,
		&r.Scope,
		&r.EvidenceSource,
		&r.EvidenceCount,
		&r.LastEvidenceAt,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userMemoryPreferenceRaw) record() *UserMemoryPreferenceRecord {
	return &UserMemoryPreferenceRecord{
		ID:                   r.ID,
		UserID:               nullableStringPtr(r.UserID),
		UserMemoryID:         nullableStringPtr(r.UserMemoryID),
		Metadata:             decodeMetadata(r.Metadata),
		Tags:                 decodeStringArrayJSON(r.Tags),
		ConclusionDirectives: nullableStringPtr(r.ConclusionDirectives),
		Type:                 nullableStringPtr(r.Type),
		Suggestions:          nullableStringPtr(r.Suggestions),
		ScorePriority:        nullFloat64Ptr(r.ScorePriority),
		HolderEntityID:       nullableStringPtr(r.HolderEntityID),
		AppliesToEntityID:    nullableStringPtr(r.AppliesToEntityID),
		Scope:                nullableStringPtr(r.Scope),
		EvidenceSource:       nullableStringPtr(r.EvidenceSource),
		EvidenceCount:        r.EvidenceCount,
		LastEvidenceAt:       nullTimePtr(r.LastEvidenceAt),
		CapturedAt:           r.CapturedAt.UTC(),
		AccessedAt:           r.AccessedAt.UTC(),
		CreatedAt:            r.CreatedAt.UTC(),
		UpdatedAt:            r.UpdatedAt.UTC(),
	}
}

type userMemoryExperienceRaw struct {
	ID              string
	UserID          sql.NullString
	UserMemoryID    sql.NullString
	Metadata        []byte
	Tags            []byte
	Type            sql.NullString
	Situation       sql.NullString
	Reasoning       sql.NullString
	PossibleOutcome sql.NullString
	Action          sql.NullString
	KeyLearning     sql.NullString
	ScoreConfidence sql.NullFloat64
	CapturedAt      time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (r *userMemoryExperienceRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.UserMemoryID,
		&r.Metadata,
		&r.Tags,
		&r.Type,
		&r.Situation,
		&r.Reasoning,
		&r.PossibleOutcome,
		&r.Action,
		&r.KeyLearning,
		&r.ScoreConfidence,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userMemoryExperienceRaw) record() *UserMemoryExperienceRecord {
	return &UserMemoryExperienceRecord{
		ID:              r.ID,
		UserID:          nullableStringPtr(r.UserID),
		UserMemoryID:    nullableStringPtr(r.UserMemoryID),
		Metadata:        decodeMetadata(r.Metadata),
		Tags:            decodeStringArrayJSON(r.Tags),
		Type:            nullableStringPtr(r.Type),
		Situation:       nullableStringPtr(r.Situation),
		Reasoning:       nullableStringPtr(r.Reasoning),
		PossibleOutcome: nullableStringPtr(r.PossibleOutcome),
		Action:          nullableStringPtr(r.Action),
		KeyLearning:     nullableStringPtr(r.KeyLearning),
		ScoreConfidence: nullFloat64Ptr(r.ScoreConfidence),
		CapturedAt:      r.CapturedAt.UTC(),
		AccessedAt:      r.AccessedAt.UTC(),
		CreatedAt:       r.CreatedAt.UTC(),
		UpdatedAt:       r.UpdatedAt.UTC(),
	}
}
