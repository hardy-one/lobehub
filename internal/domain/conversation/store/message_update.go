package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
)

func buildBasicMessageSets(b *queryBuilder, patch *MessageUpdate) ([]string, error) {
	sets := make([]string, 0, 12)
	addSet := func(column string, value any, cast string) {
		placeholder := b.add(value)
		expr := column + " = " + placeholder
		if cast != "" {
			expr += "::" + cast
		}
		sets = append(sets, expr)
	}
	if patch.Role.Set {
		if patch.Role.Value == nil {
			return nil, invalidInputError("update message", "role cannot be null")
		}
		addSet("role", *patch.Role.Value, "")
	}
	if patch.Content.Set {
		content := patch.Content.Value
		if content != nil {
			sanitized := core.SanitizeNullBytes(*content)
			content = &sanitized
		}
		addSet("content", nullableStringArg(content), "")
	}
	if patch.EditorData.Set {
		encoded, err := encodeJSONValueArg(patch.EditorData.Value)
		if err != nil {
			return nil, invalidInputError("update message", err.Error())
		}
		addSet("editor_data", encoded, "jsonb")
	}
	if patch.Summary.Set {
		addSet("summary", nullableStringArg(patch.Summary.Value), "")
	}
	if patch.Reasoning.Set {
		encoded, err := encodeJSONValueArg(patch.Reasoning.Value)
		if err != nil {
			return nil, invalidInputError("update message", err.Error())
		}
		addSet("reasoning", encoded, "jsonb")
	}
	if patch.Search.Set {
		encoded, err := encodeJSONValueArg(patch.Search.Value)
		if err != nil {
			return nil, invalidInputError("update message", err.Error())
		}
		addSet("search", encoded, "jsonb")
	}
	if patch.Model.Set {
		addSet("model", nullableStringArg(patch.Model.Value), "")
	}
	if patch.Provider.Set {
		addSet("provider", nullableStringArg(patch.Provider.Value), "")
	}
	if patch.Error.Set {
		encoded, err := encodeJSONValueArg(patch.Error.Value)
		if err != nil {
			return nil, invalidInputError("update message", err.Error())
		}
		addSet("error", encoded, "jsonb")
	}
	if patch.Tools.Set {
		encoded, err := encodeJSONValueArg(patch.Tools.Value)
		if err != nil {
			return nil, invalidInputError("update message", err.Error())
		}
		addSet("tools", encoded, "jsonb")
	}
	if patch.TraceID.Set {
		addSet("trace_id", nullableStringArg(patch.TraceID.Value), "")
	}
	if patch.ObservationID.Set {
		addSet("observation_id", nullableStringArg(patch.ObservationID.Value), "")
	}
	return sets, nil
}

// Update applies patch to the visible live message and returns the new row, or
// (nil, nil) when no visible row matched. Baseline MessageModel.update does not
// advance updated_at, so neither does this store.
//
// Metadata patches deep merge into the existing metadata under a row lock,
// metadata.usage is promoted into the dedicated usage column (explicit Usage
// wins) and removed from the merged metadata when a usage is written, matching
// MessageModel.update.
func (s *MessageStore) Update(
	ctx context.Context,
	id string,
	patch MessageUpdate,
) (*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update message", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	if patch.Role.Set {
		if patch.Role.Value == nil || !core.IsValidMessageRole(*patch.Role.Value) {
			return nil, invalidInputError("update message", "message role is not a known role")
		}
	}

	needsMetadata := patch.Metadata.Set || patch.Usage.Set
	needsOutbox := patch.Role.Set || patch.Content.Set || patch.Summary.Set
	if !needsMetadata && !needsOutbox {
		b := &queryBuilder{}
		sets, err := buildBasicMessageSets(b, &patch)
		if err != nil {
			return nil, err
		}
		if len(sets) == 0 {
			return s.FindByID(ctx, id)
		}
		idExpr := b.add(id)
		scope := s.messageOwnershipSQL(b)
		query := fmt.Sprintf(
			`UPDATE messages SET %s WHERE messages.id = %s AND %s RETURNING %s`,
			strings.Join(sets, ", "), idExpr, scope, messageColumns,
		)
		rec, err := scanMessage(s.db.QueryRowContext(ctx, query, b.args...))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, mapDBError("update message", ctx, err)
		}
		return rec, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var oldSnapshot *ftsoutbox.MessageSnapshot
	if needsOutbox {
		oldSnapshot, err = s.loadMessageFtsSnapshotTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if oldSnapshot == nil {
			return nil, nil
		}
	}

	var existingMetadata map[string]any
	if needsMetadata {
		selectBuilder := &queryBuilder{}
		selectID := selectBuilder.add(id)
		selectScope := s.messageOwnershipSQL(selectBuilder)
		var rawMetadata []byte
		selectQuery := fmt.Sprintf(
			`SELECT metadata FROM messages WHERE messages.id = %s AND %s FOR UPDATE`,
			selectID, selectScope,
		)
		err = tx.QueryRowContext(ctx, selectQuery, selectBuilder.args...).Scan(&rawMetadata)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, mapDBError("lock message metadata", ctx, err)
		}
		existingMetadata, err = decodeJSONObject(rawMetadata)
		if err != nil {
			return nil, mapDBError("decode message metadata", ctx, err)
		}
	}

	b := &queryBuilder{}
	sets, err := buildBasicMessageSets(b, &patch)
	if err != nil {
		return nil, err
	}
	if needsMetadata {
		clearMetadata := patch.Metadata.Set && patch.Metadata.Value == nil
		if clearMetadata {
			placeholder := b.add(nil)
			sets = append(sets, "metadata = "+placeholder+"::jsonb")
			if patch.Usage.Set {
				usageArg, usageErr := encodeJSONObjectArg(patch.Usage.Value)
				if usageErr != nil {
					return nil, invalidInputError("update message", usageErr.Error())
				}
				usagePlaceholder := b.add(usageArg)
				sets = append(sets, "usage = "+usagePlaceholder+"::jsonb")
			}
		} else {
			var explicitUsage map[string]any
			if patch.Usage.Set && patch.Usage.Value != nil {
				explicitUsage = patch.Usage.Value
			}
			merged, promoted := core.MergeMessageMetadataWithUsage(
				existingMetadata, patch.Metadata.Value, explicitUsage,
			)
			if patch.Usage.Set && patch.Usage.Value == nil {
				promoted = nil
				delete(merged, "usage")
			}
			encodedMetadata, encodeErr := encodeJSONObjectArg(merged)
			if encodeErr != nil {
				return nil, invalidInputError("update message", encodeErr.Error())
			}
			metadataPlaceholder := b.add(encodedMetadata)
			sets = append(sets, "metadata = "+metadataPlaceholder+"::jsonb")
			if promoted != nil {
				encodedUsage, usageErr := encodeJSONObjectArg(promoted)
				if usageErr != nil {
					return nil, invalidInputError("update message", usageErr.Error())
				}
				usagePlaceholder := b.add(encodedUsage)
				sets = append(sets, "usage = "+usagePlaceholder+"::jsonb")
			} else if patch.Usage.Set && patch.Usage.Value == nil {
				usagePlaceholder := b.add(nil)
				sets = append(sets, "usage = "+usagePlaceholder+"::jsonb")
			}
		}
	}
	idExpr := b.add(id)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(
		`UPDATE messages SET %s WHERE messages.id = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, messageColumns,
	)
	rec, err := scanMessage(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update message", ctx, err)
	}
	if needsOutbox {
		if err := enqueueMessageUpdateTx(
			ctx, tx, id, *oldSnapshot, snapshotFromMessageRecord(rec),
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update message", ctx, err)
	}
	return rec, nil
}

// UpdateMetadata merges metadataPatch into one visible live message under a
// row lock without advancing updated_at, mirroring MessageModel.updateMetadata.
// A usage object in the patch is promoted into the dedicated usage column and
// removed from the merged metadata.
func (s *MessageStore) UpdateMetadata(
	ctx context.Context,
	id string,
	patch map[string]any,
) (*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update message metadata", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	if patch == nil {
		return nil, invalidInputError("update message metadata", "metadata is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update message metadata transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	selectBuilder := &queryBuilder{}
	selectID := selectBuilder.add(id)
	selectScope := s.messageOwnershipSQL(selectBuilder)
	var rawMetadata []byte
	selectQuery := fmt.Sprintf(
		`SELECT metadata FROM messages WHERE messages.id = %s AND %s FOR UPDATE`,
		selectID, selectScope,
	)
	err = tx.QueryRowContext(ctx, selectQuery, selectBuilder.args...).Scan(&rawMetadata)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lock message metadata", ctx, err)
	}
	existingMetadata, err := decodeJSONObject(rawMetadata)
	if err != nil {
		return nil, mapDBError("decode message metadata", ctx, err)
	}
	merged, promoted := core.MergeMessageMetadataWithUsage(existingMetadata, patch, nil)
	encodedMetadata, err := encodeJSONObjectArg(merged)
	if err != nil {
		return nil, invalidInputError("update message metadata", err.Error())
	}

	b := &queryBuilder{}
	sets := make([]string, 0, 2)
	metadataPlaceholder := b.add(encodedMetadata)
	sets = append(sets, "metadata = "+metadataPlaceholder+"::jsonb")
	if promoted != nil {
		encodedUsage, usageErr := encodeJSONObjectArg(promoted)
		if usageErr != nil {
			return nil, invalidInputError("update message metadata", usageErr.Error())
		}
		usagePlaceholder := b.add(encodedUsage)
		sets = append(sets, "usage = "+usagePlaceholder+"::jsonb")
	}
	idExpr := b.add(id)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(
		`UPDATE messages SET %s WHERE messages.id = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, messageColumns,
	)
	rec, err := scanMessage(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update message metadata", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update message metadata", ctx, err)
	}
	return rec, nil
}
