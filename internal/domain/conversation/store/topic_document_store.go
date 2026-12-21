package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	knowledgecore "github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// TopicDocumentStoreOptions configures a per-request TopicDocumentStore.
type TopicDocumentStoreOptions struct {
	// UserID is the authenticated caller. Personal mode scopes by
	// topic_documents.user_id = UserID AND workspace_id IS NULL; workspace
	// mode scopes by workspace_id only.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank value selects personal mode.
	WorkspaceID *string
	// AccessScope selects the document provenance boundary. The zero value is
	// ordinary (agentShare documents excluded); an explicit agentShare scope
	// matches only documents stamped with the same shareId, topicId and
	// visitorUserId (baseline DocumentAccessScope).
	AccessScope knowledgecore.DocumentAccessScope
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// TopicDocumentAssociationRecord mirrors one public.topic_documents row
// (db/schema.sql:4877-4884).
type TopicDocumentAssociationRecord struct {
	DocumentID  string
	TopicID     string
	UserID      string
	WorkspaceID *string
	CreatedAt   time.Time
}

// TopicDocumentRecord projects one public.documents row joined through
// public.topic_documents with its association timestamp, matching the baseline
// notebook.listDocuments DTO fields.
type TopicDocumentRecord struct {
	ID             string
	Title          *string
	Content        *string
	Description    *string
	FileType       string
	Metadata       map[string]any
	TotalCharCount int32
	TotalLineCount int32
	CreatedAt      time.Time
	UpdatedAt      time.Time
	AssociatedAt   time.Time
}

// TopicDocumentStore is the PostgreSQL store for public.topic_documents and
// its document join reads. It is immutable after construction and safe for
// concurrent use; construct one per request so UserID/WorkspaceID never leak.
type TopicDocumentStore struct {
	db             *sql.DB
	userID         string
	workspaceID    string
	accessScope    knowledgecore.DocumentAccessScope
	accessScopeErr error
	now            func() time.Time
}

// NewTopicDocumentStore creates a per-request topic-document store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTopicDocumentStore(db *sql.DB, opts TopicDocumentStoreOptions) *TopicDocumentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	accessScope := opts.AccessScope
	if accessScope.Type == "" && accessScope.ShareID == "" &&
		accessScope.TopicID == "" && accessScope.VisitorUserID == "" {
		accessScope = knowledgecore.OrdinaryDocumentAccessScope()
	}
	accessScopeErr := accessScope.Validate()
	return &TopicDocumentStore{
		db:             db,
		userID:         opts.UserID,
		workspaceID:    normalizeWorkspaceID(opts.WorkspaceID),
		accessScope:    accessScope,
		accessScopeErr: accessScopeErr,
		now:            now,
	}
}

func (s *TopicDocumentStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return invalidInputError(op, "user id is required")
	}
	if s.accessScopeErr != nil {
		return invalidInputError(op, "invalid document access scope")
	}
	return nil
}

func (s *TopicDocumentStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

func (s *TopicDocumentStore) isAgentShareScope() bool {
	return s.accessScope.Type == knowledgecore.DocumentAccessScopeTypeAgentShare
}

// requireScopeTopic keeps an agent-share scope bound to the one visitor topic
// it was resolved for (baseline TopicDocumentModel is constructed per topic).
func (s *TopicDocumentStore) requireScopeTopic(op, topicID string) error {
	if s.isAgentShareScope() && topicID != s.accessScope.TopicID {
		return topicNotFoundStoreError(op)
	}
	return nil
}

// topicDocumentOwnershipSQL mirrors TopicDocumentModel.ownership:
// buildWorkspaceWhere({userId, workspaceId}, topicDocuments). The junction has
// no visibility column, so workspace mode matches workspace_id only. An
// agent-share scope additionally confines the junction to its own topic.
func (s *TopicDocumentStore) topicDocumentOwnershipSQL(b *queryBuilder) string {
	var condition string
	if s.workspaceID == "" {
		userExpr := b.add(s.userID)
		condition = fmt.Sprintf("(topic_documents.user_id = %s AND topic_documents.workspace_id IS NULL)", userExpr)
	} else {
		wsExpr := b.add(s.workspaceID)
		condition = fmt.Sprintf("(topic_documents.workspace_id = %s)", wsExpr)
	}
	if s.isAgentShareScope() {
		topicExpr := b.add(s.accessScope.TopicID)
		condition += fmt.Sprintf(" AND topic_documents.topic_id = %s", topicExpr)
	}
	return condition
}

// documentOwnershipSQL mirrors buildWorkspaceWhere on public.documents
// (visibility + is_deleted IS NOT TRUE) plus documentMatchesAccessScope:
// ordinary drops agent-share documents, agentShare matches the exact
// shareId/topicId/visitorUserId provenance.
func (s *TopicDocumentStore) documentOwnershipSQL(b *queryBuilder) string {
	return s.documentScopeSQL(b, false)
}

// documentScopeSQL is documentOwnershipSQL with an optional recycle-bin
// relaxation so trash-inspection queries can still identify a trashed document.
func (s *TopicDocumentStore) documentScopeSQL(b *queryBuilder, includeTrashed bool) string {
	scope := b.workspaceScopeQualified("documents", s.userID, s.workspaceID, true, true, includeTrashed)
	if s.isAgentShareScope() {
		shareExpr := b.add(s.accessScope.ShareID)
		visitorExpr := b.add(s.accessScope.VisitorUserID)
		topicExpr := b.add(s.accessScope.TopicID)
		return fmt.Sprintf(`(%s
			AND documents.metadata -> 'agentShare' ->> 'shareId' = %s
			AND documents.metadata -> 'agentShare' ->> 'visitorUserId' = %s
			AND documents.metadata -> 'agentShare' ->> 'topicId' = %s)`,
			scope, shareExpr, visitorExpr, topicExpr)
	}
	return "(" + scope + " AND NOT COALESCE(documents.metadata ? 'agentShare', false))"
}

// topicDocumentTopicFenceSQL requires the parent topic to be live and visible
// in caller scope. Agent-share scopes include visitor topics; ordinary scopes
// exclude them.
func (s *TopicDocumentStore) topicDocumentTopicFenceSQL(b *queryBuilder) string {
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.isAgentShareScope())
	return fmt.Sprintf(
		"EXISTS (SELECT 1 FROM topics WHERE topics.id = topic_documents.topic_id AND %s)",
		scope,
	)
}

func (s *TopicDocumentStore) topicVisible(ctx context.Context, q dbTX, op, topicID string) (bool, error) {
	if err := s.requireScopeTopic(op, topicID); err != nil {
		return false, err
	}
	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.isAgentShareScope())
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM topics WHERE topics.id = %s AND %s LIMIT 1`, topicExpr, scope,
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check topic visibility", ctx, err)
	}
	return true, nil
}

func (s *TopicDocumentStore) documentVisible(ctx context.Context, q dbTX, op, documentID string) (bool, error) {
	b := &queryBuilder{}
	docExpr := b.add(documentID)
	scope := s.documentOwnershipSQL(b)
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM documents WHERE documents.id = %s AND %s LIMIT 1`, docExpr, scope,
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check document visibility", ctx, err)
	}
	return true, nil
}

func scanTopicDocumentAssociation(row rowScanner) (*TopicDocumentAssociationRecord, error) {
	var (
		rec         TopicDocumentAssociationRecord
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.DocumentID,
		&rec.TopicID,
		&rec.UserID,
		&workspaceID,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func scanTopicDocumentRecord(row rowScanner) (*TopicDocumentRecord, error) {
	var (
		rec         TopicDocumentRecord
		title       sql.NullString
		content     sql.NullString
		description sql.NullString
		metadataRaw []byte
	)
	if err := row.Scan(
		&rec.ID,
		&title,
		&content,
		&description,
		&rec.FileType,
		&metadataRaw,
		&rec.TotalCharCount,
		&rec.TotalLineCount,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.AssociatedAt,
	); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Title = nullableString(title)
	rec.Content = nullableString(content)
	rec.Description = nullableString(description)
	rec.Metadata = metadata
	return &rec, nil
}

const topicDocumentAssociationColumns = `document_id, topic_id, user_id, workspace_id, created_at`

// Associate attaches a visible live document to a visible live topic. The PK
// is (document_id, topic_id), so re-binding the same pair is an idempotent
// no-op that returns the existing association row (baseline
// notebook.associateDocument / TopicDocumentModel.associate).
func (s *TopicDocumentStore) Associate(
	ctx context.Context,
	documentID string,
	topicID string,
) (*TopicDocumentAssociationRecord, error) {
	if err := s.ready("associate topic document"); err != nil {
		return nil, err
	}
	if err := contextError("associate topic document", ctx); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	topicID = strings.TrimSpace(topicID)
	if documentID == "" {
		return nil, invalidInputError("associate topic document", "document id is required")
	}
	if topicID == "" {
		return nil, invalidInputError("associate topic document", "topic id is required")
	}
	if err := s.requireScopeTopic("associate topic document", topicID); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin associate topic document transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	visible, err := s.topicVisible(ctx, tx, "associate topic document", topicID)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, topicNotFoundStoreError("associate topic document")
	}
	docVisible, err := s.documentVisible(ctx, tx, "associate topic document", documentID)
	if err != nil {
		return nil, err
	}
	if !docVisible {
		return nil, documentNotFoundStoreError("associate topic document")
	}

	b := &queryBuilder{}
	docExpr := b.add(documentID)
	topicExpr := b.add(topicID)
	userExpr := b.add(s.userID)
	createdExpr := b.add(s.now())
	wsExpr := b.add(s.workspaceArg())
	rec, err := scanTopicDocumentAssociation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES (%s, %s, %s, %s, %s)
		ON CONFLICT (document_id, topic_id) DO NOTHING
		RETURNING %s`, docExpr, topicExpr, userExpr, wsExpr, createdExpr, topicDocumentAssociationColumns),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		selectBuilder := &queryBuilder{}
		existingDoc := selectBuilder.add(documentID)
		existingTopic := selectBuilder.add(topicID)
		rec, err = scanTopicDocumentAssociation(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM topic_documents
			WHERE document_id = %s AND topic_id = %s
			LIMIT 1`, topicDocumentAssociationColumns, existingDoc, existingTopic),
			selectBuilder.args...))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, conflictError("associate topic document", "association disappeared during conflict")
		}
		if err != nil {
			return nil, mapDBError("associate topic document lookup existing", ctx, err)
		}
		if err := s.removeAssociationTrashTx(ctx, tx, "associate topic document", topicID, documentID); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit associate topic document existing", ctx, err)
		}
		return rec, nil
	}
	if err != nil {
		return nil, mapDBError("associate topic document insert", ctx, err)
	}
	if err := s.removeAssociationTrashTx(ctx, tx, "associate topic document", topicID, documentID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit associate topic document", ctx, err)
	}
	return rec, nil
}

// Disassociate removes one visible document-topic association in caller scope
// and returns the affected row count (baseline TopicDocumentModel.disassociate).
func (s *TopicDocumentStore) Disassociate(
	ctx context.Context,
	documentID string,
	topicID string,
) (int64, error) {
	if err := s.ready("disassociate topic document"); err != nil {
		return 0, err
	}
	if err := contextError("disassociate topic document", ctx); err != nil {
		return 0, err
	}
	documentID = strings.TrimSpace(documentID)
	topicID = strings.TrimSpace(topicID)
	if documentID == "" || topicID == "" {
		return 0, nil
	}
	if err := s.requireScopeTopic("disassociate topic document", topicID); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin disassociate topic document transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	docExpr := b.add(documentID)
	topicExpr := b.add(topicID)
	conditions := []string{
		fmt.Sprintf("topic_documents.document_id = %s", docExpr),
		fmt.Sprintf("topic_documents.topic_id = %s", topicExpr),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		"EXISTS (SELECT 1 FROM documents WHERE documents.id = topic_documents.document_id AND " + s.documentOwnershipSQL(b) + ")",
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM topic_documents WHERE %s`, strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return 0, mapDBError("disassociate topic document", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("disassociate topic document rows affected", ctx, err)
	}
	if deleted > 0 {
		if err := s.removeAssociationTrashTx(ctx, tx, "disassociate topic document", topicID, documentID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit disassociate topic document", ctx, err)
	}
	return deleted, nil
}

// GetAssociation returns one visible association row in caller scope, or
// (nil, nil) when absent or hidden.
func (s *TopicDocumentStore) GetAssociation(
	ctx context.Context,
	documentID string,
	topicID string,
) (*TopicDocumentAssociationRecord, error) {
	if err := s.ready("get topic document"); err != nil {
		return nil, err
	}
	if err := contextError("get topic document", ctx); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	topicID = strings.TrimSpace(topicID)
	if documentID == "" || topicID == "" {
		return nil, nil
	}
	if err := s.requireScopeTopic("get topic document", topicID); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	docExpr := b.add(documentID)
	topicExpr := b.add(topicID)
	conditions := []string{
		fmt.Sprintf("topic_documents.document_id = %s", docExpr),
		fmt.Sprintf("topic_documents.topic_id = %s", topicExpr),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		"EXISTS (SELECT 1 FROM documents WHERE documents.id = topic_documents.document_id AND " + s.documentOwnershipSQL(b) + ")",
	}
	rec, err := scanTopicDocumentAssociation(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topic_documents WHERE %s LIMIT 1`,
		topicDocumentAssociationColumns, strings.Join(conditions, " AND "),
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get topic document", ctx, err)
	}
	return rec, nil
}

// Topic document list pagination defaults/caps for the RPC surface. The
// unpaginated FindByTopicID adapter keeps its baseline "return all" behavior.
const (
	DefaultTopicDocumentListLimit = 50
	MaxTopicDocumentListLimit     = 200
)

// ListTopicDocumentsParams configures a paginated topic-document list.
type ListTopicDocumentsParams struct {
	TopicID    string
	FilterType *string
	Cursor     string
	Limit      int
}

// TopicDocumentPage is one stable page of topic documents plus the total
// matching row count.
type TopicDocumentPage struct {
	Items      []*TopicDocumentRecord
	NextCursor string
	Total      int64
}

func encodeTopicDocumentCursor(createdAt time.Time, documentID string) string {
	return createdAt.UTC().Format(time.RFC3339Nano) + "|" + documentID
}

func decodeTopicDocumentCursor(cursor string) (time.Time, string, bool) {
	if cursor == "" {
		return time.Time{}, "", false
	}
	separator := strings.LastIndex(cursor, "|")
	if separator <= 0 || separator == len(cursor)-1 {
		return time.Time{}, "", false
	}
	parsed, err := time.Parse(time.RFC3339Nano, cursor[:separator])
	if err != nil {
		return time.Time{}, "", false
	}
	return parsed, cursor[separator+1:], true
}

// FindByTopicID lists every document associated with a visible live topic,
// ordered by association time descending, optionally filtered by baseline
// file-type equivalence, mirroring TopicDocumentModel.findByTopicId.
// Documents hidden by workspace visibility or agent-share scope are dropped
// from the join.
func (s *TopicDocumentStore) FindByTopicID(
	ctx context.Context,
	topicID string,
	filterType *string,
) ([]*TopicDocumentRecord, error) {
	topicID = strings.TrimSpace(topicID)
	page, err := s.listTopicDocuments(ctx, topicID, filterType, "", nil)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// ListByTopic lists documents associated with a visible live topic using a
// deletion-stable (topic_documents.created_at DESC, documents.id ASC) keyset
// cursor. Limit 0 selects DefaultTopicDocumentListLimit.
func (s *TopicDocumentStore) ListByTopic(
	ctx context.Context,
	params ListTopicDocumentsParams,
) (*TopicDocumentPage, error) {
	if err := s.ready("list topic documents"); err != nil {
		return nil, err
	}
	if err := contextError("list topic documents", ctx); err != nil {
		return nil, err
	}
	if params.Limit < 0 || params.Limit > MaxTopicDocumentListLimit {
		return nil, invalidInputError("list topic documents", "limit must be between 1 and 200")
	}
	limit := params.Limit
	if limit == 0 {
		limit = DefaultTopicDocumentListLimit
	}
	return s.listTopicDocuments(
		ctx, strings.TrimSpace(params.TopicID), params.FilterType, params.Cursor, &limit,
	)
}

func (s *TopicDocumentStore) listTopicDocuments(
	ctx context.Context,
	topicID string,
	filterType *string,
	cursor string,
	limit *int,
) (*TopicDocumentPage, error) {
	if err := s.ready("list topic documents"); err != nil {
		return nil, err
	}
	if err := contextError("list topic documents", ctx); err != nil {
		return nil, err
	}
	if topicID == "" {
		return nil, topicNotFoundStoreError("list topic documents")
	}
	visible, err := s.topicVisible(ctx, s.db, "list topic documents", topicID)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, topicNotFoundStoreError("list topic documents")
	}

	var (
		cursorTime time.Time
		cursorID   string
	)
	if cursor != "" {
		var ok bool
		cursorTime, cursorID, ok = decodeTopicDocumentCursor(cursor)
		if !ok {
			return nil, invalidInputError("list topic documents", "invalid cursor")
		}
	}

	baseBuilder := &queryBuilder{}
	baseConditions := s.topicDocumentListConditions(baseBuilder, topicID, filterType)
	baseWhere := strings.Join(baseConditions, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*)
		FROM topic_documents
		INNER JOIN documents ON documents.id = topic_documents.document_id
		WHERE %s`, baseWhere), baseBuilder.args...).Scan(&total); err != nil {
		return nil, mapDBError("count topic documents", ctx, err)
	}

	pageBuilder := &queryBuilder{}
	pageConditions := s.topicDocumentListConditions(pageBuilder, topicID, filterType)
	if cursor != "" {
		pageConditions = append(pageConditions, fmt.Sprintf(
			"(topic_documents.created_at < %s OR (topic_documents.created_at = %s AND documents.id > %s))",
			pageBuilder.add(cursorTime), pageBuilder.add(cursorTime), pageBuilder.add(cursorID),
		))
	}
	query := fmt.Sprintf(`
		SELECT documents.id, documents.title, documents.content,
			documents.description, documents.file_type, documents.metadata,
			documents.total_char_count, documents.total_line_count,
			documents.created_at, documents.updated_at, topic_documents.created_at
		FROM topic_documents
		INNER JOIN documents ON documents.id = topic_documents.document_id
		WHERE %s
		ORDER BY topic_documents.created_at DESC, documents.id ASC`,
		strings.Join(pageConditions, " AND "))
	if limit != nil {
		query += fmt.Sprintf(" LIMIT %d", *limit+1)
	}
	rows, err := s.db.QueryContext(ctx, query, pageBuilder.args...)
	if err != nil {
		return nil, mapDBError("list topic documents", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]*TopicDocumentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanTopicDocumentRecord(rows)
		if scanErr != nil {
			return nil, mapDBError("scan topic documents", ctx, scanErr)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic documents", ctx, err)
	}

	nextCursor := ""
	if limit != nil && len(records) > *limit {
		records = records[:*limit]
		last := records[len(records)-1]
		nextCursor = encodeTopicDocumentCursor(last.AssociatedAt, last.ID)
	}
	return &TopicDocumentPage{Items: records, NextCursor: nextCursor, Total: total}, nil
}

func (s *TopicDocumentStore) topicDocumentListConditions(
	b *queryBuilder,
	topicID string,
	filterType *string,
) []string {
	conditions := []string{
		fmt.Sprintf("topic_documents.topic_id = %s", b.add(topicID)),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		s.documentOwnershipSQL(b),
	}
	if filterType != nil {
		conditions = append(conditions,
			fmt.Sprintf("documents.file_type = ANY(%s::text[])", b.add(core.DocumentFileTypesOfKind(*filterType))))
	}
	return conditions
}

// FindTopicIDsByDocumentID lists visible topic ids associated with a visible
// document, mirroring TopicDocumentModel.findByDocumentId.
func (s *TopicDocumentStore) FindTopicIDsByDocumentID(
	ctx context.Context,
	documentID string,
) ([]string, error) {
	if err := s.ready("list document topics"); err != nil {
		return nil, err
	}
	if err := contextError("list document topics", ctx); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return []string{}, nil
	}
	b := &queryBuilder{}
	docExpr := b.add(documentID)
	conditions := []string{
		fmt.Sprintf("topic_documents.document_id = %s", docExpr),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		"EXISTS (SELECT 1 FROM documents WHERE documents.id = topic_documents.document_id AND " + s.documentOwnershipSQL(b) + ")",
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT topic_documents.topic_id FROM topic_documents WHERE %s ORDER BY topic_documents.topic_id ASC`,
		strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return nil, mapDBError("list document topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	topicIDs := make([]string, 0)
	for rows.Next() {
		var topicID string
		if scanErr := rows.Scan(&topicID); scanErr != nil {
			return nil, mapDBError("scan document topics", ctx, scanErr)
		}
		topicIDs = append(topicIDs, topicID)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate document topics", ctx, err)
	}
	return topicIDs, nil
}

// DeleteByTopicID removes every association for a visible topic in caller
// scope (baseline TopicDocumentModel.deleteByTopicId).
func (s *TopicDocumentStore) DeleteByTopicID(ctx context.Context, topicID string) (int64, error) {
	if err := s.ready("delete topic documents by topic"); err != nil {
		return 0, err
	}
	if err := contextError("delete topic documents by topic", ctx); err != nil {
		return 0, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return 0, nil
	}
	if err := s.requireScopeTopic("delete topic documents by topic", topicID); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete topic documents by topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	conditions := []string{
		fmt.Sprintf("topic_documents.topic_id = %s", b.add(topicID)),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		"EXISTS (SELECT 1 FROM documents WHERE documents.id = topic_documents.document_id AND " + s.documentOwnershipSQL(b) + ")",
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM topic_documents WHERE %s`, strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete topic documents by topic", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete topic documents by topic rows affected", ctx, err)
	}
	if err := s.removeAssociationTrashValueTx(ctx, tx, "delete topic documents by topic", "topicId", topicID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete topic documents by topic", ctx, err)
	}
	return deleted, nil
}

// DeleteByDocumentID removes every visible association for a visible document
// in caller scope (baseline TopicDocumentModel.deleteByDocumentId).
func (s *TopicDocumentStore) DeleteByDocumentID(ctx context.Context, documentID string) (int64, error) {
	if err := s.ready("delete topic documents by document"); err != nil {
		return 0, err
	}
	if err := contextError("delete topic documents by document", ctx); err != nil {
		return 0, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete topic documents by document transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	conditions := []string{
		fmt.Sprintf("topic_documents.document_id = %s", b.add(documentID)),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		"EXISTS (SELECT 1 FROM documents WHERE documents.id = topic_documents.document_id AND " + s.documentOwnershipSQL(b) + ")",
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM topic_documents WHERE %s`, strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete topic documents by document", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete topic documents by document rows affected", ctx, err)
	}
	if err := s.removeAssociationTrashValueTx(ctx, tx, "delete topic documents by document", "documentId", documentID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete topic documents by document", ctx, err)
	}
	return deleted, nil
}
