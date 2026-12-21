package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// threadReferences is the minimal association set validated for thread writes.
type threadReferences struct {
	TopicID         *string
	SourceMessageID *string
	ParentThreadID  *string
	AgentID         *string
	GroupID         *string
}

// threadBaseScopeSQL is buildWorkspaceWhere applied to public.threads
// (user/workspace scope plus is_deleted IS NOT TRUE; threads carry no
// visibility column).
func (b *queryBuilder) threadBaseScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("threads", userID, workspaceID, false, true, false)
}

// threadOwnershipSQL mirrors ThreadModel.ownership plus the creator-facing
// topic fence the baseline router enforces with assertCanViewTopicTargets:
// the thread must be live in caller scope and its parent topic must exist,
// be live and be visible in caller scope (excluding agent-share visitor topics
// unless opted in).
func (s *ThreadStore) threadOwnershipSQL(b *queryBuilder) string {
	base := b.threadBaseScopeSQL(s.userID, s.workspaceID)
	topicScope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	fence := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM topics WHERE topics.id = threads.topic_id AND %s)",
		topicScope,
	)
	return "(" + base + " AND " + fence + ")"
}

// threadMineSQL mirrors ThreadModel.mine: ownership narrowed to threads created
// by the caller. Used by DeleteAll so a workspace sweep never deletes teammates'
// threads.
func (s *ThreadStore) threadMineSQL(b *queryBuilder) string {
	return fmt.Sprintf("(%s AND threads.user_id = %s)", s.threadOwnershipSQL(b), b.add(s.userID))
}

func normalizeThreadRef(value *string) *string {
	if value == nil {
		return nil
	}
	if normalizeCreateReference(value) == nil {
		return nil
	}
	copied := *value
	return &copied
}

// validateThreadReferences verifies that every referenced topic, source
// message, parent thread, agent and group exists in the caller's scope.
func (s *ThreadStore) validateThreadReferences(
	ctx context.Context,
	q dbTX,
	op string,
	refs threadReferences,
) error {
	check := func(label string, id *string, build func(b *queryBuilder, idExpr string) string) error {
		if id == nil {
			return nil
		}
		b := &queryBuilder{}
		idExpr := b.add(*id)
		var found int
		err := q.QueryRowContext(ctx, build(b, idExpr), b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return referenceError(op, label+" reference is missing or outside scope")
		}
		if err != nil {
			return mapDBError(op+" validate "+label+" reference", ctx, err)
		}
		return nil
	}

	if err := check("topic", refs.TopicID, func(b *queryBuilder, idExpr string) string {
		scope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
		return fmt.Sprintf(`SELECT 1 FROM topics WHERE topics.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("source message", refs.SourceMessageID, func(b *queryBuilder, idExpr string) string {
		messageStore := &MessageStore{
			userID:              s.userID,
			workspaceID:         s.workspaceID,
			includeShareVisitor: s.includeShareVisitor,
		}
		scope := messageStore.messageOwnershipSQL(b)
		return fmt.Sprintf(`SELECT 1 FROM messages WHERE messages.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("parent thread", refs.ParentThreadID, func(b *queryBuilder, idExpr string) string {
		scope := s.threadOwnershipSQL(b)
		return fmt.Sprintf(`SELECT 1 FROM threads WHERE threads.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("agent", refs.AgentID, func(b *queryBuilder, idExpr string) string {
		scope := b.workspaceScopeQualified("agents", s.userID, s.workspaceID, true, true, false)
		return fmt.Sprintf(`SELECT 1 FROM agents WHERE agents.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("group", refs.GroupID, func(b *queryBuilder, idExpr string) string {
		scope := b.workspaceScopeQualified("chat_groups", s.userID, s.workspaceID, true, true, false)
		return fmt.Sprintf(`SELECT 1 FROM chat_groups WHERE chat_groups.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	return nil
}
