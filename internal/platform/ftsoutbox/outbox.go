package ftsoutbox

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// Entity names mirror the baseline fts_search_sync_outbox.entity values used
// by capture_fts_search_sync_change triggers.
const (
	EntityAgents            = "agents"
	EntityChatGroups        = "chatGroups"
	EntityDocuments         = "documents"
	EntityFiles             = "files"
	EntityKnowledgeBases    = "knowledgeBases"
	EntityMemoryActivities  = "memoryActivities"
	EntityMemoryContexts    = "memoryContexts"
	EntityMemoryExperiences = "memoryExperiences"
	EntityMemoryIdentities  = "memoryIdentities"
	EntityMemoryPreferences = "memoryPreferences"
	EntityMessages          = "messages"
	EntityPersonaDocuments  = "personaDocuments"
	EntityTopics            = "topics"
	EntityUserMemories      = "userMemories"
)

// Item is one (entity, document_id, priority) outbox enqueue request.
type Item struct {
	Entity   string
	ID       string
	Priority int16
}

type itemKey struct {
	entity string
	id     string
}

// EnqueueItemsTx writes coalesced items into fts_search_sync_outbox through tx
// so they commit or roll back with the business write. Duplicate
// (entity, document_id) pairs inside one call keep the lowest priority;
// queue.EnqueueSQLTx applies the baseline upsert (priority LEAST, attempts
// reset, revision allocation) across existing rows.
func EnqueueItemsTx(ctx context.Context, tx *sql.Tx, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	byKey := make(map[itemKey]int16, len(items))
	keys := make([]itemKey, 0, len(items))
	for _, item := range items {
		if item.Entity == "" || item.ID == "" {
			continue
		}
		key := itemKey{entity: item.Entity, id: item.ID}
		priority, ok := byKey[key]
		if !ok {
			keys = append(keys, key)
			byKey[key] = item.Priority
			continue
		}
		if item.Priority < priority {
			byKey[key] = item.Priority
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].entity == keys[j].entity {
			return keys[i].id < keys[j].id
		}
		return keys[i].entity < keys[j].entity
	})
	outboxItems := make([]queue.OutboxItem, 0, len(keys))
	for _, key := range keys {
		outboxItems = append(outboxItems, queue.OutboxItem{
			Entity:     key.entity,
			DocumentID: key.id,
			Priority:   byKey[key],
		})
	}
	if _, err := queue.EnqueueSQLTx(ctx, tx, outboxItems); err != nil {
		return fmt.Errorf("fts outbox: enqueue: %w", err)
	}
	return nil
}

// EnqueueIDsTx enqueues one entity's ids at priority.
func EnqueueIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	entity string,
	ids []string,
	priority int16,
) error {
	if len(ids) == 0 {
		return nil
	}
	items := make([]Item, 0, len(ids))
	for _, id := range ids {
		items = append(items, Item{Entity: entity, ID: id, Priority: priority})
	}
	return EnqueueItemsTx(ctx, tx, items)
}
