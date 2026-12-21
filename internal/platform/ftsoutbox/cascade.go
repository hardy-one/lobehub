package ftsoutbox

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
)

// CascadeSeed names rows whose deletion (or the rows reached through their
// PostgreSQL ON DELETE CASCADE foreign keys) can remove messages, topics,
// threads, agents or message groups.
type CascadeSeed struct {
	MessageIDs   []string
	TopicIDs     []string
	ThreadIDs    []string
	AgentIDs     []string
	GroupIDs     []string
	WorkspaceIDs []string
	UserIDs      []string
}

// CascadeResult lists every row of the FTS-captured entities that PostgreSQL
// will delete (or has just deleted) for the seed.
type CascadeResult struct {
	MessageIDs []string
	TopicIDs   []string
	ThreadIDs  []string
	AgentIDs   []string
	GroupIDs   []string
}

type stringSet struct {
	values map[string]struct{}
}

func newStringSet(values ...[]string) *stringSet {
	set := &stringSet{values: make(map[string]struct{})}
	for _, list := range values {
		set.add(list...)
	}
	return set
}

func (s *stringSet) add(values ...string) bool {
	changed := false
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := s.values[value]; ok {
			continue
		}
		s.values[value] = struct{}{}
		changed = true
	}
	return changed
}

func (s *stringSet) addAll(values []string) bool {
	return s.add(values...)
}

func (s *stringSet) slice() []string {
	result := make([]string, 0, len(s.values))
	for value := range s.values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

// CollectCascadeTx expands the seed through the baseline schema's delete
// cascades before the caller runs its DELETE. Message groups cascade through
// parent_message_id and messages cascade through message_group_id, so the
// expansion repeats until no new row is discovered.
func CollectCascadeTx(
	ctx context.Context,
	tx *sql.Tx,
	seed CascadeSeed,
) (CascadeResult, error) {
	if tx == nil {
		return CascadeResult{}, fmt.Errorf("fts outbox: nil transaction")
	}
	messages := newStringSet(seed.MessageIDs)
	topics := newStringSet(seed.TopicIDs)
	threads := newStringSet(seed.ThreadIDs)
	agents := newStringSet(seed.AgentIDs)
	groups := newStringSet(seed.GroupIDs)
	workspaces := newStringSet(seed.WorkspaceIDs)
	users := newStringSet(seed.UserIDs)

	for {
		changed := false
		if len(users.values) > 0 || len(workspaces.values) > 0 {
			rows, err := queryStringColumnTx(ctx, tx, `
				SELECT id FROM agents
				WHERE user_id = ANY($1::text[]) OR workspace_id = ANY($2::text[])`,
				users.slice(), workspaces.slice())
			if err != nil {
				return CascadeResult{}, err
			}
			changed = agents.addAll(rows) || changed
		}
		if len(users.values) > 0 || len(workspaces.values) > 0 || len(agents.values) > 0 {
			rows, err := queryStringColumnTx(ctx, tx, `
				SELECT id FROM topics
				WHERE user_id = ANY($1::text[])
					OR workspace_id = ANY($2::text[])
					OR agent_id = ANY($3::text[])`,
				users.slice(), workspaces.slice(), agents.slice())
			if err != nil {
				return CascadeResult{}, err
			}
			changed = topics.addAll(rows) || changed
		}
		if len(users.values) > 0 || len(workspaces.values) > 0 ||
			len(topics.values) > 0 || len(agents.values) > 0 {
			rows, err := queryStringColumnTx(ctx, tx, `
				SELECT id FROM threads
				WHERE user_id = ANY($1::text[])
					OR workspace_id = ANY($2::text[])
					OR topic_id = ANY($3::text[])
					OR agent_id = ANY($4::text[])`,
				users.slice(), workspaces.slice(), topics.slice(), agents.slice())
			if err != nil {
				return CascadeResult{}, err
			}
			changed = threads.addAll(rows) || changed
		}
		if len(users.values) > 0 || len(workspaces.values) > 0 ||
			len(topics.values) > 0 || len(messages.values) > 0 || len(groups.values) > 0 {
			rows, err := queryStringColumnTx(ctx, tx, `
				SELECT id FROM message_groups
				WHERE user_id = ANY($1::text[])
					OR workspace_id = ANY($2::text[])
					OR topic_id = ANY($3::text[])
					OR parent_message_id = ANY($4::text[])
					OR parent_group_id = ANY($5::text[])`,
				users.slice(), workspaces.slice(), topics.slice(), messages.slice(),
				groups.slice())
			if err != nil {
				return CascadeResult{}, err
			}
			changed = groups.addAll(rows) || changed
		}
		if len(users.values) > 0 || len(workspaces.values) > 0 || len(topics.values) > 0 ||
			len(threads.values) > 0 || len(agents.values) > 0 || len(groups.values) > 0 {
			rows, err := queryStringColumnTx(ctx, tx, `
				SELECT id FROM messages
				WHERE user_id = ANY($1::text[])
					OR workspace_id = ANY($2::text[])
					OR topic_id = ANY($3::text[])
					OR thread_id = ANY($4::text[])
					OR agent_id = ANY($5::text[])
					OR message_group_id = ANY($6::text[])`,
				users.slice(), workspaces.slice(), topics.slice(), threads.slice(),
				agents.slice(), groups.slice())
			if err != nil {
				return CascadeResult{}, err
			}
			changed = messages.addAll(rows) || changed
		}
		if !changed {
			break
		}
	}

	return CascadeResult{
		MessageIDs: messages.slice(),
		TopicIDs:   topics.slice(),
		ThreadIDs:  threads.slice(),
		AgentIDs:   agents.slice(),
		GroupIDs:   groups.slice(),
	}, nil
}

func queryStringColumnTx(
	ctx context.Context,
	tx *sql.Tx,
	query string,
	args ...any,
) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("fts outbox: cascade query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var values []string
	for rows.Next() {
		var value string
		if scanErr := rows.Scan(&value); scanErr != nil {
			return nil, fmt.Errorf("fts outbox: scan cascade id: %w", scanErr)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fts outbox: iterate cascade ids: %w", err)
	}
	return values, nil
}
