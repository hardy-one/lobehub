package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// syncDocumentsFromFileTx executes the DocumentModel.syncFromFile UPDATE inside
// the caller's transaction. It mirrors the predicate used by
// DocumentStore.SyncFromFile: the caller's readScope, ordinary document and
// file-reference provenance, and exclusion of agent_documents import copies
// that share the document's created_at. The returned ids are sorted.
func syncDocumentsFromFileTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	fileID string,
	patch SyncFromFilePatch,
) ([]string, error) {
	if !patch.Name.Set && !patch.ParentID.Set {
		return []string{}, nil
	}

	sets := make([]string, 0, 4)
	args := []any{fileID}
	if patch.Name.Set {
		args = append(args, patch.Name.Value)
		sets = append(sets,
			fmt.Sprintf("title = $%d", len(args)),
			fmt.Sprintf("filename = $%d", len(args)),
		)
	}
	if patch.ParentID.Set {
		args = append(args, nullableString(patch.ParentID.Value))
		sets = append(sets, fmt.Sprintf("parent_id = $%d", len(args)))
	}
	sets = append(sets, "updated_at = "+nextDocumentUpdatedAtExpr)

	scopeSQL, scopeArgs := scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(`UPDATE documents SET %s
		WHERE file_id = $1
			AND (%s)
			AND (%s)
			AND (%s)
			AND NOT EXISTS (
				SELECT 1 FROM agent_documents
				WHERE agent_documents.document_id = documents.id
					AND agent_documents.created_at = documents.created_at
			)
		RETURNING id`,
		strings.Join(sets, ", "), scopeSQL,
		ordinaryDocumentAccessPredicate, ordinaryFileReferencePredicate,
	)

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("sync document from file", ctx, err)
	}
	ids := make([]string, 0, 4)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return nil, mapWriteError("sync document from file", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapWriteError("sync document from file", ctx, err)
	}
	if err := rows.Close(); err != nil {
		return nil, mapWriteError("sync document from file", ctx, err)
	}
	sort.Strings(ids)
	return ids, nil
}
