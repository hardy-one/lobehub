package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// messageReferences is the minimal association set validated for message
// writes. References must exist inside the caller's scope so cross-tenant
// rows cannot be attached even through direct store use.
type messageReferences struct {
	TopicID        *string
	SessionID      *string
	AgentID        *string
	GroupID        *string
	ThreadID       *string
	ParentID       *string
	QuotaID        *string
	MessageGroupID *string
}

// workspaceScopeQualified renders buildWorkspaceWhere for a table with
// user_id/workspace_id columns. Optional visibility and recycle-bin columns
// match the baseline tables this context touches:
//
//   - topics/agents/chat_groups carry visibility and soft-delete columns;
//   - threads carry soft-delete columns without visibility;
//   - messages carry soft-delete columns without visibility;
//   - sessions/agents_to_sessions/message_groups/message_plugins carry neither.
func (b *queryBuilder) workspaceScopeQualified(
	table string,
	userID string,
	workspaceID string,
	hasVisibility bool,
	trashAware bool,
	includeTrashed bool,
) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	userColumn := prefix + "user_id"
	workspaceColumn := prefix + "workspace_id"
	parts := make([]string, 0, 4)
	if workspaceID == "" {
		parts = append(parts, userColumn+" = "+b.add(userID))
		parts = append(parts, workspaceColumn+" IS NULL")
	} else {
		parts = append(parts, workspaceColumn+" = "+b.add(workspaceID))
		if hasVisibility {
			parts = append(parts, fmt.Sprintf(
				"(%svisibility IS NULL OR %svisibility = 'public' OR (%svisibility IN ('private', 'owner') AND %s = %s))",
				prefix, prefix, prefix, userColumn, b.add(userID),
			))
		}
	}
	if trashAware && !includeTrashed {
		parts = append(parts, prefix+"is_deleted IS NOT TRUE")
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

// messageBaseScopeSQL is buildWorkspaceWhere applied to messages itself: no
// visibility column, optional recycle-bin predicate.
func (b *queryBuilder) messageBaseScopeSQL(userID, workspaceID string, includeTrashed bool) string {
	return b.workspaceScopeQualified("messages", userID, workspaceID, false, true, includeTrashed)
}

// topicFenceSQL is the inner topic scope used by MessageScope.workspaceScope:
// buildWorkspaceWhere({userId, workspaceId}, topics) — visibility and live
// topic rows, without the visitor exclusion (that is applied separately).
func (b *queryBuilder) topicFenceSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("topics", userID, workspaceID, true, true, false)
}

func (b *queryBuilder) topicOwnershipSQL(userID, workspaceID string, includeShareVisitor bool) string {
	scope := b.workspaceScopeQualified("topics", userID, workspaceID, true, true, false)
	if includeShareVisitor {
		return scope
	}
	return "(" + scope + " AND topics.sender_id IS NULL)"
}

// notShareVisitorMessageSQL mirrors notShareVisitorMessage() in
// packages/database/src/utils/shareVisitor.ts: messages without a topic are
// kept; messages whose parent topic carries a non-null sender_id (an
// agent-share visitor topic) are excluded.
func (b *queryBuilder) notShareVisitorMessageSQL() string {
	return "NOT EXISTS (SELECT 1 FROM topics WHERE topics.id = messages.topic_id AND topics.sender_id IS NOT NULL)"
}

// messageWorkspaceScopeSQL mirrors MessageScope.workspaceScope for messages:
// workspace/user scope on messages plus the live parent-topic fence.
func (s *MessageStore) messageWorkspaceScopeSQL(b *queryBuilder, includeTrashed bool) string {
	base := b.messageBaseScopeSQL(s.userID, s.workspaceID, includeTrashed)
	// Topic scope args are appended after the message base args; conditions
	// using this string are appended in the same build order.
	fenceScope := b.topicFenceSQL(s.userID, s.workspaceID)
	fence := fmt.Sprintf(
		"(messages.topic_id IS NULL OR EXISTS (SELECT 1 FROM topics WHERE topics.id = messages.topic_id AND %s))",
		fenceScope,
	)
	return "(" + base + " AND " + fence + ")"
}

// messageOwnershipSQL mirrors MessageScope.ownership:
// workspaceScope (live, visible parent topic) AND notShareVisitorMessage.
func (s *MessageStore) messageOwnershipSQL(b *queryBuilder) string {
	scope := s.messageWorkspaceScopeSQL(b, false)
	if s.includeShareVisitor {
		return scope
	}
	return "(" + scope + " AND " + b.notShareVisitorMessageSQL() + ")"
}

// messageTrashScopeSQL mirrors MessageScope.trashScope: workspace/user scope
// on messages with includeTrashed (deliberately without the parent-topic
// fence) AND notShareVisitorMessage.
func (s *MessageStore) messageTrashScopeSQL(b *queryBuilder) string {
	scope := b.messageBaseScopeSQL(s.userID, s.workspaceID, true)
	if s.includeShareVisitor {
		return scope
	}
	return "(" + scope + " AND " + b.notShareVisitorMessageSQL() + ")"
}

func (b *queryBuilder) threadScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("threads", userID, workspaceID, false, true, false)
}

func (b *queryBuilder) pluginScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("message_plugins", userID, workspaceID, false, false, false)
}

func (b *queryBuilder) messageGroupScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("message_groups", userID, workspaceID, false, false, false)
}

func (b *queryBuilder) agentScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("agents", userID, workspaceID, true, true, false)
}

func (b *queryBuilder) chatGroupScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("chat_groups", userID, workspaceID, true, true, false)
}

func (b *queryBuilder) sessionScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("sessions", userID, workspaceID, false, false, false)
}

func (b *queryBuilder) agentsToSessionsScopeSQL(userID, workspaceID string) string {
	return b.workspaceScopeQualified("agents_to_sessions", userID, workspaceID, false, false, false)
}

func normalizeMessageRef(value *string) *string {
	if value == nil {
		return nil
	}
	if strings.TrimSpace(*value) == "" {
		return nil
	}
	copied := *value
	return &copied
}

func normalizeMessageRefs(refs messageReferences) messageReferences {
	return messageReferences{
		TopicID:        normalizeMessageRef(refs.TopicID),
		SessionID:      normalizeMessageRef(refs.SessionID),
		AgentID:        normalizeMessageRef(refs.AgentID),
		GroupID:        normalizeMessageRef(refs.GroupID),
		ThreadID:       normalizeMessageRef(refs.ThreadID),
		ParentID:       normalizeMessageRef(refs.ParentID),
		QuotaID:        normalizeMessageRef(refs.QuotaID),
		MessageGroupID: normalizeMessageRef(refs.MessageGroupID),
	}
}

func (s *MessageStore) validateMessageReferences(
	ctx context.Context,
	q dbTX,
	op string,
	refs messageReferences,
) error {
	refs = normalizeMessageRefs(refs)
	check := func(
		label string,
		id *string,
		build func(b *queryBuilder, idExpr string) string,
	) error {
		if id == nil {
			return nil
		}
		b := &queryBuilder{}
		idExpr := b.add(*id)
		query := build(b, idExpr)
		var found int
		err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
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
	if err := check("session", refs.SessionID, func(b *queryBuilder, idExpr string) string {
		scope := b.sessionScopeSQL(s.userID, s.workspaceID)
		return fmt.Sprintf(`SELECT 1 FROM sessions WHERE sessions.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("agent", refs.AgentID, func(b *queryBuilder, idExpr string) string {
		scope := b.agentScopeSQL(s.userID, s.workspaceID)
		return fmt.Sprintf(`SELECT 1 FROM agents WHERE agents.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("group", refs.GroupID, func(b *queryBuilder, idExpr string) string {
		scope := b.chatGroupScopeSQL(s.userID, s.workspaceID)
		return fmt.Sprintf(`SELECT 1 FROM chat_groups WHERE chat_groups.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("thread", refs.ThreadID, func(b *queryBuilder, idExpr string) string {
		scope := b.threadScopeSQL(s.userID, s.workspaceID)
		return fmt.Sprintf(`SELECT 1 FROM threads WHERE threads.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("parent message", refs.ParentID, func(b *queryBuilder, idExpr string) string {
		scope := s.messageOwnershipSQL(b)
		return fmt.Sprintf(`SELECT 1 FROM messages WHERE messages.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("quota message", refs.QuotaID, func(b *queryBuilder, idExpr string) string {
		scope := s.messageOwnershipSQL(b)
		return fmt.Sprintf(`SELECT 1 FROM messages WHERE messages.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	if err := check("message group", refs.MessageGroupID, func(b *queryBuilder, idExpr string) string {
		scope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
		return fmt.Sprintf(`SELECT 1 FROM message_groups WHERE message_groups.id = %s AND %s`, idExpr, scope)
	}); err != nil {
		return err
	}
	return nil
}
