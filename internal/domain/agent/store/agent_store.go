package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const agentColumns = `id, slug, title, description, tags, avatar, background_color, plugins,
	user_id, chat_config, few_shots, model, params, provider, system_role, tts,
	created_at, updated_at, accessed_at, client_id, opening_message,
	array_to_json(opening_questions)::text AS opening_questions, virtual,
	market_identifier, editor_data, pinned, session_group_id, agency_config,
	workspace_id, visibility, name, metadata, profile, society_id, deleted_at, is_deleted`

// AgentStore is the PostgreSQL store for public.agents. It is immutable after
// construction and safe for concurrent use; construct one per request so
// UserID and WorkspaceID never leak across requests.
type AgentStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentStore creates a per-request agent store. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewAgentStore(db *sql.DB, opts AgentStoreOptions) *AgentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAgent(row rowScanner) (*AgentRecord, error) {
	var (
		rec                  AgentRecord
		slug                 sql.NullString
		title                sql.NullString
		description          sql.NullString
		tagsRaw              []byte
		avatar               sql.NullString
		backgroundColor      sql.NullString
		pluginsRaw           []byte
		chatConfigRaw        []byte
		fewShotsRaw          []byte
		model                sql.NullString
		paramsRaw            []byte
		provider             sql.NullString
		systemRole           sql.NullString
		ttsRaw               []byte
		clientID             sql.NullString
		openingMessage       sql.NullString
		openingQuestionsText sql.NullString
		marketIdentifier     sql.NullString
		editorDataRaw        []byte
		pinned               sql.NullBool
		sessionGroupID       sql.NullString
		agencyConfigRaw      []byte
		workspaceID          sql.NullString
		name                 sql.NullString
		metadataRaw          []byte
		profileRaw           []byte
		societyID            sql.NullString
		deletedAt            sql.NullTime
		isDeleted            sql.NullBool
	)
	if err := row.Scan(
		&rec.ID,
		&slug,
		&title,
		&description,
		&tagsRaw,
		&avatar,
		&backgroundColor,
		&pluginsRaw,
		&rec.UserID,
		&chatConfigRaw,
		&fewShotsRaw,
		&model,
		&paramsRaw,
		&provider,
		&systemRole,
		&ttsRaw,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.AccessedAt,
		&clientID,
		&openingMessage,
		&openingQuestionsText,
		&rec.Virtual,
		&marketIdentifier,
		&editorDataRaw,
		&pinned,
		&sessionGroupID,
		&agencyConfigRaw,
		&workspaceID,
		&rec.Visibility,
		&name,
		&metadataRaw,
		&profileRaw,
		&societyID,
		&deletedAt,
		&isDeleted,
	); err != nil {
		return nil, err
	}
	rec.Slug = nullableString(slug)
	rec.Title = nullableString(title)
	rec.Description = nullableString(description)
	rec.Avatar = nullableString(avatar)
	rec.BackgroundColor = nullableString(backgroundColor)
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	rec.SystemRole = nullableString(systemRole)
	rec.ClientID = nullableString(clientID)
	rec.OpeningMessage = nullableString(openingMessage)
	rec.MarketIdentifier = nullableString(marketIdentifier)
	rec.Pinned = nullableBool(pinned)
	rec.SessionGroupID = nullableString(sessionGroupID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Name = nullableString(name)
	rec.SocietyID = nullableString(societyID)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)

	if len(tagsRaw) > 0 {
		tags, err := decodeStringList(tagsRaw)
		if err != nil {
			return nil, err
		}
		rec.Tags = tags
	}
	if openingQuestionsText.Valid {
		questions, err := decodeStringList([]byte(openingQuestionsText.String))
		if err != nil {
			return nil, err
		}
		rec.OpeningQuestions = questions
	}
	for _, target := range []struct {
		raw []byte
		dst *any
	}{
		{pluginsRaw, &rec.Plugins},
		{chatConfigRaw, &rec.ChatConfig},
		{fewShotsRaw, &rec.FewShots},
		{paramsRaw, &rec.Params},
		{ttsRaw, &rec.TTS},
		{editorDataRaw, &rec.EditorData},
		{agencyConfigRaw, &rec.AgencyConfig},
		{metadataRaw, &rec.Metadata},
		{profileRaw, &rec.Profile},
	} {
		value, err := decodeJSONValue(target.raw)
		if err != nil {
			return nil, err
		}
		*target.dst = value
	}
	return &rec, nil
}

func scanAgentRows(rows *sql.Rows, op string, ctx context.Context) ([]*AgentRecord, error) {
	defer rows.Close()
	items := make([]*AgentRecord, 0)
	for rows.Next() {
		rec, err := scanAgent(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

func (s *AgentStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if strings.TrimSpace(s.userID) == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

// scopeConditions returns the ownership predicates shared by every agent
// operation: personal mode is user_id + workspace_id IS NULL; workspace mode
// is workspace_id plus visibility-aware filtering (public rows, plus the
// caller's own private/legacy-owner rows).
func (s *AgentStore) scopeConditions(b *queryBuilder, includeTrashed bool) []string {
	conditions := make([]string, 0, 4)
	if s.workspaceID == "" {
		conditions = append(conditions,
			"user_id = "+b.add(s.userID),
			"workspace_id IS NULL",
		)
	} else {
		workspace := b.add(s.workspaceID)
		user := b.add(s.userID)
		conditions = append(conditions,
			"workspace_id = "+workspace,
			fmt.Sprintf(`(visibility IS NULL OR visibility = 'public'
				OR (visibility IN ('private', 'owner') AND user_id = %s))`, user),
		)
	}
	if !includeTrashed {
		conditions = append(conditions, "is_deleted IS NOT TRUE")
	}
	return conditions
}

// Create inserts one agent row and returns the stored record.
func (s *AgentStore) Create(ctx context.Context, input CreateAgentInput) (*AgentRecord, error) {
	if err := s.requireReady("create agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.ID) == "" {
		return nil, invalidInputError("create agent", "agent id is required")
	}
	visibility := input.Visibility
	if visibility == "" {
		visibility = core.DefaultAgentVisibility
	}
	b := &queryBuilder{}
	columns := make([]string, 0, 34)
	values := make([]string, 0, 34)
	addVal := func(column string, value any, suffix string) {
		columns = append(columns, column)
		values = append(values, b.add(value)+suffix)
	}
	addExpr := func(column, expression string) {
		columns = append(columns, column)
		values = append(values, expression)
	}

	tags := input.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsArg, err := encodeJSONValueArg(tags)
	if err != nil {
		return nil, invalidInputError("create agent", err.Error())
	}
	questions := input.OpeningQuestions
	if questions == nil {
		questions = []string{}
	}
	questionsArg, err := encodeJSONValueArg(questions)
	if err != nil {
		return nil, invalidInputError("create agent", err.Error())
	}
	params := input.Params
	if params == nil {
		params = map[string]any{}
	}
	paramsArg, err := encodeJSONValueArg(params)
	if err != nil {
		return nil, invalidInputError("create agent", err.Error())
	}
	jsonFields := []struct {
		column string
		value  any
	}{
		{"plugins", input.Plugins},
		{"chat_config", input.ChatConfig},
		{"few_shots", input.FewShots},
		{"tts", input.TTS},
		{"editor_data", input.EditorData},
		{"agency_config", input.AgencyConfig},
		{"metadata", input.Metadata},
		{"profile", input.Profile},
	}
	encodedJSON := make(map[string]any, len(jsonFields))
	for _, field := range jsonFields {
		encoded, encodeErr := encodeJSONValueArg(field.value)
		if encodeErr != nil {
			return nil, invalidInputError("create agent", encodeErr.Error())
		}
		encodedJSON[field.column] = encoded
	}

	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	nowArg := b.add(now)

	addVal("id", input.ID, "")
	addVal("slug", nullableStringArg(input.Slug), "")
	addVal("title", nullableStringArg(input.Title), "")
	addVal("description", nullableStringArg(input.Description), "")
	addVal("tags", tagsArg, "::jsonb")
	addVal("avatar", nullableStringArg(input.Avatar), "")
	addVal("background_color", nullableStringArg(input.BackgroundColor), "")
	addVal("plugins", encodedJSON["plugins"], "::jsonb")
	addVal("user_id", s.userID, "")
	addVal("chat_config", encodedJSON["chat_config"], "::jsonb")
	addVal("few_shots", encodedJSON["few_shots"], "::jsonb")
	addVal("model", nullableStringArg(input.Model), "")
	addVal("params", paramsArg, "::jsonb")
	addVal("provider", nullableStringArg(input.Provider), "")
	addVal("system_role", nullableStringArg(input.SystemRole), "")
	addVal("tts", encodedJSON["tts"], "::jsonb")
	addExpr("created_at", nowArg)
	addExpr("updated_at", nowArg)
	addExpr("accessed_at", nowArg)
	addVal("client_id", nullableStringArg(input.ClientID), "")
	addVal("opening_message", nullableStringArg(input.OpeningMessage), "")
	addExpr("opening_questions", "ARRAY(SELECT jsonb_array_elements_text("+b.add(questionsArg)+"::jsonb))")
	addVal("virtual", input.Virtual, "")
	addVal("market_identifier", nullableStringArg(input.MarketIdentifier), "")
	addVal("editor_data", encodedJSON["editor_data"], "::jsonb")
	addVal("pinned", nullableBoolArg(input.Pinned), "")
	addVal("session_group_id", nullableStringArg(input.SessionGroupID), "")
	addVal("agency_config", encodedJSON["agency_config"], "::jsonb")
	addVal("workspace_id", workspaceArg, "")
	addVal("visibility", visibility, "")
	addVal("name", nullableStringArg(input.Name), "")
	addVal("metadata", encodedJSON["metadata"], "::jsonb")
	addVal("profile", encodedJSON["profile"], "::jsonb")
	addVal("society_id", nullableStringArg(input.SocietyID), "")


	query := fmt.Sprintf(`
		INSERT INTO agents (%s) VALUES (%s)
		RETURNING %s`,
		strings.Join(columns, ", "), strings.Join(values, ", "), agentColumns)
	rec, err := scanAgent(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError("create agent", ctx, err)
	}
	return rec, nil
}

// buildListWhere builds the scoped and filtered predicates shared by List and
// Count.
func (s *AgentStore) buildListWhere(b *queryBuilder, params ListAgentsParams) ([]string, error) {
	conditions := s.scopeConditions(b, false)
	if params.Keyword != nil && *params.Keyword != "" {
		pattern := b.add("%" + *params.Keyword + "%")
		conditions = append(conditions, fmt.Sprintf(
			"(title ILIKE %s OR name ILIKE %s OR description ILIKE %s)",
			pattern, pattern, pattern))
	}
	if params.Tag != nil {
		encoded, err := encodeJSONValueArg([]string{*params.Tag})
		if err != nil {
			return nil, invalidInputError("list agents", err.Error())
		}
		conditions = append(conditions, "tags @> "+b.add(encoded)+"::jsonb")
	}
	if !params.IncludeVirtual {
		if params.IncludeInbox {
			conditions = append(conditions, `(virtual IS NOT TRUE OR slug = 'inbox')`)
		} else {
			conditions = append(conditions, `virtual IS NOT TRUE`)
		}
	}
	return conditions, nil
}

// List returns one page of visible live agents ordered by updated_at DESC,
// id ASC together with the total matching count.
func (s *AgentStore) List(ctx context.Context, params ListAgentsParams) ([]*AgentRecord, int, error) {
	if err := s.requireReady("list agents", ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions, err := s.buildListWhere(b, params)
	if err != nil {
		return nil, 0, err
	}
	where := strings.Join(conditions, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM agents WHERE "+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError("count agents", ctx, err)
	}

	query := fmt.Sprintf(`
		SELECT %s FROM agents
		WHERE %s
		ORDER BY updated_at DESC, id ASC`,
		agentColumns, where)
	if params.Limit > 0 {
		query += " LIMIT " + b.add(params.Limit)
	}
	if params.Offset > 0 {
		query += " OFFSET " + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError("list agents", ctx, err)
	}
	items, err := scanAgentRows(rows, "list agents", ctx)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// Count returns the number of visible live agents matching the filters.
func (s *AgentStore) Count(ctx context.Context, params ListAgentsParams) (int, error) {
	if err := s.requireReady("count agents", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	conditions, err := s.buildListWhere(b, params)
	if err != nil {
		return 0, err
	}
	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM agents WHERE "+strings.Join(conditions, " AND "), b.args...,
	).Scan(&total); err != nil {
		return 0, mapDBError("count agents", ctx, err)
	}
	return total, nil
}

// GetByID returns one visible live agent by id or ErrNotFound.
func (s *AgentStore) GetByID(ctx context.Context, agentID string) (*AgentRecord, error) {
	if err := s.requireReady("get agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("get agent", "agent id is required")
	}
	b := &queryBuilder{}
	idArg := b.add(agentID)
	conditions := append([]string{"id = " + idArg}, s.scopeConditions(b, false)...)
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agents
		WHERE %s
		LIMIT 1`, agentColumns, strings.Join(conditions, " AND ")), b.args...)
	rec, err := scanAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get agent", ctx, err)
	}
	return rec, nil
}

// ResolveIDBySlug resolves a trimmed slug to a visible live agent id or
// ErrNotFound.
func (s *AgentStore) ResolveIDBySlug(ctx context.Context, slug string) (string, error) {
	if err := s.requireReady("resolve agent slug", ctx); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(slug)
	if trimmed == "" {
		return "", ErrNotFound
	}
	b := &queryBuilder{}
	slugArg := b.add(trimmed)
	conditions := append([]string{"slug = " + slugArg}, s.scopeConditions(b, false)...)
	var id string
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id FROM agents
		WHERE %s
		LIMIT 1`, strings.Join(conditions, " AND ")), b.args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", mapDBError("resolve agent slug", ctx, err)
	}
	return id, nil
}

func (s *AgentStore) buildUpdateSets(b *queryBuilder, update AgentUpdate, now time.Time) ([]string, error) {
	sets := make([]string, 0, 22)
	addString := func(column string, opt Optional[*string]) {
		if !opt.Set {
			return
		}
		sets = append(sets, column+" = "+b.add(nullableStringArg(opt.Value)))
	}
	addJSON := func(column string, opt Optional[any]) error {
		if !opt.Set {
			return nil
		}
		encoded, err := encodeJSONValueArg(opt.Value)
		if err != nil {
			return invalidInputError("update agent", err.Error())
		}
		sets = append(sets, column+" = "+b.add(encoded)+"::jsonb")
		return nil
	}
	addString("title", update.Title)
	addString("name", update.Name)
	addString("description", update.Description)
	if update.Tags.Set {
		encoded, err := encodeJSONValueArg(update.Tags.Value)
		if err != nil {
			return nil, invalidInputError("update agent", err.Error())
		}
		sets = append(sets, "tags = "+b.add(encoded)+"::jsonb")
	}
	addString("avatar", update.Avatar)
	addString("background_color", update.BackgroundColor)
	if err := addJSON("plugins", update.Plugins); err != nil {
		return nil, err
	}
	if err := addJSON("chat_config", update.ChatConfig); err != nil {
		return nil, err
	}
	if err := addJSON("few_shots", update.FewShots); err != nil {
		return nil, err
	}
	addString("model", update.Model)
	if err := addJSON("params", update.Params); err != nil {
		return nil, err
	}
	addString("provider", update.Provider)
	addString("system_role", update.SystemRole)
	if err := addJSON("tts", update.TTS); err != nil {
		return nil, err
	}
	addString("opening_message", update.OpeningMessage)
	if update.OpeningQuestions.Set {
		questions := update.OpeningQuestions.Value
		if questions == nil {
			questions = []string{}
		}
		encoded, err := encodeJSONValueArg(questions)
		if err != nil {
			return nil, invalidInputError("update agent", err.Error())
		}
		sets = append(sets, "opening_questions = ARRAY(SELECT jsonb_array_elements_text("+b.add(encoded)+"::jsonb))")
	}
	if err := addJSON("agency_config", update.AgencyConfig); err != nil {
		return nil, err
	}
	if err := addJSON("metadata", update.Metadata); err != nil {
		return nil, err
	}
	if err := addJSON("profile", update.Profile); err != nil {
		return nil, err
	}
	if err := addJSON("editor_data", update.EditorData); err != nil {
		return nil, err
	}
	if len(sets) == 0 {
		return nil, invalidInputError("update agent", "no updatable fields provided")
	}
	sets = append(sets, "updated_at = "+b.add(now))
	return sets, nil
}

// Update patches mutable configuration on one visible live agent.
func (s *AgentStore) Update(ctx context.Context, agentID string, update AgentUpdate) (*AgentRecord, error) {
	if err := s.requireReady("update agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("update agent", "agent id is required")
	}
	b := &queryBuilder{}
	sets, err := s.buildUpdateSets(b, update, s.now())
	if err != nil {
		return nil, err
	}
	conditions := append([]string{"id = " + b.add(agentID)}, s.scopeConditions(b, false)...)
	query := fmt.Sprintf(`
		UPDATE agents SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), agentColumns)
	rec, err := scanAgent(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update agent", ctx, err)
	}
	return rec, nil
}

// RenameSlug updates one visible live agent's slug. A unique violation maps
// to ErrAgentSlugConflict.
func (s *AgentStore) RenameSlug(ctx context.Context, agentID, slug string) (*AgentRecord, error) {
	if err := s.requireReady("rename agent slug", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("rename agent slug", "agent id is required")
	}
	if slug == "" {
		return nil, invalidInputError("rename agent slug", "slug is required")
	}
	b := &queryBuilder{}
	slugArg := b.add(slug)
	nowArg := b.add(s.now())
	conditions := append([]string{"id = " + b.add(agentID)}, s.scopeConditions(b, false)...)
	query := fmt.Sprintf(`
		UPDATE agents SET slug = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		slugArg, nowArg, strings.Join(conditions, " AND "), agentColumns)
	rec, err := scanAgent(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("rename agent slug", ctx, err)
	}
	return rec, nil
}

// SetVisibility updates one visible live agent's visibility.
func (s *AgentStore) SetVisibility(ctx context.Context, agentID, visibility string) (*AgentRecord, error) {
	if err := s.requireReady("set agent visibility", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("set agent visibility", "agent id is required")
	}
	if strings.TrimSpace(visibility) == "" {
		return nil, invalidInputError("set agent visibility", "visibility is required")
	}
	b := &queryBuilder{}
	visArg := b.add(visibility)
	nowArg := b.add(s.now())
	conditions := append([]string{"id = " + b.add(agentID)}, s.scopeConditions(b, false)...)
	query := fmt.Sprintf(`
		UPDATE agents SET visibility = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		visArg, nowArg, strings.Join(conditions, " AND "), agentColumns)
	rec, err := scanAgent(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("set agent visibility", ctx, err)
	}
	return rec, nil
}

// SoftDelete stamps one visible live agent into the recycle bin
// (deleted_at now, is_deleted true, updated_at now).
func (s *AgentStore) SoftDelete(ctx context.Context, agentID string) (*AgentRecord, error) {
	if err := s.requireReady("soft delete agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("soft delete agent", "agent id is required")
	}
	b := &queryBuilder{}
	nowArg := b.add(s.now())
	conditions := append([]string{"id = " + b.add(agentID)}, s.scopeConditions(b, false)...)
	query := fmt.Sprintf(`
		UPDATE agents SET deleted_at = %s, is_deleted = true, updated_at = %s
		WHERE %s
		RETURNING %s`,
		nowArg, nowArg, strings.Join(conditions, " AND "), agentColumns)
	rec, err := scanAgent(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("soft delete agent", ctx, err)
	}
	return rec, nil
}

// Restore clears a trashed visible agent's recycle-bin stamps.
func (s *AgentStore) Restore(ctx context.Context, agentID string) (*AgentRecord, error) {
	if err := s.requireReady("restore agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("restore agent", "agent id is required")
	}
	b := &queryBuilder{}
	nowArg := b.add(s.now())
	conditions := append([]string{
		"id = " + b.add(agentID),
		"is_deleted = true",
	}, s.scopeConditions(b, true)...)
	query := fmt.Sprintf(`
		UPDATE agents SET deleted_at = NULL, is_deleted = NULL, updated_at = %s
		WHERE %s
		RETURNING %s`,
		nowArg, strings.Join(conditions, " AND "), agentColumns)
	rec, err := scanAgent(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("restore agent", ctx, err)
	}
	return rec, nil
}


// GetTrashedByID returns one trashed agent visible to the caller's trash scope
// (used by RestoreAgent for the permission check before mutating). Live rows
// return ErrNotFound.
func (s *AgentStore) GetTrashedByID(ctx context.Context, agentID string) (*AgentRecord, error) {
	if err := s.requireReady("get trashed agent", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("get trashed agent", "agent id is required")
	}
	b := &queryBuilder{}
	conditions := append([]string{
		"id = " + b.add(agentID),
		"is_deleted = true",
	}, s.scopeConditions(b, true)...)
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agents
		WHERE %s
		LIMIT 1`, agentColumns, strings.Join(conditions, " AND ")), b.args...)
	rec, err := scanAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get trashed agent", ctx, err)
	}
	return rec, nil
}
