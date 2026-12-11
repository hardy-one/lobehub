import {
  messages,
  topics,
  userPersonalityProfiles,
  users,
  userSettings,
} from '@lobechat/database/schemas';
import {
  isSameMaterialWindow,
  readPersonalityMaterialWatermark,
  RetrievalUserMemoryContextProvider,
  RetrievalUserMemoryIdentitiesProvider,
} from '@lobechat/memory-user-memory';
import type { LLMRoleType } from '@lobechat/model-runtime';
import type { IdentityMemoryDetail } from '@lobechat/types';
import { and, desc, eq, inArray } from 'drizzle-orm';

import { UserMemoryModel } from '@/database/models/userMemory';
import type { LobeChatDatabase } from '@/database/type';
import { notEvalTopic } from '@/database/utils/evalTopic';
import { buildWorkspaceWhere } from '@/database/utils/workspace';
import { LayersEnum } from '@/types/userMemory';

import {
  countTokens,
  trimConversationsToTokenLimit,
  trimTextToTokenLimit,
} from '../extract/embeddings';
import { buildPersonalityExtractorInput, type PersonalityExtractionInput } from './input';

/**
 * Newest messages considered per run.
 *
 * 1000 is the material ceiling, not the real bound: the 200K token budget below decides how much
 * of that window reaches the prompt.
 */
const MESSAGE_LIMIT = 1000;
/**
 * Token budget for one round's personality material, independent of the five-layer extractor.
 *
 * Qwen3.8 Flash accepts 1M input tokens, but a profile refresh is a background job whose cost must
 * stay bounded: 200K leaves roughly 5x headroom for the prompt template, comparison memories and
 * the model's output inside that window. The old code borrowed the five-layer extractor's context
 * limit, which production left unset, so personality material actually had no bound.
 */
const MATERIAL_TOKEN_LIMIT = 200_000;
/**
 * Existing memories used as comparison material, per non-identity layer (20 in total).
 *
 * These memories are a reference for reading the round, not evidence: every judgement has to
 * quote the messages of the current round, so five per layer is enough to calibrate the reading
 * without turning the prompt into a memory dump.
 */
const MEMORY_LIMIT = 5;
/** Mirrors the five-layer extractor's hard-coded recall depth. */
const TOP_K = 10;

/** Roles that carry the user's own conversation; tool/system rows are never personality evidence. */
const EVIDENCE_ROLES: LLMRoleType[] = ['user', 'assistant'];

export type PersonalitySourceMessage = {
  content: string;
  createdAt: Date;
  id: string;
  role: LLMRoleType;
  /** Topic id of the message, used as the evidence `sourceId`. */
  sourceId?: string;
};

const escapeXmlText = (text: string) =>
  text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');

const escapeXmlAttribute = (text: string) => escapeXmlText(text).replaceAll('"', '&quot;');

/**
 * Recent conversation of one user across all topics.
 *
 * The five-layer extractor reads messages per topic; personality is a whole-account assessment,
 * so it reads the newest messages across topics instead. Eval dialogue stays out for the same
 * reason as the per-topic path: synthetic evaluation turns must never become the user's material.
 */
export const listRecentUserMessages = async (
  db: LobeChatDatabase,
  userId: string,
  limit = MESSAGE_LIMIT,
): Promise<PersonalitySourceMessage[]> => {
  const rows = await db
    .select({
      content: messages.content,
      createdAt: messages.createdAt,
      id: messages.id,
      role: messages.role,
      sourceId: messages.topicId,
    })
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(
      and(
        buildWorkspaceWhere({ userId }, messages),
        inArray(messages.role, EVIDENCE_ROLES),
        notEvalTopic(),
      ),
    )
    .orderBy(desc(messages.createdAt))
    .limit(limit);

  return rows
    .filter((row): row is typeof row & { content: string } =>
      Boolean(typeof row.content === 'string' && row.content.trim().length > 0),
    )
    .map((row) => ({
      content: row.content,
      createdAt: row.createdAt,
      id: row.id,
      role: (row.role ?? 'assistant') as LLMRoleType,
      sourceId: row.sourceId ?? undefined,
    }))
    .reverse();
};

/**
 * The newest conversation message the user owns, as a watermark.
 *
 * This is the cheap half of the material check: one indexed row instead of the thousand-message
 * window `listRecentUserMessages` renders and token-counts. A round whose newest message id equals
 * the id stored in the profile's `metadata.material` has no new conversation to read, so it is
 * skipped before material collection, runtime resolution or any model call.
 */
export const getLatestPersonalityMessage = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<null | PersonalitySourceMessage> => {
  const [row] = await db
    .select({
      content: messages.content,
      createdAt: messages.createdAt,
      id: messages.id,
      role: messages.role,
      sourceId: messages.topicId,
    })
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(
      and(
        buildWorkspaceWhere({ userId }, messages),
        inArray(messages.role, EVIDENCE_ROLES),
        notEvalTopic(),
      ),
    )
    .orderBy(desc(messages.createdAt))
    .limit(1);

  if (!row) return null;

  return {
    content: typeof row.content === 'string' ? row.content : '',
    createdAt: row.createdAt,
    id: row.id,
    role: (row.role ?? 'assistant') as LLMRoleType,
    sourceId: row.sourceId ?? undefined,
  };
};

/**
 * Whether the current material window was already consumed by the stored revision.
 *
 * `false` means "run the round": a first revision has no watermark, a newer message exists, or no
 * latest message could be read at all (in which case the service cannot prove the window is the
 * same one and must not starve a profile of updates).
 */
export const isPersonalityMaterialConsumed = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<boolean> => {
  const [profile] = await db
    .select({ metadata: userPersonalityProfiles.metadata })
    .from(userPersonalityProfiles)
    .where(eq(userPersonalityProfiles.userId, userId))
    .limit(1);

  const watermark = readPersonalityMaterialWatermark(profile?.metadata?.material);
  if (!watermark?.newestMessageId) return false;

  const latest = await getLatestPersonalityMessage(db, userId);
  return isSameMaterialWindow(watermark, latest?.id ?? null);
};

/**
 * Renders the round's messages as the personality prompt's `<recent_messages>` block. Every item
 * carries the message id (evidence `messageId`) and its topic id (evidence `sourceId`), because
 * the parser rejects evidence quoting ids that were not part of this round.
 */
export const formatRecentMessages = (rows: PersonalitySourceMessage[]): string => {
  const items = rows.map(
    (row) =>
      `<message id="${escapeXmlAttribute(row.id)}" role="${escapeXmlAttribute(row.role)}" created_at="${row.createdAt.toISOString()}"${row.sourceId ? ` source_id="${escapeXmlAttribute(row.sourceId)}"` : ''}>${escapeXmlText(row.content)}</message>`,
  );

  return `<recent_messages count="${rows.length}">\n${items.join('\n')}\n</recent_messages>`;
};

/**
 * Existing memories become the extractor's comparison material.
 *
 * NOTICE: this deliberately reads the newest entries per layer instead of reusing the five-layer
 * extractor's hybrid (embedding + FTS) search. Personality is a user-global assessment, so there
 * is no topic query to embed against, and grounding it must not require a working embedding
 * provider: an embedding failure here would turn an otherwise usable round into a failure after
 * the messages were already read. Recent entries carry the same grounding signal.
 */
const buildRetrievedMemoryContexts = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<string[]> => {
  const memoryModel = new UserMemoryModel(db, userId);
  const [activities, contexts, experiences, preferences] = await Promise.all([
    memoryModel.listMemories({ layer: LayersEnum.Activity, order: 'desc', pageSize: MEMORY_LIMIT }),
    memoryModel.listMemories({ layer: LayersEnum.Context, order: 'desc', pageSize: MEMORY_LIMIT }),
    memoryModel.listMemories({
      layer: LayersEnum.Experience,
      order: 'desc',
      pageSize: MEMORY_LIMIT,
    }),
    memoryModel.listMemories({
      layer: LayersEnum.Preference,
      order: 'desc',
      pageSize: MEMORY_LIMIT,
    }),
  ]);

  if (!activities.length && !contexts.length && !experiences.length && !preferences.length) {
    return [];
  }

  const provider = new RetrievalUserMemoryContextProvider({
    retrievedMemories: {
      activities: activities.map((item) => item.activity),
      contexts: contexts.map((item) => item.context),
      experiences: experiences.map((item) => item.experience),
      preferences: preferences.map((item) => item.preference),
    },
  });
  const built = await provider.buildContext(userId, `personality:${userId}`);

  return [built.context];
};

const buildRetrievedIdentitiesContext = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<string | undefined> => {
  const memoryModel = new UserMemoryModel(db, userId);
  const identities = (await memoryModel.getAllIdentitiesWithMemory()).map((item) => ({
    ...item,
    layer: LayersEnum.Identity,
  })) as IdentityMemoryDetail[];

  if (!identities.length) return undefined;

  const provider = new RetrievalUserMemoryIdentitiesProvider({ retrievedIdentities: identities });

  return (await provider.buildContext(userId, `personality:${userId}`)).context;
};

const countMessageContentTokens = async (messages: PersonalitySourceMessage[]) => {
  const counts = await Promise.all(messages.map((message) => countTokens(message.content)));

  return counts.reduce((total, count) => total + count, 0);
};

/**
 * Keeps the newest material that fits one round's budget.
 *
 * The shared trimmer budgets message bodies only, but the prompt also carries the `<message …>`
 * wrappers. Fold that overhead into the same budget with one second pass: it keeps a suffix of the
 * first result, so every wrapper counted in the overhead is either unchanged or gone.
 */
const trimPersonalityMaterial = async (messages: PersonalitySourceMessage[]) => {
  const trimOptions = { sentenceBoundary: true } as const;
  const ctx = { countTokens, trimTextToTokenLimit };

  let trimmed = await trimConversationsToTokenLimit(
    ctx,
    messages,
    MATERIAL_TOKEN_LIMIT,
    trimOptions,
  );

  const renderedTokens = await countTokens(formatRecentMessages(trimmed));
  if (renderedTokens > MATERIAL_TOKEN_LIMIT) {
    const wrapperTokens = renderedTokens - (await countMessageContentTokens(trimmed));
    if (wrapperTokens > 0) {
      trimmed = await trimConversationsToTokenLimit(
        ctx,
        trimmed,
        Math.max(1, MATERIAL_TOKEN_LIMIT - wrapperTokens),
        trimOptions,
      );
    }
  }

  return trimmed;
};

const readUserProfile = async (db: LobeChatDatabase, userId: string) => {
  // Read straight from the account row: a display name and a response language do not justify
  // decrypting the user's key vaults outside the runtime resolution.
  const [row] = await db
    .select({
      firstName: users.firstName,
      fullName: users.fullName,
      lastName: users.lastName,
      settingsGeneral: userSettings.general,
    })
    .from(users)
    .leftJoin(userSettings, eq(users.id, userSettings.id))
    .where(eq(users.id, userId))
    .limit(1);

  const general = row?.settingsGeneral as { responseLanguage?: string } | null | undefined;
  const username =
    row?.fullName || `${row?.firstName ?? ''} ${row?.lastName ?? ''}`.trim() || 'User';

  return { language: general?.responseLanguage, username };
};

/**
 * Collects the real material one personality round needs, or `null` when the user has no recent
 * conversation to assess.
 *
 * `null` is the "skip" signal: the caller must not resolve a model runtime or spend an LLM call on
 * a round with no User utterances, because every personality claim has to be quoted from them.
 * Memory retrieval failures degrade to "no comparison material" instead of failing the round —
 * the messages are the evidence, the memories are only a reference.
 */
export const collectPersonalityExtractionMaterial = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<PersonalityExtractionInput | null> => {
  const [profile, recentMessages] = await Promise.all([
    readUserProfile(db, userId),
    listRecentUserMessages(db, userId),
  ]);

  if (recentMessages.length === 0) return null;

  const trimmed = await trimPersonalityMaterial(recentMessages);

  if (trimmed.length === 0) return null;

  let retrievedContexts: string[] = [];
  let retrievedIdentitiesContext: string | undefined;
  try {
    [retrievedContexts, retrievedIdentitiesContext] = await Promise.all([
      buildRetrievedMemoryContexts(db, userId),
      buildRetrievedIdentitiesContext(db, userId),
    ]);
  } catch (error) {
    console.warn('[personality-extraction] memory retrieval failed, continuing without it', {
      error,
      userId,
    });
  }

  const sourceIds = Array.from(
    new Set(trimmed.map((message) => message.sourceId).filter((id): id is string => Boolean(id))),
  );

  return buildPersonalityExtractorInput({
    language: profile.language,
    messageIds: trimmed.map((message) => message.id),
    recentMessages: formatRecentMessages(trimmed),
    retrievedContexts,
    retrievedIdentitiesContext,
    sessionDate: trimmed.at(-1)?.createdAt.toISOString(),
    sourceIds,
    topK: TOP_K,
    // Counted from the trimmed rows rather than from the rendered block: the service applies the
    // minimum-material threshold, and only this layer still knows each row's role.
    userMessageCount: trimmed.filter((message) => message.role === 'user').length,
    username: profile.username,
  });
};
