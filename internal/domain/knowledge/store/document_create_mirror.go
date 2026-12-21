package store

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// MirrorFileCreate mirrors DocumentService.createDocument's
// fileModel.create({ fileType, knowledgeBaseId, metadata, name, parentId,
// size, url, visibility }) call for a knowledge-base document. Object upload
// and global_files bookkeeping stay out: only the files row and the
// knowledge_base_files link are persisted.
type MirrorFileCreate struct {
	FileType        string
	Name            string
	Size            int
	URL             string
	Metadata        map[string]any
	ParentID        *string
	Visibility      *string
	KnowledgeBaseID string
}

// CreateWithMirrorFile inserts a document and, when mirror is non-nil, its
// knowledge-base mirror file row in one transaction. The document's file_id is
// set to the created file id; a mirror failure rolls the document back.
func (s *DocumentStore) CreateWithMirrorFile(
	ctx context.Context,
	input CreateDocumentRecord,
	mirror *MirrorFileCreate,
) (*DocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin create document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if mirror != nil {
		var workspaceID *string
		if s.scope.kind != scopePersonal {
			workspaceID = &s.scope.workspaceID
		}
		fileStore := NewFileWriteStore(s.db, FileWriteStoreOptions{
			UserID:      s.scope.userID,
			WorkspaceID: workspaceID,
			AccessScope: core.OrdinaryFileAccessScope(),
		})
		var knowledgeBaseID *string
		if mirror.KnowledgeBaseID != "" {
			knowledgeBaseID = &mirror.KnowledgeBaseID
		}
		file, err := fileStore.createFileTx(ctx, tx, CreateFileInput{
			FileType:        mirror.FileType,
			Name:            mirror.Name,
			Size:            mirror.Size,
			URL:             mirror.URL,
			Metadata:        mirror.Metadata,
			ParentID:        mirror.ParentID,
			Visibility:      mirror.Visibility,
			KnowledgeBaseID: knowledgeBaseID,
		})
		if err != nil {
			return nil, err
		}
		if file == nil {
			return nil, &WriteError{Op: "create document mirror file", Kind: WriteErrorDatabase}
		}
		fileID := file.ID
		input.FileID = &fileID
	}

	rec, err := s.createDocumentTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, []string{rec.ID}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit create document", ctx, err)
	}
	backfillCreatedDocumentBodies(rec, input)
	return rec, nil
}
