package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const widgetVersionColumns = `id::text, widget_id::text, user_id,
	workspace_id, version, runtime, script, content_hash, manifest,
	output_type, view, status, change_note, parent_version_id::text,
	source_type, source_agent_id, source_topic_id, source_message_id,
	source_operation_id, published_at, created_at, updated_at`

func scanWidgetVersion(row rowScanner) (*WidgetVersionRecord, error) {
	var (
		rec                                               WidgetVersionRecord
		workspaceID, changeNote, parentID                 sql.NullString
		sourceAgent, sourceTopic, sourceMessage, sourceOp sql.NullString
		manifestRaw, viewRaw                              []byte
		publishedAt                                       sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.WidgetID, &rec.UserID, &workspaceID, &rec.Version,
		&rec.Runtime, &rec.Script, &rec.ContentHash, &manifestRaw,
		&rec.OutputType, &viewRaw, &rec.Status, &changeNote, &parentID,
		&rec.SourceType, &sourceAgent, &sourceTopic, &sourceMessage, &sourceOp,
		&publishedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ChangeNote = nullableString(changeNote)
	rec.ParentVersionID = nullableString(parentID)
	rec.SourceAgentID = nullableString(sourceAgent)
	rec.SourceTopicID = nullableString(sourceTopic)
	rec.SourceMessageID = nullableString(sourceMessage)
	rec.SourceOperationID = nullableString(sourceOp)
	rec.PublishedAt = nullableTime(publishedAt)
	rec.Manifest, _ = decodeJSONObject(manifestRaw)
	rec.View, _ = decodeJSONObject(viewRaw)
	return &rec, nil
}

// FindWidgetVersion returns one version belonging to a readable widget.
func (s *DashboardStore) FindWidgetVersion(
	ctx context.Context,
	widgetID, versionID string,
) (*WidgetVersionRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(versionID)); err != nil {
		return nil, nil
	}
	widget, err := s.FindWidget(ctx, widgetID)
	if err != nil {
		return nil, err
	}
	if widget == nil {
		return nil, nil
	}
	rec, err := scanWidgetVersion(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM widget_versions
		WHERE id = $1::uuid AND widget_id = $2::uuid LIMIT 1`,
		widgetVersionColumns), versionID, widgetID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find widget version", ctx, err)
	}
	return rec, nil
}

// CreateWidgetVersion records a draft version, reusing an identical current
// draft (same content hash) instead of minting a duplicate.
func (s *DashboardStore) CreateWidgetVersion(
	ctx context.Context,
	widgetID string,
	input WidgetVersionCreate,
) (*WidgetVersionRecord, bool, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, false, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(widgetID)); err != nil {
		return nil, false, ErrWidgetNotFound
	}
	if _, inTx := s.q.(*sql.Tx); inTx {
		return s.createWidgetVersionInTx(ctx, widgetID, input)
	}
	var (
		version *WidgetVersionRecord
		reused  bool
	)
	err := s.InTx(ctx, func(tx *DashboardStore) error {
		created, wasReused, err := tx.createWidgetVersionInTx(ctx, widgetID, input)
		if err != nil {
			return err
		}
		version, reused = created, wasReused
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return version, reused, nil
}

func (s *DashboardStore) createWidgetVersionInTx(
	ctx context.Context,
	widgetID string,
	input WidgetVersionCreate,
) (*WidgetVersionRecord, bool, error) {
	contentHash := WidgetContentHash(
		input.Manifest, input.OutputType, input.Runtime, input.Script, input.View,
	)
	var (
		version *WidgetVersionRecord
		reused  bool
	)
	tx := s
	b := &workSQLBuilder{}
	readable := tx.readableSQL(b, "w")
	widgetArg := b.bind(widgetID)
	userArg := b.bind(tx.scope.userID)
	var draftID, publishedID sql.NullString
	err := tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT w.draft_version_id::text, w.published_version_id::text
			FROM widgets w
			WHERE w.id = %s::uuid AND w.user_id = %s AND %s
			LIMIT 1 FOR UPDATE`, widgetArg, userArg, readable), b.args...,
	).Scan(&draftID, &publishedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrWidgetNotFound
	}
	if err != nil {
		return nil, false, mapDBError("lock widget for version", ctx, err)
	}
	if draftID.Valid {
		draft, findErr := scanWidgetVersion(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT %s FROM widget_versions WHERE id = $1::uuid AND widget_id = $2::uuid`,
			widgetVersionColumns), draftID.String, widgetID))
		if findErr == nil && draft != nil && draft.ContentHash == contentHash {
			return draft, true, nil
		}
	}
	var latest sql.NullInt32
	if err := tx.q.QueryRowContext(ctx, `
			SELECT MAX(version) FROM widget_versions WHERE widget_id = $1::uuid`,
		widgetID).Scan(&latest); err != nil {
		return nil, false, mapDBError("read widget version number", ctx, err)
	}
	nextVersion := int32(1)
	if latest.Valid {
		nextVersion = latest.Int32 + 1
	}
	parentID := input.ParentVersionID
	if parentID == nil {
		if draftID.Valid {
			value := draftID.String
			parentID = &value
		} else if publishedID.Valid {
			value := publishedID.String
			parentID = &value
		}
	}
	var manifestRaw, viewRaw any
	if input.Manifest != nil {
		encoded, err := encodeJSONObject(input.Manifest)
		if err != nil {
			return nil, false, err
		}
		manifestRaw = encoded
	}
	if input.View != nil {
		encoded, err := encodeJSONObject(input.View)
		if err != nil {
			return nil, false, err
		}
		viewRaw = encoded
	}
	now := tx.now()
	version, err = scanWidgetVersion(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			INSERT INTO widget_versions (
				widget_id, user_id, workspace_id, version, runtime, script,
				content_hash, manifest, output_type, view, status, change_note,
				parent_version_id, source_type, source_agent_id, source_topic_id,
				source_message_id, source_operation_id, created_at, updated_at
			) VALUES (
				$1::uuid, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10::jsonb,
				'draft', $11, $12::uuid, $13, $14, $15, $16, $17, $18, $18
			)
			RETURNING %s`, widgetVersionColumns),
		widgetID, tx.scope.userID, nullableWorkspaceArg(tx.scope.workspaceID),
		nextVersion, input.Runtime, input.Script, contentHash, manifestRaw,
		input.OutputType, viewRaw, nullableStringArg(input.ChangeNote),
		nullableStringArg(parentID), input.SourceType,
		nullableStringArg(input.SourceAgentID), nullableStringArg(input.SourceTopicID),
		nullableStringArg(input.SourceMessageID), nullableStringArg(input.SourceOperationID),
		now,
	))
	if err != nil {
		return nil, false, mapDBError("create widget version", ctx, err)
	}
	if _, err := tx.q.ExecContext(ctx, `
			UPDATE widgets SET draft_version_id = $1::uuid, updated_at = $2, accessed_at = $2
			WHERE id = $3::uuid`, version.ID, now, widgetID); err != nil {
		return nil, false, mapDBError("update widget draft pointer", ctx, err)
	}
	return version, reused, nil
}

// HasSucceededRunForContentHash reports whether any version with the same
// content hash has a succeeded or partial run.
func (s *DashboardStore) HasSucceededRunForContentHash(
	ctx context.Context,
	widgetID, contentHash string,
) (bool, error) {
	if err := s.authorize(ctx, false); err != nil {
		return false, err
	}
	widget, err := s.FindWidget(ctx, widgetID)
	if err != nil {
		return false, err
	}
	if widget == nil {
		return false, nil
	}
	var exists bool
	err = s.q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM widget_runs r
			INNER JOIN widget_versions v ON v.id = r.version_id
			WHERE r.widget_id = $1::uuid
				AND r.status IN ('succeeded', 'partial')
				AND v.content_hash = $2
		)`, widgetID, contentHash).Scan(&exists)
	if err != nil {
		return false, mapDBError("check widget dry run", ctx, err)
	}
	return exists, nil
}

// PublishWidgetVersion makes a draft live after the exact content has a
// succeeded/partial run. It archives the previous published version.
func (s *DashboardStore) PublishWidgetVersion(
	ctx context.Context,
	widgetID, versionID string,
) (*WidgetVersionRecord, *WidgetRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(widgetID)); err != nil {
		return nil, nil, ErrWidgetNotFound
	}
	if _, err := uuid.Parse(strings.TrimSpace(versionID)); err != nil {
		return nil, nil, ErrWidgetVersionNotFound
	}
	var (
		version *WidgetVersionRecord
		widget  *WidgetRecord
	)
	err := s.InTx(ctx, func(tx *DashboardStore) error {
		b := &workSQLBuilder{}
		readable := tx.readableSQL(b, "w")
		widgetArg := b.bind(widgetID)
		userArg := b.bind(tx.scope.userID)
		var draftID, publishedID sql.NullString
		err := tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT w.draft_version_id::text, w.published_version_id::text
			FROM widgets w
			WHERE w.id = %s::uuid AND w.user_id = %s AND %s
			LIMIT 1 FOR UPDATE`, widgetArg, userArg, readable), b.args...,
		).Scan(&draftID, &publishedID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrWidgetNotFound
		}
		if err != nil {
			return mapDBError("lock widget for publish", ctx, err)
		}
		version, err = scanWidgetVersion(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM widget_versions
			WHERE id = $1::uuid AND widget_id = $2::uuid LIMIT 1`,
			widgetVersionColumns), versionID, widgetID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrWidgetVersionNotFound
		}
		if err != nil {
			return mapDBError("load widget version for publish", ctx, err)
		}
		if version.Status == "published" {
			widget, err = scanWidget(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT %s FROM widgets w WHERE w.id = $1::uuid`, widgetColumns),
				widgetID))
			if err != nil {
				return mapDBError("load published widget", ctx, err)
			}
			return nil
		}
		if version.Status == "draft" {
			usable, err := tx.HasSucceededRunForContentHash(ctx, widgetID, version.ContentHash)
			if err != nil {
				return err
			}
			if !usable {
				return ErrWidgetDryRunRequired
			}
		}
		now := tx.now()
		if publishedID.Valid && publishedID.String != versionID {
			if _, err := tx.q.ExecContext(ctx, `
				UPDATE widget_versions SET status = 'archived', updated_at = $1
				WHERE id = $2::uuid AND widget_id = $3::uuid`,
				now, publishedID.String, widgetID,
			); err != nil {
				return mapDBError("archive widget version", ctx, err)
			}
		}
		version.Status = "published"
		version.PublishedAt = &now
		if _, err := tx.q.ExecContext(ctx, `
			UPDATE widget_versions
			SET status = 'published', published_at = $1, published_by_user_id = $2,
				updated_at = $1
			WHERE id = $3::uuid AND widget_id = $4::uuid`,
			now, tx.scope.userID, versionID, widgetID,
		); err != nil {
			return mapDBError("publish widget version", ctx, err)
		}
		clearDraft := draftID.Valid && draftID.String == versionID
		if _, err := tx.q.ExecContext(ctx, `
			UPDATE widgets
			SET published_version_id = $1::uuid,
				draft_version_id = CASE WHEN $2::boolean THEN NULL ELSE draft_version_id END,
				updated_at = $3, accessed_at = $3
			WHERE id = $4::uuid`,
			versionID, clearDraft, now, widgetID,
		); err != nil {
			return mapDBError("update widget published pointer", ctx, err)
		}
		widget, err = scanWidget(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM widgets w WHERE w.id = $1::uuid`, widgetColumns), widgetID))
		if err != nil {
			return mapDBError("reload published widget", ctx, err)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return version, widget, nil
}
