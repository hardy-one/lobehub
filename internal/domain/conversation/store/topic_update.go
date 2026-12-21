package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// Update applies patch to the visible live topic and returns the new row, or
// (nil, nil) when no visible row matched. updated_at is always advanced to the
// store clock, including for an empty patch, matching TopicModel.update.
//
// Session/agent/group references that stay set after the patch are validated
// against the caller's scope. Metadata is replaced (not merged) like
// TopicModel.update; use UpdateMetadata for the merge-under-lock path.
func (s *TopicStore) Update(
	ctx context.Context,
	id string,
	patch TopicUpdate,
) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update topic", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	if patch.Status.Set {
		if err := validateStatus("update topic", patch.Status.Value); err != nil {
			return nil, err
		}
	}
	if patch.Visibility.Set {
		if err := validateVisibility("update topic", patch.Visibility.Value); err != nil {
			return nil, err
		}
	}

	b := &queryBuilder{}
	sets := make([]string, 0, 28)
	addSet := func(column string, value any) {
		sets = append(sets, fmt.Sprintf("%s = %s", column, b.add(value)))
	}

	if patch.Title.Set {
		addSet("title", nullableStringArg(patch.Title.Value))
	}
	if patch.Favorite.Set {
		addSet("favorite", nullableBoolArg(patch.Favorite.Value))
	}
	if patch.SessionID.Set {
		addSet("session_id", nullableStringArg(patch.SessionID.Value))
	}
	if patch.Content.Set {
		addSet("content", nullableStringArg(patch.Content.Value))
	}
	if patch.EditorData.Set {
		encoded, err := encodeJSONValueArg(patch.EditorData.Value)
		if err != nil {
			return nil, invalidInputError("update topic", err.Error())
		}
		placeholder := b.add(encoded)
		sets = append(sets, placeholder+"::jsonb")
		// Rewrite the entry with the column name (addSet cannot express a
		// cast). The placeholder is already appended exactly once.
		sets[len(sets)-1] = "editor_data = " + sets[len(sets)-1]
	}
	if patch.AgentID.Set {
		addSet("agent_id", nullableStringArg(patch.AgentID.Value))
	}
	if patch.GroupID.Set {
		addSet("group_id", nullableStringArg(patch.GroupID.Value))
	}
	if patch.ProjectID.Set {
		addSet("project_id", nullableStringArg(patch.ProjectID.Value))
	}
	if patch.ProjectWorkingDirectoryID.Set {
		placeholder := b.add(nullableStringArg(patch.ProjectWorkingDirectoryID.Value))
		sets = append(sets, "project_working_directory_id = "+placeholder+"::text::uuid")
	}
	if patch.ClientID.Set {
		addSet("client_id", nullableStringArg(patch.ClientID.Value))
	}
	if patch.Description.Set {
		addSet("description", nullableStringArg(patch.Description.Value))
	}
	if patch.HistorySummary.Set {
		addSet("history_summary", nullableStringArg(patch.HistorySummary.Value))
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONObjectArg(patch.Metadata.Value)
		if err != nil {
			return nil, invalidInputError("update topic", err.Error())
		}
		placeholder := b.add(encoded)
		sets = append(sets, "metadata = "+placeholder+"::jsonb")
	}
	if patch.Trigger.Set {
		addSet("trigger", nullableStringArg(patch.Trigger.Value))
	}
	if patch.Mode.Set {
		addSet("mode", nullableStringArg(patch.Mode.Value))
	}
	if patch.Status.Set {
		addSet("status", nullableStringArg(patch.Status.Value))
	}
	if patch.CompletedAt.Set {
		addSet("completed_at", nullableTimeArg(patch.CompletedAt.Value))
	}
	if patch.TotalCost.Set {
		addSet("total_cost", nullableFloatArg(patch.TotalCost.Value))
	}
	if patch.TotalInputTokens.Set {
		addSet("total_input_tokens", nullableIntArg(patch.TotalInputTokens.Value))
	}
	if patch.TotalOutputTokens.Set {
		addSet("total_output_tokens", nullableIntArg(patch.TotalOutputTokens.Value))
	}
	if patch.TotalTokens.Set {
		addSet("total_tokens", nullableIntArg(patch.TotalTokens.Value))
	}
	if patch.Cost.Set {
		encoded, err := encodeJSONObjectArg(patch.Cost.Value)
		if err != nil {
			return nil, invalidInputError("update topic", err.Error())
		}
		placeholder := b.add(encoded)
		sets = append(sets, "cost = "+placeholder+"::jsonb")
	}
	if patch.Usage.Set {
		encoded, err := encodeJSONObjectArg(patch.Usage.Value)
		if err != nil {
			return nil, invalidInputError("update topic", err.Error())
		}
		placeholder := b.add(encoded)
		sets = append(sets, "usage = "+placeholder+"::jsonb")
	}
	if patch.Model.Set {
		addSet("model", nullableStringArg(patch.Model.Value))
	}
	if patch.Provider.Set {
		addSet("provider", nullableStringArg(patch.Provider.Value))
	}
	if patch.SenderID.Set {
		addSet("sender_id", nullableStringArg(patch.SenderID.Value))
	}
	if patch.Visibility.Set {
		addSet("visibility", nullableStringArg(patch.Visibility.Value))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	idExpr := b.add(id)
	scope := s.ownershipSQL(b)
	query := fmt.Sprintf(`UPDATE topics SET %s WHERE id = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, topicColumns)

	var refs topicReferences
	if patch.SessionID.Set {
		refs.SessionID = patch.SessionID.Value
	}
	if patch.AgentID.Set {
		refs.AgentID = patch.AgentID.Value
	}
	if patch.GroupID.Set {
		refs.GroupID = patch.GroupID.Value
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if refs.SessionID != nil || refs.AgentID != nil || refs.GroupID != nil {
		if err := s.validateReferences(ctx, tx, "update topic", refs); err != nil {
			return nil, err
		}
	}
	needsOutbox := patch.Title.Set || patch.SessionID.Set || patch.Content.Set ||
		patch.AgentID.Set || patch.GroupID.Set || patch.Description.Set || patch.Status.Set
	var oldSnapshot *ftsoutbox.TopicSnapshot
	if needsOutbox {
		oldSnapshot, err = s.loadTopicFtsSnapshotTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if oldSnapshot == nil {
			return nil, nil
		}
	}
	rec, err := scanTopic(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update topic", ctx, err)
	}
	if needsOutbox {
		if err := enqueueTopicUpdateTx(
			ctx, tx, id, *oldSnapshot, snapshotFromTopicRecord(rec),
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update topic", ctx, err)
	}
	return rec, nil
}

// UpdateMetadata merges patch into the visible topic's metadata under a row
// lock (SELECT ... FOR UPDATE), preserving unrelated existing keys and merging
// a nested onboardingSession object, mirroring TopicModel.updateMetadata.
//
// Like the baseline method it does not advance updated_at, and it returns
// (nil, nil) when no visible live row exists. The baseline's server-owned
// ownedWorktrees/lastSettledOperationId preservation and reasoning-config
// rewrite are not implemented; see README gaps.
func (s *TopicStore) UpdateMetadata(
	ctx context.Context,
	id string,
	patch map[string]any,
) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update topic metadata", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update topic metadata transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	selectBuilder := &queryBuilder{}
	selectID := selectBuilder.add(id)
	selectScope := s.ownershipSQL(selectBuilder)
	var existingRaw []byte
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT metadata FROM topics WHERE id = %s AND %s FOR UPDATE`,
		selectID, selectScope,
	), selectBuilder.args...).Scan(&existingRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lock topic metadata", ctx, err)
	}
	existing, err := decodeJSONObject(existingRaw)
	if err != nil {
		return nil, mapDBError("decode topic metadata", ctx, err)
	}
	merged := core.MergeTopicMetadata(existing, patch)
	encoded, err := encodeJSONObjectArg(merged)
	if err != nil {
		return nil, invalidInputError("update topic metadata", err.Error())
	}

	updateBuilder := &queryBuilder{}
	metadataExpr := updateBuilder.add(encoded)
	updateID := updateBuilder.add(id)
	updateScope := s.ownershipSQL(updateBuilder)
	rec, err := scanTopic(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE topics SET metadata = %s::jsonb WHERE id = %s AND %s RETURNING %s`,
		metadataExpr, updateID, updateScope, topicColumns,
	), updateBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update topic metadata", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update topic metadata", ctx, err)
	}
	return rec, nil
}

// MarkRead clears an unread topic to active and advances updated_at, guarded
// on status = 'unread' like TopicModel.markRead. Returns (nil, nil) when the
// topic is not visible or is no longer unread.
func (s *TopicStore) MarkRead(ctx context.Context, id string) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("mark topic read", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin mark topic read transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	updatedAt := b.add(s.now())
	idExpr := b.add(id)
	scope := s.ownershipSQL(b)
	rec, err := scanTopic(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE topics SET status = 'active', updated_at = %s
		 WHERE id = %s AND status = 'unread' AND %s RETURNING %s`,
		updatedAt, idExpr, scope, topicColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("mark topic read", ctx, err)
	}
	if err := enqueueTopicIDsTx(
		ctx, tx, []string{rec.ID}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit mark topic read", ctx, err)
	}
	return rec, nil
}
