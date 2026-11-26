import { sql } from 'drizzle-orm';

import { userMemoriesContexts } from '../../schemas';
import type { LobeChatDatabase } from '../../type';

/**
 * The parent memory ids of a context, one row per id, for a lateral join.
 *
 * A context names its parent twice: the singular `userMemoryId` every layer shares, and the
 * legacy `userMemoryIds` list. Expanding both into ids lets a query join `user_memories` by
 * primary key, the shape upstream's `contextMemoryIds` uses for the list alone.
 *
 * Distinct, because the singular link can repeat an id that is also in the list.
 */
export const contextParentMemoryIdSource = sql`(
  SELECT ${userMemoriesContexts.userMemoryId} AS memory_id
  WHERE ${userMemoriesContexts.userMemoryId} IS NOT NULL
  UNION ALL
  SELECT listed.id AS memory_id
  FROM jsonb_array_elements_text(
    CASE WHEN jsonb_typeof(${userMemoriesContexts.userMemoryIds}) = 'array'
      THEN ${userMemoriesContexts.userMemoryIds}
      ELSE '[]'::jsonb
    END
  ) AS listed(id)
)`;

export const contextParentMemoryIds = (db: LobeChatDatabase) =>
  db
    .selectDistinct({ memoryId: sql<string>`parent_ids.memory_id`.as('memory_id') })
    .from(sql`${contextParentMemoryIdSource} AS parent_ids`)
    .as('context_parent_memory_ids');
