package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"strings"
)

// Create inserts one workspace topic comment idempotently on
// (topic_id, author_user_id, client_id), mirroring
// TopicCommentModel.createWithMentions:
//
//   - the parent topic must be live, visible and non-visitor in caller scope
//     and is locked FOR UPDATE; comments are workspace-only;
//   - an optional parent comment must be a top-level comment in the same topic
//     (single-level threading) and a reply cannot carry a message anchor;
//   - an optional message anchor must belong to the same topic and is
//     snapshotted into anchor_preview;
//   - candidate mention ids are validated against active workspace members
//     (self excluded) and stored in topic_comment_mentions.
//
// A retry hitting the unique idempotency key returns the existing row with
// IsDuplicate=true and no mention additions.
func (s *TopicCommentStore) Create(
	ctx context.Context,
	raw CreateTopicCommentInput,
) (CreateTopicCommentResult, error) {
	if err := s.ready("create topic comment"); err != nil {
		return CreateTopicCommentResult{}, err
	}
	if err := contextError("create topic comment", ctx); err != nil {
		return CreateTopicCommentResult{}, err
	}
	input, err := validateTopicCommentInput("create topic comment", raw)
	if err != nil {
		return CreateTopicCommentResult{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreateTopicCommentResult{}, mapDBError("begin create topic comment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Lock the parent topic row so concurrent creates serialize with topic
	// visibility/workspace mutations.
	topicBuilder := &queryBuilder{}
	topicExpr := topicBuilder.add(input.TopicID)
	topicScope := topicBuilder.topicOwnershipSQL(s.userID, s.workspaceID, false)
	var lockedTopicID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT topics.id FROM topics WHERE topics.id = %s AND %s LIMIT 1 FOR UPDATE`,
		topicExpr, topicScope,
	), topicBuilder.args...).Scan(&lockedTopicID)
	if errors.Is(err, sql.ErrNoRows) {
		return CreateTopicCommentResult{}, topicNotFoundStoreError("create topic comment")
	}
	if err != nil {
		return CreateTopicCommentResult{}, mapDBError("create topic comment lock topic", ctx, err)
	}

	// Validate the reply target before the message anchor.
	if input.ParentCommentID != nil {
		parentBuilder := &queryBuilder{}
		parentIDExpr := parentBuilder.add(*input.ParentCommentID)
		wsExpr := parentBuilder.add(s.workspaceID)
		var (
			parentID          string
			parentParentID    sql.NullString
			parentTopicID     string
			parentWorkspaceID string
		)
		err = tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT topic_comments.id, topic_comments.parent_comment_id,
				topic_comments.topic_id, topic_comments.workspace_id
			FROM topic_comments
			WHERE topic_comments.id = %s AND topic_comments.workspace_id = %s
			LIMIT 1 FOR KEY SHARE`, parentIDExpr, wsExpr), parentBuilder.args...,
		).Scan(&parentID, &parentParentID, &parentTopicID, &parentWorkspaceID)
		if errors.Is(err, sql.ErrNoRows) {
			return CreateTopicCommentResult{}, referenceError("create topic comment", "parent comment not found in the topic")
		}
		if err != nil {
			return CreateTopicCommentResult{}, mapDBError("create topic comment lookup parent", ctx, err)
		}
		if parentTopicID != input.TopicID || parentWorkspaceID != s.workspaceID {
			return CreateTopicCommentResult{}, referenceError("create topic comment", "parent comment not found in the topic")
		}
		if parentParentID.Valid {
			return CreateTopicCommentResult{}, invalidInputError("create topic comment", "replies can only target a top-level comment")
		}
	}

	// Snapshot an anchored message's preview when messageId is provided.
	var anchorPreview map[string]any
	if input.MessageID != nil {
		messageBuilder := &queryBuilder{}
		messageIDExpr := messageBuilder.add(*input.MessageID)
		var (
			messageTopicID string
			messageContent sql.NullString
			messageRole    sql.NullString
		)
		err = tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT messages.topic_id, messages.content, messages.role
			FROM messages
			WHERE messages.id = %s AND messages.is_deleted IS NOT TRUE
			LIMIT 1`, messageIDExpr), messageBuilder.args...,
		).Scan(&messageTopicID, &messageContent, &messageRole)
		if errors.Is(err, sql.ErrNoRows) {
			return CreateTopicCommentResult{}, referenceError("create topic comment", "message does not belong to the topic")
		}
		if err != nil {
			return CreateTopicCommentResult{}, mapDBError("create topic comment lookup message", ctx, err)
		}
		if messageTopicID != input.TopicID {
			return CreateTopicCommentResult{}, referenceError("create topic comment", "message does not belong to the topic")
		}
		anchorPreview = map[string]any{
			"excerpt": core.BuildTopicCommentAnchorPreviewExcerpt(nullableString(messageContent)),
		}
		if messageRole.Valid {
			anchorPreview["role"] = messageRole.String
		}
	}

	mentionedUserIDs, err := s.filterMentionedUserIDs(ctx, tx, "create topic comment", input.MentionedUserIDs)
	if err != nil {
		return CreateTopicCommentResult{}, err
	}

	commentID, err := newTopicCommentID()
	if err != nil {
		return CreateTopicCommentResult{}, fmt.Errorf("conversation/store: create topic comment: generate comment id: %w", err)
	}
	editorArg, err := encodeJSONValueArg(input.EditorData)
	if err != nil {
		return CreateTopicCommentResult{}, invalidInputError("create topic comment", err.Error())
	}
	anchorArg, err := encodeAnchorPreviewArg(anchorPreview)
	if err != nil {
		return CreateTopicCommentResult{}, invalidInputError("create topic comment", err.Error())
	}
	now := s.now()

	insertBuilder := &queryBuilder{}
	idExpr := insertBuilder.add(commentID)
	topicIDExpr := insertBuilder.add(input.TopicID)
	messageIDArg := insertBuilder.add(nullableStringArg(input.MessageID))
	parentIDArg := insertBuilder.add(nullableStringArg(input.ParentCommentID))
	authorArg := insertBuilder.add(s.userID)
	wsExpr := insertBuilder.add(s.workspaceID)
	contentArg := insertBuilder.add(input.Content)
	editorArgExpr := insertBuilder.add(editorArg)
	clientIDArg := insertBuilder.add(input.ClientID)
	anchorArgExpr := insertBuilder.add(anchorArg)
	nowExpr := insertBuilder.add(now)

	insertQuery := fmt.Sprintf(`
		INSERT INTO topic_comments (
			id, topic_id, message_id, parent_comment_id, author_user_id,
			workspace_id, content, editor_data, client_id, anchor_preview,
			created_at, updated_at
		) VALUES (
			%s, %s, %s, %s, %s,
			%s, %s, %s::jsonb, %s, %s::jsonb,
			%s, %s
		)
		ON CONFLICT (topic_id, author_user_id, client_id) DO NOTHING
		RETURNING %s`,
		idExpr, topicIDExpr, messageIDArg, parentIDArg, authorArg,
		wsExpr, contentArg, editorArgExpr, clientIDArg, anchorArgExpr,
		nowExpr, nowExpr, topicCommentColumns,
	)
	rec, err := scanTopicComment(tx.QueryRowContext(ctx, insertQuery, insertBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		// Idempotent retry: return the existing row unchanged.
		selectBuilder := &queryBuilder{}
		existingTopic := selectBuilder.add(input.TopicID)
		existingWS := selectBuilder.add(s.workspaceID)
		existingClient := selectBuilder.add(input.ClientID)
		existingAuthor := selectBuilder.add(s.userID)
		rec, err = scanTopicComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM topic_comments
			WHERE topic_id = %s AND workspace_id = %s AND client_id = %s AND author_user_id = %s
			LIMIT 1`, topicCommentColumns, existingTopic, existingWS, existingClient, existingAuthor),
			selectBuilder.args...))
		if errors.Is(err, sql.ErrNoRows) {
			return CreateTopicCommentResult{}, conflictError("create topic comment", "idempotent row disappeared during conflict")
		}
		if err != nil {
			return CreateTopicCommentResult{}, mapDBError("create topic comment lookup duplicate", ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return CreateTopicCommentResult{}, mapDBError("commit create topic comment duplicate", ctx, err)
		}
		return CreateTopicCommentResult{Comment: rec, IsDuplicate: true}, nil
	}
	if err != nil {
		return CreateTopicCommentResult{}, mapDBError("create topic comment insert", ctx, err)
	}

	for _, mentionedUserID := range mentionedUserIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO topic_comment_mentions (comment_id, mentioned_user_id, workspace_id, created_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (comment_id, mentioned_user_id) DO NOTHING`,
			rec.ID, mentionedUserID, s.workspaceID, now,
		); err != nil {
			return CreateTopicCommentResult{}, mapDBError("create topic comment insert mention", ctx, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return CreateTopicCommentResult{}, mapDBError("commit create topic comment", ctx, err)
	}
	return CreateTopicCommentResult{
		Comment:             rec,
		AddedMentionUserIDs: mentionedUserIDs,
	}, nil
}

// FindByID returns one comment in caller workspace/topic scope, or (nil, nil)
// when missing, outside scope or hidden by the moderated-row read predicate.
func (s *TopicCommentStore) FindByID(
	ctx context.Context,
	id string,
	opts TopicCommentReadOptions,
) (*TopicCommentRecord, error) {
	if err := s.ready("find topic comment"); err != nil {
		return nil, err
	}
	if err := contextError("find topic comment", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	wsExpr := b.add(s.workspaceID)
	conditions := []string{
		fmt.Sprintf("topic_comments.id = %s", idExpr),
		fmt.Sprintf("topic_comments.workspace_id = %s", wsExpr),
		s.topicFenceSQL(b),
	}
	if condition := s.moderatedReadConditionSQL(b, opts.IncludeAllModerated); condition != "" {
		conditions = append(conditions, condition)
	}
	rec, err := scanTopicComment(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topic_comments WHERE %s LIMIT 1`,
		topicCommentColumns, strings.Join(conditions, " AND "),
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find topic comment", ctx, err)
	}
	return rec, nil
}

// Update applies patch to an active comment authored by the caller, advancing
// updated_at and maintaining mention rows when MentionedUserIDs is set.
// Edits are strictly author-only; tombstones and moderated rows are frozen.
// Returns (nil, nil) when no owned active comment matched.
func (s *TopicCommentStore) Update(
	ctx context.Context,
	id string,
	patch UpdateTopicCommentInput,
) (*UpdateTopicCommentResult, error) {
	if err := s.ready("update topic comment"); err != nil {
		return nil, err
	}
	if err := contextError("update topic comment", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}

	if patch.Content.Set {
		normalized, ok := core.NormalizeTopicCommentContent(patch.Content.Value)
		if !ok {
			return nil, invalidInputError("update topic comment", "content is required and must be at most 10000 characters")
		}
		patch.Content = SetOptional(normalized)
	}
	if patch.EditorData.Set && !core.ValidateTopicCommentEditorData(patch.EditorData.Value) {
		return nil, invalidInputError("update topic comment", "editorData must not exceed 128 KiB")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update topic comment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	b := &queryBuilder{}
	sets := make([]string, 0, 3)
	if patch.Content.Set {
		sets = append(sets, "content = "+b.add(patch.Content.Value))
	}
	if patch.EditorData.Set {
		encoded, encodeErr := encodeJSONValueArg(patch.EditorData.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update topic comment", encodeErr.Error())
		}
		sets = append(sets, "editor_data = "+b.add(encoded)+"::jsonb")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	idExpr := b.add(id)
	wsExpr := b.add(s.workspaceID)
	authorExpr := b.add(s.userID)
	conditions := []string{
		fmt.Sprintf("topic_comments.id = %s", idExpr),
		fmt.Sprintf("topic_comments.workspace_id = %s", wsExpr),
		fmt.Sprintf("topic_comments.author_user_id = %s", authorExpr),
		"topic_comments.deleted_at IS NULL",
		"topic_comments.moderated_at IS NULL",
		s.topicFenceSQL(b),
	}
	rec, err := scanTopicComment(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE topic_comments SET %s WHERE %s RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), topicCommentColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update topic comment", ctx, err)
	}

	addedMentionUserIDs, err := s.syncCommentMentions(ctx, tx, rec.ID, patch.MentionedUserIDs, "update topic comment")
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update topic comment", ctx, err)
	}
	return &UpdateTopicCommentResult{Comment: rec, AddedMentionUserIDs: addedMentionUserIDs}, nil
}

func (s *TopicCommentStore) syncCommentMentions(
	ctx context.Context,
	tx dbTX,
	commentID string,
	patch Optional[[]string],
	op string,
) ([]string, error) {
	if !patch.Set {
		return nil, nil
	}
	next, err := s.filterMentionedUserIDs(ctx, tx, op, patch.Value)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT mentioned_user_id FROM topic_comment_mentions WHERE comment_id = $1`, commentID)
	if err != nil {
		return nil, mapDBError(op+" load mentions", ctx, err)
	}
	existing := make(map[string]struct{})
	for rows.Next() {
		var userID string
		if scanErr := rows.Scan(&userID); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError(op+" scan mentions", ctx, scanErr)
		}
		existing[userID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError(op+" iterate mentions", ctx, err)
	}
	_ = rows.Close()

	nextSet := make(map[string]struct{}, len(next))
	for _, userID := range next {
		nextSet[userID] = struct{}{}
	}
	added := make([]string, 0, len(next))
	for _, userID := range next {
		if _, ok := existing[userID]; !ok {
			added = append(added, userID)
		}
	}
	removed := make([]string, 0, len(existing))
	for userID := range existing {
		if _, ok := nextSet[userID]; !ok {
			removed = append(removed, userID)
		}
	}
	now := s.now()
	for _, userID := range added {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO topic_comment_mentions (comment_id, mentioned_user_id, workspace_id, created_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (comment_id, mentioned_user_id) DO NOTHING`,
			commentID, userID, s.workspaceID, now,
		); err != nil {
			return nil, mapDBError(op+" insert mention", ctx, err)
		}
	}
	if len(removed) > 0 {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM topic_comment_mentions
			WHERE comment_id = $1 AND workspace_id = $2 AND mentioned_user_id = ANY($3::text[])`,
			commentID, s.workspaceID, removed,
		); err != nil {
			return nil, mapDBError(op+" delete mentions", ctx, err)
		}
	}
	return added, nil
}

// Delete removes one active comment authored by the caller, mirroring the
// baseline hybrid delete:
//
//   - a comment with structural replies is tombstoned in place (content and
//     editorData blanked, mentions dropped, deleted_at stamped) so replies
//     survive under a placeholder ("soft");
//   - a reply-less comment is hard-deleted; when it was the last reply of a
//     tombstoned root, that root is garbage-collected in the same transaction
//     ("hard").
//
// Returns "" when no owned active comment matched (no-op). Structural deletes
// in a thread serialize on the root row lock.
func (s *TopicCommentStore) Delete(ctx context.Context, id string) (string, error) {
	if err := s.ready("delete topic comment"); err != nil {
		return "", err
	}
	if err := contextError("delete topic comment", ctx); err != nil {
		return "", err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", mapDBError("begin delete topic comment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	candidateBuilder := &queryBuilder{}
	candID := candidateBuilder.add(id)
	candWS := candidateBuilder.add(s.workspaceID)
	candAuthor := candidateBuilder.add(s.userID)
	candFence := s.topicFenceSQL(candidateBuilder)
	var (
		candidateID       string
		candidateParentID sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_comments.id, topic_comments.parent_comment_id
		FROM topic_comments
		WHERE topic_comments.id = %s
			AND topic_comments.workspace_id = %s
			AND topic_comments.author_user_id = %s
			AND topic_comments.moderated_at IS NULL
			AND %s
		LIMIT 1`, candID, candWS, candAuthor, candFence), candidateBuilder.args...,
	).Scan(&candidateID, &candidateParentID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapDBError("delete topic comment lookup candidate", ctx, err)
	}

	rootID := candidateID
	if candidateParentID.Valid {
		rootID = candidateParentID.String
	}
	rootBuilder := &queryBuilder{}
	rootIDExpr := rootBuilder.add(rootID)
	rootWS := rootBuilder.add(s.workspaceID)
	rootFence := s.topicFenceSQL(rootBuilder)
	var lockedRootID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_comments.id FROM topic_comments
		WHERE topic_comments.id = %s
			AND topic_comments.workspace_id = %s
			AND topic_comments.parent_comment_id IS NULL
			AND %s
		FOR UPDATE`, rootIDExpr, rootWS, rootFence), rootBuilder.args...,
	).Scan(&lockedRootID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapDBError("delete topic comment lock root", ctx, err)
	}

	// Re-check authorization/state after waiting on the root lock.
	checkBuilder := &queryBuilder{}
	checkID := checkBuilder.add(id)
	checkWS := checkBuilder.add(s.workspaceID)
	checkAuthor := checkBuilder.add(s.userID)
	checkFence := s.topicFenceSQL(checkBuilder)
	var (
		checkDeletedAt sql.NullTime
		checkIDOut     string
		checkParentOut sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_comments.deleted_at, topic_comments.id, topic_comments.parent_comment_id
		FROM topic_comments
		WHERE topic_comments.id = %s
			AND topic_comments.workspace_id = %s
			AND topic_comments.author_user_id = %s
			AND topic_comments.moderated_at IS NULL
			AND %s
		LIMIT 1`, checkID, checkWS, checkAuthor, checkFence), checkBuilder.args...,
	).Scan(&checkDeletedAt, &checkIDOut, &checkParentOut)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapDBError("delete topic comment recheck", ctx, err)
	}
	if checkDeletedAt.Valid {
		return "", nil
	}

	var structuralReplies int64
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM topic_comments WHERE parent_comment_id = $1`, id,
	).Scan(&structuralReplies); err != nil {
		return "", mapDBError("delete topic comment count replies", ctx, err)
	}

	if structuralReplies > 0 {
		now := s.now()
		if _, err := tx.ExecContext(ctx, `
			UPDATE topic_comments
			SET content = '', deleted_at = $2, editor_data = NULL, updated_at = $2
			WHERE id = $1 AND workspace_id = $3`,
			id, now, s.workspaceID,
		); err != nil {
			return "", mapDBError("delete topic comment tombstone", ctx, err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM topic_comment_mentions WHERE comment_id = $1`, id,
		); err != nil {
			return "", mapDBError("delete topic comment drop mentions", ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return "", mapDBError("commit soft delete topic comment", ctx, err)
		}
		return "soft", nil
	}

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM topic_comments WHERE id = $1 AND workspace_id = $2`, id, s.workspaceID,
	); err != nil {
		return "", mapDBError("delete topic comment hard delete", ctx, err)
	}

	// Tombstone GC: a soft-deleted root exists only while live replies keep it
	// alive; deleting the last reply collects the root in the same transaction.
	if checkParentOut.Valid {
		parentID := checkParentOut.String
		var parentDeletedAt sql.NullTime
		err := tx.QueryRowContext(ctx, `
			SELECT deleted_at FROM topic_comments
			WHERE id = $1 AND workspace_id = $2 AND parent_comment_id IS NULL
			LIMIT 1`, parentID, s.workspaceID,
		).Scan(&parentDeletedAt)
		if err == nil && parentDeletedAt.Valid {
			var siblings int64
			if err := tx.QueryRowContext(ctx,
				`SELECT count(*) FROM topic_comments WHERE parent_comment_id = $1`, parentID,
			).Scan(&siblings); err != nil {
				return "", mapDBError("delete topic comment count siblings", ctx, err)
			}
			if siblings == 0 {
				if _, err := tx.ExecContext(ctx,
					`DELETE FROM topic_comments WHERE id = $1 AND workspace_id = $2`,
					parentID, s.workspaceID,
				); err != nil {
					return "", mapDBError("delete topic comment collect tombstone", ctx, err)
				}
			}
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", mapDBError("delete topic comment lookup parent", ctx, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return "", mapDBError("commit hard delete topic comment", ctx, err)
	}
	return "hard", nil
}

// ModerateRemove marks another user's active comment as owner-moderated for a
// recoverable 30-day window without changing its content or updated_at. It
// mirrors TopicCommentModel.moderateRemove; authorization (owner/RBAC scope)
// stays a caller concern. Self-authored and already-moderated rows return
// (nil, nil).
func (s *TopicCommentStore) ModerateRemove(ctx context.Context, id string) (*TopicCommentRecord, error) {
	if err := s.ready("moderate remove topic comment"); err != nil {
		return nil, err
	}
	if err := contextError("moderate remove topic comment", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	now := s.now()
	expiresAt := now.Add(TopicCommentModerationRecovery)

	b := &queryBuilder{}
	nowExpr := b.add(now)
	callerExpr := b.add(s.userID)
	expiresExpr := b.add(expiresAt)
	idExpr := b.add(id)
	wsExpr := b.add(s.workspaceID)
	authorExpr := b.add(s.userID)
	fence := s.topicFenceSQL(b)
	rec, err := scanTopicComment(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE topic_comments
		SET moderated_at = %s, moderated_by_user_id = %s, moderation_expires_at = %s
		WHERE topic_comments.id = %s
			AND topic_comments.workspace_id = %s
			AND topic_comments.deleted_at IS NULL
			AND topic_comments.moderated_at IS NULL
			AND (topic_comments.author_user_id IS NULL OR topic_comments.author_user_id <> %s)
			AND %s
		RETURNING %s`, nowExpr, callerExpr, expiresExpr, idExpr, wsExpr, authorExpr, fence, topicCommentColumns),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("moderate remove topic comment", ctx, err)
	}
	return rec, nil
}

// RestoreModerated restores one moderated comment within its recovery window.
// Without the baseline RBAC restore permission, only the recorded moderator may
// restore it. Returns ErrModerationExpired when the window has lapsed.
func (s *TopicCommentStore) RestoreModerated(ctx context.Context, id string) (*TopicCommentRecord, error) {
	if err := s.ready("restore topic comment"); err != nil {
		return nil, err
	}
	if err := contextError("restore topic comment", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	now := s.now()

	b := &queryBuilder{}
	nowExpr := b.add(now)
	idExpr := b.add(id)
	wsExpr := b.add(s.workspaceID)
	moderatorExpr := b.add(s.userID)
	fence := s.topicFenceSQL(b)
	rec, err := scanTopicComment(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE topic_comments
		SET moderated_at = NULL, moderated_by_user_id = NULL, moderation_expires_at = NULL
		WHERE topic_comments.id = %s
			AND topic_comments.workspace_id = %s
			AND topic_comments.moderated_at IS NOT NULL
			AND topic_comments.moderation_expires_at > %s
			AND topic_comments.deleted_at IS NULL
			AND topic_comments.moderated_by_user_id = %s
			AND %s
		RETURNING %s`, idExpr, wsExpr, nowExpr, moderatorExpr, fence, topicCommentColumns),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		checkBuilder := &queryBuilder{}
		checkID := checkBuilder.add(id)
		checkWS := checkBuilder.add(s.workspaceID)
		checkModerator := checkBuilder.add(s.userID)
		checkFence := s.topicFenceSQL(checkBuilder)
		var expiresAt sql.NullTime
		checkErr := s.db.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT topic_comments.moderation_expires_at FROM topic_comments
			WHERE topic_comments.id = %s
				AND topic_comments.workspace_id = %s
				AND topic_comments.moderated_at IS NOT NULL
				AND topic_comments.deleted_at IS NULL
				AND topic_comments.moderated_by_user_id = %s
				AND %s
			LIMIT 1`, checkID, checkWS, checkModerator, checkFence), checkBuilder.args...,
		).Scan(&expiresAt)
		if checkErr == nil && expiresAt.Valid && !expiresAt.Time.After(now) {
			return nil, moderationExpiredStoreError("restore topic comment")
		}
		if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
			return nil, mapDBError("restore topic comment check window", ctx, checkErr)
		}
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("restore topic comment", ctx, err)
	}
	return rec, nil
}

// ListMentions returns the stored mention rows for a comment, ordered by
// creation time. Used by tests and future notification/read surfaces.
func (s *TopicCommentStore) ListMentions(ctx context.Context, commentID string) ([]*TopicCommentMentionRecord, error) {
	if err := s.ready("list topic comment mentions"); err != nil {
		return nil, err
	}
	if err := contextError("list topic comment mentions", ctx); err != nil {
		return nil, err
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, comment_id, mentioned_user_id, workspace_id, created_at
		FROM topic_comment_mentions
		WHERE comment_id = $1 AND workspace_id = $2
		ORDER BY created_at ASC, mentioned_user_id ASC`, commentID, s.workspaceID)
	if err != nil {
		return nil, mapDBError("list topic comment mentions", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	var mentions []*TopicCommentMentionRecord
	for rows.Next() {
		mention, scanErr := scanTopicCommentMention(rows)
		if scanErr != nil {
			return nil, mapDBError("scan topic comment mention", ctx, scanErr)
		}
		mentions = append(mentions, mention)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic comment mentions", ctx, err)
	}
	return mentions, nil
}
