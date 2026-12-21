package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	conversationcore "github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

const (
	// pendingWorktreePurgeHold mirrors PENDING_WORKTREE_PURGE_HOLD_MS: how
	// long a cleanup waiting on an offline device keeps its topic in the bin.
	pendingWorktreePurgeHold = 30 * 24 * time.Hour
	staleWorktreeClaim       = 10 * time.Minute
	agentDocumentFileSource  = "agent-document"
	toolResultFileSource     = "tool-result"
)

// FileObjectCleanupError wraps a FileObjectDeleter failure raised while
// purging released file rows. The purge transaction is rolled back before the
// error is returned, so the rows and their objects remain retryable.
type FileObjectCleanupError struct {
	Err error
}

// Error returns a fixed message without leaking storage details.
func (e *FileObjectCleanupError) Error() string {
	return "agent/store: delete released file object"
}

// Unwrap exposes the underlying deleter error to errors.Is / errors.As.
func (e *FileObjectCleanupError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is lets errors.Is match ErrAgentFileObjectCleanup.
func (e *FileObjectCleanupError) Is(target error) bool {
	return target == ErrAgentFileObjectCleanup
}

func (s *AgentStore) plainScopeSQL(b *queryBuilder, alias string) string {
	if s.workspaceID == "" {
		return fmt.Sprintf(
			"(%s.user_id = %s AND %s.workspace_id IS NULL)",
			alias, b.add(s.userID), alias,
		)
	}
	return alias + ".workspace_id = " + b.add(s.workspaceID)
}

func isHeldWorktreeTopic(metadata map[string]any, status *string) bool {
	if status != nil && conversationcore.IsOwnedWorktreeHoldStatus(*status) {
		return true
	}
	if metadata == nil {
		return false
	}
	running, ok := metadata["runningOperation"]
	return ok && running != nil
}

// recordTrashedWorktreeCleanupsTx stamps pending cleanup records on the owned
// worktrees of trashed topics, mirroring the baseline scheduleWorktreeCleanup
// when no device is reachable: the device runs the cleanup when it connects.
// Topics that are still running or waiting on the user keep their worktree.
func (s *AgentStore) recordTrashedWorktreeCleanupsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	topics []trashTopicRow,
	now time.Time,
) error {
	iso := now.UTC().Format("2006-01-02T15:04:05.000Z")
	for _, topic := range topics {
		if len(topic.Metadata) == 0 || isHeldWorktreeTopic(topic.Metadata, topic.Status) {
			continue
		}
		worktrees := conversationcore.ResolveOwnedWorktrees(topic.Metadata, iso)
		if len(worktrees) == 0 {
			continue
		}
		changed := false
		for index := range worktrees {
			cleanup := worktrees[index].Cleanup
			canStart := cleanup == nil || cleanup.State == "pending"
			if !canStart && cleanup != nil && cleanup.State == "running" {
				if at, err := time.Parse(time.RFC3339Nano, cleanup.At); err == nil &&
					now.Sub(at) > staleWorktreeClaim {
					canStart = true
				}
			}
			if !canStart {
				continue
			}
			trigger := "trashed"
			next := &conversationcore.OwnedWorktreeCleanup{
				At:      iso,
				State:   "pending",
				Trigger: &trigger,
			}
			if worktrees[index].DeviceID != nil && *worktrees[index].DeviceID != "" {
				reason := "deviceOffline"
				next.Reason = &reason
			}
			worktrees[index].Cleanup = next
			changed = true
		}
		if !changed {
			continue
		}
		metadata := conversationcore.WithOwnedWorktrees(topic.Metadata, worktrees)
		metadataArg, err := encodeJSONObjectArg(metadata)
		if err != nil {
			return invalidInputError(op, err.Error())
		}
		ub := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE topics SET metadata = `+ub.add(metadataArg)+`::jsonb
			WHERE id = `+ub.add(topic.ID), ub.args...); err != nil {
			return err
		}
	}
	return nil
}

// clearTrashedWorktreeCleanupsTx drops pending worktree cleanups stamped by a
// trash that has now been undone, so a restored agent does not keep its purge
// blocked on a cleanup the device will never run for a live topic.
func (s *AgentStore) clearTrashedWorktreeCleanupsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs, extraTopicIDs []string,
	now time.Time,
) error {
	if len(agentIDs) == 0 && len(extraTopicIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	conditions := make([]string, 0, 2)
	if len(agentIDs) > 0 {
		conditions = append(conditions, addInClause(b, "agent_id", agentIDs))
	}
	if len(extraTopicIDs) > 0 {
		conditions = append(conditions, addInClause(b, "id", extraTopicIDs))
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, metadata FROM topics WHERE `+strings.Join(conditions, " OR "), b.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	type topicUpdate struct {
		id       string
		metadata map[string]any
	}
	updates := make([]topicUpdate, 0)
	iso := now.UTC().Format("2006-01-02T15:04:05.000Z")
	for rows.Next() {
		var id string
		var raw []byte
		if scanErr := rows.Scan(&id, &raw); scanErr != nil {
			_ = rows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		metadata, decodeErr := decodeJSONObject(raw)
		if decodeErr != nil {
			_ = rows.Close()
			return mapDBError(op, ctx, decodeErr)
		}
		worktrees := conversationcore.ResolveOwnedWorktrees(metadata, iso)
		changed := false
		for index := range worktrees {
			cleanup := worktrees[index].Cleanup
			if cleanup == nil || cleanup.State != "pending" {
				continue
			}
			if cleanup.Trigger == nil || *cleanup.Trigger != "trashed" {
				continue
			}
			worktrees[index].Cleanup = nil
			changed = true
		}
		if !changed {
			continue
		}
		updates = append(updates, topicUpdate{
			id:       id,
			metadata: conversationcore.WithOwnedWorktrees(metadata, worktrees),
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op, ctx, err)
	}
	_ = rows.Close()
	for _, update := range updates {
		encoded, encodeErr := encodeJSONObjectArg(update.metadata)
		if encodeErr != nil {
			return invalidInputError(op, encodeErr.Error())
		}
		ub := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE topics SET metadata = `+ub.add(encoded)+`::jsonb
			WHERE id = `+ub.add(update.id), ub.args...); err != nil {
			return err
		}
	}
	return nil
}

// assertNoWaitingWorktreeCleanupTx blocks purging an agent while any of its
// topics still has an owned-worktree cleanup waiting on its device (baseline
// TrashPurgeBlockedError).
func (s *AgentStore) assertNoWaitingWorktreeCleanupTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	now time.Time,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT metadata FROM topics
		WHERE `+addInClause(b, "agent_id", agentIDs)+`
		   OR id IN (
			SELECT resource_id FROM trash_items
			WHERE resource_type = 'topic'
			  AND root_id IN (
				SELECT id FROM trash_items
				WHERE resource_type = 'agent' AND root_id IS NULL
				  AND `+addInClause(b, "resource_id", agentIDs)+`
			  )
		   )`, b.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer rows.Close()
	iso := now.UTC().Format("2006-01-02T15:04:05.000Z")
	for rows.Next() {
		var raw []byte
		if scanErr := rows.Scan(&raw); scanErr != nil {
			return mapDBError(op, ctx, scanErr)
		}
		metadata, decodeErr := decodeJSONObject(raw)
		if decodeErr != nil {
			return mapDBError(op, ctx, decodeErr)
		}
		for _, entry := range conversationcore.ResolveOwnedWorktrees(metadata, iso) {
			if entry.Cleanup == nil ||
				(entry.Cleanup.State != "pending" && entry.Cleanup.State != "running") {
				continue
			}
			at, parseErr := time.Parse(time.RFC3339Nano, entry.Cleanup.At)
			if parseErr != nil {
				continue
			}
			if now.Sub(at) < pendingWorktreePurgeHold {
				return &Error{
					Op:        op,
					Kind:      ErrorKindConflict,
					Sentinels: []error{ErrAgentWorktreeCleanupPending},
					cause:     ErrAgentWorktreeCleanupPending,
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// deleteAgentInboundWebhooksTx mirrors the baseline removeByAgent teardown on
// trash: inbound webhooks bound to an agent do not survive the agent leaving
// service.
func (s *AgentStore) deleteAgentInboundWebhooksTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		DELETE FROM inbound_webhooks WHERE `+addInClause(b, "agent_id", agentIDs), b.args...)
}

// unmountAgentConnectorsTx clears mountedByAgentId from other members' base
// connector rows so no connector keeps a dangling agent link after purge.
func (s *AgentStore) unmountAgentConnectorsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE user_connectors
		SET metadata = metadata - 'mountedByAgentId'
		WHERE metadata ->> 'mountedByAgentId' IN (`+placeholdersFor(b, agentIDs)+`)`, b.args...)
}

// deleteAgentSpacesTx removes an agent's dedicated knowledge space; the
// documents' knowledge_base_id FK detaches to NULL.
func (s *AgentStore) deleteAgentSpacesTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		DELETE FROM knowledge_bases
		WHERE type = 'agent'
		  AND settings -> 'owner' ->> 'id' IN (`+placeholdersFor(b, agentIDs)+`)`, b.args...)
}

// purgeAgentDocumentsTx deletes every agent_documents binding of the purged
// agents and the backing documents no other agent still binds. It returns the
// document file ids that must be released once references are re-checked.
func (s *AgentStore) purgeAgentDocumentsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
) ([]string, error) {
	if len(agentIDs) == 0 {
		return nil, nil
	}
	bb := &queryBuilder{}
	bindingIDs, err := queryStringColumn(ctx, tx, op, `
		SELECT id::text FROM agent_documents
		WHERE `+addInClause(bb, "agent_id", agentIDs)+`
		  AND `+s.plainScopeSQL(bb, "agent_documents"), bb.args...)
	if err != nil {
		return nil, err
	}

	db := &queryBuilder{}
	docIDs, err := queryStringColumn(ctx, tx, op, `
		SELECT DISTINCT document_id FROM agent_documents
		WHERE `+addInClause(db, "agent_id", agentIDs)+`
		  AND `+s.plainScopeSQL(db, "agent_documents"), db.args...)
	if err != nil {
		return nil, err
	}
	if len(bindingIDs) > 0 {
		del := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM agent_documents WHERE `+addInClause(del, "id::text", bindingIDs),
			del.args...); err != nil {
			return nil, err
		}
	}
	if len(docIDs) == 0 {
		return nil, nil
	}

	lock := &queryBuilder{}
	if _, err := queryStringColumn(ctx, tx, op, `
		SELECT id FROM documents
		WHERE `+addInClause(lock, "id", docIDs)+`
		  AND `+s.plainScopeSQL(lock, "documents")+`
		ORDER BY id FOR UPDATE`, lock.args...); err != nil {
		return nil, err
	}
	rb := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		DELETE FROM documents d
		WHERE `+addInClause(rb, "d.id", docIDs)+`
		  AND `+s.plainScopeSQL(rb, "d")+`
		  AND NOT EXISTS (
			SELECT 1 FROM agent_documents ad WHERE ad.document_id = d.id
		  )
		RETURNING d.file_id`, rb.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	fileIDs := make([]string, 0)
	for rows.Next() {
		var fileID sql.NullString
		if scanErr := rows.Scan(&fileID); scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		if fileID.Valid && fileID.String != "" {
			fileIDs = append(fileIDs, fileID.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return uniqueStrings(fileIDs), nil
}

type purgeFileRow struct {
	ID              string
	URL             string
	FileHash        sql.NullString
	ChunkTaskID     sql.NullString
	EmbeddingTaskID sql.NullString
	Metadata        map[string]any
}

const purgeFileColumns = `id, url, file_hash, chunk_task_id::text, embedding_task_id::text, metadata`

func scanPurgeFileRow(row rowScanner) (*purgeFileRow, error) {
	var (
		rec      purgeFileRow
		fileHash sql.NullString
		chunkID  sql.NullString
		embedID  sql.NullString
		metaRaw  []byte
	)
	if err := row.Scan(&rec.ID, &rec.URL, &fileHash, &chunkID, &embedID, &metaRaw); err != nil {
		return nil, err
	}
	rec.FileHash = fileHash
	rec.ChunkTaskID = chunkID
	rec.EmbeddingTaskID = embedID
	metadata, err := decodeJSONObject(metaRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	return &rec, nil
}

// findAgentShareFilesTx returns the visitor uploads belonging to the shares
// of the purged agents. They count toward the owner's storage but never
// surface in the library.
func (s *AgentStore) findAgentShareFilesTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
) ([]*purgeFileRow, error) {
	if len(agentIDs) == 0 {
		return nil, nil
	}
	b := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT `+purgeFileColumns+`
		FROM files
		WHERE metadata -> 'agentShare' ->> 'shareId' IN (
			SELECT id::text FROM agent_shares WHERE `+addInClause(b, "agent_id", agentIDs)+`
		)
		  AND `+s.plainScopeSQL(b, "files"), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	files := make([]*purgeFileRow, 0)
	for rows.Next() {
		rec, scanErr := scanPurgeFileRow(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		files = append(files, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return files, nil
}

// findToolResultImageFileIDsTx collects the tool-result images shown by the
// messages the purge is about to delete. It must run before messages/topics go.
func (s *AgentStore) findToolResultImageFileIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
) ([]string, error) {
	if len(agentIDs) == 0 {
		return nil, nil
	}
	b := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT img ->> 'fileId'
		FROM message_plugins mp
		INNER JOIN messages m ON m.id = mp.id
		CROSS JOIN LATERAL jsonb_array_elements(
			CASE WHEN jsonb_typeof(mp.state -> 'images') = 'array'
				THEN mp.state -> 'images' ELSE '[]'::jsonb END
		) AS img
		WHERE jsonb_typeof(mp.state -> 'images') = 'array'
		  AND (m.agent_id IN (`+placeholdersFor(b, agentIDs)+`)
		       OR m.topic_id IN (SELECT id FROM topics WHERE `+addInClause(b, "agent_id", agentIDs)+`))
		  AND `+s.plainScopeSQL(b, "m"), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var fileID sql.NullString
		if scanErr := rows.Scan(&fileID); scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		if fileID.Valid && fileID.String != "" {
			ids = append(ids, fileID.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return uniqueStrings(ids), nil
}

// fileReferencePredicate returns NOT EXISTS fragments for every persisted
// content reference that keeps a `files` row alive (baseline FILE_REFERENCES).
func fileReferencePredicate(alias string) []string {
	refs := []struct {
		table  string
		column string
	}{
		{"messages_files", "file_id"},
		{"channel_message_files", "file_id"},
		{"files_to_sessions", "file_id"},
		{"documents", "file_id"},
		{"knowledge_base_files", "file_id"},
		{"agents_files", "file_id"},
		{"generations", "file_id"},
		{"message_tts", "file_id"},
		{"verify_evidence", "file_id"},
		{"meetings", "audio_file_id"},
		{"acceptance_review_marks", "screenshot_file_id"},
	}
	clauses := make([]string, 0, len(refs))
	for _, ref := range refs {
		clauses = append(clauses, fmt.Sprintf(
			"NOT EXISTS (SELECT 1 FROM %s ref WHERE ref.%s = %s.id)",
			ref.table, ref.column, alias,
		))
	}
	return clauses
}

func (s *AgentStore) purgeDocumentFileRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	fileIDs []string,
) error {
	if len(fileIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	conditions := []string{
		addInClause(b, "f.id", fileIDs),
		"f.source = " + b.add(agentDocumentFileSource),
		s.plainScopeSQL(b, "f"),
	}
	conditions = append(conditions, fileReferencePredicate("f")...)
	rows, err := tx.QueryContext(ctx, `
		SELECT `+purgeFileColumns+` FROM files f
		WHERE `+strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	files := make([]*purgeFileRow, 0)
	for rows.Next() {
		rec, scanErr := scanPurgeFileRow(rows)
		if scanErr != nil {
			_ = rows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		files = append(files, rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op, ctx, err)
	}
	_ = rows.Close()
	return s.purgeFileRowsTx(ctx, tx, op, files, false)
}

func (s *AgentStore) purgeToolResultFilesTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	fileIDs []string,
) error {
	if len(fileIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	conditions := []string{
		addInClause(b, "f.id", fileIDs),
		"f.source = " + b.add(toolResultFileSource),
		s.plainScopeSQL(b, "f"),
		`NOT EXISTS (
			SELECT 1 FROM message_plugins mp
			WHERE (mp.user_id = f.user_id
			       OR (f.workspace_id IS NOT NULL AND mp.workspace_id = f.workspace_id))
			  AND (
				COALESCE(mp.state -> 'images', '[]'::jsonb) @> jsonb_build_array(jsonb_build_object('fileId', f.id))
				OR mp.state ->> 'fileId' = f.id
			  )
		)`,
		`NOT EXISTS (
			SELECT 1 FROM works w
			INNER JOIN work_versions wv ON wv.work_id = w.id
			WHERE (w.user_id = f.user_id
			       OR (f.workspace_id IS NOT NULL AND w.workspace_id = f.workspace_id))
			  AND (
				wv.metadata ->> 'fileId' = f.id
				OR wv.metadata -> 'collection' ->> 'coverFileId' = f.id
				OR COALESCE(wv.metadata -> 'collection' -> 'items', '[]'::jsonb)
					@> jsonb_build_array(jsonb_build_object('fileId', f.id))
			  )
		)`,
		`NOT EXISTS (SELECT 1 FROM messages_files mf WHERE mf.file_id = f.id)`,
		`NOT EXISTS (SELECT 1 FROM documents d WHERE d.file_id = f.id)`,
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT `+purgeFileColumns+` FROM files f
		WHERE `+strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	files := make([]*purgeFileRow, 0)
	for rows.Next() {
		rec, scanErr := scanPurgeFileRow(rows)
		if scanErr != nil {
			_ = rows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		files = append(files, rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op, ctx, err)
	}
	_ = rows.Close()
	return s.purgeFileRowsTx(ctx, tx, op, files, false)
}

// purgeFileRowsTx removes file rows with their chunks, mirror documents and
// async tasks, then releases unreferenced global files and calls the injected
// object deleter inside the transaction. A deleter error rolls the transaction
// back so the purge stays retryable.
func (s *AgentStore) purgeFileRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	files []*purgeFileRow,
	releaseUnhashed bool,
) error {
	if len(files) == 0 {
		return nil
	}
	fileIDs := make([]string, 0, len(files))
	taskIDs := make([]string, 0)
	hashes := make([]string, 0)
	seenHash := make(map[string]struct{})
	for _, file := range files {
		fileIDs = append(fileIDs, file.ID)
		if file.ChunkTaskID.Valid && file.ChunkTaskID.String != "" {
			taskIDs = append(taskIDs, file.ChunkTaskID.String)
		}
		if file.EmbeddingTaskID.Valid && file.EmbeddingTaskID.String != "" {
			taskIDs = append(taskIDs, file.EmbeddingTaskID.String)
		}
		if file.FileHash.Valid && file.FileHash.String != "" {
			if _, ok := seenHash[file.FileHash.String]; !ok {
				seenHash[file.FileHash.String] = struct{}{}
				hashes = append(hashes, file.FileHash.String)
			}
		}
	}
	fileIDs = uniqueStrings(fileIDs)

	chunkBuilder := &queryBuilder{}
	chunkRows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT chunk_id::text FROM file_chunks
		WHERE `+addInClause(chunkBuilder, "file_id", fileIDs), chunkBuilder.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	chunkIDs := make([]string, 0)
	for chunkRows.Next() {
		var chunkID sql.NullString
		if scanErr := chunkRows.Scan(&chunkID); scanErr != nil {
			_ = chunkRows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		if chunkID.Valid && chunkID.String != "" {
			chunkIDs = append(chunkIDs, chunkID.String)
		}
	}
	if err := chunkRows.Err(); err != nil {
		_ = chunkRows.Close()
		return mapDBError(op, ctx, err)
	}
	_ = chunkRows.Close()
	if len(chunkIDs) > 0 {
		eb := &queryBuilder{}
		if err := execMapped(ctx, tx, op,
			"DELETE FROM embeddings WHERE "+addInClause(eb, "chunk_id", chunkIDs), eb.args...); err != nil {
			return err
		}
		db := &queryBuilder{}
		if err := execMapped(ctx, tx, op,
			"DELETE FROM document_chunks WHERE "+addInClause(db, "chunk_id", chunkIDs), db.args...); err != nil {
			return err
		}
		cb := &queryBuilder{}
		if err := execMapped(ctx, tx, op,
			"DELETE FROM chunks WHERE "+addInClause(cb, "id", chunkIDs), cb.args...); err != nil {
			return err
		}
	}
	fcb := &queryBuilder{}
	if err := execMapped(ctx, tx, op,
		"DELETE FROM file_chunks WHERE "+addInClause(fcb, "file_id", fileIDs), fcb.args...); err != nil {
		return err
	}

	md := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM documents
		WHERE source_type = 'file'
		  AND `+addInClause(md, "file_id", fileIDs)+`
		  AND `+s.plainScopeSQL(md, "documents"), md.args...); err != nil {
		return err
	}
	if len(taskIDs) > 0 {
		at := &queryBuilder{}
		if err := execMapped(ctx, tx, op,
			"DELETE FROM async_tasks WHERE "+addInClause(at, "id::text", uniqueStrings(taskIDs)),
			at.args...); err != nil {
			return err
		}
	}
	fd := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM files WHERE `+addInClause(fd, "id", fileIDs)+`
		  AND `+s.plainScopeSQL(fd, "files"), fd.args...); err != nil {
		return err
	}

	releasedURLs := make([]string, 0)
	releasedSeen := make(map[string]struct{})
	release := func(url string) {
		if url == "" {
			return
		}
		if _, ok := releasedSeen[url]; ok {
			return
		}
		releasedSeen[url] = struct{}{}
		releasedURLs = append(releasedURLs, url)
	}
	if len(hashes) > 0 {
		used := make(map[string]struct{})
		fh := &queryBuilder{}
		remainingHashes, queryErr := queryStringColumn(ctx, tx, op, `
			SELECT DISTINCT file_hash FROM files
			WHERE `+addInClause(fh, "file_hash", hashes), fh.args...)
		if queryErr != nil {
			return queryErr
		}
		for _, hash := range remainingHashes {
			used[hash] = struct{}{}
		}
		eh := &queryBuilder{}
		emojiHashes, queryErr := queryStringColumn(ctx, tx, op, `
			SELECT DISTINCT file_hash FROM custom_emojis
			WHERE `+addInClause(eh, "file_hash", hashes), eh.args...)
		if queryErr != nil {
			return queryErr
		}
		for _, hash := range emojiHashes {
			used[hash] = struct{}{}
		}
		unused := make([]string, 0, len(hashes))
		for _, hash := range hashes {
			if _, ok := used[hash]; !ok {
				unused = append(unused, hash)
			}
		}
		if len(unused) > 0 {
			gd := &queryBuilder{}
			if err := execMapped(ctx, tx, op,
				"DELETE FROM global_files WHERE "+addInClause(gd, "hash_id", unused),
				gd.args...); err != nil {
				return err
			}
			unusedSet := stringKeySet(unused)
			for _, file := range files {
				if file.FileHash.Valid {
					if _, ok := unusedSet[file.FileHash.String]; ok {
						release(file.URL)
					}
				}
			}
		}
	}
	if releaseUnhashed {
		for _, file := range files {
			if file.FileHash.Valid && file.FileHash.String != "" {
				continue
			}
			if _, ok := file.Metadata["agentShare"]; !ok {
				continue
			}
			ub := &queryBuilder{}
			stillUsed, queryErr := rowExists(ctx, tx, op, `
				SELECT 1 FROM files WHERE url = `+ub.add(file.URL)+` LIMIT 1`, ub.args...)
			if queryErr != nil {
				return queryErr
			}
			if !stillUsed {
				release(file.URL)
			}
		}
	}
	return s.deleteReleasedObjects(ctx, releasedURLs)
}

func (s *AgentStore) deleteReleasedObjects(ctx context.Context, urls []string) error {
	if s.objectDeleter == nil || len(urls) == 0 {
		return nil
	}
	for _, url := range urls {
		if err := s.objectDeleter.DeleteFileObject(ctx, url); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return &FileObjectCleanupError{Err: err}
		}
	}
	return nil
}
