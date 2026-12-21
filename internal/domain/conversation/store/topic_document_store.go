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

// TopicDocumentStoreOptions configures a per-request TopicDocumentStore.
type TopicDocumentStoreOptions struct {
	// UserID is the authenticated caller. Personal mode scopes by
	// topic_documents.user_id = UserID AND workspace_id IS NULL; workspace
	// mode scopes by workspace_id only.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank value selects personal mode.
	WorkspaceID *string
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
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTopicDocumentStore creates a per-request topic-document store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTopicDocumentStore(db *sql.DB, opts TopicDocumentStoreOptions) *TopicDocumentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TopicDocumentStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *TopicDocumentStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *TopicDocumentStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

// topicDocumentOwnershipSQL mirrors TopicDocumentModel.ownership:
// buildWorkspaceWhere({userId, workspaceId}, topicDocuments). The junction has
// no visibility column, so workspace mode matches workspace_id only.
func (s *TopicDocumentStore) topicDocumentOwnershipSQL(b *queryBuilder) string {
	if s.workspaceID == "" {
		userExpr := b.add(s.userID)
		return fmt.Sprintf("(topic_documents.user_id = %s AND topic_documents.workspace_id IS NULL)", userExpr)
	}
	wsExpr := b.add(s.workspaceID)
	return fmt.Sprintf("(topic_documents.workspace_id = %s)", wsExpr)
}

// documentOwnershipSQL mirrors buildWorkspaceWhere on public.documents
// (visibility + is_deleted IS NOT TRUE) plus the ordinary access-scope guard
// that drops agent-share documents (metadata ? 'agentShare').
func (s *TopicDocumentStore) documentOwnershipSQL(b *queryBuilder) string {
	scope := b.workspaceScopeQualified("documents", s.userID, s.workspaceID, true, true, false)
	return "(" + scope + " AND NOT COALESCE(documents.metadata ? 'agentShare', false))"
}

// topicDocumentTopicFenceSQL requires the parent topic to be live and visible
// in caller scope (personal or workspace visibility rules, non-visitor).
func (s *TopicDocumentStore) topicDocumentTopicFenceSQL(b *queryBuilder) string {
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, false)
	return fmt.Sprintf(
		"EXISTS (SELECT 1 FROM topics WHERE topics.id = topic_documents.topic_id AND %s)",
		scope,
	)
}

func (s *TopicDocumentStore) topicVisible(ctx context.Context, q dbTX, op, topicID string) (bool, error) {
	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, false)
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

// FindByTopicID lists documents associated with a visible live topic, ordered
// by association time descending, optionally filtered by baseline file-type
// equivalence, mirroring TopicDocumentModel.findByTopicId. Documents hidden by
// workspace visibility or agent-share scope are dropped from the join.
func (s *TopicDocumentStore) FindByTopicID(
	ctx context.Context,
	topicID string,
	filterType *string,
) ([]*TopicDocumentRecord, error) {
	if err := s.ready("list topic documents"); err != nil {
		return nil, err
	}
	if err := contextError("list topic documents", ctx); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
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

	b := &queryBuilder{}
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
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT documents.id, documents.title, documents.content,
			documents.description, documents.file_type, documents.metadata,
			documents.total_char_count, documents.total_line_count,
			documents.created_at, documents.updated_at, topic_documents.created_at
		FROM topic_documents
		INNER JOIN documents ON documents.id = topic_documents.document_id
		WHERE %s
		ORDER BY topic_documents.created_at DESC, documents.id ASC`,
		strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return nil, mapDBError("list topic documents", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	var records []*TopicDocumentRecord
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
	return records, nil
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
