import {
  userPersonalityProfileHistories,
  userPersonalityProfiles,
} from '@lobechat/database/schemas';
import {
  applyFacetFreezes,
  comparePersonalityRounds,
  readPersonalityBackfillCursor,
  readPersonalityConfirmation,
  readPersonalityEvidenceLedger,
  readPersonalityMaterialWatermark,
  toMaterialWatermark,
} from '@lobechat/memory-user-memory';
import {
  normalizePersonalityDocument,
  PERSONALITY_INDICATOR_SET_VERSION,
  type PersonalityBackfillCursor,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { and, eq } from 'drizzle-orm';

import type { LobeChatDatabase } from '@/database/type';
import type { PersonalityExtractionOutcome } from '@/memory-user-memory/extractors/personality';
import { PersonalityExtractor } from '@/memory-user-memory/extractors/personality';
import type { PersonalityDimensionPending } from '@/memory-user-memory/schemas/personalityStack';
import type { MemoryExtractionRuntimeOptions } from '@/memory-user-memory/services/extractExecutor';
import { parseMemoryExtractionConfig } from '@/server/globalConfig/parseMemoryExtractionConfig';
import { resolveMemoryExtractionRuntime } from '@/server/services/memory/userMemory/extract';

import {
  MIN_USER_MESSAGES_FOR_EXTRACTION,
  type PersonalityBackfillRound,
  type PersonalityExtractionInput,
} from './input';
import { diffDimensionStrength, stampChangedVersions } from './strengthChanges';
import {
  createRunPersonalityAnalysisGate,
  createUserMemorySettingsReader,
  type PersonalityAnalysisGate,
} from './switch';

/**
 * Contract version of the extraction prompt. v4 replaces Call A's thirty facet scores with one
 * four-value judgement per behavioural indicator, recorded in `metadata.evidenceLedger`; v3 added
 * the per-facet trend, v2 Call B's dimension trend. Rows written by an older build are read as they
 * are and never backfilled, so their `promptVersion` keeps naming the contract that produced them.
 */
const PROMPT_VERSION = 'personality-extraction.v4';

/** The material floor a round is judged by; the collector keeps reading until it can be met. */

export type { PersonalityExtractionInput };

/**
 * The cursor one round records: the newest message it actually included, when it finished reading,
 * and how many messages it read.
 *
 * Both facts come from the material, never from a fresh read of the newest row. A message written
 * while this round was analysing is therefore still unprocessed afterwards even when its
 * `createdAt` sorts behind the cursor, which `lastRunAt` covers.
 */
const resolveRoundCursor = (input: PersonalityExtractionInput, roundStartedAt: Date) =>
  toMaterialWatermark({
    count: input.messageIds.length,
    cursorAt: input.sessionDate ?? null,
    cursorId: input.messageIds.at(-1) ?? null,
    lastRunAt: input.collectedAt ?? roundStartedAt,
  });

/**
 * Reverse cursor to store after a round that did not collect a backfill batch: reuse the stored
 * one, or seed it at the forward cursor position on the first v4 round. A profile with no forward
 * cursor has no older history to backfill (its forward scan starts at the oldest message).
 */
const resolveStoredBackfillCursor = (
  metadata: Record<string, unknown> | null | undefined,
): PersonalityBackfillCursor => {
  const stored = readPersonalityBackfillCursor(metadata?.backfillCursor);
  if (stored) return stored;

  const material = readPersonalityMaterialWatermark(metadata?.material);
  if (material?.cursorAt || material?.cursorId) {
    return { cursorAt: material.cursorAt, cursorId: material.cursorId, exhausted: false };
  }

  return { cursorAt: null, cursorId: null, exhausted: true };
};
/**
 * Where one half of a round's document came from. The extractor reports this per half, because a
 * failed half is filled with the previous revision while a successful half is measured anew.
 */
export type PersonalityPartOrigin = 'carried-over' | 'fresh';

export interface PersonalityExtractionSources {
  bigFive: PersonalityPartOrigin;
  mbti: PersonalityPartOrigin;
}

/** The extractor's v3 result: a full document plus where each half of it came from. */
export type { PersonalityExtractionOutcome };

/** `metadata.sources`: one label per half, `fresh` or `carried-over:<revision it was taken from>`. */
export type PersonalityStoredSources = Record<'bigFive' | 'mbti', string>;

export type PersonalityExtractionResult =
  | { reason: 'backfill_progress'; status: 'skipped' }
  | { reason: 'insufficient_dimensions'; status: 'skipped' }
  | { reason: 'insufficient_material'; status: 'skipped' }
  | { reason: 'no_change'; status: 'skipped' }
  | { reason: 'no_material'; status: 'skipped' }
  | { reason: 'personality_disabled'; status: 'skipped' }
  | { reason: 'version_conflict'; status: 'skipped' }
  | {
      document: UserPersonalityDocument;
      previousVersion: number | null;
      sources: PersonalityStoredSources;
      status: 'persisted';
      version: number;
    };

export type PersonalityRuntimeResolver = (userId: string) => Promise<{
  /** Model `userMemoryPersonaWriter` (memory profile writer) resolves to; call C writes with it. */
  conclusionModel: string;
  /** Model `memoryAnalysisAgentConfig` (memory analysis) resolves to; calls A and B score with it. */
  model: string;
  runtimes: MemoryExtractionRuntimeOptions;
}>;

const logSkip = (userId: string, reason: string) => {
  console.info('[personality-extraction] skipped', { reason, userId });
};

/** Postgres unique violation, possibly wrapped by the driver/drizzle error chain. */
const isUniqueViolation = (error: unknown): boolean => {
  for (let current = error, depth = 0; current && depth < 5; depth += 1) {
    if ((current as { code?: unknown }).code === '23505') return true;
    current = (current as { cause?: unknown }).cause;
  }

  return false;
};

/**
 * Turns the extractor's per-half origin into the stored label. `carried-over` always names the
 * revision it was taken from, which only this layer knows (it read the previous document).
 */
export const describeStoredSource = (
  origin: PersonalityPartOrigin,
  previousVersion: number | null,
): string => {
  if (origin === 'fresh') return 'fresh';
  if (previousVersion === null) {
    throw new Error('The extractor carried a half over, but no previous revision exists.');
  }

  return `carried-over:${previousVersion}`;
};

const describeSources = (
  sources: PersonalityExtractionSources,
  previousVersion: number | null,
): PersonalityStoredSources => ({
  bigFive: describeStoredSource(sources.bigFive, previousVersion),
  mbti: describeStoredSource(sources.mbti, previousVersion),
});

type PreviousProfile = {
  document: UserPersonalityDocument;
  id: string;
  metadata: Record<string, unknown> | null;
  version: number;
};

/**
 * `metadata.pending` is read back defensively: it is a JSONB column, so a row written by another
 * build (or hand-edited) must not break a round. Anything that is not a `{ lean, rounds }` record
 * is dropped, which restarts that dimension's two-round count instead of trusting a bad shape.
 */
const readPendingDimensions = (
  metadata: Record<string, unknown> | null,
): PersonalityDimensionPending => {
  const pending = metadata?.pending;
  if (!pending || typeof pending !== 'object' || Array.isArray(pending)) return {};

  const result: PersonalityDimensionPending = {};
  for (const [dimension, value] of Object.entries(pending as Record<string, unknown>)) {
    if (!value || typeof value !== 'object' || Array.isArray(value)) continue;
    const { lean, rounds } = value as { lean?: unknown; rounds?: unknown };
    if (typeof lean !== 'string' || typeof rounds !== 'number' || !Number.isInteger(rounds))
      continue;
    result[dimension] = { lean, rounds };
  }

  return result;
};

/**
 * Runs one personality extraction round and persists it as one profile revision.
 *
 * The service only orchestrates: it decides whether there is material, supplies the previous
 * revision, and writes the result. It no longer throttles by time (repeated rounds are bounded by
 * the webhook schedule) and no longer judges a document's evidence — the extractor validates every
 * scored item as it receives it, and a half that fails there is either carried over or the round is
 * abandoned before reaching this layer.
 *
 * Locking: the model calls run outside any transaction. The write is a single transaction whose
 * update is conditional on the revision the round was based on, so a round that lost a race sees a
 * changed `version` and gives up instead of overwriting the newer profile. A concurrent first
 * revision has no row to compare against; the per-user unique index rejects the loser and that
 * rejection is reported as the same conflict.
 */
export class UserPersonalityExtractionService {
  constructor(
    private readonly db: LobeChatDatabase,
    private readonly resolveRuntime: PersonalityRuntimeResolver,
    private readonly now: () => Date = () => new Date(),
    /**
     * Test seam for the user-facing switch. A workflow passes the gate it already checked for this
     * user, so the settings row is read once instead of once per check; the default keeps a
     * directly constructed service self-contained.
     */
    private readonly isPersonalityAnalysisEnabled: PersonalityAnalysisGate = createRunPersonalityAnalysisGate(
      createUserMemorySettingsReader(db),
    ),
  ) {}

  async extract(
    userId: string,
    input: null | PersonalityExtractionInput,
    backfill?: null | PersonalityBackfillRound,
  ): Promise<PersonalityExtractionResult> {
    // When this round started. It is the fallback `lastRunAt` for a caller that collected material
    // without stamping it, and the fallback `capturedAt` for the revision.
    const roundStartedAt = this.now();

    const forwardMaterial =
      input && (input.messageIds.length > 0 || Boolean(input.recentMessages?.trim()))
        ? input
        : null;
    const backfillRound =
      backfill &&
      (backfill.input.messageIds.length > 0 || Boolean(backfill.input.recentMessages?.trim()))
        ? backfill
        : null;

    // No message ids and no rendered conversation means the round has nothing to assess. This is a
    // material check, not an evidence check: an empty round must not reach a model at all.
    if (!forwardMaterial && !backfillRound) {
      logSkip(userId, 'no_material');
      return { reason: 'no_material', status: 'skipped' };
    }

    // The user-facing opt-out runs after the material check and before anything reads a profile or
    // resolves a model: a switched-off account costs one settings read and no LLM call. The
    // workflow checks the same gate before collecting material; this second call reuses that
    // decision for the run instead of reading `user_settings` again.
    if (!(await this.isPersonalityAnalysisEnabled(userId))) {
      logSkip(userId, 'personality_disabled');
      return { reason: 'personality_disabled', status: 'skipped' };
    }

    // Rule 3: a round below the minimum behavioural sample is skipped before any profile read,
    // model call or write, so a thin observation cannot advance `capturedAt` or add a revision.
    // The cursor moves only on a persisted or `no_change` round, so these messages are simply
    // handed to the next round instead of being consumed.
    let forward = forwardMaterial;
    if (forward && forward.userMessageCount < MIN_USER_MESSAGES_FOR_EXTRACTION) {
      if (!backfillRound) {
        console.info('[personality-extraction] skipped', {
          reason: 'insufficient_material',
          userMessageCount: forward.userMessageCount,
          userId,
        });
        return { reason: 'insufficient_material', status: 'skipped' };
      }
      // The thin forward batch stays unread for a later round; the historical backfill still runs.
      console.info(
        '[personality-extraction] forward material below floor; running history backfill',
        {
          userMessageCount: forward.userMessageCount,
          userId,
        },
      );
      forward = null;
    }

    // The previous revision is both the extractor's fallback input and the optimistic baseline of
    // the write below; reading it once keeps those two consistent.
    const previous = await this.readPreviousProfile(userId);

    const { conclusionModel, model, runtimes } = await this.resolveRuntime(userId);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      // Calls A/B keep the memory analysis runtime; call C writes with the memory profile writer's
      // model and runtime. Without a separate writer runtime the measurement pair serves both, so a
      // caller that only resolves the layer extractor still gets a working round.
      conclusionModel,
      conclusionModelRuntime: runtimes.personaWriter ?? runtimes.layerExtractor,
      model,
      modelRuntime: runtimes.layerExtractor,
    });
    const previousLedger = readPersonalityEvidenceLedger(previous?.metadata?.evidenceLedger);
    const previousBackfillCursor = resolveStoredBackfillCursor(previous?.metadata ?? null);

    // A round with no forward material is a historical backfill-only round: judge only the
    // indicator half into the ledger, leave the MBTI document and revision untouched, and write
    // metadata only. No new history revision is created for historical evidence.
    if (!forward) {
      if (!previous || !backfillRound) {
        logSkip(userId, 'no_material');
        return { reason: 'no_material', status: 'skipped' };
      }

      const measured = await extractor.extractIndicators({
        material: backfillRound.input,
        previousLedger,
      });
      if (!measured.ok) {
        console.warn('[personality-extraction] backfill indicator judgement failed', {
          reason: measured.reason,
          userId,
        });
      }

      const capturedAt = backfillRound.input.capturedAt ?? roundStartedAt;
      // A rejected window is discarded into `lastWindowFailure` and never holds the cursor, the
      // same exit as a forward round: a permanently unjudgeable historical batch cannot pin the
      // reverse cursor forever.
      const ledger = applyFacetFreezes(measured.data.ledger, {
        // The profile row keeps its revision number on a metadata-only write.
        atVersion: previous.version,
        collectedAt: capturedAt.toISOString(),
      });
      const updated = await this.db
        .update(userPersonalityProfiles)
        .set({
          metadata: {
            ...previous.metadata,
            backfillCursor: backfillRound.cursor,
            evidenceLedger: ledger,
            indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
          },
        })
        .where(
          and(
            eq(userPersonalityProfiles.id, previous.id),
            eq(userPersonalityProfiles.version, previous.version),
          ),
        )
        .returning({ id: userPersonalityProfiles.id });

      if (updated.length === 0) {
        logSkip(userId, 'version_conflict');
        return { reason: 'version_conflict', status: 'skipped' };
      }

      console.info('[personality-extraction] backfill progress', {
        backfillExhausted: backfillRound.cursor.exhausted,
        userId,
        windows: measured.data.summary.succeeded,
      });
      return { reason: 'backfill_progress', status: 'skipped' };
    }
    const outcome = await extractor.extract({
      material: forward,
      previousConfirmation: readPersonalityConfirmation(previous?.metadata?.confirmation),
      previousLedger,
      previousPending: readPendingDimensions(previous?.metadata ?? null),
      previousProfile: previous?.document ?? null,
    });

    // The extractor reports every statement it had to override because it broke the trend
    // contract. Nothing is thrown: the round continues with the corrected accumulation, and the
    // override stays visible in the run log.
    for (const warning of outcome.warnings) {
      console.warn('[personality-extraction] trend override', { userId, warning });
    }

    // A revision with one more `X` than the contract allows is not a profile: it is declined here,
    // before the version counter advances, so the stored type and `capturedAt` stay untouched.
    if (outcome.insufficientDimensions) {
      logSkip(userId, 'insufficient_dimensions');
      return { reason: 'insufficient_dimensions', status: 'skipped' };
    }

    const normalizedDocument = normalizePersonalityDocument(outcome.document);
    const { agentLayerExtractor } = parseMemoryExtractionConfig();
    const dimensions = outcome.dimensions ?? [];
    const previousVersion = previous?.version ?? null;

    const capturedAt = forward.capturedAt ?? roundStartedAt;

    // The same round also consumes one bounded historical batch when backfill has not finished.
    // Its indicator windows append to the same ledger; a failed batch stays for the next round.
    let nextBackfillCursor = previousBackfillCursor;
    let mergedLedger = outcome.ledger;
    if (backfillRound) {
      const measured = await extractor.extractIndicators({
        material: backfillRound.input,
        previousLedger: mergedLedger,
      });
      // Even a failed batch advances the reverse cursor: the failure is recorded on the ledger and
      // the discarded window must not pin the backfill to the same batch forever.
      mergedLedger = measured.data.ledger;
      nextBackfillCursor = backfillRound.cursor;
      if (!measured.ok) {
        console.warn('[personality-extraction] backfill indicator judgement failed', {
          reason: measured.reason,
          userId,
        });
      }
    }

    // Freezing is a write-side decision: it needs the revision the round is about to become, and
    // compares this round's derived interval against the one the previous round persisted in
    // `facetIntervals`. The ledger still holds judgements and counts, plus that interval baseline —
    // a freeze records the interval it froze at, never a score.
    const ledger = applyFacetFreezes(mergedLedger, {
      atVersion: previousVersion === null ? 1 : previousVersion + 1,
      collectedAt: capturedAt.toISOString(),
    });

    // `no_change`: this round resolved exactly the previous revision — same lean, strength and
    // clearRounds per dimension, same 30 facet scores, same quotation fingerprints. A new version
    // number (and a history row, and a moved `capturedAt`) would claim an update that did not
    // happen, so only the metadata moves: the material window it consumed, the quotation
    // fingerprints it counted, and the candidates it still holds — a round that resolved to the
    // same document still judged them, and a withdrawn candidate must not stay alive to become
    // the first of the two rounds a letter switch needs.
    const comparison =
      previous && previous.document
        ? comparePersonalityRounds(previous.document, normalizedDocument)
        : null;
    // `no_change` needs both halves to be unchanged: the document resolved to the previous one AND
    // the round recorded no new evidence window. New judgements are a change even when they leave
    // the MBTI letters alone, because the derived Big Five reading moved.
    // Writing an empty ledger over a row that never had one records nothing new, so it is not a
    // change; a new window, or counts folded into the rollup, are.
    const evidenceGrew =
      ledger.windows.length !== (previousLedger?.windows.length ?? 0) ||
      JSON.stringify(ledger.rollup) !== JSON.stringify(previousLedger?.rollup ?? {});
    const unchanged = Boolean(comparison?.unchanged) && !evidenceGrew;

    // The cursor this round consumed. Moving it is tied to a successful write, not to which half
    // was measured: the round persisted the ledger and document it produced, so re-reading the
    // same batch would only re-judge evidence the ledger already counts. A rejected window is
    // discarded and never holds the cursor.
    //
    // A round that writes nothing (below the floor, below the dimension floor, switched off,
    // losing the version race) keeps its cursor wherever the last write left it.
    const material = resolveRoundCursor(forward, roundStartedAt);

    if (previous && comparison?.unchanged && unchanged) {
      const updated = await this.db
        .update(userPersonalityProfiles)
        .set({
          metadata: {
            ...previous.metadata,
            backfillCursor: nextBackfillCursor,
            confirmation: outcome.confirmation,
            evidenceLedger: ledger,
            indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
            material,
            // Overwrites whatever the previous revision held, so a candidate this round withdrew
            // is forgotten instead of being handed to the next round as an already-waiting one.
            pending: outcome.pending,
          },
        })
        .where(
          and(
            eq(userPersonalityProfiles.id, previous.id),
            eq(userPersonalityProfiles.version, previous.version),
          ),
        )
        .returning({ id: userPersonalityProfiles.id });

      if (updated.length === 0) {
        logSkip(userId, 'version_conflict');
        return { reason: 'version_conflict', status: 'skipped' };
      }

      console.info('[personality-extraction] skipped', {
        reason: 'no_change',
        userId,
        version: previous.version,
      });
      return { reason: 'no_change', status: 'skipped' };
    }

    const version = previousVersion === null ? 1 : previousVersion + 1;
    const strengthChanges = diffDimensionStrength(previous?.document ?? null, normalizedDocument);
    const persistedDocument = stampChangedVersions(
      normalizedDocument,
      previous?.document ?? null,
      version,
      strengthChanges,
    );
    if (strengthChanges.length > 0) {
      console.info('[personality-extraction] strengthChanges', {
        changes: strengthChanges,
        userId,
      });
    }
    const metadata = {
      // Reverse-history backfill progress, independent of the forward `material` cursor. Seeded at
      // the pre-round forward position on the first v4 round and advanced backwards by each batch.
      backfillCursor: nextBackfillCursor,
      // `model` stays the scoring model so rows written before this split keep their meaning;
      // `conclusionModel` names the writer that produced `document.conclusion`. Rows already in the
      // table are never backfilled.
      conclusionModel,
      // The four judgements behind `document.mbti.type`, without their quotations: a reader can
      // filter a revision by dimension without parsing the document.
      dimensions,
      // The material window this revision consumed. The next round compares its newest message
      // against this id and skips itself when the conversation has not moved.
      material,
      model,
      // Candidates a differing letter still needs one more clear round for, carried to the next
      // round through this key.
      pending: outcome.pending,
      promptVersion: PROMPT_VERSION,
      // The quotation fingerprints counted per dimension. A quotation listed here can never be a
      // second confirmation, which is what stops a re-read window from inflating the strength.
      confirmation: outcome.confirmation,
      // The behavioural-evidence ledger: one four-value judgement per indicator per window, plus
      // folded counts for older windows. This is the only Big Five state; bands, coverage and every
      // other reading are derived from it on read, never stored. `metadata.facetConfirmation` is no
      // longer written (the indicator/message pair is the dedupe key now) and a row that carries one
      // keeps it as an unread historical snapshot.
      evidenceLedger: ledger,
      indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
      provider: agentLayerExtractor.provider,
      sources: describeSources(outcome.sources, previousVersion),
      // Rule 2 leaves a trace: the dimension whose letter moved, what it moved from and why.
      // `null` when no letter moved.
      typeSwitch: outcome.typeSwitch,
      // Dimensions this round could not decide. Three or more would have skipped the round.
      xDimensions: dimensions
        .filter((dimension) => dimension.lean === 'undetermined')
        .map((dimension) => dimension.dimension),
    };

    const writeRevision = () =>
      this.db.transaction(async (tx) => {
        let profileId = previous?.id;

        if (previous) {
          // Optimistic write: only the round that still sees the revision it read may replace it.
          const updated = await tx
            .update(userPersonalityProfiles)
            .set({
              capturedAt,
              document: persistedDocument,
              metadata,
              updatedAt: capturedAt,
              version,
            })
            .where(
              and(
                eq(userPersonalityProfiles.id, previous.id),
                eq(userPersonalityProfiles.version, previous.version),
              ),
            )
            .returning({ id: userPersonalityProfiles.id });

          if (updated.length === 0) {
            logSkip(userId, 'version_conflict');
            return { reason: 'version_conflict', status: 'skipped' } as const;
          }
          profileId = updated[0].id;
        } else {
          const [inserted] = await tx
            .insert(userPersonalityProfiles)
            .values({ capturedAt, document: persistedDocument, metadata, userId, version })
            .returning({ id: userPersonalityProfiles.id });
          profileId = inserted.id;
        }

        await tx.insert(userPersonalityProfileHistories).values({
          capturedAt,
          document: persistedDocument,
          metadata,
          nextVersion: version,
          previousVersion,
          profileId,
          reasoning: outcome.reasoning ?? persistedDocument.conclusion,
          sourceIds: forward.sourceIds,
          userId,
        });

        return {
          document: persistedDocument,
          previousVersion,
          sources: metadata.sources,
          status: 'persisted' as const,
          version,
        };
      });

    try {
      return await writeRevision();
    } catch (error) {
      // Two first revisions race on a row that does not exist yet; the unique index decides and
      // the loser must not overwrite the winner either.
      if (!previous && isUniqueViolation(error)) {
        logSkip(userId, 'version_conflict');
        return { reason: 'version_conflict', status: 'skipped' };
      }
      throw error;
    }
  }

  private readPreviousProfile = async (userId: string): Promise<PreviousProfile | undefined> => {
    const [row] = await this.db
      .select({
        document: userPersonalityProfiles.document,
        id: userPersonalityProfiles.id,
        metadata: userPersonalityProfiles.metadata,
        version: userPersonalityProfiles.version,
      })
      .from(userPersonalityProfiles)
      .where(eq(userPersonalityProfiles.userId, userId))
      .limit(1);

    return row;
  };
}

export const buildPersonalityExtractorInput = (params: {
  language?: string;
  messageIds: string[];
  recentMessages?: string;
  retrievedContexts?: string[];
  retrievedIdentitiesContext?: string;
  sessionDate?: string;
  /** Source ids (topic ids) the round's messages came from; evidence must cite them exactly. */
  sourceIds: string[];
  topK?: number;
  /** User-role messages among `messageIds`, counted from the rows the collector read. */
  userMessageCount: number;
  username?: string;
}): PersonalityExtractionInput => ({
  language: params.language,
  messageIds: params.messageIds,
  recentMessages: params.recentMessages,
  retrievedContexts: params.retrievedContexts,
  retrievedIdentitiesContext: params.retrievedIdentitiesContext,
  sessionDate: params.sessionDate,
  sourceIds: params.sourceIds,
  topK: params.topK,
  userMessageCount: params.userMessageCount,
  username: params.username,
});

export const resolvePersonalityExtractionRuntime = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<{
  conclusionModel: string;
  model: string;
  runtimes: MemoryExtractionRuntimeOptions;
}> => {
  return resolveMemoryExtractionRuntime(db, userId);
};
