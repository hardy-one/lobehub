import {
  userPersonalityProfileHistories,
  userPersonalityProfiles,
} from '@lobechat/database/schemas';
import type { UserPersonalityDocument } from '@lobechat/types';
import { eq } from 'drizzle-orm';

import type { LobeChatDatabase } from '@/database/type';
import { PersonalityExtractor } from '@/memory-user-memory/extractors/personality';
import type { MemoryExtractionRuntimeOptions } from '@/memory-user-memory/services/extractExecutor';
import { parseMemoryExtractionConfig } from '@/server/globalConfig/parseMemoryExtractionConfig';
import { resolveMemoryExtractionRuntime } from '@/server/services/memory/userMemory/extract';

const PROMPT_VERSION = 'personality-extraction-v1';
const EXTRACTION_INTERVAL_MS = 24 * 60 * 60 * 1000;

export type PersonalityExtractionInput = {
  capturedAt?: Date;
  language?: string;
  messageIds: string[];
  /** Rendered `<recent_messages>` block. Without it the extractor has no User utterance to quote. */
  recentMessages?: string;
  retrievedContexts?: string[];
  retrievedIdentitiesContext?: string;
  sessionDate?: string;
  sourceIds: string[];
  topK?: number;
  username?: string;
};

export type PersonalityExtractionResult =
  | { reason: 'disabled'; status: 'skipped' }
  | { reason: 'no_material'; status: 'skipped' }
  | { reason: 'within_interval'; status: 'skipped' }
  | {
      document: UserPersonalityDocument;
      previousVersion: number | null;
      status: 'persisted';
      version: number;
    };

export type PersonalityRuntimeResolver = (userId: string) => Promise<{
  model: string;
  runtimes: MemoryExtractionRuntimeOptions;
}>;

export const isPersonalityExtractionEnabled = () =>
  parseMemoryExtractionConfig().featureFlags.enablePersonalityExtraction;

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

const PROFILE_WRITE_ATTEMPTS = 3;

/**
 * The first revision of a user has no row to lock, so two concurrent first runs both see none and
 * the unique per-user index rejects the loser. Replaying the transaction after that error lets it
 * read the committed row and write the next version instead of failing the workflow step (whose
 * retry would pay for the extraction's model calls again).
 */
const retryOnProfileInsertConflict = async <T>(write: () => Promise<T>): Promise<T> => {
  for (let attempt = 1; ; attempt += 1) {
    try {
      return await write();
    } catch (error) {
      if (attempt >= PROFILE_WRITE_ATTEMPTS || !isUniqueViolation(error)) throw error;
    }
  }
};

/**
 * Runs personality extraction once per user per 24h and persists one profile revision.
 *
 * The flag, material and rate-limit checks happen before any runtime or model work: a round with
 * no recent User utterance cannot produce evidence, so it must not spend a model call. The write
 * path takes a `FOR UPDATE` lock on the unique per-user profile row, so two concurrent triggers
 * serialize on the same user and produce consecutive versions; the first insert has no row to lock
 * yet, so the unique index rejects the loser and the transaction is replayed once it can see the
 * committed row.
 */
export class UserPersonalityExtractionService {
  constructor(
    private readonly db: LobeChatDatabase,
    private readonly resolveRuntime: PersonalityRuntimeResolver,
    private readonly now: () => Date = () => new Date(),
  ) {}

  async extract(
    userId: string,
    input: PersonalityExtractionInput,
  ): Promise<PersonalityExtractionResult> {
    if (!isPersonalityExtractionEnabled()) {
      logSkip(userId, 'feature_flag_disabled');
      return { reason: 'disabled', status: 'skipped' };
    }
    // No message ids and no rendered conversation means there is nothing to quote: the extractor
    // can only return an evidence-free profile, which the parser refuses. Skip before resolving a
    // runtime so an empty round never reaches a model.
    if (input.messageIds.length === 0 && !input.recentMessages?.trim()) {
      logSkip(userId, 'no_material');
      return { reason: 'no_material', status: 'skipped' };
    }

    // NOTICE: this precheck stays outside the write transaction on purpose. Reading it under the
    // `FOR UPDATE` lock would mean holding a row lock across the extractor's model calls (minutes,
    // not milliseconds), which blocks the same user's hourly workflow and can outlive the lock
    // timeout. Two overlapping triggers therefore can both extract; the lock and version increment
    // still produce consecutive versions, and the duplicate costs one extra round for one user.
    const [latest] = await this.db
      .select({ capturedAt: userPersonalityProfiles.capturedAt })
      .from(userPersonalityProfiles)
      .where(eq(userPersonalityProfiles.userId, userId))
      .limit(1);
    if (latest && this.now().getTime() - latest.capturedAt.getTime() < EXTRACTION_INTERVAL_MS) {
      logSkip(userId, 'within_24h');
      return { reason: 'within_interval', status: 'skipped' };
    }

    const { model, runtimes } = await this.resolveRuntime(userId);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model,
      modelRuntime: runtimes.layerExtractor,
    });
    const document = await extractor.structuredCall({
      language: input.language,
      messageIds: input.messageIds,
      recentMessages: input.recentMessages,
      retrievedContexts: input.retrievedContexts,
      retrievedIdentitiesContext: input.retrievedIdentitiesContext,
      sessionDate: input.sessionDate,
      sourceIds: input.sourceIds,
      topK: input.topK,
      username: input.username,
    });

    const { agentLayerExtractor } = parseMemoryExtractionConfig();
    const capturedAt = input.capturedAt ?? this.now();
    const metadata = {
      model,
      promptVersion: PROMPT_VERSION,
      provider: agentLayerExtractor.provider,
    };

    const writeRevision = () =>
      this.db.transaction(async (tx) => {
        const [existing] = await tx
          .select({ id: userPersonalityProfiles.id, version: userPersonalityProfiles.version })
          .from(userPersonalityProfiles)
          .where(eq(userPersonalityProfiles.userId, userId))
          .limit(1)
          .for('update');

        const previousVersion = existing?.version ?? null;
        const version = previousVersion === null ? 1 : previousVersion + 1;
        const profileId =
          existing?.id ??
          (
            await tx
              .insert(userPersonalityProfiles)
              .values({
                capturedAt,
                document,
                metadata,
                userId,
                version,
              })
              .returning({ id: userPersonalityProfiles.id })
          )[0].id;

        if (existing) {
          await tx
            .update(userPersonalityProfiles)
            .set({ capturedAt, document, metadata, updatedAt: capturedAt, version })
            .where(eq(userPersonalityProfiles.id, profileId));
        }

        await tx.insert(userPersonalityProfileHistories).values({
          capturedAt,
          document,
          metadata,
          nextVersion: version,
          previousVersion,
          profileId,
          reasoning: document.conclusion,
          sourceIds: input.sourceIds,
          userId,
        });

        return { document, previousVersion, status: 'persisted' as const, version };
      });

    return retryOnProfileInsertConflict(writeRevision);
  }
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
  username: params.username,
});

export const resolvePersonalityExtractionRuntime = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<{ model: string; runtimes: MemoryExtractionRuntimeOptions }> => {
  return resolveMemoryExtractionRuntime(db, userId);
};
