package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// AgentDocumentStoreOptions configures a per-request AgentDocumentStore.
type AgentDocumentStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentDocumentInput is the insert payload accepted by
// AgentDocumentStore.Create. When DocumentID is set the store associates that
// existing document; otherwise it creates a backing documents row from
// Filename/Content and links it in the same transaction.
type CreateAgentDocumentInput struct {
	AgentID          string
	DocumentID       *string
	Filename         string
	Content          string
	Title            *string
	Description      *string
	FileType         *string
	Source           *string
	SourceType       *string
	FileID           *string
	ParentID         *string
	Metadata         map[string]any
	EditorData       any
	TemplateID       *string
	AccessSelf       *int
	AccessShared     *int
	AccessPublic     *int
	PolicyLoad       *string
	Policy           any
	PolicyLoadPos    *string
	PolicyLoadFormat *string
	PolicyLoadRule   *string
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
}

// AgentDocumentUpdate patches binding settings and backing document metadata.
type AgentDocumentUpdate struct {
	TemplateID       Optional[*string]
	AccessSelf       Optional[int]
	AccessShared     Optional[int]
	AccessPublic     Optional[int]
	PolicyLoad       Optional[string]
	Policy           Optional[any]
	PolicyLoadPos    Optional[string]
	PolicyLoadFormat Optional[string]
	PolicyLoadRule   Optional[string]
	Title            Optional[*string]
	Filename         Optional[*string]
	Content          Optional[*string]
	Description      Optional[*string]
	FileType         Optional[*string]
	ParentID         Optional[*string]
	Metadata         Optional[map[string]any]
	EditorData       Optional[any]
}

// Empty reports whether the patch carries no field updates.
func (u AgentDocumentUpdate) Empty() bool {
	return !u.TemplateID.Set && !u.AccessSelf.Set && !u.AccessShared.Set &&
		!u.AccessPublic.Set && !u.PolicyLoad.Set && !u.Policy.Set &&
		!u.PolicyLoadPos.Set && !u.PolicyLoadFormat.Set && !u.PolicyLoadRule.Set &&
		!u.Title.Set && !u.Filename.Set && !u.Content.Set && !u.Description.Set &&
		!u.FileType.Set && !u.ParentID.Set && !u.Metadata.Set && !u.EditorData.Set
}

// ListAgentDocumentsParams filters and paginates agent document bindings.
type ListAgentDocumentsParams struct {
	AgentID         *string
	DocumentID      *string
	TemplateID      *string
	PolicyLoad      *string
	SourceType      *string
	Keyword         *string
	ParentID        *string
	MetadataTopicID *string
	IncludeDeleted  bool
	DeletedOnly     bool
	Limit           int
	Offset          int
}

// AgentDocumentRecord mirrors one agent_documents binding joined with its
// backing documents metadata row.
type AgentDocumentRecord struct {
	ID               string
	UserID           string
	WorkspaceID      *string
	AgentID          string
	DocumentID       string
	TemplateID       *string
	AccessSelf       int
	AccessShared     int
	AccessPublic     int
	PolicyLoad       string
	Policy           any
	PolicyLoadPos    string
	PolicyLoadFormat string
	PolicyLoadRule   string
	DeletedAt        *time.Time
	DeletedByUserID  *string
	DeletedByAgentID *string
	DeleteReason     *string
	CreatedAt        time.Time
	UpdatedAt        time.Time

	Title             *string
	Filename          *string
	Description       *string
	FileType          string
	SourceType        string
	Source            string
	FileID            *string
	ParentID          *string
	Metadata          map[string]any
	Content           string
	EditorData        any
	DocumentCreatedAt time.Time
	DocumentUpdatedAt time.Time
}

// AgentDocumentStore is the PostgreSQL store for public.agent_documents
// bindings joined with backing public.documents metadata. It is immutable and
// safe for concurrent use after construction.
type AgentDocumentStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentDocumentStore creates a per-request agent document store.
func NewAgentDocumentStore(db *sql.DB, opts AgentDocumentStoreOptions) *AgentDocumentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentDocumentStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

const agentDocumentSelectColumns = `ad.id::text, ad.user_id, ad.workspace_id, ad.agent_id,
	ad.document_id, ad.template_id, ad.access_self, ad.access_shared, ad.access_public,
	ad.policy_load, ad.policy, ad.policy_load_position, ad.policy_load_format,
	ad.policy_load_rule, ad.deleted_at, ad.deleted_by_user_id, ad.deleted_by_agent_id,
	ad.delete_reason, ad.created_at, ad.updated_at,
	d.title, d.filename, d.description, d.file_type, d.source_type, d.source,
	d.file_id, d.parent_id, d.metadata, d.content, d.editor_data,
	d.created_at, d.updated_at`

func (s *AgentDocumentStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

// agentVisibleCondition returns the scope/visibility predicate for an agents
// alias named ag. It is shared by document, share and label stores.
func (s *AgentDocumentStore) agentVisibleCondition(b *queryBuilder) string {
	return agentScopeCondition(b, s.userID, s.workspaceID, "ag")
}

func agentScopeCondition(b *queryBuilder, userID, workspaceID, alias string) string {
	if workspaceID == "" {
		return fmt.Sprintf(
			`%s.user_id = %s AND %s.workspace_id IS NULL AND %s.is_deleted IS NOT TRUE`,
			alias, b.add(userID), alias, alias,
		)
	}
	workspace := b.add(workspaceID)
	user := b.add(userID)
	return fmt.Sprintf(
		`%s.workspace_id = %s AND %s.is_deleted IS NOT TRUE
			AND (%s.visibility IS NULL OR %s.visibility = 'public'
				OR (%s.visibility IN ('private', 'owner') AND %s.user_id = %s))`,
		alias, workspace, alias, alias, alias, alias, alias, user,
	)
}

// bindingScopeCondition returns the workspace-aware ownership predicate for
// agent_documents alias ad.
func (s *AgentDocumentStore) bindingScopeCondition(b *queryBuilder) []string {
	if s.workspaceID == "" {
		return []string{
			"ad.user_id = " + b.add(s.userID),
			"ad.workspace_id IS NULL",
		}
	}
	return []string{"ad.workspace_id = " + b.add(s.workspaceID)}
}

// documentScopeCondition returns the visibility-aware ownership predicate for
// documents alias d, mirroring buildWorkspaceWhere(ctx, documents) plus
// is_deleted IS NOT TRUE.
func (s *AgentDocumentStore) documentScopeCondition(b *queryBuilder) string {
	if s.workspaceID == "" {
		return fmt.Sprintf(
			`d.user_id = %s AND d.workspace_id IS NULL AND d.is_deleted IS NOT TRUE`,
			b.add(s.userID),
		)
	}
	workspace := b.add(s.workspaceID)
	user := b.add(s.userID)
	return fmt.Sprintf(
		`d.workspace_id = %s AND d.is_deleted IS NOT TRUE
			AND (d.visibility IS NULL OR d.visibility = 'public'
				OR (d.visibility IN ('private', 'owner') AND d.user_id = %s))`,
		workspace, user,
	)
}

func (s *AgentDocumentStore) documentConditions(b *queryBuilder, includeDeleted bool) []string {
	conditions := []string{
		s.agentVisibleCondition(b),
		s.documentScopeCondition(b),
	}
	conditions = append(conditions, s.bindingScopeCondition(b)...)
	if !includeDeleted {
		conditions = append(conditions, "ad.deleted_at IS NULL")
	}
	return conditions
}

func scanAgentDocument(row rowScanner) (*AgentDocumentRecord, error) {
	var (
		rec            AgentDocumentRecord
		workspaceID    sql.NullString
		templateID     sql.NullString
		policyRaw      []byte
		deletedAt      sql.NullTime
		deletedByUser  sql.NullString
		deletedByAgent sql.NullString
		deleteReason   sql.NullString
		title          sql.NullString
		filename       sql.NullString
		description    sql.NullString
		fileID         sql.NullString
		parentID       sql.NullString
		metadataRaw    []byte
		content        sql.NullString
		editorDataRaw  []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &rec.AgentID, &rec.DocumentID,
		&templateID, &rec.AccessSelf, &rec.AccessShared, &rec.AccessPublic,
		&rec.PolicyLoad, &policyRaw, &rec.PolicyLoadPos, &rec.PolicyLoadFormat,
		&rec.PolicyLoadRule, &deletedAt, &deletedByUser, &deletedByAgent,
		&deleteReason, &rec.CreatedAt, &rec.UpdatedAt,
		&title, &filename, &description, &rec.FileType, &rec.SourceType, &rec.Source,
		&fileID, &parentID, &metadataRaw, &content, &editorDataRaw,
		&rec.DocumentCreatedAt, &rec.DocumentUpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.TemplateID = nullableString(templateID)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.DeletedByUserID = nullableString(deletedByUser)
	rec.DeletedByAgentID = nullableString(deletedByAgent)
	rec.DeleteReason = nullableString(deleteReason)
	rec.Title = nullableString(title)
	rec.Filename = nullableString(filename)
	rec.Description = nullableString(description)
	rec.FileID = nullableString(fileID)
	rec.ParentID = nullableString(parentID)
	rec.Content = content.String
	policy, err := decodeJSONValue(policyRaw)
	if err != nil {
		return nil, err
	}
	rec.Policy = policy
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	editorData, err := decodeJSONValue(editorDataRaw)
	if err != nil {
		return nil, err
	}
	rec.EditorData = editorData
	return &rec, nil
}

func scanAgentDocumentRows(rows *sql.Rows, op string, ctx context.Context) ([]*AgentDocumentRecord, error) {
	defer rows.Close()
	items := make([]*AgentDocumentRecord, 0)
	for rows.Next() {
		rec, err := scanAgentDocument(rows)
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

func (s *AgentDocumentStore) loadDocument(
	ctx context.Context,
	db dbTX,
	id string,
	includeDeleted bool,
) (*AgentDocumentRecord, error) {
	op := "get agent document"
	b := &queryBuilder{}
	conditions := append([]string{"ad.id = " + b.add(id) + "::uuid"}, s.documentConditions(b, includeDeleted)...)
	query := fmt.Sprintf(`
		SELECT %s FROM agent_documents ad
		JOIN documents d ON d.id = ad.document_id
		JOIN agents ag ON ag.id = ad.agent_id
		WHERE %s
		LIMIT 1`, agentDocumentSelectColumns, joinAnd(conditions))
	rec, err := scanAgentDocument(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentDocumentStore) ensureVisibleAgent(
	ctx context.Context,
	tx dbTX,
	op, agentID string,
) error {
	b := &queryBuilder{}
	conditions := []string{"ag.id = " + b.add(agentID), s.agentVisibleCondition(b)}
	exists, err := rowExists(ctx, tx, op, "SELECT 1 FROM agents ag WHERE "+joinAnd(conditions), b.args...)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

// Create inserts a new backing document and binding, or associates an
// existing scoped document idempotently. The bool reports whether a new
// binding was inserted.
func (s *AgentDocumentStore) Create(
	ctx context.Context,
	input CreateAgentDocumentInput,
) (*AgentDocumentRecord, bool, error) {
	const op = "create agent document"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	if agentID == "" {
		return nil, false, invalidInputError(op, "agent id is required")
	}
	documentID := ""
	if input.DocumentID != nil {
		documentID = strings.TrimSpace(*input.DocumentID)
		if documentID == "" {
			return nil, false, invalidInputError(op, "document id must not be blank")
		}
	}
	if documentID == "" && strings.TrimSpace(input.Filename) == "" {
		return nil, false, invalidInputError(op, "filename is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)

	if err := s.ensureVisibleAgent(ctx, tx, op, agentID); err != nil {
		return nil, false, err
	}

	now := s.now()
	accessSelf, accessShared, accessPublic := 31, 0, 0
	if input.AccessSelf != nil {
		accessSelf = *input.AccessSelf
	}
	if input.AccessShared != nil {
		accessShared = *input.AccessShared
	}
	if input.AccessPublic != nil {
		accessPublic = *input.AccessPublic
	}
	policyLoad := allOrDefault(input.PolicyLoad, core.PolicyLoadProgressive)
	policyPos := allOrDefault(input.PolicyLoadPos, core.DocumentLoadPositionBeforeFirstUser)
	policyFormat := allOrDefault(input.PolicyLoadFormat, core.DocumentLoadFormatRaw)
	policyRule := allOrDefault(input.PolicyLoadRule, core.DocumentLoadRuleAlways)

	if documentID != "" {
		b := &queryBuilder{}
		docConditions := []string{"d.id = " + b.add(documentID), s.documentScopeCondition(b)}
		exists, existsErr := rowExists(ctx, tx, op,
			"SELECT 1 FROM documents d WHERE "+joinAnd(docConditions), b.args...)
		if existsErr != nil {
			return nil, false, existsErr
		}
		if !exists {
			return nil, false, ErrNotFound
		}

		tb := &queryBuilder{}
		var workspaceArg any
		if s.workspaceID != "" {
			workspaceArg = s.workspaceID
		}
		policyArg, encodeErr := encodeJSONValueArg(input.Policy)
		if encodeErr != nil {
			return nil, false, invalidInputError(op, encodeErr.Error())
		}
		var templateArg any
		if input.TemplateID != nil {
			templateArg = *input.TemplateID
		}
		query := fmt.Sprintf(`
			INSERT INTO agent_documents (
				user_id, workspace_id, agent_id, document_id, template_id,
				access_self, access_shared, access_public, policy_load, policy,
				policy_load_position, policy_load_format, policy_load_rule,
				created_at, updated_at
			) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s::jsonb, %s, %s, %s, %s, %s)
			ON CONFLICT (agent_id, document_id, user_id) DO NOTHING
			RETURNING id::text`,
			tb.add(s.userID), tb.add(workspaceArg), tb.add(agentID), tb.add(documentID),
			tb.add(templateArg), tb.add(accessSelf), tb.add(accessShared),
			tb.add(accessPublic), tb.add(policyLoad), tb.add(policyArg),
			tb.add(policyPos), tb.add(policyFormat), tb.add(policyRule),
			tb.add(now), tb.add(now),
		)
		var bindingID string
		insertErr := tx.QueryRowContext(ctx, query, tb.args...).Scan(&bindingID)
		created := true
		if errors.Is(insertErr, sql.ErrNoRows) {
			created = false
			sb := &queryBuilder{}
			conditions := append([]string{}, s.bindingScopeCondition(sb)...)
			conditions = append(conditions,
				"ad.agent_id = "+sb.add(agentID),
				"ad.document_id = "+sb.add(documentID),
				"ad.user_id = "+sb.add(s.userID),
			)
			selectErr := tx.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT ad.id::text FROM agent_documents ad
				WHERE %s LIMIT 1`, joinAnd(conditions)), sb.args...).Scan(&bindingID)
			if errors.Is(selectErr, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			if selectErr != nil {
				return nil, false, mapDBError(op, ctx, selectErr)
			}
		} else if insertErr != nil {
			return nil, false, mapDBError(op, ctx, insertErr)
		}
		rec, loadErr := s.loadDocument(ctx, tx, bindingID, true)
		if loadErr != nil {
			return nil, false, loadErr
		}
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return rec, created, nil
	}

	// Create a new backing documents row then the binding.
	filename := strings.TrimSpace(input.Filename)
	title := ""
	if input.Title != nil {
		title = strings.TrimSpace(*input.Title)
	}
	if title == "" {
		title = core.DefaultDocumentTitle(filename)
	}
	fileType := allOrDefault(input.FileType, core.AgentDocumentFileTypeDefault)
	sourceType := allOrDefault(input.SourceType, core.AgentDocumentSourceTypeDefault)
	source := ""
	if input.Source != nil {
		source = *input.Source
	} else {
		source = fmt.Sprintf("agent-document://%s/%s", agentID, url.PathEscape(filename))
	}
	metadata := core.SanitizeDocumentMetadata(input.Metadata)
	metadataArg, encodeErr := encodeJSONObjectArg(metadata)
	if encodeErr != nil {
		return nil, false, invalidInputError(op, encodeErr.Error())
	}
	description := input.Description
	if description == nil {
		description = core.DocumentDescriptionFromMetadata(metadata)
	}
	editorDataArg, encodeErr := encodeJSONValueArg(input.EditorData)
	if encodeErr != nil {
		return nil, false, invalidInputError(op, encodeErr.Error())
	}
	policyArg, encodeErr := encodeJSONValueArg(input.Policy)
	if encodeErr != nil {
		return nil, false, invalidInputError(op, encodeErr.Error())
	}
	charCount, lineCount := core.DocumentStats(input.Content)
	documentIDValue, idErr := kernel.NewPrefixedIDSize(kernel.NamespaceDocuments, 16)
	if idErr != nil {
		return nil, false, internalResourceError(op, idErr)
	}
	createdAt := now
	if input.CreatedAt != nil {
		createdAt = *input.CreatedAt
	}
	updatedAt := now
	if input.UpdatedAt != nil {
		updatedAt = *input.UpdatedAt
	}

	db := &queryBuilder{}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	var fileIDArg any
	if input.FileID != nil {
		fileIDArg = strings.TrimSpace(*input.FileID)
		if fileIDArg == "" {
			fileIDArg = nil
		}
	}
	var parentArg any
	if input.ParentID != nil && strings.TrimSpace(*input.ParentID) != "" {
		parentArg = strings.TrimSpace(*input.ParentID)
	}
	docQuery := fmt.Sprintf(`
		INSERT INTO documents (
			id, title, content, file_type, filename, total_char_count, total_line_count,
			metadata, source_type, source, file_id, user_id, editor_data, description,
			parent_id, workspace_id, visibility, accessed_at, created_at, updated_at
		) VALUES (%s, %s, %s, %s, %s, %s, %s, %s::jsonb, %s, %s, %s, %s, %s::jsonb, %s, %s, %s, 'public', %s, %s, %s)`,
		db.add(documentIDValue.String()), db.add(title), db.add(input.Content),
		db.add(fileType), db.add(filename), db.add(charCount), db.add(lineCount),
		db.add(metadataArg), db.add(sourceType), db.add(source), db.add(fileIDArg),
		db.add(s.userID), db.add(editorDataArg), db.add(nullableStringArg(description)),
		db.add(parentArg), db.add(workspaceArg), db.add(now), db.add(createdAt),
		db.add(updatedAt),
	)
	if _, err := tx.ExecContext(ctx, docQuery, db.args...); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}

	bb := &queryBuilder{}
	var templateArg any
	if input.TemplateID != nil {
		templateArg = *input.TemplateID
	}
	bindQuery := fmt.Sprintf(`
		INSERT INTO agent_documents (
			user_id, workspace_id, agent_id, document_id, template_id,
			access_self, access_shared, access_public, policy_load, policy,
			policy_load_position, policy_load_format, policy_load_rule,
			created_at, updated_at
		) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s::jsonb, %s, %s, %s, %s, %s)
		RETURNING id::text`,
		bb.add(s.userID), bb.add(workspaceArg), bb.add(agentID), bb.add(documentIDValue.String()),
		bb.add(templateArg), bb.add(accessSelf), bb.add(accessShared), bb.add(accessPublic),
		bb.add(policyLoad), bb.add(policyArg), bb.add(policyPos), bb.add(policyFormat),
		bb.add(policyRule), bb.add(createdAt), bb.add(updatedAt),
	)
	var bindingID string
	if err := tx.QueryRowContext(ctx, bindQuery, bb.args...).Scan(&bindingID); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	rec, err := s.loadDocument(ctx, tx, bindingID, false)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return rec, true, nil
}

func allOrDefault(value *string, fallback string) string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return fallback
	}
	return strings.TrimSpace(*value)
}

func internalResourceError(op string, cause error) error {
	return &Error{Op: op, Kind: ErrorKindDatabase, Sentinels: []error{ErrDatabase}, cause: cause}
}

// GetByID returns one live visible agent document binding.
func (s *AgentDocumentStore) GetByID(ctx context.Context, id string) (*AgentDocumentRecord, error) {
	const op = "get agent document"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, err
	}
	return s.loadDocument(ctx, s.db, normalized, false)
}

// Update patches binding settings and backing document fields in one
// transaction, returning the updated projection.
func (s *AgentDocumentStore) Update(
	ctx context.Context,
	id string,
	update AgentDocumentUpdate,
) (*AgentDocumentRecord, error) {
	const op = "update agent document"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, err
	}
	if update.Empty() {
		return nil, invalidInputError(op, "no updatable fields provided")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)

	existing, err := s.loadDocument(ctx, tx, normalized, false)
	if err != nil {
		return nil, err
	}
	now := s.now()

	b := &queryBuilder{}
	bindSets := []string{"updated_at = " + b.add(now)}
	if update.TemplateID.Set {
		bindSets = append(bindSets, "template_id = "+b.add(nullableStringArg(update.TemplateID.Value)))
	}
	if update.AccessSelf.Set {
		bindSets = append(bindSets, "access_self = "+b.add(update.AccessSelf.Value))
	}
	if update.AccessShared.Set {
		bindSets = append(bindSets, "access_shared = "+b.add(update.AccessShared.Value))
	}
	if update.AccessPublic.Set {
		bindSets = append(bindSets, "access_public = "+b.add(update.AccessPublic.Value))
	}
	if update.PolicyLoad.Set {
		bindSets = append(bindSets, "policy_load = "+b.add(update.PolicyLoad.Value))
	}
	if update.Policy.Set {
		if update.Policy.Value != nil {
			if _, ok := update.Policy.Value.(map[string]any); !ok {
				return nil, invalidInputError(op, "policy must be a JSON object")
			}
		}
		encoded, encodeErr := encodeJSONValueArg(update.Policy.Value)
		if encodeErr != nil {
			return nil, invalidInputError(op, encodeErr.Error())
		}
		bindSets = append(bindSets, "policy = "+b.add(encoded)+"::jsonb")
	}
	if update.PolicyLoadPos.Set {
		bindSets = append(bindSets, "policy_load_position = "+b.add(update.PolicyLoadPos.Value))
	}
	if update.PolicyLoadFormat.Set {
		bindSets = append(bindSets, "policy_load_format = "+b.add(update.PolicyLoadFormat.Value))
	}
	if update.PolicyLoadRule.Set {
		bindSets = append(bindSets, "policy_load_rule = "+b.add(update.PolicyLoadRule.Value))
	}
	bindConditions := append([]string{"ad.id = " + b.add(normalized) + "::uuid"}, s.bindingScopeCondition(b)...)
	bindConditions = append(bindConditions,
		"EXISTS (SELECT 1 FROM agents ag WHERE ag.id = ad.agent_id AND "+s.agentVisibleCondition(b)+")")
	bindQuery := fmt.Sprintf(`UPDATE agent_documents ad SET %s WHERE %s`,
		strings.Join(bindSets, ", "), joinAnd(bindConditions))
	if _, err := tx.ExecContext(ctx, bindQuery, b.args...); err != nil {
		return nil, mapDBError(op, ctx, err)
	}

	b = &queryBuilder{}
	docSets := []string{"updated_at = " + b.add(now)}
	if update.Title.Set {
		docSets = append(docSets, "title = "+b.add(nullableStringArg(update.Title.Value)))
	}
	if update.Filename.Set {
		docSets = append(docSets, "filename = "+b.add(nullableStringArg(update.Filename.Value)))
	}
	if update.Content.Set {
		content := ""
		if update.Content.Value != nil {
			content = *update.Content.Value
		}
		charCount, lineCount := core.DocumentStats(content)
		docSets = append(docSets,
			"content = "+b.add(nullableStringArg(update.Content.Value)),
			"total_char_count = "+b.add(charCount),
			"total_line_count = "+b.add(lineCount),
		)
	}
	if update.Metadata.Set {
		metadata := core.SanitizeDocumentMetadata(update.Metadata.Value)
		encoded, encodeErr := encodeJSONObjectArg(metadata)
		if encodeErr != nil {
			return nil, invalidInputError(op, encodeErr.Error())
		}
		docSets = append(docSets, "metadata = "+b.add(encoded)+"::jsonb")
		if !update.Description.Set {
			docSets = append(docSets, "description = "+b.add(nullableStringArg(core.DocumentDescriptionFromMetadata(metadata))))
		}
	}
	if update.Description.Set {
		docSets = append(docSets, "description = "+b.add(nullableStringArg(update.Description.Value)))
	}
	if update.FileType.Set {
		if update.FileType.Value == nil || strings.TrimSpace(*update.FileType.Value) == "" {
			return nil, invalidInputError(op, "file type must not be empty")
		}
		docSets = append(docSets, "file_type = "+b.add(strings.TrimSpace(*update.FileType.Value)))
	}
	if update.ParentID.Set {
		docSets = append(docSets, "parent_id = "+b.add(nullableStringArg(update.ParentID.Value)))
	}
	if update.EditorData.Set {
		encoded, encodeErr := encodeJSONValueArg(update.EditorData.Value)
		if encodeErr != nil {
			return nil, invalidInputError(op, encodeErr.Error())
		}
		docSets = append(docSets, "editor_data = "+b.add(encoded)+"::jsonb")
	}
	docConditions := []string{"d.id = " + b.add(existing.DocumentID), s.documentScopeCondition(b)}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE documents d SET %s WHERE %s`,
		strings.Join(docSets, ", "), joinAnd(docConditions)), b.args...); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	rec, err := s.loadDocument(ctx, tx, normalized, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// SoftDelete stamps deleted_at and disables autoload on one live scoped
// binding. The backing documents row is retained for restore.
func (s *AgentDocumentStore) SoftDelete(
	ctx context.Context,
	id string,
	deleteReason *string,
) (*AgentDocumentRecord, error) {
	const op = "delete agent document"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	now := s.now()
	b := &queryBuilder{}
	conditions := append([]string{
		"ad.id = " + b.add(normalized) + "::uuid",
		"ad.deleted_at IS NULL",
	}, s.bindingScopeCondition(b)...)
	conditions = append(conditions,
		"EXISTS (SELECT 1 FROM agents ag WHERE ag.id = ad.agent_id AND "+s.agentVisibleCondition(b)+")")
	query := fmt.Sprintf(`
		UPDATE agent_documents ad
		SET deleted_at = %s, deleted_by_user_id = %s, deleted_by_agent_id = NULL,
			delete_reason = %s, policy_load = 'disabled'
		WHERE %s
		RETURNING ad.id::text`,
		b.add(now), b.add(s.userID), b.add(nullableStringArg(deleteReason)),
		joinAnd(conditions))
	var updatedID string
	err = tx.QueryRowContext(ctx, query, b.args...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	rec, err := s.loadDocument(ctx, tx, normalized, true)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Restore clears soft-delete metadata on one scoped binding and re-enables
// progressive loading.
func (s *AgentDocumentStore) Restore(
	ctx context.Context,
	id string,
) (*AgentDocumentRecord, error) {
	const op = "restore agent document"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	b := &queryBuilder{}
	conditions := append([]string{"ad.id = " + b.add(normalized) + "::uuid"}, s.bindingScopeCondition(b)...)
	conditions = append(conditions,
		"EXISTS (SELECT 1 FROM agents ag WHERE ag.id = ad.agent_id AND "+s.agentVisibleCondition(b)+")")
	query := fmt.Sprintf(`
		UPDATE agent_documents ad
		SET deleted_at = NULL, deleted_by_user_id = NULL, deleted_by_agent_id = NULL,
			delete_reason = NULL, policy_load = 'progressive'
		WHERE %s
		RETURNING ad.id::text`, joinAnd(conditions))
	var updatedID string
	err = tx.QueryRowContext(ctx, query, b.args...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	rec, err := s.loadDocument(ctx, tx, normalized, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentDocumentStore) buildListConditions(
	b *queryBuilder,
	params ListAgentDocumentsParams,
) []string {
	includeDeleted := params.IncludeDeleted || params.DeletedOnly
	conditions := s.documentConditions(b, includeDeleted)
	if params.DeletedOnly {
		conditions = append(conditions, "ad.deleted_at IS NOT NULL")
	} else if !params.IncludeDeleted {
		conditions = append(conditions, "ad.deleted_at IS NULL")
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, "ad.agent_id = "+b.add(strings.TrimSpace(*params.AgentID)))
	}
	if params.DocumentID != nil && strings.TrimSpace(*params.DocumentID) != "" {
		conditions = append(conditions, "ad.document_id = "+b.add(strings.TrimSpace(*params.DocumentID)))
	}
	if params.TemplateID != nil && strings.TrimSpace(*params.TemplateID) != "" {
		conditions = append(conditions, "ad.template_id = "+b.add(strings.TrimSpace(*params.TemplateID)))
	}
	if params.PolicyLoad != nil && strings.TrimSpace(*params.PolicyLoad) != "" {
		conditions = append(conditions, "ad.policy_load = "+b.add(strings.TrimSpace(*params.PolicyLoad)))
	}
	if params.SourceType != nil {
		switch strings.TrimSpace(*params.SourceType) {
		case "", "all":
		case "web":
			conditions = append(conditions, "d.source_type = 'web'")
		case "file":
			conditions = append(conditions, "d.source_type <> 'web'")
		default:
			conditions = append(conditions, "FALSE")
		}
	}
	if params.ParentID != nil {
		parentID := strings.TrimSpace(*params.ParentID)
		if parentID == "" || strings.EqualFold(parentID, "root") {
			conditions = append(conditions, "d.parent_id IS NULL")
		} else {
			conditions = append(conditions, "d.parent_id = "+b.add(parentID))
		}
	}
	if params.Keyword != nil && strings.TrimSpace(*params.Keyword) != "" {
		pattern := b.add("%" + strings.TrimSpace(*params.Keyword) + "%")
		conditions = append(conditions,
			fmt.Sprintf("(d.title ILIKE %s OR d.filename ILIKE %s OR COALESCE(d.description, '') ILIKE %s)",
				pattern, pattern, pattern))
	}
	if params.MetadataTopicID != nil && strings.TrimSpace(*params.MetadataTopicID) != "" {
		conditions = append(conditions,
			"d.metadata ->> 'topicId' = "+b.add(strings.TrimSpace(*params.MetadataTopicID)))
	}
	return conditions
}

// CountChildrenByParent counts live visible child documents per parent id for
// one usable agent. Root documents use an empty key.
func (s *AgentDocumentStore) CountChildrenByParent(
	ctx context.Context,
	agentID string,
) (map[string]int, error) {
	const op = "count agent document children"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"ad.agent_id = " + b.add(agentID),
		"ad.deleted_at IS NULL",
	}
	conditions = append(conditions, s.documentConditions(b, false)...)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(d.parent_id, ''), COUNT(*)
		FROM agent_documents ad
		INNER JOIN documents d ON d.id = ad.document_id
		INNER JOIN agents ag ON ag.id = ad.agent_id
		WHERE %s
		GROUP BY COALESCE(d.parent_id, '')`, joinAnd(conditions)), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	counts := make(map[string]int)
	for rows.Next() {
		var parentID string
		var count int
		if scanErr := rows.Scan(&parentID, &count); scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		counts[parentID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return counts, nil
}

// List returns one page of scoped bindings ordered by updated_at DESC, id ASC
// together with the total matching count.
func (s *AgentDocumentStore) List(
	ctx context.Context,
	params ListAgentDocumentsParams,
) ([]*AgentDocumentRecord, int, error) {
	const op = "list agent documents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := s.buildListConditions(b, params)
	where := joinAnd(conditions)
	from := `FROM agent_documents ad
		JOIN documents d ON d.id = ad.document_id
		JOIN agents ag ON ag.id = ad.agent_id`
	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) "+from+" WHERE "+where, b.args...).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := fmt.Sprintf("SELECT %s %s WHERE %s ORDER BY ad.updated_at DESC, ad.id ASC",
		agentDocumentSelectColumns, from, where)
	if params.Limit > 0 {
		query += " LIMIT " + b.add(params.Limit)
	}
	if params.Offset > 0 {
		query += " OFFSET " + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	items, err := scanAgentDocumentRows(rows, op, ctx)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

var _ = kernel.NamespaceDocuments
