package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// Expertise store scope sentinels. Missing or out-of-scope rows in
// domain-scoped writes report the relevant sentinel so API adapters can map
// them to ConnectRPC NotFound without leaking database details.
var (
	ErrExpertiseNotFound        = fmt.Errorf("%w: expertise", ErrNotFound)
	ErrExpertiseDomainNotFound  = fmt.Errorf("%w: expertise domain", ErrNotFound)
	ErrExpertiseLessonNotFound  = fmt.Errorf("%w: expertise lesson", ErrNotFound)
	ErrExpertiseBindingNotFound = fmt.Errorf("%w: expertise binding", ErrNotFound)
	ErrExpertiseHitNotFound     = fmt.Errorf("%w: expertise hit", ErrNotFound)
	ErrExpertiseInsightNotFound = fmt.Errorf("%w: expertise insight", ErrNotFound)
)

// ExpertiseStoreOptions configures per-request expertise stores. UserID is the
// authenticated caller; WorkspaceID follows buildWorkspaceWhere (nil or blank
// selects personal mode, otherwise workspace mode). Clock supplies explicit
// timestamp writes; nil means time.Now.
type ExpertiseStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

type expertiseScope struct {
	userID      string
	workspaceID string
}

func newExpertiseScope(userID string, workspaceID *string) expertiseScope {
	scope := expertiseScope{userID: userID}
	if workspaceID != nil {
		scope.workspaceID = strings.TrimSpace(*workspaceID)
	}
	return scope
}

// expertiseSQLBuilder tracks bound arguments in append order so every
// predicate fragment references the right positional placeholder.
type expertiseSQLBuilder struct {
	args []any
}

func (b *expertiseSQLBuilder) add(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

// workspaceVisibilityPredicate renders the buildWorkspaceWhere predicate for a
// table carrying user_id, workspace_id, visibility and optionally is_deleted.
// Personal mode ignores visibility and applies is_deleted IS NOT TRUE when
// requested; workspace mode includes public/own-private rows.
func (b *expertiseSQLBuilder) workspaceVisibilityPredicate(
	alias string,
	scope expertiseScope,
	withTrashedFilter bool,
) string {
	trash := ""
	if withTrashedFilter {
		trash = fmt.Sprintf(" AND %s.is_deleted IS NOT TRUE", alias)
	}
	if scope.workspaceID == "" {
		user := b.add(scope.userID)
		return fmt.Sprintf("(%s.user_id = %s AND %s.workspace_id IS NULL%s)", alias, user, alias, trash)
	}
	workspace := b.add(scope.workspaceID)
	user := b.add(scope.userID)
	return fmt.Sprintf(
		"(%s.workspace_id = %s AND (%s.visibility IS NULL OR %s.visibility = 'public' OR (%s.visibility IN ('private', 'owner') AND %s.user_id = %s))%s)",
		alias, workspace, alias, alias, alias, alias, user, trash,
	)
}

// domainPredicate renders domainScopeWhere over expertise_domains aliased as
// alias (no is_deleted column, no trash filter).
func (b *expertiseSQLBuilder) domainPredicate(alias string, scope expertiseScope) string {
	return b.workspaceVisibilityPredicate(alias, scope, false)
}

// insightPredicate renders buildWorkspaceWhere over expertise_insights, which
// has no visibility column.
func (b *expertiseSQLBuilder) insightPredicate(alias string, scope expertiseScope) string {
	if scope.workspaceID == "" {
		user := b.add(scope.userID)
		return fmt.Sprintf("(%s.user_id = %s AND %s.workspace_id IS NULL)", alias, user, alias)
	}
	workspace := b.add(scope.workspaceID)
	return fmt.Sprintf("(%s.workspace_id = %s)", alias, workspace)
}

// ownerBindingPredicate renders the "always-on owner" binding arm: the caller's
// workspace in workspace mode or the caller's user binding in personal mode.
func (b *expertiseSQLBuilder) ownerBindingPredicate(alias string, scope expertiseScope) string {
	if scope.workspaceID != "" {
		return fmt.Sprintf("%s.bound_workspace_id = %s", alias, b.add(scope.workspaceID))
	}
	return fmt.Sprintf("%s.bound_user_id = %s", alias, b.add(scope.userID))
}

// bindingWorkspaceScope filters bindings by the row's workspace_id: personal
// rows carry NULL workspace_id, workspace rows carry the active workspace.
func (b *expertiseSQLBuilder) bindingWorkspaceScope(alias string, scope expertiseScope) string {
	if scope.workspaceID == "" {
		return fmt.Sprintf("%s.workspace_id IS NULL", alias)
	}
	return fmt.Sprintf("%s.workspace_id = %s", alias, b.add(scope.workspaceID))
}

func (b *expertiseSQLBuilder) ownerScopeExact(alias string, scope expertiseScope) string {
	if scope.workspaceID == "" {
		return fmt.Sprintf("(%s.user_id = %s AND %s.workspace_id IS NULL)", alias, b.add(scope.userID), alias)
	}
	return fmt.Sprintf("%s.workspace_id = %s", alias, b.add(scope.workspaceID))
}

type expertiseQueryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func expertiseContextErr(op string, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	return nil
}

func expertiseInvalid(op, message string) error {
	return fmt.Errorf("knowledge/store: %s: %w: %s", op, ErrInvalidInput, message)
}

func expertiseRequiredID(op, field, value string) error {
	if strings.TrimSpace(value) == "" {
		return expertiseInvalid(op, field+" is required")
	}
	return nil
}

func expertiseJSONArg(field string, value any) (any, error) {
	encoded, err := encodeJSONArg(field, value)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %w: %v", ErrInvalidInput, err)
	}
	return encoded, nil
}

func expertiseJSONBytes(raw []byte) any {
	return decodeJSONValue(raw)
}

func expertiseStringSliceFromJSON(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func expertiseSectionsFromJSON(raw []byte) []core.ExpertiseLessonSection {
	if len(raw) == 0 {
		return nil
	}
	var sections []core.ExpertiseLessonSection
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil
	}
	return sections
}

func expertiseStringSliceFromTextArray(raw sql.NullString) []string {
	if !raw.Valid || raw.String == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw.String), &values); err != nil {
		return nil
	}
	return values
}

func expertiseNullableStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}

func expertiseNullableIntPtr(value sql.NullInt32) *int {
	if !value.Valid {
		return nil
	}
	v := int(value.Int32)
	return &v
}

func expertiseNullableInt64Ptr(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	v := int(value.Int64)
	return &v
}

func expertiseNullableTimePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	v := value.Time
	return &v
}

func expertiseNullableFloatPtr(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	v := value.Float64
	return &v
}

func expertiseFloatArg(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func expertiseIntPtrArg(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func expertiseStringPtrArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func expertiseTimePtrArg(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

// ExpertiseDomainRecord is the full expertise_domains row.
type ExpertiseDomainRecord struct {
	ID                   string
	Slug                 string
	Title                string
	Description          *string
	UserID               string
	WorkspaceID          *string
	Visibility           string
	Source               string
	ParentDomainID       *string
	DomainFilter         string
	OutOfScope           *string
	Layers               any
	LayerSource          string
	CanonEntries         any
	CanonDocumentID      *string
	Flow                 any
	EvidenceSpec         any
	LessonBaseDocumentID *string
	AnchorCandidates     any
	AnchorChosenAt       *time.Time
	AnchorChosenByUserID *string
	SeedState            string
	SeedRunID            *string
	AccessedAt           time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

const expertiseDomainColumns = `id, slug, title, description, user_id, workspace_id,
	visibility, source, parent_domain_id, domain_filter, out_of_scope, layers,
	layer_source, canon_entries, canon_document_id, flow, evidence_spec,
	lesson_base_document_id, anchor_candidates, anchor_chosen_at,
	anchor_chosen_by_user_id, seed_state, seed_run_id::text, accessed_at, created_at,
	updated_at`

type expertiseDomainScanAux struct {
	description          sql.NullString
	workspaceID          sql.NullString
	parentDomainID       sql.NullString
	outOfScope           sql.NullString
	layersRaw            []byte
	canonEntriesRaw      []byte
	canonDocumentID      sql.NullString
	flowRaw              []byte
	evidenceSpecRaw      []byte
	lessonBaseDocumentID sql.NullString
	anchorCandidatesRaw  []byte
	anchorChosenAt       sql.NullTime
	anchorChosenByUserID sql.NullString
	seedRunID            sql.NullString
}

func (a *expertiseDomainScanAux) dest(rec *ExpertiseDomainRecord) []any {
	return []any{
		&rec.ID, &rec.Slug, &rec.Title, &a.description, &rec.UserID, &a.workspaceID,
		&rec.Visibility, &rec.Source, &a.parentDomainID, &rec.DomainFilter, &a.outOfScope,
		&a.layersRaw, &rec.LayerSource, &a.canonEntriesRaw, &a.canonDocumentID,
		&a.flowRaw, &a.evidenceSpecRaw, &a.lessonBaseDocumentID, &a.anchorCandidatesRaw,
		&a.anchorChosenAt, &a.anchorChosenByUserID, &rec.SeedState, &a.seedRunID,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	}
}

func scanExpertiseDomain(row rowScanner) (*ExpertiseDomainRecord, error) {
	rec := &ExpertiseDomainRecord{}
	aux := &expertiseDomainScanAux{}
	err := row.Scan(aux.dest(rec)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Description = expertiseNullableStringPtr(aux.description)
	rec.WorkspaceID = expertiseNullableStringPtr(aux.workspaceID)
	rec.ParentDomainID = expertiseNullableStringPtr(aux.parentDomainID)
	rec.OutOfScope = expertiseNullableStringPtr(aux.outOfScope)
	rec.Layers = expertiseJSONBytes(aux.layersRaw)
	rec.CanonEntries = expertiseJSONBytes(aux.canonEntriesRaw)
	rec.CanonDocumentID = expertiseNullableStringPtr(aux.canonDocumentID)
	rec.Flow = expertiseJSONBytes(aux.flowRaw)
	rec.EvidenceSpec = expertiseJSONBytes(aux.evidenceSpecRaw)
	rec.LessonBaseDocumentID = expertiseNullableStringPtr(aux.lessonBaseDocumentID)
	rec.AnchorCandidates = expertiseJSONBytes(aux.anchorCandidatesRaw)
	rec.AnchorChosenAt = expertiseNullableTimePtr(aux.anchorChosenAt)
	rec.AnchorChosenByUserID = expertiseNullableStringPtr(aux.anchorChosenByUserID)
	rec.SeedRunID = expertiseNullableStringPtr(aux.seedRunID)
	return rec, nil
}

// ExpertiseBindingRecord is the full expertise_bindings row.
type ExpertiseBindingRecord struct {
	ID               string
	DomainID         string
	AgentID          *string
	ProjectID        *string
	BoundWorkspaceID *string
	BoundUserID      *string
	ContributionMode string
	AddedByUserID    *string
	WorkspaceID      *string
	Enabled          bool
	SortOrder        int
	AccessedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

const expertiseBindingColumns = `id::text, domain_id, agent_id, project_id,
	bound_workspace_id, bound_user_id, contribution_mode, added_by_user_id,
	workspace_id, enabled, sort_order, accessed_at, created_at, updated_at`

func scanExpertiseBinding(row rowScanner) (*ExpertiseBindingRecord, error) {
	rec := &ExpertiseBindingRecord{}
	var agentID, projectID, boundWorkspaceID, boundUserID, addedByUserID, workspaceID sql.NullString
	err := row.Scan(
		&rec.ID, &rec.DomainID, &agentID, &projectID, &boundWorkspaceID, &boundUserID,
		&rec.ContributionMode, &addedByUserID, &workspaceID, &rec.Enabled, &rec.SortOrder,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.AgentID = expertiseNullableStringPtr(agentID)
	rec.ProjectID = expertiseNullableStringPtr(projectID)
	rec.BoundWorkspaceID = expertiseNullableStringPtr(boundWorkspaceID)
	rec.BoundUserID = expertiseNullableStringPtr(boundUserID)
	rec.AddedByUserID = expertiseNullableStringPtr(addedByUserID)
	rec.WorkspaceID = expertiseNullableStringPtr(workspaceID)
	return rec, nil
}

// ExpertiseBindingSummary is the binding projection returned when listing
// domains bound to a carrier.
type ExpertiseBindingSummary struct {
	ID               string
	ContributionMode string
	Enabled          bool
	SortOrder        int
}

// ExpertiseBoundDomain pairs a visible domain with the first matching binding
// (listDomainsBoundTo deduplicates by domain id).
type ExpertiseBoundDomain struct {
	Domain  *ExpertiseDomainRecord
	Binding ExpertiseBindingSummary
}

// ExpertiseLessonRecord is the full expertise_lessons row.
type ExpertiseLessonRecord struct {
	ID                  string
	DomainID            string
	CreatedByUserID     *string
	Code                string
	Polarity            string
	Title               string
	Sections            []core.ExpertiseLessonSection
	Layer               *string
	Tags                []string
	CanonAnchor         *string
	OriginRunID         *string
	OriginHitID         *string
	Status              string
	RejectedReason      *string
	SalvagedFromID      *string
	RetiredAt           *time.Time
	Compilability       string
	CompiledCriterionID *string
	HitCount            int
	HitRunCount         int
	FalsePositiveCount  int
	LastHitAt           *time.Time
	LastHitRunID        *string
	GeneralizedFromIDs  []string
	Specificity         *string
	ExampleCount        int
	CurrentRevision     int
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
	ReasonKind          *string
	ReasonSource        *string
	Backtest            any
	SortOrder           *int
	Enforcement         *string
	Direction           *string
}

// expertiseLessonSelectColumns reads tags through array_to_json so SQL NULL
// stays distinguishable from an empty array without a custom array codec.
const expertiseLessonSelectColumns = `l.id::text, l.domain_id, l.created_by_user_id, l.code,
	l.polarity, l.title, l.sections, l.layer, array_to_json(l.tags)::text,
	l.canon_anchor, l.origin_run_id::text, l.origin_hit_id::text, l.status, l.rejected_reason,
	l.salvaged_from_id::text, l.retired_at, l.compilability, l.compiled_criterion_id::text,
	l.hit_count, l.hit_run_count, l.false_positive_count, l.last_hit_at,
	l.last_hit_run_id::text, l.generalized_from_ids, l.specificity, l.example_count,
	l.current_revision, l.accessed_at, l.created_at, l.updated_at, l.reason_kind,
	l.reason_source, l.backtest, l.sort_order, l.enforcement, l.direction`

func scanExpertiseLesson(row rowScanner) (*ExpertiseLessonRecord, error) {
	rec := &ExpertiseLessonRecord{}
	var (
		createdByUserID, layer, canonAnchor, originRunID, originHitID sql.NullString
		rejectedReason, salvagedFromID, compiledCriterionID           sql.NullString
		lastHitRunID, specificity, reasonKind, reasonSource           sql.NullString
		enforcement, direction, tagsRaw                               sql.NullString
		retiredAt, lastHitAt                                          sql.NullTime
		sectionsRaw, generalizedFromIDsRaw, backtestRaw               []byte
		sortOrder                                                     sql.NullInt32
	)
	err := row.Scan(
		&rec.ID, &rec.DomainID, &createdByUserID, &rec.Code, &rec.Polarity, &rec.Title,
		&sectionsRaw, &layer, &tagsRaw, &canonAnchor, &originRunID, &originHitID,
		&rec.Status, &rejectedReason, &salvagedFromID, &retiredAt, &rec.Compilability,
		&compiledCriterionID, &rec.HitCount, &rec.HitRunCount, &rec.FalsePositiveCount,
		&lastHitAt, &lastHitRunID, &generalizedFromIDsRaw, &specificity, &rec.ExampleCount,
		&rec.CurrentRevision, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt, &reasonKind,
		&reasonSource, &backtestRaw, &sortOrder, &enforcement, &direction,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.CreatedByUserID = expertiseNullableStringPtr(createdByUserID)
	rec.Sections = expertiseSectionsFromJSON(sectionsRaw)
	rec.Layer = expertiseNullableStringPtr(layer)
	rec.Tags = expertiseStringSliceFromTextArray(tagsRaw)
	rec.CanonAnchor = expertiseNullableStringPtr(canonAnchor)
	rec.OriginRunID = expertiseNullableStringPtr(originRunID)
	rec.OriginHitID = expertiseNullableStringPtr(originHitID)
	rec.RejectedReason = expertiseNullableStringPtr(rejectedReason)
	rec.SalvagedFromID = expertiseNullableStringPtr(salvagedFromID)
	rec.RetiredAt = expertiseNullableTimePtr(retiredAt)
	rec.CompiledCriterionID = expertiseNullableStringPtr(compiledCriterionID)
	rec.LastHitAt = expertiseNullableTimePtr(lastHitAt)
	rec.LastHitRunID = expertiseNullableStringPtr(lastHitRunID)
	if len(generalizedFromIDsRaw) > 0 {
		_ = json.Unmarshal(generalizedFromIDsRaw, &rec.GeneralizedFromIDs)
	}
	rec.Specificity = expertiseNullableStringPtr(specificity)
	rec.ReasonKind = expertiseNullableStringPtr(reasonKind)
	rec.ReasonSource = expertiseNullableStringPtr(reasonSource)
	rec.Backtest = expertiseJSONBytes(backtestRaw)
	rec.SortOrder = expertiseNullableIntPtr(sortOrder)
	rec.Enforcement = expertiseNullableStringPtr(enforcement)
	rec.Direction = expertiseNullableStringPtr(direction)
	return rec, nil
}

// ExpertiseLessonWithTier pairs a lesson with its computed usage tier.
type ExpertiseLessonWithTier struct {
	Lesson *ExpertiseLessonRecord
	Tier   string
}

// ExpertiseLessonHitRecord is one hit of a lesson joined with its run and
// optional topic title (baseline listLessonHits).
type ExpertiseLessonHitRecord struct {
	CreatedAt   time.Time
	Example     *string
	Note        *string
	Outcome     string
	RunIndex    int
	RunTitle    string
	Severity    *string
	SubjectID   string
	SubjectType string
	Where       *string
}

// ExpertiseLessonRevisionView is one edit-history entry as returned by
// listLessonRevisions (baseline does not project sections in the list).
type ExpertiseLessonRevisionView struct {
	ID        string
	Revision  int
	Feedback  *string
	ChangedBy string
	Kind      string
	PrevTitle *string
	CreatedAt time.Time
	ByViewer  bool
}

// ExpertiseLessonSourceRecord is one lineage hit as returned by
// listLessonSources.
type ExpertiseLessonSourceRecord struct {
	AcceptanceID    *string
	CheckTitle      *string
	CreatedAt       time.Time
	Example         *string
	DocumentFileID  *string
	DocumentID      *string
	FromAcceptance  bool
	MaterialType    *string
	ID              string
	MessageID       *string
	ReviewerComment *string
	RoundIndex      *int
	Severity        *string
	TopicAgentID    *string
	TopicID         *string
	UserDecision    *string
	Where           *string
}

// ExpertiseGroupAgentRecord is the visible agent summary embedded in a rule
// group owner.
type ExpertiseGroupAgentRecord struct {
	Avatar          *string
	BackgroundColor *string
	ID              string
	Title           *string
}

// ExpertiseGroupOwnerRecord mirrors ExpertiseGroupOwner in the baseline rules
// listing.
type ExpertiseGroupOwnerRecord struct {
	Kind  string
	Agent *ExpertiseGroupAgentRecord
}

// ExpertiseRuleLessonRecord is one rule entry of a group.
type ExpertiseRuleLessonRecord struct {
	Lesson               *ExpertiseLessonRecord
	ConversationHitCount int
	MaterialHitCount     int
	RejectionHitCount    int
	Authored             bool
}

// ExpertiseRuleScopeRecord is one mount scope of a group.
type ExpertiseRuleScopeRecord struct {
	ID    string
	Kind  string
	Title *string
}

// ExpertiseRuleGroupRecord is one group returned by listRules.
type ExpertiseRuleGroupRecord struct {
	Owner        ExpertiseGroupOwnerRecord
	DomainID     string
	DomainTitle  string
	DomainFilter string
	OutOfScope   *string
	Rules        []ExpertiseRuleLessonRecord
	Scopes       []ExpertiseRuleScopeRecord
}

// ExpertiseInsightRecord is the full expertise_insights row.
type ExpertiseInsightRecord struct {
	ID                     string
	DomainID               *string
	UserID                 *string
	WorkspaceID            *string
	Kind                   string
	Headline               string
	Body                   string
	ActionLabel            *string
	ActionTarget           any
	Evidence               any
	Confidence             *float64
	Status                 string
	DismissReason          *string
	StaleAfterRunIndex     *int
	GeneratedByOperationID *string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

const expertiseInsightColumns = `id::text, domain_id, user_id, workspace_id, kind, headline,
	body, action_label, action_target, evidence, confidence, status,
	dismiss_reason, stale_after_run_index, generated_by_operation_id,
	created_at, updated_at`

func scanExpertiseInsight(row rowScanner) (*ExpertiseInsightRecord, error) {
	rec := &ExpertiseInsightRecord{}
	var (
		domainID, userID, workspaceID, actionLabel sql.NullString
		dismissReason, generatedByOperationID      sql.NullString
		actionTargetRaw, evidenceRaw               []byte
		confidence                                 sql.NullFloat64
		staleAfterRunIndex                         sql.NullInt32
	)
	err := row.Scan(
		&rec.ID, &domainID, &userID, &workspaceID, &rec.Kind, &rec.Headline, &rec.Body,
		&actionLabel, &actionTargetRaw, &evidenceRaw, &confidence, &rec.Status,
		&dismissReason, &staleAfterRunIndex, &generatedByOperationID,
		&rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.DomainID = expertiseNullableStringPtr(domainID)
	rec.UserID = expertiseNullableStringPtr(userID)
	rec.WorkspaceID = expertiseNullableStringPtr(workspaceID)
	rec.ActionLabel = expertiseNullableStringPtr(actionLabel)
	rec.ActionTarget = expertiseJSONBytes(actionTargetRaw)
	rec.Evidence = expertiseJSONBytes(evidenceRaw)
	rec.Confidence = expertiseNullableFloatPtr(confidence)
	rec.DismissReason = expertiseNullableStringPtr(dismissReason)
	rec.StaleAfterRunIndex = expertiseNullableIntPtr(staleAfterRunIndex)
	rec.GeneratedByOperationID = expertiseNullableStringPtr(generatedByOperationID)
	return rec, nil
}

// ExpertiseSnapshotRecord is the full expertise_domain_snapshots row.
type ExpertiseSnapshotRecord struct {
	ID            string
	DomainID      string
	RunID         *string
	RunIndex      int
	LearnedTotal  int
	RetiredTotal  int
	ActiveCount   int
	CompiledCount int
	LayerCounts   any
	PInf          *float64
	Tau           *float64
	Maturity      *float64
	FitSampleSize *int
	FitR2         *float64
	FitConfidence *string
	FitComputedAt *time.Time
	TauPinned     bool
	ObservedSpan  *float64
	PlateauKind   *string
	LayerCoverage *float64
	CanonCoverage *float64
	ActiveRate    *float64
	CapturedAt    time.Time
}

const expertiseSnapshotColumns = `s.id::text, s.domain_id, s.run_id::text, s.run_index,
	s.learned_total, s.retired_total, s.active_count, s.compiled_count,
	s.layer_counts, s.p_inf::double precision, s.tau::double precision,
	s.maturity::double precision, s.fit_sample_size, s.fit_r2::double precision,
	s.fit_confidence, s.fit_computed_at, s.tau_pinned,
	s.observed_span::double precision, s.plateau_kind,
	s.layer_coverage::double precision, s.canon_coverage::double precision,
	s.active_rate::double precision, s.captured_at`

func scanExpertiseSnapshot(row rowScanner) (*ExpertiseSnapshotRecord, error) {
	rec := &ExpertiseSnapshotRecord{}
	var (
		runID, fitConfidence, plateauKind        sql.NullString
		layerCountsRaw                           []byte
		pInf, tau, maturity, fitR2, observedSpan sql.NullFloat64
		layerCoverage, canonCoverage, activeRate sql.NullFloat64
		fitSampleSize                            sql.NullInt32
		fitComputedAt                            sql.NullTime
	)
	err := row.Scan(
		&rec.ID, &rec.DomainID, &runID, &rec.RunIndex, &rec.LearnedTotal,
		&rec.RetiredTotal, &rec.ActiveCount, &rec.CompiledCount, &layerCountsRaw,
		&pInf, &tau, &maturity, &fitSampleSize, &fitR2, &fitConfidence,
		&fitComputedAt, &rec.TauPinned, &observedSpan, &plateauKind,
		&layerCoverage, &canonCoverage, &activeRate, &rec.CapturedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.RunID = expertiseNullableStringPtr(runID)
	rec.LayerCounts = expertiseJSONBytes(layerCountsRaw)
	rec.PInf = expertiseNullableFloatPtr(pInf)
	rec.Tau = expertiseNullableFloatPtr(tau)
	rec.Maturity = expertiseNullableFloatPtr(maturity)
	rec.FitSampleSize = expertiseNullableIntPtr(fitSampleSize)
	rec.FitR2 = expertiseNullableFloatPtr(fitR2)
	rec.FitConfidence = expertiseNullableStringPtr(fitConfidence)
	rec.FitComputedAt = expertiseNullableTimePtr(fitComputedAt)
	rec.ObservedSpan = expertiseNullableFloatPtr(observedSpan)
	rec.PlateauKind = expertiseNullableStringPtr(plateauKind)
	rec.LayerCoverage = expertiseNullableFloatPtr(layerCoverage)
	rec.CanonCoverage = expertiseNullableFloatPtr(canonCoverage)
	rec.ActiveRate = expertiseNullableFloatPtr(activeRate)
	return rec, nil
}

// ExpertiseRunRecord is the full expertise_runs row.
type ExpertiseRunRecord struct {
	ID             string
	DomainID       string
	RunIndex       int
	IsSeedRun      bool
	ActorType      string
	ActorID        string
	SubjectType    string
	SubjectID      string
	WindowStart    *time.Time
	WindowEnd      *time.Time
	ReflectionKey  *string
	HadHumanInLoop bool
	UserID         *string
	WorkspaceID    *string
	InstanceCount  int
	RefineCount    int
	NewCount       int
	StartedAt      time.Time
	CompletedAt    *time.Time
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

const expertiseRunColumns = `id::text, domain_id, run_index, is_seed_run, actor_type,
	actor_id, subject_type, subject_id, window_start, window_end, reflection_key,
	had_human_in_loop, user_id, workspace_id, instance_count, refine_count,
	new_count, started_at, completed_at, accessed_at, created_at, updated_at`

func scanExpertiseRun(row rowScanner) (*ExpertiseRunRecord, error) {
	rec := &ExpertiseRunRecord{}
	var (
		windowStart, windowEnd, completedAt sql.NullTime
		reflectionKey, userID, workspaceID  sql.NullString
	)
	err := row.Scan(
		&rec.ID, &rec.DomainID, &rec.RunIndex, &rec.IsSeedRun, &rec.ActorType,
		&rec.ActorID, &rec.SubjectType, &rec.SubjectID, &windowStart, &windowEnd,
		&reflectionKey, &rec.HadHumanInLoop, &userID, &workspaceID,
		&rec.InstanceCount, &rec.RefineCount, &rec.NewCount, &rec.StartedAt,
		&completedAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.WindowStart = expertiseNullableTimePtr(windowStart)
	rec.WindowEnd = expertiseNullableTimePtr(windowEnd)
	rec.ReflectionKey = expertiseNullableStringPtr(reflectionKey)
	rec.UserID = expertiseNullableStringPtr(userID)
	rec.WorkspaceID = expertiseNullableStringPtr(workspaceID)
	rec.CompletedAt = expertiseNullableTimePtr(completedAt)
	return rec, nil
}

// ExpertiseHitRecord is the full expertise_hits row.
type ExpertiseHitRecord struct {
	ID                  string
	RunID               string
	LessonID            string
	DomainID            string
	Outcome             string
	Where               *string
	Note                *string
	Example             *string
	Severity            *string
	EvidenceID          *string
	OperationID         *string
	SourceCheckResultID *string
	SourceMessageID     *string
	UserDecision        *string
	UserDecisionAt      *time.Time
	CreatedAt           time.Time
}

const expertiseHitColumns = `id::text, run_id::text, lesson_id::text, domain_id, outcome, "where",
	note, example, severity, evidence_id::text, operation_id, source_check_result_id::text,
	source_message_id, user_decision, user_decision_at, created_at`

func scanExpertiseHit(row rowScanner) (*ExpertiseHitRecord, error) {
	rec := &ExpertiseHitRecord{}
	var (
		where, note, example, severity, evidenceID        sql.NullString
		operationID, sourceCheckResultID, sourceMessageID sql.NullString
		userDecision                                      sql.NullString
		userDecisionAt                                    sql.NullTime
	)
	err := row.Scan(
		&rec.ID, &rec.RunID, &rec.LessonID, &rec.DomainID, &rec.Outcome, &where,
		&note, &example, &severity, &evidenceID, &operationID, &sourceCheckResultID,
		&sourceMessageID, &userDecision, &userDecisionAt, &rec.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Where = expertiseNullableStringPtr(where)
	rec.Note = expertiseNullableStringPtr(note)
	rec.Example = expertiseNullableStringPtr(example)
	rec.Severity = expertiseNullableStringPtr(severity)
	rec.EvidenceID = expertiseNullableStringPtr(evidenceID)
	rec.OperationID = expertiseNullableStringPtr(operationID)
	rec.SourceCheckResultID = expertiseNullableStringPtr(sourceCheckResultID)
	rec.SourceMessageID = expertiseNullableStringPtr(sourceMessageID)
	rec.UserDecision = expertiseNullableStringPtr(userDecision)
	rec.UserDecisionAt = expertiseNullableTimePtr(userDecisionAt)
	return rec, nil
}

// ExpertiseHitDecisionRecord is the returning row of SetHitDecision.
type ExpertiseHitDecisionRecord struct {
	ID             string
	UserDecision   *string
	UserDecisionAt *time.Time
}

// ExpertiseReliabilityRecord is one pass/violation count per run.
type ExpertiseReliabilityRecord struct {
	DomainID  string
	RunIndex  int
	Pass      int
	Violation int
}

// ExpertiseHumanFlagRecord is the had_human_in_loop flag for one run.
type ExpertiseHumanFlagRecord struct {
	RunIndex       int
	HadHumanInLoop bool
}

// ExpertiseSeriesRecord is one snapshot point for a domain.
type ExpertiseSeriesRecord struct {
	DomainID      string
	RunIndex      int
	ActiveCount   int
	LearnedTotal  int
	CompiledCount int
}

// ExpertiseLessonStatsRecord mirrors ExpertiseModel.lessonStats.
type ExpertiseLessonStatsRecord struct {
	Total  int
	Hits   int
	Unused int
}

// ExpertiseCanonAnchorCounts mirrors ExpertiseModel.canonAnchorCounts.
type ExpertiseCanonAnchorCounts struct {
	ByKey      map[string]int
	Unanchored int
}

// CreateExpertiseDomainInput mirrors createDomain params in
// packages/database/src/models/expertise/domains.ts:31-50.
type ExpertiseDomainCarrier struct {
	Type string // agent | project | user
	ID   string
}

type CreateExpertiseDomainInput struct {
	ID            string
	Slug          string
	Brief         string
	Title         string
	DomainFilter  string
	OutOfScope    string
	Layers        any
	CanonEntries  any
	Flow          any
	EvidenceSpec  any
	LayerSource   string
	LayerCanonRef string
	Rationale     string
	Carrier       ExpertiseDomainCarrier
}

// ExpertiseDomainPatch mirrors updateRuleGroup in
// packages/database/src/models/expertise/domains.ts:156-175. A set empty
// OutOfScope/Title/Gate is ignored (baseline truthiness); OutOfScope set to a
// nil pointer clears the column.
type ExpertiseDomainPatch struct {
	Title      *string
	Gate       *string
	OutOfScope Optional[*string]
}

// CreateExpertiseBindingInput creates one binding row for a visible domain.
type CreateExpertiseBindingInput struct {
	DomainID         string
	CarrierType      string
	CarrierID        string
	ContributionMode *string
	Enabled          *bool
	SortOrder        *int
}

// ExpertiseBindingPatch updates the writable binding columns.
type ExpertiseBindingPatch struct {
	ContributionMode Optional[string]
	Enabled          Optional[bool]
	SortOrder        Optional[int]
}

// CreateExpertiseInsightInput stores one generated insight. UserID and
// WorkspaceID come from the store scope.
type CreateExpertiseInsightInput struct {
	DomainID               *string
	Kind                   string
	Headline               string
	Body                   string
	ActionLabel            *string
	ActionTarget           any
	Evidence               any
	Confidence             *float64
	StaleAfterRunIndex     *int
	GeneratedByOperationID *string
}

// CreateRuleInput mirrors createRule params in
// packages/database/src/models/expertise/filing.ts:69-89.
type CreateRuleInput struct {
	DomainID      string
	Title         string
	Why           string
	How           string
	Limits        string
	Enforcement   *string
	Direction     *string
	Compilability *string
	OriginRunID   *string
}

// CreateRuleResult is the created rule identity.
type CreateRuleResult struct {
	ID   string
	Code string
}

// TeachLessonInput mirrors teachLesson params.
type TeachLessonInput struct {
	DomainID string
	Text     string
}

// TeachLessonResult is the created lesson identity.
type TeachLessonResult struct {
	ID   string
	Code string
}

// ReviseLessonResult is the lesson identity after a conversational revision.
type ReviseLessonResult struct {
	ID       string
	Revision int
}

// UpdateRuleResult is the lesson identity after an edit from the rule
// document.
type UpdateRuleResult struct {
	ID       string
	Revision int
}

// ReorderRuleResult is the resulting order of active rules in a group.
type ReorderRuleResult struct {
	DomainID string
	Order    []string
}

// MoveRuleResult is the live lesson id after filing into another group.
type MoveRuleResult struct {
	ID       string
	DomainID string
}

// MergeRulesResult identifies the archived source and updated target.
type MergeRulesResult struct {
	FromID   string
	IntoID   string
	Revision int
}

// MaterialRunInput mirrors insertMaterialRun params.
type MaterialRunInput struct {
	DomainID      string
	ReflectionKey string
	SubjectID     string
	SubjectType   string
}

// MaterialHitInput mirrors insertMaterialHit params.
type MaterialHitInput struct {
	DomainID string
	LessonID string
	Quote    string
	RunID    string
	Where    string
}

// DistilledMaterial mirrors DistilledMaterial in the repository.
type DistilledMaterial struct {
	SubjectID   *string
	SubjectType string
	Title       string
	Type        string
}

// DistilledRule mirrors the create-rule payload in a distilled item.
type DistilledRule struct {
	Title         string
	Why           *string
	How           *string
	Limits        *string
	Enforcement   *string
	Compilability *string
}

// DistilledNewGroup mirrors the optional new group of a distilled item.
type DistilledNewGroup struct {
	Gate  string
	Title string
}

// DistilledItem mirrors DistilledItem in the repository.
type DistilledItem struct {
	Kind     string // create | merge
	DomainID *string
	NewGroup *DistilledNewGroup
	Quote    string
	Rule     *DistilledRule
	IntoID   *string
}

// DistilledResult is one written candidate identity and kind.
type DistilledResult struct {
	ID   string
	Kind string
}

// CreateExpertiseRunInput is the writable payload for a generic run insert.
type CreateExpertiseRunInput struct {
	DomainID       string
	RunIndex       *int
	IsSeedRun      bool
	ActorType      string
	ActorID        string
	SubjectType    string
	SubjectID      string
	WindowStart    *time.Time
	WindowEnd      *time.Time
	ReflectionKey  *string
	HadHumanInLoop bool
	InstanceCount  int
	RefineCount    int
	NewCount       int
	StartedAt      *time.Time
	CompletedAt    *time.Time
}

// CreateExpertiseHitInput is the writable payload for a generic hit insert.
type CreateExpertiseHitInput struct {
	RunID               string
	LessonID            string
	DomainID            string
	Outcome             string
	Where               *string
	Note                *string
	Example             *string
	Severity            *string
	EvidenceID          *string
	OperationID         *string
	SourceCheckResultID *string
	SourceMessageID     *string
	UserDecision        *string
	UserDecisionAt      *time.Time
}

// CreateExpertiseSnapshotInput is the writable payload for a snapshot row.
type CreateExpertiseSnapshotInput struct {
	DomainID      string
	RunID         *string
	RunIndex      int
	LearnedTotal  int
	RetiredTotal  int
	ActiveCount   int
	CompiledCount int
	LayerCounts   any
	PInf          *float64
	Tau           *float64
	Maturity      *float64
	FitSampleSize *int
	FitR2         *float64
	FitConfidence *string
	FitComputedAt *time.Time
	TauPinned     bool
	ObservedSpan  *float64
	PlateauKind   *string
	LayerCoverage *float64
	CanonCoverage *float64
	ActiveRate    *float64
}

// ExpertiseSnapshotFitPatch updates the backfilled fit columns of a snapshot.
type ExpertiseSnapshotFitPatch struct {
	PInf          Optional[float64]
	Tau           Optional[float64]
	Maturity      Optional[float64]
	FitSampleSize Optional[int]
	FitR2         Optional[float64]
	FitConfidence Optional[string]
	FitComputedAt Optional[*time.Time]
	TauPinned     Optional[bool]
	ObservedSpan  Optional[float64]
	PlateauKind   Optional[string]
	LayerCoverage Optional[float64]
	CanonCoverage Optional[float64]
	ActiveRate    Optional[float64]
}

// ExpertiseRecentOutcomeRecord is one recent hit outcome in the L0 portrait.
type ExpertiseRecentOutcomeRecord struct {
	Pass         bool
	RunIndex     int
	SubjectID    string
	SubjectTitle *string
	SubjectType  string
}

// ExpertisePortraitLessonRecord is one active lesson in the L0 portrait.
type ExpertisePortraitLessonRecord struct {
	ID           string
	DomainID     string
	Code         string
	Title        string
	CreatedAt    time.Time
	HitCount     int
	LastHitAt    *time.Time
	Layer        *string
	Recent       []ExpertiseRecentOutcomeRecord
	TaughtByUser bool
}
