package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

var (
	// ErrInvalidSessionArgument is returned for negative paging/limit arguments.
	ErrInvalidSessionArgument = errors.New("identity/store: invalid session argument")
	// ErrInvalidSessionType is returned when a session type is neither "agent"
	// nor "group".
	ErrInvalidSessionType = errors.New("identity/store: invalid session type")
	// ErrEmptyUpdate is returned when a patch provides no fields.
	ErrEmptyUpdate = errors.New("identity/store: empty update")
	// ErrSessionGroupHasPrivateChildren is matched (via errors.Is) when
	// PublishToWorkspace refuses a folder that still holds private children.
	ErrSessionGroupHasPrivateChildren = errors.New("identity/store: session group has private children")
)

// SessionStoreOptions configures a per-request SessionStore.
type SessionStoreOptions struct {
	// UserID is the authenticated caller. It scopes personal mode and acts as
	// the creator for workspace visibility checks on linked agents.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// Clock supplies created_at/updated_at/accessed_at timestamps. Nil means
	// time.Now.
	Clock func() time.Time
}

// SessionStore is the PostgreSQL store for public.sessions and its linked
// agents_to_sessions/agents reads, aligned with SessionModel
// (packages/database/src/models/session.ts).
type SessionStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewSessionStore creates a per-request session store. A nil db is accepted
// so callers can build a store unconditionally; every operation then returns
// ErrNilDB.
func NewSessionStore(db *sql.DB, opts SessionStoreOptions) *SessionStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &SessionStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeStoreWorkspace(opts.WorkspaceID),
		now:         now,
	}
}

func normalizeStoreWorkspace(workspaceID *string) string {
	if workspaceID == nil {
		return ""
	}
	return strings.TrimSpace(*workspaceID)
}

func workspaceScopePredicate(userID, workspaceID, table string, start int) (string, []any) {
	if workspaceID == "" {
		return fmt.Sprintf(
			"%s.user_id = $%d AND %s.workspace_id IS NULL",
			table, start, table,
		), []any{userID}
	}
	return fmt.Sprintf("%s.workspace_id = $%d", table, start), []any{workspaceID}
}

func (s *SessionStore) scopePredicate(start int) (string, []any) {
	return workspaceScopePredicate(s.userID, s.workspaceID, "sessions", start)
}

func (s *SessionStore) agentsToSessionsScopePredicate(alias string, start int) (string, []any) {
	return workspaceScopePredicate(s.userID, s.workspaceID, alias, start)
}

// agentsScopePredicate mirrors buildWorkspaceWhere for public.agents: it adds
// the visibility filter in workspace mode and excludes trashed rows.
func (s *SessionStore) agentsScopePredicate(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf(
			"%s.user_id = $%d AND %s.workspace_id IS NULL AND %s.is_deleted IS NOT TRUE",
			alias, start, alias, alias,
		), []any{s.userID}
	}
	return fmt.Sprintf(
		`%s.workspace_id = $%d
		 AND (%s.visibility IS NULL OR %s.visibility = 'public'
		      OR (%s.visibility IN ('private', 'owner') AND %s.user_id = $%d))
		 AND %s.is_deleted IS NOT TRUE`,
		alias, start, alias, alias, alias, alias, start+1, alias,
	), []any{s.workspaceID, s.userID}
}

// noTrashedAgentPredicate mirrors SessionModel.noTrashedAgent: no linked agent
// has is_deleted = true. Soft-deleted agents make their shell invisible and
// non-writable for writes, while sessions carry no recycle-bin columns of
// their own.
const noTrashedAgentPredicate = `NOT EXISTS (
	SELECT 1 FROM agents_to_sessions ats_t
	JOIN agents a_t ON a_t.id = ats_t.agent_id
	WHERE ats_t.session_id = sessions.id AND a_t.is_deleted IS TRUE
)`

// visiblePredicate mirrors SessionModel.visible: a shell with any trashed
// agent is hidden, except a legacy type='group' shell that still has at least
// one live linked agent.
const visiblePredicate = `(` + noTrashedAgentPredicate + ` OR (
	sessions.type = 'group' AND EXISTS (
		SELECT 1 FROM agents_to_sessions ats_g
		JOIN agents a_g ON a_g.id = ats_g.agent_id
		WHERE ats_g.session_id = sessions.id AND a_g.is_deleted IS NOT TRUE
	)
))`

func placeholders(start, count int) string {
	parts := make([]string, count)
	for i := 0; i < count; i++ {
		parts[i] = fmt.Sprintf("$%d", start+i)
	}
	return strings.Join(parts, ", ")
}

func stringArgs(values []string) []any {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	return args
}

func uniqueStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func randomSessionSlug() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz"
	buf := make([]byte, 13)
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	for i := 0; i < 6; i++ {
		buf[i] = alphabet[int(raw[i])%len(alphabet)]
	}
	buf[6] = '-'
	for i := 0; i < 6; i++ {
		buf[7+i] = alphabet[int(raw[6+i])%len(alphabet)]
	}
	return string(buf), nil
}

// Query lists sessions in caller scope, excluding slug 'inbox', ordered by
// updated_at DESC with current*pageSize offset. PageSize zero uses 9999.
func (s *SessionStore) Query(
	ctx context.Context,
	options SessionQueryOptions,
) ([]SessionWithRelations, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if options.Current < 0 || options.PageSize < 0 {
		return nil, fmt.Errorf("%w: current/pageSize must be non-negative", ErrInvalidSessionArgument)
	}
	pageSize := options.PageSize
	if pageSize == 0 {
		pageSize = 9999
	}
	offset := options.Current * pageSize

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("identity/store: begin session query transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scopePredicate(1)
	args := append([]any{}, scopeArgs...)
	limitPlaceholder := len(args) + 1
	args = append(args, pageSize)
	offsetPlaceholder := len(args) + 1
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM sessions
		 WHERE (%s) AND %s AND sessions.slug <> 'inbox'
		 ORDER BY sessions.updated_at DESC
		 LIMIT $%d OFFSET $%d`,
		sessionColumns, scopeSQL, visiblePredicate, limitPlaceholder, offsetPlaceholder,
	)

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("identity/store: query sessions: %w", err)
	}
	sessions := make([]SessionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanSession(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("identity/store: scan session row: %w", scanErr)
		}
		sessions = append(sessions, *rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("identity/store: iterate session rows: %w", err)
	}
	_ = rows.Close()

	if len(sessions) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("identity/store: commit session query: %w", err)
		}
		return []SessionWithRelations{}, nil
	}

	ids := make([]string, len(sessions))
	groupIDs := make([]string, 0)
	for i, rec := range sessions {
		ids[i] = rec.ID
		if rec.GroupID != nil {
			groupIDs = append(groupIDs, *rec.GroupID)
		}
	}
	groupIDs = uniqueStrings(groupIDs)

	agentsBySession := make(map[string][]SessionAgentRecord, len(sessions))
	filterAgentQuery := fmt.Sprintf(
		`SELECT ats.session_id, %s
		 FROM agents_to_sessions ats
		 JOIN agents a ON a.id = ats.agent_id
		 WHERE ats.session_id IN (%s) AND a.is_deleted IS NOT TRUE
		 ORDER BY ats.session_id, a.id`,
		agentSelectColumns(), placeholders(1, len(ids)),
	)
	agentRows, err := tx.QueryContext(ctx, filterAgentQuery, stringArgs(ids)...)
	if err != nil {
		return nil, fmt.Errorf("identity/store: query session agents: %w", err)
	}
	for agentRows.Next() {
		var sessionID string
		var state sessionAgentScanState
		dest := append([]any{&sessionID}, state.destinations()...)
		if scanErr := agentRows.Scan(dest...); scanErr != nil {
			_ = agentRows.Close()
			return nil, fmt.Errorf("identity/store: scan session agent row: %w", scanErr)
		}
		agentsBySession[sessionID] = append(agentsBySession[sessionID], *state.record())
	}
	if err := agentRows.Err(); err != nil {
		_ = agentRows.Close()
		return nil, fmt.Errorf("identity/store: iterate session agents: %w", err)
	}
	_ = agentRows.Close()

	groupsByID := make(map[string]*SessionGroupRecord, len(groupIDs))
	if len(groupIDs) > 0 {
		groupQuery := fmt.Sprintf(
			`SELECT %s FROM session_groups WHERE id IN (%s)`,
			sessionGroupColumns, placeholders(1, len(groupIDs)),
		)
		groupRows, err := tx.QueryContext(ctx, groupQuery, stringArgs(groupIDs)...)
		if err != nil {
			return nil, fmt.Errorf("identity/store: query session groups: %w", err)
		}
		for groupRows.Next() {
			rec, scanErr := scanSessionGroup(groupRows)
			if scanErr != nil {
				_ = groupRows.Close()
				return nil, fmt.Errorf("identity/store: scan session group row: %w", scanErr)
			}
			groupsByID[rec.ID] = rec
		}
		if err := groupRows.Err(); err != nil {
			_ = groupRows.Close()
			return nil, fmt.Errorf("identity/store: iterate session groups: %w", err)
		}
		_ = groupRows.Close()
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("identity/store: commit session query: %w", err)
	}

	result := make([]SessionWithRelations, 0, len(sessions))
	for _, rec := range sessions {
		item := SessionWithRelations{Session: rec}
		if agents, ok := agentsBySession[rec.ID]; ok {
			item.Agents = agents
		} else {
			item.Agents = []SessionAgentRecord{}
		}
		if rec.GroupID != nil {
			item.Group = groupsByID[*rec.GroupID]
		}
		result = append(result, item)
	}
	return result, nil
}

// FindByIdOrSlug returns one visible session matched by id or slug together
// with its first live linked agent and joined group. Missing, out-of-scope
// and trashed-agent-hidden rows return (nil, nil).
func (s *SessionStore) FindByIdOrSlug(
	ctx context.Context,
	idOrSlug string,
) (*SessionDetail, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("identity/store: begin session lookup transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scopePredicate(2)
	args := append([]any{idOrSlug}, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM sessions
		 WHERE (sessions.id = $1 OR sessions.slug = $1)
		 AND (%s) AND %s
		 LIMIT 1`,
		sessionColumns, scopeSQL, visiblePredicate,
	)
	rec, err := scanSession(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("identity/store: find session by id or slug: %w", err)
	}

	detail := &SessionDetail{Session: *rec}

	agentQuery := fmt.Sprintf(
		`SELECT %s FROM agents_to_sessions ats
		 JOIN agents a ON a.id = ats.agent_id
		 WHERE ats.session_id = $1 AND a.is_deleted IS NOT TRUE
		 ORDER BY ats.agent_id
		 LIMIT 1`,
		agentSelectColumns(),
	)
	agent, err := scanSessionAgent(tx.QueryRowContext(ctx, agentQuery, rec.ID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("identity/store: find session agent: %w", err)
	}
	if err == nil {
		detail.Agent = agent
	}

	if rec.GroupID != nil {
		groupQuery := fmt.Sprintf(`SELECT %s FROM session_groups WHERE id = $1 LIMIT 1`, sessionGroupColumns)
		group, groupErr := scanSessionGroup(tx.QueryRowContext(ctx, groupQuery, *rec.GroupID))
		if groupErr != nil && !errors.Is(groupErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: find session group: %w", groupErr)
		}
		if groupErr == nil {
			detail.Group = group
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("identity/store: commit session lookup: %w", err)
	}
	return detail, nil
}

// HasMoreThanN reports whether more than n visible sessions exist in scope.
func (s *SessionStore) HasMoreThanN(ctx context.Context, n int) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if n < 0 {
		return false, fmt.Errorf("%w: n must be non-negative", ErrInvalidSessionArgument)
	}
	scopeSQL, scopeArgs := s.scopePredicate(1)
	limitPlaceholder := len(scopeArgs) + 1
	args := append(append([]any{}, scopeArgs...), n+1)
	query := fmt.Sprintf(
		`SELECT id FROM sessions WHERE (%s) AND %s LIMIT $%d`,
		scopeSQL, visiblePredicate, limitPlaceholder,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("identity/store: count sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		count++
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("identity/store: iterate sessions: %w", err)
	}
	return count > n, nil
}

// Create mirrors SessionModel.create: a group writes only the session row; an
// agent writes an agent row, the session row and the agents_to_sessions link
// in one transaction. A non-empty Slug is probed in the bare scope first and
// returns the existing session row when found.
func (s *SessionStore) Create(
	ctx context.Context,
	params CreateSessionParams,
) (*SessionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	sessionType := params.Type
	if sessionType == "" {
		sessionType = "agent"
	}
	if sessionType != "agent" && sessionType != "group" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSessionType, sessionType)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("identity/store: begin create session transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if params.Slug != "" {
		scopeSQL, scopeArgs := s.scopePredicate(2)
		args := append([]any{params.Slug}, scopeArgs...)
		query := fmt.Sprintf(
			`SELECT %s FROM sessions WHERE sessions.slug = $1 AND (%s) LIMIT 1`,
			sessionColumns, scopeSQL,
		)
		existing, probeErr := scanSession(tx.QueryRowContext(ctx, query, args...))
		if probeErr != nil && !errors.Is(probeErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: probe session slug: %w", probeErr)
		}
		if probeErr == nil {
			if err := tx.Commit(); err != nil {
				return nil, fmt.Errorf("identity/store: commit session probe: %w", err)
			}
			return existing, nil
		}
	}

	id := params.ID
	if id == "" {
		generated, genErr := kernel.NewPrefixedID(kernel.NamespaceSessions)
		if genErr != nil {
			return nil, fmt.Errorf("identity/store: generate session id: %w", genErr)
		}
		id = generated.String()
	}
	slug := params.Slug
	if slug == "" {
		generatedSlug, slugErr := randomSessionSlug()
		if slugErr != nil {
			return nil, fmt.Errorf("identity/store: generate session slug: %w", slugErr)
		}
		slug = generatedSlug
	}

	now := s.now()
	pinned := false
	if params.Session.Pinned != nil {
		pinned = *params.Session.Pinned
	}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}

	if sessionType == "agent" {
		cfg := AgentCreateConfig{}
		if params.Config != nil {
			cfg = *params.Config
		}
		agentID, agentErr := kernel.NewPrefixedID(kernel.NamespaceAgents)
		if agentErr != nil {
			return nil, fmt.Errorf("identity/store: generate agent id: %w", agentErr)
		}
		tags := cfg.Tags
		if tags == nil {
			tags = []string{}
		}
		tagsArg, encErr := encodeSessionJSON("tags", tags, []string{})
		if encErr != nil {
			return nil, encErr
		}
		paramsArg, encErr := encodeSessionJSON("params", nonNilMap(cfg.Params), map[string]any{})
		if encErr != nil {
			return nil, encErr
		}
		ttsArg, encErr := encodeSessionJSON("tts", nonNilMap(cfg.TTS), map[string]any{})
		if encErr != nil {
			return nil, encErr
		}
		chatConfigArg, encErr := encodeSessionJSON("chat_config", nonNilMap(cfg.ChatConfig), map[string]any{})
		if encErr != nil {
			return nil, encErr
		}
		openingQuestions := cfg.OpeningQuestions
		if openingQuestions == nil {
			openingQuestions = []string{}
		}
		pluginsArg, encErr := encodeSessionJSON("plugins", cfg.Plugins, nil)
		if encErr != nil {
			return nil, encErr
		}
		fewShotsArg, encErr := encodeSessionJSON("few_shots", cfg.FewShots, nil)
		if encErr != nil {
			return nil, encErr
		}
		editorDataArg, encErr := encodeSessionJSON("editor_data", cfg.EditorData, nil)
		if encErr != nil {
			return nil, encErr
		}

		agentInsert := `INSERT INTO agents (
			id, title, description, tags, avatar, background_color, model, params,
			system_role, provider, plugins, opening_message, opening_questions,
			tts, chat_config, few_shots, editor_data, market_identifier,
			user_id, workspace_id, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4::jsonb, $5, $6, $7, $8::jsonb,
			$9, $10, $11::jsonb, $12, $13::text[],
			$14::jsonb, $15::jsonb, $16::jsonb, $17::jsonb, $18,
			$19, $20, $21, $22
		)`
		if _, err := tx.ExecContext(ctx, agentInsert,
			agentID.String(),
			nullableStringArg(cfg.Title),
			nullableStringArg(cfg.Description),
			tagsArg,
			nullableStringArg(cfg.Avatar),
			nullableStringArg(cfg.BackgroundColor),
			nullableStringArg(cfg.Model),
			paramsArg,
			nullableStringArg(cfg.SystemRole),
			nullableStringArg(cfg.Provider),
			pluginsArg,
			nullableStringArg(cfg.OpeningMessage),
			openingQuestions,
			ttsArg,
			chatConfigArg,
			fewShotsArg,
			editorDataArg,
			nullableStringArg(cfg.MarketIdentifier),
			s.userID,
			workspaceArg,
			now,
			now,
		); err != nil {
			return nil, fmt.Errorf("identity/store: create session agent: %w", err)
		}

		sessionInsert := fmt.Sprintf(`INSERT INTO sessions (
			id, slug, title, description, avatar, background_color, type,
			user_id, group_id, pinned, client_id, workspace_id, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12, $13, $14
		) RETURNING %s`, sessionColumns)
		session, err := scanSession(tx.QueryRowContext(ctx, sessionInsert,
			id,
			slug,
			nullableStringArg(params.Session.Title),
			nullableStringArg(params.Session.Description),
			nullableStringArg(params.Session.Avatar),
			nullableStringArg(params.Session.BackgroundColor),
			sessionType,
			s.userID,
			nullableStringArg(params.Session.GroupID),
			pinned,
			nullableStringArg(params.Session.ClientID),
			workspaceArg,
			now,
			now,
		))
		if err != nil {
			return nil, fmt.Errorf("identity/store: create session: %w", err)
		}

		linkInsert := `INSERT INTO agents_to_sessions (agent_id, session_id, user_id, workspace_id)
			VALUES ($1, $2, $3, $4)`
		if _, err := tx.ExecContext(ctx, linkInsert,
			agentID.String(), id, s.userID, workspaceArg,
		); err != nil {
			return nil, fmt.Errorf("identity/store: create session agent link: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("identity/store: commit create session: %w", err)
		}
		return session, nil
	}

	sessionInsert := fmt.Sprintf(`INSERT INTO sessions (
		id, slug, title, description, avatar, background_color, type,
		user_id, group_id, pinned, client_id, workspace_id, created_at, updated_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7,
		$8, $9, $10, $11, $12, $13, $14
	) RETURNING %s`, sessionColumns)
	session, err := scanSession(tx.QueryRowContext(ctx, sessionInsert,
		id,
		slug,
		nullableStringArg(params.Session.Title),
		nullableStringArg(params.Session.Description),
		nullableStringArg(params.Session.Avatar),
		nullableStringArg(params.Session.BackgroundColor),
		sessionType,
		s.userID,
		nullableStringArg(params.Session.GroupID),
		pinned,
		nullableStringArg(params.Session.ClientID),
		workspaceArg,
		now,
		now,
	))
	if err != nil {
		return nil, fmt.Errorf("identity/store: create group session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("identity/store: commit create session: %w", err)
	}
	return session, nil
}

func nonNilMap(value map[string]any) any {
	if value == nil {
		return nil
	}
	return value
}

func encodeSessionJSON(field string, value any, defaultValue any) (any, error) {
	if value == nil {
		if defaultValue == nil {
			return nil, nil
		}
		value = defaultValue
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("identity/store: encode %s: %w", field, err)
	}
	return string(encoded), nil
}

// CreateInbox ensures a visible inbox session (slug 'inbox') exists and
// returns it. Unlike the baseline (which returns undefined when present), the
// existing record is returned so callers always receive the inbox row.
func (s *SessionStore) CreateInbox(
	ctx context.Context,
	config *AgentCreateConfig,
) (*SessionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scopePredicate(1)
	query := fmt.Sprintf(
		`SELECT %s FROM sessions
		 WHERE sessions.slug = 'inbox' AND (%s) AND %s
		 LIMIT 1`,
		sessionColumns, scopeSQL, visiblePredicate,
	)
	existing, err := scanSession(s.db.QueryRowContext(ctx, query, scopeArgs...))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("identity/store: find inbox session: %w", err)
	}
	if err == nil {
		return existing, nil
	}
	return s.Create(ctx, CreateSessionParams{
		Type:   "agent",
		Slug:   "inbox",
		Config: config,
	})
}

// Delete hard-deletes a visible writable session, removes its
// agents_to_sessions links and deletes linked agents that become orphans in
// caller scope.
func (s *SessionStore) Delete(ctx context.Context, id string) (SessionDeleteResult, error) {
	if s == nil || s.db == nil {
		return SessionDeleteResult{}, ErrNilDB
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: begin delete session transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	writeSQL, writeArgs := s.writeOwnershipPredicate(2)
	args := append([]any{id}, writeArgs...)
	var targetID string
	err = tx.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT sessions.id FROM sessions WHERE sessions.id = $1 AND (%s) LIMIT 1`, writeSQL),
		args...,
	).Scan(&targetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SessionDeleteResult{OrphanedAgentIDs: []string{}}, nil
		}
		return SessionDeleteResult{}, fmt.Errorf("identity/store: resolve session for delete: %w", err)
	}

	linksScope, linkScopeArgs := s.agentsToSessionsScopePredicate("agents_to_sessions", 2)
	linkArgs := append([]any{id}, linkScopeArgs...)
	linkRows, err := tx.QueryContext(ctx,
		fmt.Sprintf(
			`SELECT agents_to_sessions.agent_id FROM agents_to_sessions
			 WHERE agents_to_sessions.session_id = $1 AND (%s)`,
			linksScope,
		),
		linkArgs...,
	)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: list session agent links: %w", err)
	}
	agentIDs := make([]string, 0)
	for linkRows.Next() {
		var agentID string
		if scanErr := linkRows.Scan(&agentID); scanErr != nil {
			_ = linkRows.Close()
			return SessionDeleteResult{}, fmt.Errorf("identity/store: scan session agent link: %w", scanErr)
		}
		agentIDs = append(agentIDs, agentID)
	}
	if err := linkRows.Err(); err != nil {
		_ = linkRows.Close()
		return SessionDeleteResult{}, fmt.Errorf("identity/store: iterate session agent links: %w", err)
	}
	_ = linkRows.Close()
	agentIDs = uniqueStrings(agentIDs)

	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM agents_to_sessions
			 WHERE agents_to_sessions.session_id = $1 AND (%s)`,
			linksScope,
		),
		linkArgs...,
	); err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: delete session agent links: %w", err)
	}

	sessionScope, sessionScopeArgs := s.scopePredicate(2)
	result, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM sessions
			 WHERE sessions.id = $1 AND (%s) AND %s`,
			sessionScope, noTrashedAgentPredicate,
		),
		append([]any{id}, sessionScopeArgs...)...,
	)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: delete session: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: session delete count: %w", err)
	}

	orphans, err := s.clearOrphanAgents(ctx, tx, agentIDs)
	if err != nil {
		return SessionDeleteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: commit delete session: %w", err)
	}
	return SessionDeleteResult{OrphanedAgentIDs: orphans, Count: affected}, nil
}

// BatchDelete mirrors SessionModel.batchDelete.
func (s *SessionStore) BatchDelete(ctx context.Context, ids []string) (SessionDeleteResult, error) {
	if s == nil || s.db == nil {
		return SessionDeleteResult{}, ErrNilDB
	}
	if len(ids) == 0 {
		return SessionDeleteResult{OrphanedAgentIDs: []string{}}, nil
	}
	ids = uniqueStrings(ids)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: begin batch delete transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	writeSQL, writeScopeArgs := s.writeOwnershipPredicate(len(ids) + 1)
	visibleArgs := append(stringArgs(ids), writeScopeArgs...)
	visibleQuery := fmt.Sprintf(
		`SELECT sessions.id FROM sessions
		 WHERE sessions.id IN (%s) AND (%s)`,
		placeholders(1, len(ids)), writeSQL,
	)
	rows, err := tx.QueryContext(ctx, visibleQuery, visibleArgs...)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: resolve sessions for batch delete: %w", err)
	}
	visible := make([]string, 0, len(ids))
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return SessionDeleteResult{}, fmt.Errorf("identity/store: scan visible session: %w", scanErr)
		}
		visible = append(visible, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return SessionDeleteResult{}, fmt.Errorf("identity/store: iterate visible sessions: %w", err)
	}
	_ = rows.Close()
	visible = uniqueStrings(visible)
	if len(visible) == 0 {
		return SessionDeleteResult{OrphanedAgentIDs: []string{}}, nil
	}

	linkScope, linkScopeArgs := s.agentsToSessionsScopePredicate("agents_to_sessions", len(visible)+1)
	linkArgs := append(stringArgs(visible), linkScopeArgs...)
	linkRows, err := tx.QueryContext(ctx,
		fmt.Sprintf(
			`SELECT agents_to_sessions.agent_id FROM agents_to_sessions
			 WHERE agents_to_sessions.session_id IN (%s) AND (%s)`,
			placeholders(1, len(visible)), linkScope,
		),
		linkArgs...,
	)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: list batch session links: %w", err)
	}
	agentIDs := make([]string, 0)
	for linkRows.Next() {
		var agentID string
		if scanErr := linkRows.Scan(&agentID); scanErr != nil {
			_ = linkRows.Close()
			return SessionDeleteResult{}, fmt.Errorf("identity/store: scan batch session link: %w", scanErr)
		}
		agentIDs = append(agentIDs, agentID)
	}
	if err := linkRows.Err(); err != nil {
		_ = linkRows.Close()
		return SessionDeleteResult{}, fmt.Errorf("identity/store: iterate batch session links: %w", err)
	}
	_ = linkRows.Close()
	agentIDs = uniqueStrings(agentIDs)

	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM agents_to_sessions
			 WHERE agents_to_sessions.session_id IN (%s) AND (%s)`,
			placeholders(1, len(visible)), linkScope,
		),
		linkArgs...,
	); err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: delete batch session links: %w", err)
	}

	sessionScope, sessionScopeArgs := s.scopePredicate(len(visible) + 1)
	deleteArgs := append(stringArgs(visible), sessionScopeArgs...)
	result, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM sessions
			 WHERE sessions.id IN (%s) AND (%s) AND %s`,
			placeholders(1, len(visible)), sessionScope, noTrashedAgentPredicate,
		),
		deleteArgs...,
	)
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: batch delete sessions: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: batch delete count: %w", err)
	}

	orphans, err := s.clearOrphanAgents(ctx, tx, agentIDs)
	if err != nil {
		return SessionDeleteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SessionDeleteResult{}, fmt.Errorf("identity/store: commit batch delete: %w", err)
	}
	return SessionDeleteResult{OrphanedAgentIDs: orphans, Count: affected}, nil
}

// DeleteAll mirrors SessionModel.deleteAll: it removes links of writable
// sessions, hard-deletes all agents inside the caller's agents scope, then
// hard-deletes the resolved session rows (bare scope). Returns deleted session
// count.
func (s *SessionStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("identity/store: begin delete all sessions transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	writeSQL, writeScopeArgs := s.writeOwnershipPredicate(1)
	rows, err := tx.QueryContext(ctx,
		fmt.Sprintf(`SELECT sessions.id FROM sessions WHERE (%s)`, writeSQL),
		writeScopeArgs...,
	)
	if err != nil {
		return 0, fmt.Errorf("identity/store: resolve sessions for delete all: %w", err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("identity/store: scan session for delete all: %w", scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("identity/store: iterate sessions for delete all: %w", err)
	}
	_ = rows.Close()
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return 0, nil
	}

	linkScope, linkScopeArgs := s.agentsToSessionsScopePredicate("agents_to_sessions", len(ids)+1)
	linkArgs := append(stringArgs(ids), linkScopeArgs...)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM agents_to_sessions
			 WHERE agents_to_sessions.session_id IN (%s) AND (%s)`,
			placeholders(1, len(ids)), linkScope,
		),
		linkArgs...,
	); err != nil {
		return 0, fmt.Errorf("identity/store: delete all session links: %w", err)
	}

	agentsScope, agentsScopeArgs := s.agentsScopePredicate("agents", 1)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM agents WHERE (%s)`, agentsScope),
		agentsScopeArgs...,
	); err != nil {
		return 0, fmt.Errorf("identity/store: delete all session agents: %w", err)
	}

	sessionScope, sessionScopeArgs := s.scopePredicate(len(ids) + 1)
	deleteArgs := append(stringArgs(ids), sessionScopeArgs...)
	result, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM sessions WHERE sessions.id IN (%s) AND (%s)`,
			placeholders(1, len(ids)), sessionScope,
		),
		deleteArgs...,
	)
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete all sessions: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete all count: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("identity/store: commit delete all sessions: %w", err)
	}
	return affected, nil
}

// clearOrphanAgents mirrors SessionModel.clearOrphanAgent: an agent is orphaned
// when no agents_to_sessions link remains (query is not scope-filtered), then
// orphaned agents are deleted only inside the caller's agents scope.
func (s *SessionStore) clearOrphanAgents(
	ctx context.Context,
	tx *sql.Tx,
	agentIDs []string,
) ([]string, error) {
	if len(agentIDs) == 0 {
		return []string{}, nil
	}
	rows, err := tx.QueryContext(ctx,
		fmt.Sprintf(
			`SELECT agents_to_sessions.agent_id FROM agents_to_sessions
			 WHERE agents_to_sessions.agent_id IN (%s)`,
			placeholders(1, len(agentIDs)),
		),
		stringArgs(agentIDs)...,
	)
	if err != nil {
		return nil, fmt.Errorf("identity/store: query remaining session links: %w", err)
	}
	linked := make(map[string]struct{}, len(agentIDs))
	for rows.Next() {
		var agentID string
		if scanErr := rows.Scan(&agentID); scanErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("identity/store: scan remaining session link: %w", scanErr)
		}
		linked[agentID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("identity/store: iterate remaining session links: %w", err)
	}
	_ = rows.Close()

	orphans := make([]string, 0, len(agentIDs))
	for _, agentID := range agentIDs {
		if _, ok := linked[agentID]; !ok {
			orphans = append(orphans, agentID)
		}
	}
	if len(orphans) == 0 {
		return []string{}, nil
	}

	agentsScope, agentsScopeArgs := s.agentsScopePredicate("agents", len(orphans)+1)
	args := append(stringArgs(orphans), agentsScopeArgs...)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM agents WHERE agents.id IN (%s) AND (%s)`,
			placeholders(1, len(orphans)), agentsScope,
		),
		args...,
	); err != nil {
		return nil, fmt.Errorf("identity/store: delete orphaned session agents: %w", err)
	}
	return orphans, nil
}

// DeleteEmptyShellsByIDs mirrors SessionModel.deleteEmptyShellsByIds: deletes
// scoped sessions that have no topics and no messages referencing them.
func (s *SessionStore) DeleteEmptyShellsByIDs(ctx context.Context, ids []string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if len(ids) == 0 {
		return 0, nil
	}
	ids = uniqueStrings(ids)
	scopeSQL, scopeArgs := s.scopePredicate(len(ids) + 1)
	args := append(stringArgs(ids), scopeArgs...)
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM sessions
			 WHERE sessions.id IN (%s) AND (%s)
			 AND NOT EXISTS (SELECT 1 FROM topics WHERE topics.session_id = sessions.id)
			 AND NOT EXISTS (SELECT 1 FROM messages WHERE messages.session_id = sessions.id)`,
			placeholders(1, len(ids)), scopeSQL,
		),
		args...,
	)
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete empty session shells: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete empty shells count: %w", err)
	}
	return affected, nil
}

// Update applies a partial session update within visible caller scope and
// returns the updated row (nil when no visible row matches). Timestamps are
// not bumped implicitly, matching SessionModel.update.
func (s *SessionStore) Update(
	ctx context.Context,
	id string,
	patch SessionUpdate,
) (*SessionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	sets := make([]string, 0, 11)
	args := []any{id}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.Slug.Set {
		add("slug", patch.Slug.Value)
	}
	if patch.Title.Set {
		add("title", nullableStringArg(patch.Title.Value))
	}
	if patch.Description.Set {
		add("description", nullableStringArg(patch.Description.Value))
	}
	if patch.Avatar.Set {
		add("avatar", nullableStringArg(patch.Avatar.Value))
	}
	if patch.BackgroundColor.Set {
		add("background_color", nullableStringArg(patch.BackgroundColor.Value))
	}
	if patch.Type.Set {
		add("type", nullableStringArg(patch.Type.Value))
	}
	if patch.GroupID.Set {
		add("group_id", nullableStringArg(patch.GroupID.Value))
	}
	if patch.ClientID.Set {
		add("client_id", nullableStringArg(patch.ClientID.Value))
	}
	if patch.Pinned.Set {
		add("pinned", nullableBoolArg(patch.Pinned.Value))
	}
	if patch.UpdatedAt.Set {
		add("updated_at", patch.UpdatedAt.Value)
	}
	if patch.AccessedAt.Set {
		add("accessed_at", patch.AccessedAt.Value)
	}
	if len(sets) == 0 {
		return nil, ErrEmptyUpdate
	}

	scopeSQL, scopeArgs := s.scopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE sessions SET %s
		 WHERE sessions.id = $1 AND (%s) AND %s
		 RETURNING %s`,
		strings.Join(sets, ", "), scopeSQL, visiblePredicate, sessionColumns,
	)
	rec, err := scanSession(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("identity/store: update session: %w", err)
	}
	return rec, nil
}

func (s *SessionStore) writeOwnershipPredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scopePredicate(start)
	return fmt.Sprintf("(%s) AND %s", scopeSQL, noTrashedAgentPredicate), scopeArgs
}

func (s *SessionStore) ownershipPredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scopePredicate(start)
	return fmt.Sprintf("(%s) AND %s", scopeSQL, visiblePredicate), scopeArgs
}
