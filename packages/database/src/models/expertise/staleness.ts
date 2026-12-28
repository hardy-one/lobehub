import { and, desc, eq, inArray, lt, sql } from 'drizzle-orm';

import {
  expertiseBindings,
  expertiseDomains,
  expertiseHits,
  expertiseLessons,
  expertiseRuns,
  topics,
} from '../../schemas';
import { buildWorkspaceWhere } from '../../utils/workspace';
import type { ExpertiseContext } from './context';
import { domainScopeWhere } from './context';
import { listProtectedLessonIds } from './lessons';

export interface RetireStaleLessonsOptions {
  /**
   * Report the candidates without retiring them. Used to inspect a night's
   * decision before it is allowed to change the rule base.
   */
  dryRun?: boolean;
  /** Hits inside the window at or below which a lesson counts as unused. */
  maxHits?: number;
  /**
   * How many of the responsible agents' most recent topics the window covers.
   * This number also decides eligibility: a lesson must have been written
   * before the window's oldest topic, so it has lived through a full window
   * instead of starting at zero hits by construction.
   */
  windowTopics?: number;
}

export interface RetiredLesson {
  code: string;
  domainId: string;
  hitsInWindow: number;
  id: string;
}

export interface SkippedDomain {
  domainId: string;
  reason: 'no-agent' | 'no-topics' | 'young';
  title: string;
}

export interface RetireStaleLessonsResult {
  retired: RetiredLesson[];
  skipped: SkippedDomain[];
}

/**
 * Which topics a domain's window is drawn from.
 *
 * An explicit agent binding scopes the window to those agents. A user-level
 * binding means the domain is shared across the owner's whole roster, so the
 * window is the owner's own recent topics — scoping it to one agent would make
 * a domain look unused while another agent keeps applying it.
 */
type DomainScope = { agentIds: string[]; kind: 'agents' } | { kind: 'user' };

const resolveDomainScope = async (
  ctx: ExpertiseContext,
  domainId: string,
): Promise<DomainScope | null> => {
  const bindings = await ctx.db
    .select({
      agentId: expertiseBindings.agentId,
      boundUserId: expertiseBindings.boundUserId,
    })
    .from(expertiseBindings)
    .where(and(eq(expertiseBindings.domainId, domainId), eq(expertiseBindings.enabled, true)));

  const agentIds = bindings.map((binding) => binding.agentId).filter((id): id is string => !!id);

  if (agentIds.length > 0) return { agentIds, kind: 'agents' };
  if (bindings.some((binding) => binding.boundUserId === ctx.userId)) return { kind: 'user' };

  return null;
};

const scopeWhere = (ctx: ExpertiseContext, scope: DomainScope, workspaceId?: string | null) =>
  and(
    scope.kind === 'user' ? eq(topics.userId, ctx.userId) : inArray(topics.agentId, scope.agentIds),
    // Topics from another workspace (or a team workspace's topics for a personal domain) are
    // not this domain's window: counting them would push the domain's own topics out of it.
    buildWorkspaceWhere({ userId: ctx.userId, workspaceId: workspaceId ?? undefined }, topics),
  );

/**
 * Retires lessons that have already lived through a full window of work and
 * still have not been applied inside one.
 *
 * Both the verdict and the eligibility are measured in topics rather than
 * days: a hundred topics is a hundred pieces of work whatever the calendar
 * says, and a lesson that predates them has had a fair sample.
 */
export const retireStaleLessons = async (
  ctx: ExpertiseContext,
  options: RetireStaleLessonsOptions = {},
): Promise<RetireStaleLessonsResult> => {
  // Zero is the only hit count that says "unused": a lesson applied once proves the
  // window still reaches it, and counting depends on every caller recording its hits.
  const { dryRun = false, maxHits = 0, windowTopics = 100 } = options;
  const now = new Date();
  const retired: RetiredLesson[] = [];
  const skipped: SkippedDomain[] = [];

  const domains = await ctx.db
    .select({
      id: expertiseDomains.id,
      title: expertiseDomains.title,
      workspaceId: expertiseDomains.workspaceId,
    })
    .from(expertiseDomains)
    .where(domainScopeWhere(ctx));

  for (const domain of domains) {
    const scope = await resolveDomainScope(ctx, domain.id);
    if (!scope) {
      skipped.push({ domainId: domain.id, reason: 'no-agent', title: domain.title });
      continue;
    }

    const where = scopeWhere(ctx, scope, domain.workspaceId);

    const [total] = await ctx.db
      .select({ value: sql<number>`count(*)::int` })
      .from(topics)
      .where(where);

    // A domain that has not seen a full window yet has no meaningful zero-hit
    // verdict: every lesson would read as unused the day it is written.
    if (Number(total?.value ?? 0) < windowTopics) {
      skipped.push({ domainId: domain.id, reason: 'young', title: domain.title });
      continue;
    }

    const windowRows = await ctx.db
      .select({ id: topics.id, updatedAt: topics.updatedAt })
      .from(topics)
      .where(where)
      .orderBy(desc(topics.updatedAt))
      .limit(windowTopics);

    const windowTopicIds = windowRows.map((row) => row.id);
    if (windowTopicIds.length === 0) {
      skipped.push({ domainId: domain.id, reason: 'no-topics', title: domain.title });
      continue;
    }

    // A lesson written after the window's oldest topic has not lived through a
    // full window: its own creation removed every earlier topic, so it starts
    // at zero hits no matter how it will be used.
    const windowStartAt = windowRows.at(-1)!.updatedAt;

    // Count only hits whose run points at a topic inside the window. Hits from
    // acceptance or goal-gate runs are real evidence, but they do not belong to
    // a topic window and would otherwise keep a lesson alive indefinitely.
    const counts = await ctx.db
      .select({
        code: expertiseLessons.code,
        hits: sql<number>`count(${expertiseRuns.id})::int`,
        id: expertiseLessons.id,
      })
      .from(expertiseLessons)
      .leftJoin(expertiseHits, eq(expertiseHits.lessonId, expertiseLessons.id))
      .leftJoin(
        expertiseRuns,
        and(
          eq(expertiseRuns.id, expertiseHits.runId),
          eq(expertiseRuns.subjectType, 'topic'),
          inArray(expertiseRuns.subjectId, windowTopicIds),
        ),
      )
      .where(
        and(
          eq(expertiseLessons.domainId, domain.id),
          eq(expertiseLessons.status, 'active'),
          lt(expertiseLessons.createdAt, windowStartAt),
        ),
      )
      .groupBy(expertiseLessons.id, expertiseLessons.code);

    // Upstream's automatic upkeep never archives a lesson the user wrote, edited
    // or restored, or one that enforces a rule; the topic window follows the same
    // rule so the two retirement passes cannot disagree.
    const protectedIds = new Set(await listProtectedLessonIds(ctx, domain.id));
    const stale = counts.filter(
      (lesson) => Number(lesson.hits) <= maxHits && !protectedIds.has(lesson.id),
    );
    if (stale.length === 0) continue;

    if (!dryRun) {
      await ctx.db
        .update(expertiseLessons)
        .set({
          rejectedReason: `auto-retired: not applied in the last ${windowTopics} topics`,
          retiredAt: now,
          status: 'retired',
          updatedAt: now,
        })
        .where(
          inArray(
            expertiseLessons.id,
            stale.map((lesson) => lesson.id),
          ),
        );
    }

    retired.push(
      ...stale.map((lesson) => ({
        code: lesson.code,
        domainId: domain.id,
        hitsInWindow: Number(lesson.hits),
        id: lesson.id,
      })),
    );
  }

  return { retired, skipped };
};
