package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	knowledgecore "github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// FindTopicDocumentTwinParams identifies one verbatim document twin.
type FindTopicDocumentTwinParams struct {
	TopicID  string
	Title    string
	Content  string
	FileType string
}

// CreateTopicDocumentInput is the writable payload for Create. Source and
// SourceType default to the baseline notebook values when blank; FileType
// defaults to markdown.
type CreateTopicDocumentInput struct {
	TopicID     string
	Title       string
	Content     string
	Description *string
	FileType    string
	Metadata    map[string]any
	Source      string
	SourceType  string
}

// CreateTopicDocumentResult reports the created or reused document and its
// topic association.
type CreateTopicDocumentResult struct {
	Document    *TopicDocumentRecord
	Association *TopicDocumentAssociationRecord
	IsDuplicate bool
}

func topicDocumentScopedMetadata(
	metadata map[string]any,
	scope knowledgecore.DocumentAccessScope,
) map[string]any {
	if metadata == nil && scope.Type != knowledgecore.DocumentAccessScopeTypeAgentShare {
		return nil
	}
	out := make(map[string]any, len(metadata)+1)
	for key, value := range metadata {
		if key == "agentShare" {
			continue
		}
		out[key] = value
	}
	if scope.Type == knowledgecore.DocumentAccessScopeTypeAgentShare {
		out["agentShare"] = map[string]any{
			"shareId":       scope.ShareID,
			"topicId":       scope.TopicID,
			"visitorUserId": scope.VisitorUserID,
		}
	}
	return out
}

func topicDocumentUTF16Length(content string) int {
	return len(utf16.Encode([]rune(content)))
}

func topicDocumentLineCount(content string) int {
	return strings.Count(content, "\n") + 1
}

func (s *TopicDocumentStore) findVerbatimTwinTx(
	ctx context.Context,
	q dbTX,
	op string,
	topicID string,
	title string,
	content string,
	fileType string,
) (*TopicDocumentRecord, error) {
	b := &queryBuilder{}
	conditions := []string{
		fmt.Sprintf("topic_documents.topic_id = %s", b.add(topicID)),
		fmt.Sprintf("documents.title = %s", b.add(title)),
		fmt.Sprintf("documents.content = %s", b.add(content)),
		fmt.Sprintf("documents.file_type = ANY(%s::text[])", b.add(core.DocumentFileTypesOfKind(fileType))),
		s.topicDocumentOwnershipSQL(b),
		s.topicDocumentTopicFenceSQL(b),
		s.documentOwnershipSQL(b),
	}
	rec, err := scanTopicDocumentRecord(q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT documents.id, documents.title, documents.content,
			documents.description, documents.file_type, documents.metadata,
			documents.total_char_count, documents.total_line_count,
			documents.created_at, documents.updated_at, topic_documents.created_at
		FROM topic_documents
		INNER JOIN documents ON documents.id = topic_documents.document_id
		WHERE %s
		ORDER BY topic_documents.created_at DESC, documents.id ASC
		LIMIT 1`, strings.Join(conditions, " AND ")), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// FindVerbatimTwin returns the topic's existing document with the same title,
// byte-identical content and equivalent file kind, or (nil, nil). It mirrors
// TopicDocumentModel.findVerbatimTwin.
func (s *TopicDocumentStore) FindVerbatimTwin(
	ctx context.Context,
	params FindTopicDocumentTwinParams,
) (*TopicDocumentRecord, error) {
	const op = "find verbatim topic document twin"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	topicID := strings.TrimSpace(params.TopicID)
	if topicID == "" {
		return nil, topicNotFoundStoreError(op)
	}
	fileType := strings.TrimSpace(params.FileType)
	if fileType == "" {
		return nil, invalidInputError(op, "file type is required")
	}
	if err := s.requireScopeTopic(op, topicID); err != nil {
		return nil, err
	}
	visible, err := s.topicVisible(ctx, s.db, op, topicID)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, topicNotFoundStoreError(op)
	}
	return s.findVerbatimTwinTx(ctx, s.db, op, topicID, params.Title, params.Content, fileType)
}

// Create inserts one topic document and its association atomically, or reuses
// an existing verbatim twin instead of duplicating the row. The parent topic is
// locked so concurrent identical writes serialize.
func (s *TopicDocumentStore) Create(
	ctx context.Context,
	input CreateTopicDocumentInput,
) (*CreateTopicDocumentResult, error) {
	const op = "create topic document"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	topicID := strings.TrimSpace(input.TopicID)
	if topicID == "" {
		return nil, invalidInputError(op, "topic id is required")
	}
	if err := s.requireScopeTopic(op, topicID); err != nil {
		return nil, err
	}
	fileType := strings.TrimSpace(input.FileType)
	if fileType == "" {
		fileType = "markdown"
	}
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = "notebook"
	}
	sourceType := strings.TrimSpace(input.SourceType)
	if sourceType == "" {
		sourceType = "api"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockTopic := lockBuilder.add(topicID)
	lockScope := lockBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.isAgentShareScope())
	var locked int
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM topics WHERE id = %s AND %s FOR UPDATE`,
		lockTopic, lockScope,
	), lockBuilder.args...).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, topicNotFoundStoreError(op)
	}
	if err != nil {
		return nil, mapDBError(op+" lock topic", ctx, err)
	}

	twin, err := s.findVerbatimTwinTx(ctx, tx, op, topicID, input.Title, input.Content, fileType)
	if err != nil {
		return nil, err
	}
	if twin != nil {
		assocBuilder := &queryBuilder{}
		assocDoc := assocBuilder.add(twin.ID)
		assocTopic := assocBuilder.add(topicID)
		assocOwnership := s.topicDocumentOwnershipSQL(assocBuilder)
		assoc, scanErr := scanTopicDocumentAssociation(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM topic_documents
			WHERE document_id = %s AND topic_id = %s AND %s
			LIMIT 1`, topicDocumentAssociationColumns, assocDoc, assocTopic, assocOwnership),
			assocBuilder.args...))
		if scanErr != nil {
			return nil, mapDBError(op+" load twin association", ctx, scanErr)
		}
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op+" commit twin", ctx, err)
		}
		return &CreateTopicDocumentResult{
			Document:    twin,
			Association: assoc,
			IsDuplicate: true,
		}, nil
	}

	generatedID, err := kernel.NewPrefixedIDSize(kernel.NamespaceDocuments, 16)
	if err != nil {
		return nil, mapDBError(op+" generate document id", ctx, err)
	}
	documentID := generatedID.String()
	metadataArg, err := encodeJSONObjectArg(topicDocumentScopedMetadata(input.Metadata, s.accessScope))
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}

	docBuilder := &queryBuilder{}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	insertDoc := fmt.Sprintf(`
		INSERT INTO documents (
			id, title, content, description, file_type, total_char_count,
			total_line_count, metadata, source, source_type, user_id,
			workspace_id, visibility, accessed_at, created_at, updated_at
		) VALUES (
			%s, %s, %s, %s, %s, %s, %s, %s::jsonb, %s, %s, %s, %s, 'public', %s, %s, %s
		)`,
		docBuilder.add(documentID), docBuilder.add(input.Title), docBuilder.add(input.Content),
		docBuilder.add(nullableStringArg(input.Description)), docBuilder.add(fileType),
		docBuilder.add(topicDocumentUTF16Length(input.Content)), docBuilder.add(topicDocumentLineCount(input.Content)),
		docBuilder.add(metadataArg), docBuilder.add(source), docBuilder.add(sourceType), docBuilder.add(s.userID),
		docBuilder.add(workspaceArg), docBuilder.add(now), docBuilder.add(now), docBuilder.add(now),
	)
	if _, err := tx.ExecContext(ctx, insertDoc, docBuilder.args...); err != nil {
		return nil, mapDBError(op+" insert document", ctx, err)
	}

	assocBuilder := &queryBuilder{}
	assocDoc := assocBuilder.add(documentID)
	assocTopic := assocBuilder.add(topicID)
	assocUser := assocBuilder.add(s.userID)
	assocWS := assocBuilder.add(workspaceArg)
	assocNow := assocBuilder.add(now)
	assoc, err := scanTopicDocumentAssociation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES (%s, %s, %s, %s, %s)
		ON CONFLICT (document_id, topic_id) DO NOTHING
		RETURNING %s`, assocDoc, assocTopic, assocUser, assocWS, assocNow,
		topicDocumentAssociationColumns), assocBuilder.args...))
	if err != nil {
		return nil, mapDBError(op+" insert association", ctx, err)
	}

	recordBuilder := &queryBuilder{}
	recordDoc := recordBuilder.add(documentID)
	recordTopic := recordBuilder.add(topicID)
	recordOwnership := s.topicDocumentOwnershipSQL(recordBuilder)
	document, err := scanTopicDocumentRecord(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT documents.id, documents.title, documents.content,
			documents.description, documents.file_type, documents.metadata,
			documents.total_char_count, documents.total_line_count,
			documents.created_at, documents.updated_at, topic_documents.created_at
		FROM topic_documents
		INNER JOIN documents ON documents.id = topic_documents.document_id
		WHERE topic_documents.document_id = %s AND topic_documents.topic_id = %s
			AND %s
		LIMIT 1`, recordDoc, recordTopic, recordOwnership), recordBuilder.args...))
	if err != nil {
		return nil, mapDBError(op+" load document", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return &CreateTopicDocumentResult{Document: document, Association: assoc}, nil
}
