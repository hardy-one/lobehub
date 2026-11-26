import type { SQL } from 'drizzle-orm';
import { and, desc, eq, or, sql } from 'drizzle-orm';

import type {
  userMemoriesActivities,
  userMemoriesExperiences,
  userMemoriesIdentities,
  userMemoriesPreferences,
} from '../../../schemas';
import { userMemories, userMemoriesContexts } from '../../../schemas';
import { inJsonStringArray } from '../../../utils/inJsonStringArray';
import type { UserMemoryQueryContext } from './context';

type LexicalLayerTable =
  | typeof userMemoriesActivities
  | typeof userMemoriesContexts
  | typeof userMemoriesExperiences
  | typeof userMemoriesIdentities
  | typeof userMemoriesPreferences;

/**
 * How many candidate ids one collection may return per query.
 *
 * The ids are read into memory and then sent back as an `IN (...)` list, so an unbounded collection
 * is a memory and parameter-count problem as soon as a query word matches broadly ("the", a common
 * name). The bound is relative to the requested page — five pages' worth is more than ranking can
 * use — and capped so a huge page size cannot defeat it.
 */
const CANDIDATE_LIMIT_MULTIPLIER = 5;
const CANDIDATE_LIMIT_MAX = 200;

export const collectLexicalCandidateIds = async (
  ctx: UserMemoryQueryContext,
  table: LexicalLayerTable,
  matches: { child: SQL; parent: SQL },
  pageSize: number,
): Promise<string[]> => {
  const candidateLimit = Math.min(
    Math.max(pageSize, 1) * CANDIDATE_LIMIT_MULTIPLIER,
    CANDIDATE_LIMIT_MAX,
  );
  const [parentIds, childIds] = await Promise.all([
    ctx.db
      .select({ id: userMemories.id })
      .from(userMemories)
      .where(and(ctx.memoryWhere(userMemories), matches.parent))
      .orderBy(desc(userMemories.createdAt))
      .limit(candidateLimit),
    table === userMemoriesContexts
      ? ctx.db
          .select({ id: userMemoriesContexts.id })
          .from(userMemoriesContexts)
          .where(
            and(
              ctx.memoryWhere(userMemoriesContexts),
              matches.child,
              or(
                sql`EXISTS (
                  SELECT 1
                  FROM jsonb_array_elements_text(${userMemoriesContexts.userMemoryIds}) AS legacy_ids(mem_id)
                  JOIN ${userMemories} ON ${userMemories.id} = legacy_ids.mem_id
                  WHERE ${userMemories.userId} = ${userMemoriesContexts.userId}
                    AND ${userMemories.isDeleted} IS NOT TRUE
                    AND (${userMemories.state} IS NULL OR ${userMemories.state} <> ALL (ARRAY['superseded', 'rejected']))
                )`,
                sql`${userMemoriesContexts.userMemoryId} IS NOT NULL`,
              ),
            ),
          )
          .orderBy(desc(userMemoriesContexts.createdAt))
          .limit(candidateLimit)
      : ctx.db
          .select({ id: table.id })
          .from(table)
          .where(and(ctx.memoryWhere(table), matches.child))
          .orderBy(desc(table.createdAt))
          .limit(candidateLimit),
  ]);

  const parentIdList = parentIds.map(({ id }) => id);
  if (parentIdList.length === 0) return childIds.map(({ id }) => id);

  const linkedRows =
    table === userMemoriesContexts
      ? await ctx.db
          .select({ id: userMemoriesContexts.id })
          .from(userMemoriesContexts)
          .where(
            and(
              ctx.memoryWhere(userMemoriesContexts),
              or(
                sql`EXISTS (
                  SELECT 1
                  FROM jsonb_array_elements_text(${userMemoriesContexts.userMemoryIds}) AS legacy_ids(mem_id)
                  WHERE ${inJsonStringArray(sql`legacy_ids.mem_id`, parentIdList)}
                )`,
                and(
                  sql`${userMemoriesContexts.userMemoryId} IS NOT NULL`,
                  inJsonStringArray(userMemoriesContexts.userMemoryId, parentIdList),
                ),
              ),
            ),
          )
          .orderBy(desc(userMemoriesContexts.createdAt))
          .limit(candidateLimit)
      : await ctx.db
          .select({ id: table.id })
          .from(table)
          .innerJoin(userMemories, eq(userMemories.id, table.userMemoryId))
          .where(
            and(
              ctx.memoryWhere(table),
              ctx.memoryWhere(userMemories),
              inJsonStringArray(userMemories.id, parentIdList),
            ),
          )
          .orderBy(desc(table.createdAt))
          .limit(candidateLimit);

  return [...new Set([...childIds.map(({ id }) => id), ...linkedRows.map(({ id }) => id)])];
};
