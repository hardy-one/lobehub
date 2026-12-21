package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *TopicCommentStore) moderateRemoveTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	id string,
) (*TopicCommentRecord, error) {
	stamp := s.now()
	expiresAt := stamp.Add(TopicCommentModerationRecovery)

	b := &queryBuilder{}
	nowExpr := b.add(stamp)
	callerExpr := b.add(s.userID)
	expiresExpr := b.add(expiresAt)
	idExpr := b.add(id)
	wsExpr := b.add(s.workspaceID)
	authorExpr := b.add(s.userID)
	fence := s.topicFenceSQL(b)
	rec, err := scanTopicComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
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
		return nil, mapDBError(op, ctx, err)
	}
	meta := map[string]any{
		"topicId": rec.TopicID,
		"role":    "topicComment",
	}
	if rec.ParentCommentID != nil {
		meta["parentCommentId"] = *rec.ParentCommentID
	}
	if rec.MessageID != nil {
		meta["messageId"] = *rec.MessageID
	}
	content := rec.Content
	entry := trashEntry{
		ResourceType: core.TrashResourceTypeTopicComment,
		ResourceID:   rec.ID,
		Title:        core.TrashTitle(&content, core.TrashMessageTitleLength),
		Meta:         meta,
	}
	if _, err := registerTrashRootTx(
		ctx, tx, op, s.userID, s.workspaceID, entry, stamp,
	); err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *TopicCommentStore) restoreModeratedTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	id string,
	allowAnyModerator bool,
) (*TopicCommentRecord, error) {
	now := s.now()
	b := &queryBuilder{}
	nowExpr := b.add(now)
	idExpr := b.add(id)
	wsExpr := b.add(s.workspaceID)
	moderatorCondition := ""
	if !allowAnyModerator {
		moderatorExpr := b.add(s.userID)
		moderatorCondition = fmt.Sprintf("AND topic_comments.moderated_by_user_id = %s", moderatorExpr)
	}
	fence := s.topicFenceSQL(b)
	rec, err := scanTopicComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE topic_comments
		SET moderated_at = NULL, moderated_by_user_id = NULL, moderation_expires_at = NULL
		WHERE topic_comments.id = %s
			AND topic_comments.workspace_id = %s
			AND topic_comments.moderated_at IS NOT NULL
			AND topic_comments.moderation_expires_at > %s
			AND topic_comments.deleted_at IS NULL
			%s
			AND %s
		RETURNING %s`, idExpr, wsExpr, nowExpr, moderatorCondition, fence, topicCommentColumns),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		checkBuilder := &queryBuilder{}
		checkID := checkBuilder.add(id)
		checkWS := checkBuilder.add(s.workspaceID)
		checkModerator := ""
		if !allowAnyModerator {
			checkModerator = fmt.Sprintf(
				"AND topic_comments.moderated_by_user_id = %s", checkBuilder.add(s.userID),
			)
		}
		checkFence := s.topicFenceSQL(checkBuilder)
		var expiresAt sql.NullTime
		checkErr := tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT topic_comments.moderation_expires_at FROM topic_comments
			WHERE topic_comments.id = %s
				AND topic_comments.workspace_id = %s
				AND topic_comments.moderated_at IS NOT NULL
				AND topic_comments.deleted_at IS NULL
				%s
				AND %s
			LIMIT 1`, checkID, checkWS, checkModerator, checkFence), checkBuilder.args...,
		).Scan(&expiresAt)
		if checkErr == nil && expiresAt.Valid && !expiresAt.Time.After(now) {
			return nil, moderationExpiredStoreError(op)
		}
		if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
			return nil, mapDBError(op+" check window", ctx, checkErr)
		}
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeTopicComment, []string{rec.ID},
	); err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *TopicCommentStore) purgeModeratedTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	b := &queryBuilder{}
	var (
		deletedAt   sql.NullTime
		moderatedAt sql.NullTime
	)
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT deleted_at, moderated_at FROM topic_comments
		WHERE id = %s AND workspace_id = %s
		FOR UPDATE`, b.add(id), b.add(s.workspaceID)),
		b.args...).Scan(&deletedAt, &moderatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return mapDBError(op+" load comment", ctx, err)
	}
	if !deletedAt.Valid && !moderatedAt.Valid {
		// A live comment referenced by a stale registry row must survive.
		return nil
	}
	replyBuilder := &queryBuilder{}
	var replyCount int64
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM topic_comments WHERE parent_comment_id = %s`,
		replyBuilder.add(id),
	), replyBuilder.args...).Scan(&replyCount); err != nil {
		return mapDBError(op+" count replies", ctx, err)
	}
	if replyCount > 0 {
		return trashPurgeBlockedStoreError(op, "moderated topic comment still has replies")
	}
	deleteBuilder := &queryBuilder{}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM topic_comments WHERE id = %s AND workspace_id = %s`,
		deleteBuilder.add(id), deleteBuilder.add(s.workspaceID),
	), deleteBuilder.args...); err != nil {
		return mapDBError(op+" delete comment", ctx, err)
	}
	return nil
}
