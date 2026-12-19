package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ExpertiseDomainStore persists expertise_domains, expertise_bindings and
// expertise_insights for one caller and scope. Construct one per request; it
// is immutable after construction and safe for concurrent use.
type ExpertiseDomainStore struct {
	db    *sql.DB
	scope expertiseScope
	now   func() time.Time
}

// NewExpertiseDomainStore creates a per-request domain/binding/insight store.
// A nil db is accepted; every operation then returns ErrNilDB.
func NewExpertiseDomainStore(db *sql.DB, opts ExpertiseStoreOptions) *ExpertiseDomainStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ExpertiseDomainStore{
		db:    db,
		scope: newExpertiseScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ExpertiseDomainStore) clock() time.Time {
	return s.now().UTC()
}

func (s *ExpertiseDomainStore) ready(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := expertiseContextErr(op, ctx); err != nil {
		return err
	}
	if strings.TrimSpace(s.scope.userID) == "" {
		return expertiseInvalid(op, "user id is required")
	}
	return nil
}

func (s *ExpertiseDomainStore) isWorkspace() bool {
	return s.scope.workspaceID != ""
}

func (s *ExpertiseDomainStore) workspaceArg() any {
	if s.scope.workspaceID == "" {
		return nil
	}
	return s.scope.workspaceID
}

func (s *ExpertiseDomainStore) workspacePtr() *string {
	if s.scope.workspaceID == "" {
		return nil
	}
	value := s.scope.workspaceID
	return &value
}

// FindDomain returns one visible anchored domain (anchor_chosen_at IS NOT NULL
// and domainScopeWhere), or nil when missing/out of scope.
func (s *ExpertiseDomainStore) FindDomain(
	ctx context.Context,
	domainID string,
) (*ExpertiseDomainRecord, error) {
	if err := s.ready("find expertise domain", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" {
		return nil, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT %s FROM expertise_domains d
		 WHERE d.id = $1 AND d.anchor_chosen_at IS NOT NULL AND %s
		 LIMIT 1`,
		expertiseDomainColumns, scopeSQL,
	)
	rec, err := scanExpertiseDomain(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find expertise domain: %w", err)
	}
	return rec, nil
}

func scanExpertiseDomainWithExtras(
	row rowScanner,
	extras ...any,
) (*ExpertiseDomainRecord, error) {
	rec := &ExpertiseDomainRecord{}
	aux := &expertiseDomainScanAux{}
	dest := append(aux.dest(rec), extras...)
	err := row.Scan(dest...)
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

// listDomainsBoundTo mirrors listDomainsBoundTo in
// packages/database/src/models/expertise/domains.ts:33-91. carrier renders
// the carrier arm over binding alias b; nil means owner-only.
func (s *ExpertiseDomainStore) listDomainsBoundTo(
	ctx context.Context,
	op string,
	carrier func(*expertiseSQLBuilder) string,
	includeOwner bool,
) ([]ExpertiseBoundDomain, error) {
	return s.listDomainsBoundToQuery(ctx, s.db, op, carrier, includeOwner)
}

func (s *ExpertiseDomainStore) listDomainsBoundToQuery(
	ctx context.Context,
	q expertiseQueryer,
	op string,
	carrier func(*expertiseSQLBuilder) string,
	includeOwner bool,
) ([]ExpertiseBoundDomain, error) {

	b := &expertiseSQLBuilder{}
	domainScope := b.domainPredicate("d", s.scope)
	var reach string
	switch {
	case carrier == nil:
		reach = b.ownerBindingPredicate("b", s.scope)
	case includeOwner:
		carrierSQL := carrier(b)
		ownerSQL := b.ownerBindingPredicate("b", s.scope)
		reach = "(" + carrierSQL + " OR " + ownerSQL + ")"
	default:
		reach = carrier(b)
	}
	query := fmt.Sprintf(
		`SELECT %s, b.id, b.contribution_mode, b.enabled, b.sort_order
		 FROM expertise_bindings b
		 INNER JOIN expertise_domains d ON d.id = b.domain_id
		 WHERE b.enabled = TRUE
		   AND d.anchor_chosen_at IS NOT NULL
		   AND %s
		   AND %s
		 ORDER BY b.sort_order ASC, d.created_at ASC`,
		prefixColumns("d", expertiseDomainColumns), domainScope, reach,
	)
	rows, err := q.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()

	seen := map[string]struct{}{}
	result := make([]ExpertiseBoundDomain, 0)
	for rows.Next() {
		var summary ExpertiseBindingSummary
		rec, scanErr := scanExpertiseDomainWithExtras(
			rows,
			&summary.ID,
			&summary.ContributionMode,
			&summary.Enabled,
			&summary.SortOrder,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, scanErr)
		}
		if rec == nil {
			continue
		}
		if _, ok := seen[rec.ID]; ok {
			continue
		}
		seen[rec.ID] = struct{}{}
		result = append(result, ExpertiseBoundDomain{Domain: rec, Binding: summary})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// ListDomainsForAgent lists enabled domains mounted on an authorized agent,
// without inheriting the owner's groups (baseline listDomainsForAgent).
func (s *ExpertiseDomainStore) ListDomainsForAgent(
	ctx context.Context,
	agentID string,
) ([]ExpertiseBoundDomain, error) {
	if err := s.ready("list expertise domains for agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return []ExpertiseBoundDomain{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{agentID}}
	agentScope := b.workspaceVisibilityPredicate("a", s.scope, true)
	var found int
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM agents a WHERE a.id = $1 AND %s LIMIT 1`, agentScope,
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return []ExpertiseBoundDomain{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: list expertise domains for agent: %w", err)
	}
	return s.listDomainsBoundTo(ctx, "list expertise domains for agent", func(b *expertiseSQLBuilder) string {
		return fmt.Sprintf("b.agent_id = %s", b.add(agentID))
	}, false)
}

// ListDomainsForProject lists enabled domains mounted on a project plus the
// caller's always-on owner domains (baseline listDomainsForProject).
func (s *ExpertiseDomainStore) ListDomainsForProject(
	ctx context.Context,
	projectID string,
) ([]ExpertiseBoundDomain, error) {
	if err := s.ready("list expertise domains for project", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) == "" {
		return []ExpertiseBoundDomain{}, nil
	}
	return s.listDomainsBoundTo(ctx, "list expertise domains for project", func(b *expertiseSQLBuilder) string {
		return fmt.Sprintf("b.project_id = %s", b.add(projectID))
	}, true)
}

// ListDomainsForOwner lists the caller's always-on domains only (baseline
// listDomainsForOwner).
func (s *ExpertiseDomainStore) ListDomainsForOwner(ctx context.Context) ([]ExpertiseBoundDomain, error) {
	if err := s.ready("list expertise domains for owner", ctx); err != nil {
		return nil, err
	}
	return s.listDomainsBoundTo(ctx, "list expertise domains for owner", nil, true)
}

func (s *ExpertiseDomainStore) validateCarrierReference(
	ctx context.Context,
	op string,
	carrierType string,
	carrierID string,
) error {
	switch carrierType {
	case "agent":
		if strings.TrimSpace(carrierID) == "" {
			return expertiseInvalid(op, "carrier id is required")
		}
		b := &expertiseSQLBuilder{args: []any{carrierID}}
		scope := b.workspaceVisibilityPredicate("a", s.scope, true)
		var found int
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT 1 FROM agents a WHERE a.id = $1 AND %s LIMIT 1`, scope,
		), b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("knowledge/store: %s: %w: agent reference is missing or outside scope", op, ErrReferenceViolation)
		}
		if err != nil {
			return fmt.Errorf("knowledge/store: %s: validate agent: %w", op, err)
		}
	case "project":
		if strings.TrimSpace(carrierID) == "" {
			return expertiseInvalid(op, "carrier id is required")
		}
		b := &expertiseSQLBuilder{args: []any{carrierID}}
		scope := b.workspaceVisibilityPredicate("p", s.scope, true)
		var found int
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT 1 FROM projects p WHERE p.id = $1 AND %s LIMIT 1`, scope,
		), b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("knowledge/store: %s: %w: project reference is missing or outside scope", op, ErrReferenceViolation)
		}
		if err != nil {
			return fmt.Errorf("knowledge/store: %s: validate project: %w", op, err)
		}
	case "user":
		if carrierID != "" && carrierID != s.scope.userID {
			return fmt.Errorf("knowledge/store: %s: %w: user reference is outside scope", op, ErrReferenceViolation)
		}
	case "workspace":
		if s.scope.workspaceID == "" || carrierID != s.scope.workspaceID {
			return fmt.Errorf("knowledge/store: %s: %w: workspace reference is outside scope", op, ErrReferenceViolation)
		}
	default:
		return expertiseInvalid(op, "carrier type must be agent, project, workspace or user")
	}
	return nil
}

// CreateDomain persists one reviewed anchor and its initial binding in one
// transaction, mirroring createDomain in
// packages/database/src/models/expertise/domains.ts:119-150.
func (s *ExpertiseDomainStore) CreateDomain(
	ctx context.Context,
	input CreateExpertiseDomainInput,
) (*ExpertiseDomainRecord, error) {
	const op = "create expertise domain"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, err := s.createDomainTx(ctx, tx, op, input)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return rec, nil
}

func (s *ExpertiseDomainStore) createDomainTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	input CreateExpertiseDomainInput,
) (*ExpertiseDomainRecord, error) {
	title := strings.TrimSpace(input.Title)
	domainFilter := strings.TrimSpace(input.DomainFilter)
	brief := strings.TrimSpace(input.Brief)
	if title == "" {
		return nil, expertiseInvalid(op, "title is required")
	}
	if domainFilter == "" {
		return nil, expertiseInvalid(op, "domain filter is required")
	}
	if brief == "" {
		return nil, expertiseInvalid(op, "brief is required")
	}
	layerSource := input.LayerSource
	if layerSource == "" {
		layerSource = core.ExpertiseLayerSourceInvented
	}
	if !core.IsValidExpertiseLayerSource(layerSource) {
		return nil, expertiseInvalid(op, "layer source must be canonical or invented")
	}
	carrierType := input.Carrier.Type
	if carrierType == "" {
		carrierType = "user"
	}
	carrierID := input.Carrier.ID
	if carrierType == "user" {
		if carrierID == "" {
			carrierID = s.scope.userID
		}
		if carrierID != s.scope.userID {
			return nil, fmt.Errorf("knowledge/store: %s: %w: user reference is outside scope", op, ErrReferenceViolation)
		}
	}
	if err := s.validateCarrierReference(ctx, op, carrierType, carrierID); err != nil {
		return nil, err
	}

	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceExpertiseDomains)
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: generate id: %w", op, err)
		}
		id = generated.String()
	}
	slug := input.Slug
	if slug == "" {
		slug = core.NormalizeExpertiseDomainSlug(title, id)
	}
	candidate := core.BuildExpertiseAnchorCandidate(core.ExpertiseAnchorCandidateInput{
		Title:         title,
		DomainFilter:  domainFilter,
		OutOfScope:    input.OutOfScope,
		LayerCanonRef: input.LayerCanonRef,
		Rationale:     input.Rationale,
		LayerSource:   layerSource,
		Layers:        input.Layers,
		CanonEntries:  input.CanonEntries,
	})
	anchorCandidates, err := expertiseJSONArg("anchor_candidates", []any{candidate})
	if err != nil {
		return nil, err
	}
	layersArg, err := expertiseJSONArg("layers", defaultJSONArray(input.Layers))
	if err != nil {
		return nil, err
	}
	canonArg, err := expertiseJSONArg("canon_entries", defaultJSONArray(input.CanonEntries))
	if err != nil {
		return nil, err
	}
	flowArg, err := expertiseJSONArg("flow", defaultJSONArray(input.Flow))
	if err != nil {
		return nil, err
	}
	evidenceArg, err := expertiseJSONArg("evidence_spec", defaultJSONArray(input.EvidenceSpec))
	if err != nil {
		return nil, err
	}
	now := s.clock()

	insertDomain := fmt.Sprintf(
		`INSERT INTO expertise_domains (
			id, slug, title, description, user_id, workspace_id, visibility,
			source, domain_filter, out_of_scope, layers, layer_source,
			canon_entries, flow, evidence_spec, anchor_candidates,
			anchor_chosen_at, anchor_chosen_by_user_id, seed_state,
			created_at, updated_at, accessed_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, 'private', 'user', $7, $8, $9::jsonb, $10,
			$11::jsonb, $12::jsonb, $13::jsonb, $14::jsonb, $15, $16, 'seeded',
			$17, $17, $17
		) RETURNING %s`,
		expertiseDomainColumns,
	)
	rec, err := scanExpertiseDomain(tx.QueryRowContext(
		ctx, insertDomain,
		id,
		slug,
		title,
		nullableText(brief),
		s.scope.userID,
		s.workspaceArg(),
		domainFilter,
		nullableText(strings.TrimSpace(input.OutOfScope)),
		layersArg,
		layerSource,
		canonArg,
		flowArg,
		evidenceArg,
		anchorCandidates,
		now,
		s.scope.userID,
		now,
	))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}

	carrierColumn, carrierValue, err := s.carrierColumns(carrierType, carrierID)
	if err != nil {
		return nil, err
	}
	var last sql.NullInt32
	maxQuery := fmt.Sprintf(
		`SELECT max(sort_order) FROM expertise_bindings WHERE %s = $1`, carrierColumn,
	)
	if err := tx.QueryRowContext(ctx, maxQuery, carrierValue).Scan(&last); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	sortOrder := 0
	if last.Valid {
		sortOrder = int(last.Int32) + 1
	}
	bindingQuery := fmt.Sprintf(
		`INSERT INTO expertise_bindings (
			domain_id, %s, contribution_mode, added_by_user_id, workspace_id,
			enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1, $2, 'derive', $3, $4, TRUE, $5, $6, $6, $6)`,
		carrierColumn,
	)
	if _, err := tx.ExecContext(
		ctx,
		bindingQuery,
		id,
		carrierValue,
		s.scope.userID,
		s.workspaceArg(),
		sortOrder,
		now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return rec, nil
}

func defaultJSONArray(value any) any {
	if value == nil {
		return []any{}
	}
	return value
}

func (s *ExpertiseDomainStore) carrierColumns(
	carrierType string,
	carrierID string,
) (string, string, error) {
	switch carrierType {
	case "agent":
		return "agent_id", carrierID, nil
	case "project":
		return "project_id", carrierID, nil
	case "user":
		if s.isWorkspace() {
			return "bound_workspace_id", s.scope.workspaceID, nil
		}
		return "bound_user_id", s.scope.userID, nil
	case "workspace":
		if carrierID == "" {
			carrierID = s.scope.workspaceID
		}
		return "bound_workspace_id", carrierID, nil
	default:
		return "", "", expertiseInvalid("carrier", "carrier type must be agent, project, workspace or user")
	}
}

// CreateRuleGroup opens a reviewer group mounted on the caller, returning an
// existing owned group whose trimmed title matches case-insensitively
// (baseline createRuleGroup).
func (s *ExpertiseDomainStore) CreateRuleGroup(
	ctx context.Context,
	title, gate, outOfScope string,
) (string, error) {
	const op = "create expertise rule group"
	if err := s.ready(op, ctx); err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := s.createRuleGroupTx(ctx, tx, op, title, gate, outOfScope)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	return id, nil
}

func (s *ExpertiseDomainStore) createRuleGroupTx(
	ctx context.Context,
	tx *sql.Tx,
	op, title, gate, outOfScope string,
) (string, error) {
	title = strings.TrimSpace(title)
	gate = strings.TrimSpace(gate)
	if title == "" {
		return "", expertiseInvalid(op, "title is required")
	}
	if gate == "" {
		return "", expertiseInvalid(op, "gate is required")
	}
	existing, err := s.listDomainsBoundToQuery(ctx, tx, op, nil, true)
	if err != nil {
		return "", err
	}
	for _, bound := range existing {
		if strings.EqualFold(strings.TrimSpace(bound.Domain.Title), title) {
			return bound.Domain.ID, nil
		}
	}
	rec, err := s.createDomainTx(ctx, tx, op, CreateExpertiseDomainInput{
		Brief:        title,
		Title:        title,
		DomainFilter: gate,
		OutOfScope:   outOfScope,
		Carrier:      ExpertiseDomainCarrier{Type: "user"},
	})
	if err != nil {
		return "", err
	}
	if rec == nil {
		return "", ErrExpertiseDomainNotFound
	}
	return rec.ID, nil
}

// UpdateDomain applies a rule-group patch to one visible anchored domain and
// refreshes updated_at. It reports whether a row matched.
func (s *ExpertiseDomainStore) UpdateDomain(
	ctx context.Context,
	domainID string,
	patch ExpertiseDomainPatch,
) (bool, error) {
	const op = "update expertise domain"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(domainID) == "" {
		return false, expertiseInvalid(op, "domain id is required")
	}
	sets := []string{}
	args := []any{domainID}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.Title != nil {
		if title := strings.TrimSpace(*patch.Title); title != "" {
			add("title", title)
		}
	}
	if patch.Gate != nil {
		if gate := strings.TrimSpace(*patch.Gate); gate != "" {
			add("domain_filter", gate)
		}
	}
	if patch.OutOfScope.Set {
		if patch.OutOfScope.Value == nil {
			add("out_of_scope", nil)
		} else {
			add("out_of_scope", nullableText(strings.TrimSpace(*patch.OutOfScope.Value)))
		}
	}
	add("updated_at", s.clock())

	b := &expertiseSQLBuilder{args: args}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_domains d SET %s
		 WHERE d.id = $1 AND d.anchor_chosen_at IS NOT NULL AND %s
		 RETURNING d.id`,
		strings.Join(sets, ", "), scopeSQL,
	)
	var updatedID string
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError(op, ctx, err)
	}
	return true, nil
}

// DeleteDomain hard-deletes one visible domain; bindings, lessons, runs, hits,
// snapshots and insights cascade in PostgreSQL (baseline deleteDomain).
func (s *ExpertiseDomainStore) DeleteDomain(ctx context.Context, domainID string) (bool, error) {
	const op = "delete expertise domain"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(domainID) == "" {
		return false, expertiseInvalid(op, "domain id is required")
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`DELETE FROM expertise_domains d WHERE d.id = $1 AND %s RETURNING d.id`,
		scopeSQL,
	)
	var deletedID string
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError(op, ctx, err)
	}
	return true, nil
}

// ListBindings returns all bindings of one visible domain ordered by sort
// order then creation time.
func (s *ExpertiseDomainStore) ListBindings(
	ctx context.Context,
	domainID string,
) ([]ExpertiseBindingRecord, error) {
	const op = "list expertise bindings"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" {
		return nil, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_bindings b
		 INNER JOIN expertise_domains d ON d.id = b.domain_id
		 WHERE b.domain_id = $1 AND %s
		 ORDER BY b.sort_order ASC, b.created_at ASC`,
		prefixColumns("b", expertiseBindingColumns), scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseBindingRecord, 0)
	for rows.Next() {
		rec, scanErr := scanExpertiseBinding(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, scanErr)
		}
		if rec != nil {
			result = append(result, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

func prefixColumns(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, ".") {
			parts[i] = trimmed
			continue
		}
		parts[i] = alias + "." + trimmed
	}
	return strings.Join(parts, ", ")
}

// CreateBinding creates one binding row on a visible anchored domain.
func (s *ExpertiseDomainStore) CreateBinding(
	ctx context.Context,
	input CreateExpertiseBindingInput,
) (*ExpertiseBindingRecord, error) {
	const op = "create expertise binding"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DomainID) == "" {
		return nil, expertiseInvalid(op, "domain id is required")
	}
	domain, err := s.FindDomain(ctx, input.DomainID)
	if err != nil {
		return nil, err
	}
	if domain == nil {
		return nil, nil
	}
	carrierType := strings.TrimSpace(input.CarrierType)
	if err := s.validateCarrierReference(ctx, op, carrierType, strings.TrimSpace(input.CarrierID)); err != nil {
		return nil, err
	}
	column, carrierValue, err := s.carrierColumns(carrierType, strings.TrimSpace(input.CarrierID))
	if err != nil {
		return nil, err
	}
	contribution := core.ExpertiseContributionModeDerive
	if input.ContributionMode != nil && *input.ContributionMode != "" {
		contribution = *input.ContributionMode
	}
	if !core.IsValidExpertiseContributionMode(contribution) {
		return nil, expertiseInvalid(op, "contribution mode must be read-only, contribute or derive")
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	sortOrder := 0
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	} else {
		var last sql.NullInt32
		maxQuery := fmt.Sprintf(
			`SELECT max(sort_order) FROM expertise_bindings WHERE %s = $1`, column,
		)
		if err := s.db.QueryRowContext(ctx, maxQuery, carrierValue).Scan(&last); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		if last.Valid {
			sortOrder = int(last.Int32) + 1
		}
	}
	now := s.clock()
	query := fmt.Sprintf(
		`INSERT INTO expertise_bindings (
			domain_id, %s, contribution_mode, added_by_user_id, workspace_id,
			enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $8)
		RETURNING %s`,
		column, expertiseBindingColumns,
	)
	rec, err := scanExpertiseBinding(s.db.QueryRowContext(
		ctx, query,
		input.DomainID,
		carrierValue,
		contribution,
		s.scope.userID,
		s.workspaceArg(),
		enabled,
		sortOrder,
		now,
	))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return rec, nil
}

// UpdateBinding patches contribution mode, enabled and sort order of one
// visible binding.
func (s *ExpertiseDomainStore) UpdateBinding(
	ctx context.Context,
	bindingID string,
	patch ExpertiseBindingPatch,
) (*ExpertiseBindingRecord, error) {
	const op = "update expertise binding"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(bindingID) == "" {
		return nil, expertiseInvalid(op, "binding id is required")
	}
	sets := []string{}
	args := []any{bindingID}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.ContributionMode.Set {
		if !core.IsValidExpertiseContributionMode(patch.ContributionMode.Value) {
			return nil, expertiseInvalid(op, "contribution mode must be read-only, contribute or derive")
		}
		add("contribution_mode", patch.ContributionMode.Value)
	}
	if patch.Enabled.Set {
		add("enabled", patch.Enabled.Value)
	}
	if patch.SortOrder.Set {
		add("sort_order", patch.SortOrder.Value)
	}
	add("updated_at", s.clock())
	b := &expertiseSQLBuilder{args: args}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_bindings b
		 SET %s
		 FROM expertise_domains d
		 WHERE b.id = $1 AND b.domain_id = d.id AND %s
		 RETURNING %s`,
		strings.Join(sets, ", "), scopeSQL, prefixColumns("b", expertiseBindingColumns),
	)
	rec, err := scanExpertiseBinding(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return rec, nil
}

// DeleteBinding hard-deletes one visible binding.
func (s *ExpertiseDomainStore) DeleteBinding(ctx context.Context, bindingID string) (bool, error) {
	const op = "delete expertise binding"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(bindingID) == "" {
		return false, expertiseInvalid(op, "binding id is required")
	}
	b := &expertiseSQLBuilder{args: []any{bindingID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`DELETE FROM expertise_bindings b
		 USING expertise_domains d
		 WHERE b.id = $1 AND b.domain_id = d.id AND %s`,
		scopeSQL,
	)
	result, err := s.db.ExecContext(ctx, query, b.args...)
	if err != nil {
		return false, mapWriteError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("knowledge/store: %s: rows affected: %w", op, err)
	}
	return affected > 0, nil
}

// ListInsights returns active insights visible in caller scope for the given
// domains (plus cross-domain insights with domain_id NULL), ordered by
// confidence DESC with the baseline limit of 10 (baseline listInsights).
func (s *ExpertiseDomainStore) ListInsights(
	ctx context.Context,
	domainIDs []string,
) ([]ExpertiseInsightRecord, error) {
	const op = "list expertise insights"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if len(domainIDs) == 0 {
		return []ExpertiseInsightRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainIDs}}
	insightScope := b.insightPredicate("i", s.scope)
	domainScope := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_insights i
		 WHERE (i.domain_id = ANY($1::text[]) OR i.domain_id IS NULL)
		   AND i.status = 'active'
		   AND %s
		   AND (i.domain_id IS NULL OR EXISTS (
		     SELECT 1 FROM expertise_domains d WHERE d.id = i.domain_id AND %s
		   ))
		 ORDER BY i.confidence DESC
		 LIMIT 10`,
		prefixColumns("i", expertiseInsightColumns), insightScope, domainScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseInsightRecord, 0)
	for rows.Next() {
		rec, scanErr := scanExpertiseInsight(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, scanErr)
		}
		if rec != nil {
			result = append(result, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// CreateInsight persists one insight in caller scope. A non-nil domain id must
// belong to a visible anchored domain.
func (s *ExpertiseDomainStore) CreateInsight(
	ctx context.Context,
	input CreateExpertiseInsightInput,
) (*ExpertiseInsightRecord, error) {
	const op = "create expertise insight"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Kind) == "" || strings.TrimSpace(input.Headline) == "" || strings.TrimSpace(input.Body) == "" {
		return nil, expertiseInvalid(op, "kind, headline and body are required")
	}
	if input.DomainID != nil && strings.TrimSpace(*input.DomainID) != "" {
		domain, err := s.FindDomain(ctx, *input.DomainID)
		if err != nil {
			return nil, err
		}
		if domain == nil {
			return nil, ErrExpertiseDomainNotFound
		}
	} else {
		input.DomainID = nil
	}
	actionTargetArg, err := expertiseJSONArg("action_target", input.ActionTarget)
	if err != nil {
		return nil, err
	}
	evidenceArg, err := expertiseJSONArg("evidence", defaultJSONArray(input.Evidence))
	if err != nil {
		return nil, err
	}
	now := s.clock()
	query := fmt.Sprintf(
		`INSERT INTO expertise_insights (
			domain_id, user_id, workspace_id, kind, headline, body, action_label,
			action_target, evidence, confidence, status, stale_after_run_index,
			generated_by_operation_id, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10, 'active', $11, $12, $13, $13)
		RETURNING %s`,
		expertiseInsightColumns,
	)
	rec, err := scanExpertiseInsight(s.db.QueryRowContext(
		ctx, query,
		expertiseStringPtrArg(input.DomainID),
		s.scope.userID,
		s.workspaceArg(),
		input.Kind,
		input.Headline,
		input.Body,
		expertiseStringPtrArg(input.ActionLabel),
		actionTargetArg,
		evidenceArg,
		expertiseFloatArg(input.Confidence),
		expertiseIntPtrArg(input.StaleAfterRunIndex),
		expertiseStringPtrArg(input.GeneratedByOperationID),
		now,
	))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return rec, nil
}

// DismissInsight marks one visible insight as dismissed, storing reason.
func (s *ExpertiseDomainStore) DismissInsight(
	ctx context.Context,
	insightID string,
	reason *string,
) (bool, error) {
	const op = "dismiss expertise insight"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(insightID) == "" {
		return false, expertiseInvalid(op, "insight id is required")
	}
	b := &expertiseSQLBuilder{args: []any{insightID, expertiseStringPtrArg(reason), s.clock()}}
	scopeSQL := b.insightPredicate("i", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_insights i
		 SET status = 'dismissed', dismiss_reason = $2, updated_at = $3
		 WHERE i.id = $1 AND %s
		 RETURNING i.id`,
		scopeSQL,
	)
	var id string
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError(op, ctx, err)
	}
	return true, nil
}
