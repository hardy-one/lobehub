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

func (s *TopicDocumentStore) topicProjectIDTx(
	ctx context.Context,
	tx dbTX,
	op string,
	topicID string,
) (*string, error) {
	b := &queryBuilder{}
	var projectID sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT project_id FROM topics WHERE id = %s`, b.add(topicID),
	), b.args...).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" lookup topic project", ctx, err)
	}
	return nullableString(projectID), nil
}

func (s *TopicDocumentStore) documentTitleTx(
	ctx context.Context,
	tx dbTX,
	op string,
	documentID string,
) (*string, error) {
	b := &queryBuilder{}
	var title sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT title FROM documents WHERE id = %s`, b.add(documentID),
	), b.args...).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" lookup document title", ctx, err)
	}
	return nullableString(title), nil
}

// trashAssociationTx removes one visible live topic-document association and
// stores everything Restore needs in trash_items. topic_documents has no
// soft-delete columns, so moving the association to the bin is a stash: the
// source row is removed inside the same transaction that registers the root.
func (s *TopicDocumentStore) trashAssociationTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	topicID string,
	documentID string,
) (*TrashItemRecord, error) {
	topicID = strings.TrimSpace(topicID)
	documentID = strings.TrimSpace(documentID)
	if topicID == "" || documentID == "" {
		return nil, invalidInputError(op, "topic id and document id are required")
	}
	visibleTopic, err := s.topicVisible(ctx, tx, op, topicID)
	if err != nil {
		return nil, err
	}
	if !visibleTopic {
		return nil, topicNotFoundStoreError(op)
	}
	visibleDocument, err := s.documentVisible(ctx, tx, op, documentID)
	if err != nil {
		return nil, err
	}
	if !visibleDocument {
		return nil, documentNotFoundStoreError(op)
	}

	b := &queryBuilder{}
	conditions := []string{
		"topic_documents.document_id = " + b.add(documentID),
		"topic_documents.topic_id = " + b.add(topicID),
		s.topicDocumentOwnershipSQL(b),
	}
	assoc, err := scanTopicDocumentAssociation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM topic_documents WHERE %s FOR UPDATE`,
		topicDocumentAssociationColumns, strings.Join(conditions, " AND ")), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" lock association", ctx, err)
	}
	title, err := s.documentTitleTx(ctx, tx, op, documentID)
	if err != nil {
		return nil, err
	}
	projectID, err := s.topicProjectIDTx(ctx, tx, op, topicID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM topic_documents WHERE document_id = $1 AND topic_id = $2`,
		documentID, topicID,
	); err != nil {
		return nil, mapDBError(op+" remove association", ctx, err)
	}
	meta := map[string]any{
		"documentId": documentID,
		"topicId":    topicID,
		"userId":     assoc.UserID,
		"createdAt":  assoc.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	if assoc.WorkspaceID != nil {
		meta["workspaceId"] = *assoc.WorkspaceID
	}
	entry := trashEntry{
		ResourceType: core.TrashResourceTypeTopicDocument,
		ResourceID:   core.TopicDocumentResourceID(topicID, documentID),
		Title:        core.TrashTitle(title, 0),
		Meta:         meta,
		ProjectID:    projectID,
	}
	return registerTrashRootTx(ctx, tx, op, s.userID, s.workspaceID, entry, s.now())
}

func topicDocumentMetaString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	value, ok := meta[key]
	if !ok || value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func (s *TopicDocumentStore) associationMeta(
	item *TrashItemRecord,
	op string,
) (topicID, documentID, userID string, workspaceID *string, createdAt time.Time, err error) {
	topicID = topicDocumentMetaString(item.Meta, "topicId")
	documentID = topicDocumentMetaString(item.Meta, "documentId")
	if parsedTopic, parsedDocument, ok := core.ParseTopicDocumentResourceID(item.ResourceID); ok {
		if topicID == "" {
			topicID = parsedTopic
		}
		if documentID == "" {
			documentID = parsedDocument
		}
	}
	if topicID == "" || documentID == "" {
		return "", "", "", nil, time.Time{}, trashItemNotFoundStoreError(op, "topic document trash item is missing association metadata")
	}
	userID = s.userID
	if value := topicDocumentMetaString(item.Meta, "userId"); value != "" {
		userID = value
	}
	if value := topicDocumentMetaString(item.Meta, "workspaceId"); value != "" {
		workspaceID = &value
	} else if s.workspaceID != "" {
		ws := s.workspaceID
		workspaceID = &ws
	}
	createdAt = s.now()
	if value := topicDocumentMetaString(item.Meta, "createdAt"); value != "" {
		if parsed, parseErr := time.Parse(time.RFC3339Nano, value); parseErr == nil {
			createdAt = parsed
		}
	}
	return topicID, documentID, userID, workspaceID, createdAt, nil
}

// restoreAssociationTx re-inserts a stashed topic-document association. The
// parent topic must be live and visible in caller scope; a trashed document is
// reported as a trashed parent, missing/invisible documents as not found.
func (s *TopicDocumentStore) restoreAssociationTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) error {
	topicID, documentID, userID, workspaceID, createdAt, err := s.associationMeta(item, op)
	if err != nil {
		return err
	}
	visibleTopic, err := s.topicVisible(ctx, tx, op, topicID)
	if err != nil {
		return err
	}
	if !visibleTopic {
		checkBuilder := &queryBuilder{}
		topicStore := &TopicStore{
			db: s.db, userID: s.userID, workspaceID: s.workspaceID, now: s.now,
		}
		var found int
		checkErr := tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT 1 FROM topics
			WHERE id = %s AND %s AND is_deleted IS TRUE`,
			checkBuilder.add(topicID), topicStore.trashScopeSQL(checkBuilder),
		), checkBuilder.args...).Scan(&found)
		if checkErr == nil {
			return trashParentTrashedStoreError(op, "parent topic is in the recycle bin")
		}
		if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
			return mapDBError(op+" check parent topic", ctx, checkErr)
		}
		return topicNotFoundStoreError(op)
	}
	visibleDocument, err := s.documentVisible(ctx, tx, op, documentID)
	if err != nil {
		return err
	}
	if !visibleDocument {
		checkBuilder := &queryBuilder{}
		scope := checkBuilder.workspaceScopeQualified(
			"documents", s.userID, s.workspaceID, true, true, true,
		) + " AND NOT COALESCE(documents.metadata ? 'agentShare', false)"
		var found int
		checkErr := tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT 1 FROM documents
			WHERE id = %s AND %s AND is_deleted IS TRUE`,
			checkBuilder.add(documentID), scope,
		), checkBuilder.args...).Scan(&found)
		if checkErr == nil {
			return trashParentTrashedStoreError(op, "document is in the recycle bin")
		}
		if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
			return mapDBError(op+" check document", ctx, checkErr)
		}
		return documentNotFoundStoreError(op)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (document_id, topic_id) DO NOTHING`,
		documentID, topicID, userID, nullableStringArg(workspaceID), createdAt,
	); err != nil {
		return mapDBError(op+" restore association", ctx, err)
	}
	return nil
}

func (s *TopicDocumentStore) removeAssociationTrashValueTx(
	ctx context.Context,
	tx dbTX,
	op string,
	metaKey string,
	value string,
) error {
	b := &queryBuilder{}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items
		WHERE resource_type = `+b.add(core.TrashResourceTypeTopicDocument)+`
			AND meta->>'`+metaKey+`' = `+b.add(value)+`
			AND `+trashRowUserWorkspaceScopeSQL(b, s.userID, s.workspaceID), b.args...); err != nil {
		return mapDBError(op+" delete topic-document trash row", ctx, err)
	}
	return nil
}

func (s *TopicDocumentStore) removeAssociationTrashTx(
	ctx context.Context,
	tx dbTX,
	op string,
	topicID string,
	documentID string,
) error {
	return removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeTopicDocument,
		[]string{core.TopicDocumentResourceID(topicID, documentID)},
	)
}
