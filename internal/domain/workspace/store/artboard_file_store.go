package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ArtboardFileRecord mirrors one public.files row owned by an artboard.
type ArtboardFileRecord struct {
	ID          string
	Path        string
	Hash        string
	Size        int64
	ContentType string
	Key         string
}

// ArtboardFileWriteRecord is one stored file metadata row to persist.
type ArtboardFileWriteRecord struct {
	Path        string
	Hash        string
	Size        int64
	ContentType string
	Key         string
}

// ListArtboardFiles returns the metadata rows of an artboard's stored files.
func (s *ArtboardStore) ListArtboardFiles(
	ctx context.Context,
	artboardID string,
) ([]ArtboardFileRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	var where string
	args := []any{artboardID}
	if s.scope.workspaceID != "" {
		where = "workspace_id = $2"
		args = append(args, s.scope.workspaceID)
	} else {
		where = "workspace_id IS NULL AND user_id = $2"
		args = append(args, s.scope.userID)
	}
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, COALESCE(metadata ->> 'path', ''), COALESCE(file_hash, ''),
			size, file_type, url
		FROM files
		WHERE source = 'artboard' AND metadata ->> 'artboardId' = $1
			AND %s AND is_deleted IS NOT TRUE
		ORDER BY COALESCE(metadata ->> 'path', '') ASC`, where), args...)
	if err != nil {
		return nil, mapDBError("list artboard files", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	files := make([]ArtboardFileRecord, 0)
	for rows.Next() {
		var rec ArtboardFileRecord
		var size int64
		if scanErr := rows.Scan(
			&rec.ID, &rec.Path, &rec.Hash, &size, &rec.ContentType, &rec.Key,
		); scanErr != nil {
			return nil, mapDBError("scan artboard file", ctx, scanErr)
		}
		rec.Size = size
		files = append(files, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate artboard files", ctx, err)
	}
	return files, nil
}

// ReplaceArtboardFiles records written/deleted artboard file metadata in the
// public.files table (matching ArtboardFileModel.record).
func (s *ArtboardStore) ReplaceArtboardFiles(
	ctx context.Context,
	artboardID string,
	written []ArtboardFileWriteRecord,
	deleted []string,
) error {
	if err := s.authorize(ctx, true); err != nil {
		return err
	}
	now := s.now()
	for _, path := range deleted {
		var err error
		if s.scope.workspaceID != "" {
			_, err = s.q.ExecContext(ctx, `
				DELETE FROM files
				WHERE source = 'artboard'
					AND metadata ->> 'artboardId' = $1
					AND metadata ->> 'path' = $2
					AND workspace_id = $3`,
				artboardID, path, s.scope.workspaceID)
		} else {
			_, err = s.q.ExecContext(ctx, `
				DELETE FROM files
				WHERE source = 'artboard'
					AND metadata ->> 'artboardId' = $1
					AND metadata ->> 'path' = $2
					AND workspace_id IS NULL AND user_id = $3`,
				artboardID, path, s.scope.userID)
		}
		if err != nil {
			return mapDBError("delete artboard file record", ctx, err)
		}
	}
	for _, file := range written {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceFiles)
		if err != nil {
			return err
		}
		id := generated.String()
		name := file.Path
		if index := strings.LastIndex(file.Path, "/"); index >= 0 {
			name = file.Path[index+1:]
		}
		metadata, err := encodeJSONObject(map[string]any{
			"artboardId": artboardID,
			"path":       file.Path,
		})
		if err != nil {
			return err
		}
		if s.scope.workspaceID != "" {
			if _, err := s.q.ExecContext(ctx, `
				DELETE FROM files
				WHERE source = 'artboard' AND workspace_id = $1
					AND metadata ->> 'artboardId' = $2
					AND metadata ->> 'path' = $3`,
				s.scope.workspaceID, artboardID, file.Path); err != nil {
				return mapDBError("replace artboard file record", ctx, err)
			}
		} else {
			if _, err := s.q.ExecContext(ctx, `
				DELETE FROM files
				WHERE source = 'artboard' AND workspace_id IS NULL AND user_id = $1
					AND metadata ->> 'artboardId' = $2
					AND metadata ->> 'path' = $3`,
				s.scope.userID, artboardID, file.Path); err != nil {
				return mapDBError("replace artboard file record", ctx, err)
			}
		}
		if _, err := s.q.ExecContext(ctx, `
			INSERT INTO global_files (
				hash_id, file_type, size, url, created_at, accessed_at, creator
			) VALUES ($1, $2, $3, $4, $5, $5, $6)
			ON CONFLICT (hash_id) DO NOTHING`,
			file.Hash, file.ContentType, file.Size, file.Key, now, s.scope.userID,
		); err != nil {
			return mapDBError("register artboard global file", ctx, err)
		}
		if _, err := s.q.ExecContext(ctx, `
			INSERT INTO files (
				id, user_id, file_type, name, size, url, metadata, file_hash,
				source, workspace_id, visibility, created_at, updated_at,
				accessed_at
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7::jsonb, $8, 'artboard', $9,
				'public', $10, $10, $10
			)`,
			id, s.scope.userID, file.ContentType, name, file.Size, file.Key,
			metadata, file.Hash, nullableWorkspaceArg(s.scope.workspaceID), now,
		); err != nil {
			return mapDBError("insert artboard file record", ctx, err)
		}
	}
	return nil
}
