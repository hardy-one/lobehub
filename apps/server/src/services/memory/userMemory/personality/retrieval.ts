import {
  messages,
  topics,
  userPersonalityProfiles,
  users,
  userSettings,
} from '@lobechat/database/schemas';
import {
  readPersonalityMaterialWatermark,
  RetrievalUserMemoryContextProvider,
  RetrievalUserMemoryIdentitiesProvider,
} from '@lobechat/memory-user-memory';
import type { LLMRoleType } from '@lobechat/model-runtime';
import type { IdentityMemoryDetail, PersonalityMaterialCursor } from '@lobechat/types';
import { and, asc, eq, gt, inArray, or, type SQL, sql } from 'drizzle-orm';

import { createdAtIso, messageStrictlyAfter } from '@/database/models/message/cursorWindow';
import { UserMemoryModel } from '@/database/models/userMemory';
import type { LobeChatDatabase } from '@/database/type';
import { notEvalTopic } from '@/database/utils/evalTopic';
import { buildWorkspaceWhere } from '@/database/utils/workspace';
import { LayersEnum } from '@/types/userMemory';

import {
  countTokens,
  trimTextToTokenLimit,
  trimTextToTokenLimitAtSentenceBoundary,
} from '../extract/embeddings';
import {
  buildPersonalityExtractorInput,
  MIN_USER_MESSAGES_FOR_EXTRACTION,
  type PersonalityExtractionInput,
} from './input';
import {
  PERSONALITY_STAGED_SAMPLE_MAX_COUNT,
  personalityMetadataRevisionMatches,
  type PersonalityStagedSample,
  readPersonalityMetadataRevision,
  readPersonalityScanCursor,
  readPersonalityStagedSamples,
} from './progress';

/**
 * Messages one round reads at most.
 *
 * This is a read bound, not the material ceiling: the 200K token budget below decides how much of
 * the window reaches the prompt. Reading forward from the cursor means a backlog is caught up in
 * `limit`-sized rounds from the oldest unprocessed message, so nothing is skipped by growing.
 */
const UNPROCESSED_MESSAGE_LIMIT = 200;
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
 * Messages one scan may accumulate while it looks for enough User material.
 *
 * The batch bound alone is not enough. A conversation that is mostly assistant turns puts very few
 * User utterances in the first 200 rows, and a round that stopped there would report
 * `insufficient_material` without advancing the cursor — then read the same 200 rows again next
 * hour, forever. The scan therefore keeps reading forward, five batches at most, until the floor is
 * met, the token budget is spent, or the history runs out. Every iteration moves the boundary, so a
 * sparse conversation converges instead of pinning the round to one window.
 */
const MATERIAL_SCAN_MESSAGE_LIMIT = 1000;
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
/** A single staged User sample is capped so metadata cannot grow with one huge message. */
const STAGED_SAMPLE_MAX_TOKENS = 4_000;
/** Total token cap for all staged User samples, further bounded by the round's own budget. */
const STAGED_SAMPLE_TOTAL_TOKENS = 20_000;
/** An oversized head message keeps a fraction of the budget so following messages can still fit. */
const OVERSIZED_HEAD_BUDGET_SHARE = 0.25;
/** Without a persisted profile there is nowhere to checkpoint; scan further before giving up. */
const NO_PROFILE_SCAN_MESSAGE_LIMIT = MATERIAL_SCAN_MESSAGE_LIMIT * 10;

/** Roles that carry the user's own conversation; tool/system rows are never personality evidence. */
const EVIDENCE_ROLES: LLMRoleType[] = ['user', 'assistant'];

export type PersonalitySourceMessage = {
  content: string;
  createdAt: Date;
  /** Exact database timestamp for cursor comparisons; `createdAt` is millisecond-truncated. */
  createdAtIso: string;
  id: string;
  role: LLMRoleType;
  /** Topic id of the message, used as the evidence `sourceId`. */
  sourceId?: string;
};

const escapeXmlText = (text: string) =>
  text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');

const escapeXmlAttribute = (text: string) => escapeXmlText(text).replaceAll('"', '&quot;');

/** An empty or whitespace-only body carries nothing to assess and is not material. */
const hasMessageContent = sql`length(btrim(coalesce(${messages.content}, ''))) > 0`;

/**
 * The scope every personality message read shares.
 *
 * Eval dialogue stays out for the same reason as the five-layer per-topic path: synthetic
 * evaluation turns must never become the user's material.
 */
const personalityMessageScope = (userId: string) =>
  and(
    buildWorkspaceWhere({ userId }, messages),
    inArray(messages.role, EVIDENCE_ROLES),
    notEvalTopic(),
    hasMessageContent,
  );

const toDate = (value: null | string): Date | null => {
  if (!value) return null;
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
};

/**
 * "Not processed yet", expressed against the stored cursor.
 *
 * `(createdAt, id) > (cursorAt, cursorId)` is the contiguous forward read: the pair keeps two
 * messages written in the same instant ordered the same way the read orders them, so a boundary
 * sharing a timestamp cannot be skipped or repeated.
 *
 * `createdAt > lastRunAt` adds the rows a writer stamped behind the cursor. A round stamps
 * `lastRunAt` after its own reads, so a row it actually included can never come back through this
 * branch; what the branch still covers is a row written later but carrying an older timestamp — an
 * import of old conversation, or a writer whose clock lags. Without the branch such a row
 * sits behind the cursor for good, because the cursor only ever moves forward.
 *
 * `undefined` means "no cursor": the first round has no lower bound, so it reads from the oldest
 * material — see `listUnprocessedUserMessages` for why it does not start from the newest batch.
 */
const unprocessedMessagesWhere = (cursor: null | PersonalityMaterialCursor): SQL | undefined => {
  const cursorAt = cursor?.cursorAt ?? null;
  const lastRunAt = toDate(cursor?.lastRunAt ?? null);
  if (!cursorAt && !lastRunAt) return undefined;

  const afterCursor = cursorAt
    ? cursor?.cursorId
      ? messageStrictlyAfter({ createdAt: cursorAt, id: cursor.cursorId })
      : gt(messages.createdAt, sql`${cursorAt}::timestamptz`)
    : undefined;
  const arrivedAfterRoundStart = lastRunAt ? gt(messages.createdAt, lastRunAt) : undefined;

  if (afterCursor && arrivedAfterRoundStart) return or(afterCursor, arrivedAfterRoundStart);

  return afterCursor ?? arrivedAfterRoundStart;
};

const readMessageColumns = {
  content: messages.content,
  createdAt: messages.createdAt,
  createdAtIso,
  id: messages.id,
  role: messages.role,
  sourceId: messages.topicId,
};

const toSourceMessages = (
  rows: {
    content: null | string;
    createdAt: Date;
    createdAtIso: string;
    id: string;
    role: null | string;
    sourceId: null | string;
  }[],
): PersonalitySourceMessage[] =>
  rows.map((row) => ({
    content: row.content ?? '',
    createdAt: row.createdAt,
    createdAtIso: row.createdAtIso,
    id: row.id,
    role: (row.role ?? 'assistant') as LLMRoleType,
    sourceId: row.sourceId ?? undefined,
  }));

/**
 * Conversation of one user that no round has consumed yet, oldest first.
 *
 * Personality is a whole-account assessment, so the read spans topics instead of one conversation.
 * Reading forward from the cursor is what makes a backlog converge: the oldest unprocessed
 * messages go first, and every later round continues from where this one stopped.
 *
 * A first round has no lower bound, so it starts at the oldest material as well. The alternative —
 * starting from the newest batch — would put everything older behind a cursor that only ever moves
 * forward, and those messages could never be read at all. Starting at the oldest batch means the
 * profile is built forward instead: an account whose whole history fits in one round (the usual
 * case) still reads everything, and a larger archive is caught up batch by batch rather than
 * silently dropped.
 */
export const listUnprocessedUserMessages = async (
  db: LobeChatDatabase,
  userId: string,
  cursor: null | PersonalityMaterialCursor,
  limit = UNPROCESSED_MESSAGE_LIMIT,
): Promise<PersonalitySourceMessage[]> => {
  const rows = await db
    .select(readMessageColumns)
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(and(personalityMessageScope(userId), unprocessedMessagesWhere(cursor)))
    .orderBy(asc(messages.createdAt), asc(messages.id))
    .limit(limit);

  return toSourceMessages(rows);
};

/**
 * Repairs a cursor that names a message without its timestamp.
 *
 * `metadata.material` written before the cursor shape could carry `cursorId` — or the legacy
 * `newestMessageId` — with no time next to it. An id alone cannot bound the read, and dropping the
 * bound would replay the whole history into the prompt, so the message's own `createdAt` is looked
 * up once. If that message is gone the cursor is returned as it stands and the replay is logged
 * instead of happening silently.
 */
const resolveMaterialCursorAt = async <T extends PersonalityMaterialCursor>(
  db: LobeChatDatabase,
  cursor: null | T,
): Promise<null | T> => {
  if (!cursor?.cursorId || cursor.cursorAt) return cursor;

  const [row] = await db
    .select({ createdAt: createdAtIso })
    .from(messages)
    .where(eq(messages.id, cursor.cursorId))
    .limit(1);

  if (!row) {
    console.warn('[personality-extraction] material cursor names an unknown message', {
      cursorId: cursor.cursorId,
    });
    return cursor;
  }

  return { ...cursor, cursorAt: row.createdAt };
};

/**
 * Whether the user has any message the stored forward cursor has not consumed.
 *
 * This is the cheap gate in front of a round: one `limit 1` read instead of the material query
 * and a model call.
 */
export const hasUnprocessedPersonalityMessages = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<boolean> => {
  const [profile] = await db
    .select({ metadata: userPersonalityProfiles.metadata })
    .from(userPersonalityProfiles)
    .where(eq(userPersonalityProfiles.userId, userId))
    .limit(1);

  if (readPersonalityStagedSamples(profile?.metadata?.stagedSamples).length > 0) return true;

  const storedScan = readPersonalityScanCursor(profile?.metadata?.scan);
  const material = await resolveMaterialCursorAt(
    db,
    storedScan ?? readPersonalityMaterialWatermark(profile?.metadata?.material),
  );

  const [row] = await db
    .select({ id: messages.id })
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(and(personalityMessageScope(userId), unprocessedMessagesWhere(material)))
    .limit(1);

  return Boolean(row);
};

/**
 * Renders the round's messages as the personality prompt's `<recent_messages>` block. Every item
 * carries the message id (evidence `messageId`) and its topic id (evidence `sourceId`), because
 * the parser rejects evidence quoting ids that were not part of this round.
 */
const renderMessageItem = (row: PersonalitySourceMessage): string =>
  `<message id="${escapeXmlAttribute(row.id)}" role="${escapeXmlAttribute(row.role)}" created_at="${row.createdAt.toISOString()}"${row.sourceId ? ` source_id="${escapeXmlAttribute(row.sourceId)}"` : ''}>${escapeXmlText(row.content)}</message>`;

export const formatRecentMessages = (rows: PersonalitySourceMessage[]): string => {
  const items = rows.map((row) => renderMessageItem(row));

  return `<recent_messages count="${rows.length}">\n${items.join('\n')}\n</recent_messages>`;
};

/**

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
  const [activities, contexts, preferences] = await Promise.all([
    memoryModel.listMemories({ layer: LayersEnum.Activity, order: 'desc', pageSize: MEMORY_LIMIT }),
    memoryModel.listMemories({ layer: LayersEnum.Context, order: 'desc', pageSize: MEMORY_LIMIT }),
    memoryModel.listMemories({
      layer: LayersEnum.Preference,
      order: 'desc',
      pageSize: MEMORY_LIMIT,
    }),
  ]);

  if (!activities.length && !contexts.length && !preferences.length) {
    return [];
  }

  const provider = new RetrievalUserMemoryContextProvider({
    retrievedMemories: {
      activities: activities.map((item) => item.activity),
      contexts: contexts.map((item) => item.context),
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

/**
 * One message plus what its rendered `<message …>` element costs in the round's budget.
 *
 * Priced once, while reading: the budget and the prompt then agree on what a row costs, instead of
 * measuring bodies here and wrappers somewhere else.
 */
type PricedMessage = {
  cost: number;
  message: PersonalitySourceMessage;
};

const priceMessages = async (rows: PersonalitySourceMessage[]): Promise<PricedMessage[]> =>
  Promise.all(
    rows.map(async (message) => ({
      cost: await countTokens(renderMessageItem(message)),
      message,
    })),
  );

const countMaterialTokens = (rows: PersonalitySourceMessage[]) =>
  countTokens(formatRecentMessages(rows));

/** Where the next page of one scan starts: past the last row it already read. */
const pageCursor = (rows: PersonalitySourceMessage[]): PersonalityMaterialCursor | null => {
  const last = rows.at(-1);
  if (!last) return null;

  // No run stamp on a page boundary. `lastRunAt` belongs to the round, and reusing the stored one
  // would hand the same late rows back on every page.
  return { cursorAt: last.createdAtIso, cursorId: last.id, lastRunAt: null };
};

const countUserMessages = (rows: PersonalitySourceMessage[]) =>
  rows.filter((row) => row.role === 'user').length;

/** The block's own envelope: the opening and closing tags, with their line breaks. */
const materialEnvelope = (count: number) =>
  `<recent_messages count="${count}">\n</recent_messages>`;

const trimVerbatimContent = async (content: string, contentLimit: number): Promise<string> => {
  // `trimTextToTokenLimit` rebuilds punctuation-separated segments joined by spaces, so when that
  // rewrite would stop the kept text being a verbatim slice of the message, the cut moves to a
  // sentence boundary and the quote stays exactly what the user wrote.
  const plain = await trimTextToTokenLimit(content, contentLimit);
  const verbatim = Boolean(plain.trim()) && content.includes(plain);

  return verbatim ? plain : trimTextToTokenLimitAtSentenceBoundary(content, contentLimit);
};

/**
 * Takes the head of an ordered material list that fits one round's budget.
 *
 * Head, not tail: the cursor names the last message a round included and only ever moves forward,
 * so a budget that dropped the *oldest* rows of a batch would leave them behind the cursor for
 * good. Dropping the newest end instead means the next round starts exactly where this one stopped.
 *
 * A message larger than the whole budget cannot be read whole. That single row keeps its newest end
 * (cut at a sentence boundary) so the round can still quote it, and the cursor moves past it
 * deliberately: holding the cursor would re-read the same oversized row every round, and never
 * progress. When other rows follow, the oversized head keeps only a fraction of the budget so those
 * rows can still join the same round instead of being starved by it forever.
 */
const takeMaterialHead = async <T extends PricedMessage>(
  scanned: T[],
  tokenLimit: number,
): Promise<T[]> => {
  const kept: T[] = [];
  const envelopeCost = await countTokens(materialEnvelope(scanned.length));
  let remaining = tokenLimit - envelopeCost;

  for (const entry of scanned) {
    if (entry.cost <= remaining) {
      kept.push(entry);
      remaining -= entry.cost;
      continue;
    }

    if (kept.length === 0) {
      const wrapper = await countTokens(renderMessageItem({ ...entry.message, content: '' }));
      const fullContentLimit = Math.max(1, tokenLimit - envelopeCost - wrapper);
      const contentLimit =
        scanned.length > 1
          ? Math.max(
              1,
              Math.min(
                fullContentLimit,
                Math.floor(fullContentLimit * OVERSIZED_HEAD_BUDGET_SHARE),
              ),
            )
          : fullContentLimit;

      // One message larger than the whole budget: truncate its content instead of dropping the row,
      // so the cursor can still move past material no budget can hold.
      const trimmed = await trimVerbatimContent(entry.message.content, contentLimit);
      const trimmedMessage = { ...entry.message, content: trimmed || entry.message.content };
      const trimmedCost = await countTokens(renderMessageItem(trimmedMessage));
      kept.push({ ...entry, cost: trimmedCost, message: trimmedMessage });
      remaining = Math.max(0, remaining - trimmedCost);
      continue;
    }

    break;
  }

  // Per-element costs are not exactly additive once the rows are joined, so the rendered block has
  // the last word. The estimate is a few tokens optimistic at most, so this drops the straddling row
  // and nothing else. Popping the tail preserves each source's contiguous prefix.
  while (
    kept.length > 0 &&
    (await countMaterialTokens(kept.map((entry) => entry.message))) > tokenLimit
  )
    kept.pop();

  if (kept.length === 0 && scanned[0]) {
    const entry = scanned[0];
    const wrapper = await countTokens(renderMessageItem({ ...entry.message, content: '' }));
    const contentLimit = Math.max(1, tokenLimit - envelopeCost - wrapper);
    const trimmed = await trimVerbatimContent(entry.message.content, contentLimit);
    const trimmedMessage = { ...entry.message, content: trimmed || entry.message.content };
    const trimmedCost = await countTokens(renderMessageItem(trimmedMessage));
    kept.push({ ...entry, cost: trimmedCost, message: trimmedMessage });
  }

  return kept;
};

const stagedSampleBudgets = (tokenLimit: number) => ({
  perSample: Math.max(1, Math.min(STAGED_SAMPLE_MAX_TOKENS, Math.floor(tokenLimit / 4))),
  total: Math.max(1, Math.min(STAGED_SAMPLE_TOTAL_TOKENS, Math.floor(tokenLimit / 2))),
});

const capStagedSampleMessage = async (
  message: PersonalitySourceMessage,
  maxTokens: number,
): Promise<PersonalitySourceMessage> => {
  const currentCost = await countTokens(renderMessageItem(message));
  if (currentCost <= maxTokens) return message;

  const wrapper = await countTokens(renderMessageItem({ ...message, content: '' }));
  const contentLimit = Math.max(1, maxTokens - wrapper);
  const trimmed = await trimVerbatimContent(message.content, contentLimit);

  return { ...message, content: trimmed || message.content };
};

const restoreStagedSamples = async (
  records: PersonalityStagedSample[],
  tokenLimit: number,
): Promise<PricedMessage[]> => {
  const budgets = stagedSampleBudgets(tokenLimit);
  const restored: PricedMessage[] = [];
  let totalCost = 0;

  for (const record of records) {
    const message = await capStagedSampleMessage(
      {
        content: record.content,
        createdAt: new Date(record.createdAt),
        createdAtIso: record.createdAt,
        id: record.id,
        role: 'user',
        sourceId: record.sourceId,
      },
      budgets.perSample,
    );
    const cost = await countTokens(renderMessageItem(message));
    if (restored.length > 0 && totalCost + cost > budgets.total) break;

    restored.push({ cost, message });
    totalCost += cost;
  }

  return restored;
};

const buildStagedRecords = async (
  messages: PersonalitySourceMessage[],
  tokenLimit: number,
): Promise<PersonalityStagedSample[]> => {
  const budgets = stagedSampleBudgets(tokenLimit);
  const records: PersonalityStagedSample[] = [];
  let totalCost = 0;

  for (const message of messages) {
    if (records.length > 0 && totalCost >= budgets.total) break;
    if (records.length >= PERSONALITY_STAGED_SAMPLE_MAX_COUNT) break;

    const capped = await capStagedSampleMessage(message, budgets.perSample);
    const cost = await countTokens(renderMessageItem(capped));
    if (records.length > 0 && totalCost + cost > budgets.total) break;

    records.push({
      content: capped.content,
      cost,
      createdAt: capped.createdAtIso,
      id: capped.id,
      ...(capped.sourceId ? { sourceId: capped.sourceId } : {}),
    });
    totalCost += cost;
  }

  return records;
};

const buildForwardInput = async (params: {
  collectedAt: Date;
  db: LobeChatDatabase;
  profile: Awaited<ReturnType<typeof readUserProfile>>;
  rows: PersonalitySourceMessage[];
  userId: string;
}): Promise<PersonalityExtractionInput | null> => {
  const { collectedAt, db, profile, rows, userId } = params;
  if (rows.length === 0) return null;

  // The newest message this round actually included. The next round's cursor starts right after it,
  // which is why the budget keeps the head: the rows it dropped are still unprocessed.
  const newest = rows.at(-1)!;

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
    new Set(rows.map((message) => message.sourceId).filter((id): id is string => Boolean(id))),
  );

  return buildPersonalityExtractorInput({
    collectedAt: collectedAt.toISOString(),
    language: profile.language,
    messageIds: rows.map((message) => message.id),
    // The same rows, structured: the extractor cuts them into windows and verifies every quotation
    // against the message it cites, which the rendered block cannot prove.
    messages: rows.map((message) => ({
      content: message.content,
      createdAt: message.createdAt,
      id: message.id,
      role: message.role === 'user' ? 'user' : 'assistant',
      ...(message.sourceId ? { sourceId: message.sourceId } : {}),
    })),
    recentMessages: formatRecentMessages(rows),
    retrievedContexts,
    retrievedIdentitiesContext,
    sessionDate: newest.createdAtIso,
    sourceIds,
    topK: TOP_K,
    // Counted from the trimmed rows rather than from the rendered block: the service applies the
    // minimum-material threshold, and only this layer still knows each row's role.
    userMessageCount: countUserMessages(rows),
    username: profile.username,
  });
};

const readUserProfile = async (db: LobeChatDatabase, userId: string) => {
  // Read straight from the account row: a display name and a response language do not justify
  // decrypting the user's key vaults outside the runtime resolution. The personality row comes
  // along for its material cursor, scan position, staged samples and metadata revision.
  const [row] = await db
    .select({
      firstName: users.firstName,
      fullName: users.fullName,
      lastName: users.lastName,
      profileId: userPersonalityProfiles.id,
      profileMetadata: userPersonalityProfiles.metadata,
      settingsGeneral: userSettings.general,
    })
    .from(users)
    .leftJoin(userSettings, eq(users.id, userSettings.id))
    .leftJoin(userPersonalityProfiles, eq(userPersonalityProfiles.userId, users.id))
    .where(eq(users.id, userId))
    .limit(1);

  const general = row?.settingsGeneral as { responseLanguage?: string } | null | undefined;
  const username =
    row?.fullName || `${row?.firstName ?? ''} ${row?.lastName ?? ''}`.trim() || 'User';
  const metadata = row?.profileMetadata ?? null;

  const materialCursor = await resolveMaterialCursorAt(
    db,
    readPersonalityMaterialWatermark(metadata?.material),
  );
  const storedScan = readPersonalityScanCursor(metadata?.scan);
  const resolvedScan = storedScan ? await resolveMaterialCursorAt(db, storedScan) : null;
  const scanCursor = resolvedScan ?? materialCursor;

  return {
    cursor: materialCursor,
    hasProfile: Boolean(row?.profileId),
    language: general?.responseLanguage,
    metadata,
    revision: readPersonalityMetadataRevision(metadata),
    scanCursor,
    stagedSamples: readPersonalityStagedSamples(metadata?.stagedSamples),
    username,
  };
};

/** Wall-clock and budget seams of the collector. Both have production defaults. */
export type ExtractionMaterialOptions = {
  /** Token budget of one round's material; tests read the head and scan rules with a small one. */
  materialTokenLimit?: number;
  /** Clock seam for the instant stored as the cursor's `lastRunAt`. */
  now?: () => Date;
};

/**
 * Collects the real material one personality round needs, or `null` when every message has already
 * been consumed.
 *
 * `null` is the "skip" signal: the caller must not resolve a model runtime or spend an LLM call on
 * a round with nothing new to read. Memory retrieval failures degrade to "no comparison material"
 * instead of failing the round — the messages are the evidence, the memories are only a reference.
 */
export const collectPersonalityExtractionMaterial = async (
  db: LobeChatDatabase,
  userId: string,
  options: ExtractionMaterialOptions = {},
): Promise<PersonalityExtractionInput | null> => {
  const tokenLimit = options.materialTokenLimit ?? MATERIAL_TOKEN_LIMIT;
  // Material, scan progress and staged samples are read first: the message query starts from the
  // scan position and never re-reads the filler segments a previous round already advanced past.
  const profile = await readUserProfile(db, userId);

  const stagedPriced = await restoreStagedSamples(profile.stagedSamples, tokenLimit);
  const scanned: PricedMessage[] = [];
  let boundary: null | PersonalityMaterialCursor = profile.scanCursor;
  let lastScanned: PersonalitySourceMessage | null = null;
  const scanLimit = profile.hasProfile
    ? MATERIAL_SCAN_MESSAGE_LIMIT
    : NO_PROFILE_SCAN_MESSAGE_LIMIT;

  while (true) {
    const batch = await listUnprocessedUserMessages(
      db,
      userId,
      boundary,
      UNPROCESSED_MESSAGE_LIMIT,
    );
    if (batch.length === 0) break;

    const priced = await priceMessages(batch);
    scanned.push(...priced);
    lastScanned = batch.at(-1) ?? null;

    const totalUserCount = countUserMessages([
      ...stagedPriced.map((entry) => entry.message),
      ...scanned.map((entry) => entry.message),
    ]);
    if (totalUserCount >= MIN_USER_MESSAGES_FOR_EXTRACTION) break;
    if (batch.length < UNPROCESSED_MESSAGE_LIMIT) break;
    if (scanned.length >= scanLimit) break;

    const nextBoundary = pageCursor(batch);
    if (!nextBoundary) break;
    boundary = nextBoundary;
  }

  const candidates: PricedMessage[] = [];
  const seen = new Set<string>();
  for (const entry of [...stagedPriced, ...scanned]) {
    if (seen.has(entry.message.id)) continue;
    seen.add(entry.message.id);
    candidates.push(entry);
  }
  if (candidates.length === 0) return null;

  const trimmed = await takeMaterialHead(candidates, tokenLimit);
  const rows = trimmed.map((entry) => entry.message);
  if (rows.length === 0) return null;

  // When this round starts collecting is stamped *after* its reads, never before them.
  const collectedAt = (options.now ?? (() => new Date()))();

  // A round that still cannot meet the User floor consumes nothing, so it checkpoints where the
  // scanner stopped and which User samples it saw. Without that, a sparse or oversized prefix
  // would be scanned again every hour and the profile would never move past it.
  if (profile.hasProfile && countUserMessages(rows) < MIN_USER_MESSAGES_FOR_EXTRACTION) {
    const stagedRecords = await buildStagedRecords(
      candidates.filter((entry) => entry.message.role === 'user').map((entry) => entry.message),
      tokenLimit,
    );
    const scanAdvanced = scanned.length > 0 && Boolean(lastScanned);
    const stagedChanged = JSON.stringify(stagedRecords) !== JSON.stringify(profile.stagedSamples);
    const nextScan = scanAdvanced
      ? {
          cursorAt: lastScanned!.createdAtIso,
          cursorId: lastScanned!.id,
          lastRunAt: collectedAt.toISOString(),
        }
      : null;

    if (scanAdvanced || stagedChanged) {
      const updated = await db
        .update(userPersonalityProfiles)
        .set({
          metadata: {
            ...profile.metadata,
            revision: profile.revision + 1,
            ...(nextScan ? { scan: nextScan } : {}),
            stagedSamples: stagedRecords,
          },
        })
        .where(
          and(
            eq(userPersonalityProfiles.userId, userId),
            personalityMetadataRevisionMatches(profile.revision),
          ),
        )
        .returning({ id: userPersonalityProfiles.id });

      if (updated.length === 0) {
        console.info('[personality-extraction] scan progress conflict', { userId });
      }
    }
  }

  return buildForwardInput({ collectedAt, db, profile, rows, userId });
};
