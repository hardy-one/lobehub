import {
  messages,
  topics,
  userPersonalityProfiles,
  users,
  userSettings,
} from '@lobechat/database/schemas';
import {
  readPersonalityBackfillCursor,
  readPersonalityMaterialWatermark,
  RetrievalUserMemoryContextProvider,
  RetrievalUserMemoryIdentitiesProvider,
} from '@lobechat/memory-user-memory';
import type { LLMRoleType } from '@lobechat/model-runtime';
import type {
  IdentityMemoryDetail,
  PersonalityBackfillCursor,
  PersonalityMaterialCursor,
  PersonalityMaterialWatermark,
} from '@lobechat/types';
import { and, asc, desc, eq, gt, inArray, lt, or, type SQL, sql } from 'drizzle-orm';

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
  type PersonalityBackfillRound,
  type PersonalityExtractionInput,
} from './input';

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
 * branch; what the branch still covers is a row written later but carrying an older timestamp — a
 * backfill importing old conversation, or a writer whose clock lags. Without the branch such a row
 * sits behind the cursor for good, because the cursor only ever moves forward.
 *
 * `undefined` means "no cursor": the first round has no lower bound, so it reads from the oldest
 * material — see `listUnprocessedUserMessages` for why it does not start from the newest batch.
 */
const unprocessedMessagesWhere = (cursor: null | PersonalityMaterialCursor): SQL | undefined => {
  const cursorAt = toDate(cursor?.cursorAt ?? null);
  const lastRunAt = toDate(cursor?.lastRunAt ?? null);
  if (!cursorAt && !lastRunAt) return undefined;

  // Row-value comparison rather than `createdAt > x OR (createdAt = x AND id > y)`: the two say the
  // same thing, but only this form lets the planner use the `(user_id, created_at, id)` index as one
  // range instead of combining two.
  const afterCursor = cursorAt
    ? cursor?.cursorId
      ? sql`(${messages.createdAt}, ${messages.id}) > (${cursorAt}, ${cursor.cursorId})`
      : gt(messages.createdAt, cursorAt)
    : undefined;
  const arrivedAfterRoundStart = lastRunAt ? gt(messages.createdAt, lastRunAt) : undefined;

  if (afterCursor && arrivedAfterRoundStart) return or(afterCursor, arrivedAfterRoundStart);

  return afterCursor ?? arrivedAfterRoundStart;
};

const readMessageColumns = {
  content: messages.content,
  createdAt: messages.createdAt,
  id: messages.id,
  role: messages.role,
  sourceId: messages.topicId,
};

const toSourceMessages = (
  rows: {
    content: null | string;
    createdAt: Date;
    id: string;
    role: null | string;
    sourceId: null | string;
  }[],
): PersonalitySourceMessage[] =>
  rows.map((row) => ({
    content: row.content ?? '',
    createdAt: row.createdAt,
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
    .select({ createdAt: messages.createdAt })
    .from(messages)
    .where(eq(messages.id, cursor.cursorId))
    .limit(1);

  if (!row) {
    console.warn('[personality-extraction] material cursor names an unknown message', {
      cursorId: cursor.cursorId,
    });
    return cursor;
  }

  return { ...cursor, cursorAt: row.createdAt.toISOString() };
};

/** The cursor a profile already consumed, read from `metadata.material`. */
const seedBackfillCursor = (
  stored: null | PersonalityBackfillCursor,
  forward: null | PersonalityMaterialCursor,
): PersonalityBackfillCursor => {
  if (stored) return stored;
  // A profile without a forward cursor has never read any history: the forward scan starts at
  // the oldest message, so there is nothing older for the reverse pass to re-judge.
  if (!forward?.cursorAt && !forward?.cursorId) {
    return { cursorAt: null, cursorId: null, exhausted: true };
  }

  return {
    cursorAt: forward.cursorAt ?? null,
    cursorId: forward.cursorId ?? null,
    exhausted: false,
  };
};

const resolveBackfillCursorAt = async (
  db: LobeChatDatabase,
  cursor: PersonalityBackfillCursor,
): Promise<PersonalityBackfillCursor> => {
  if (cursor.exhausted || !cursor.cursorId || cursor.cursorAt) return cursor;

  const [row] = await db
    .select({ createdAt: messages.createdAt })
    .from(messages)
    .where(eq(messages.id, cursor.cursorId))
    .limit(1);

  if (!row) {
    console.warn('[personality-extraction] backfill cursor names an unknown message', {
      cursorId: cursor.cursorId,
    });
    return { ...cursor, exhausted: true };
  }

  return { ...cursor, cursorAt: row.createdAt.toISOString() };
};

/** Strictly older than the reverse cursor's `(createdAt, id)` boundary. */
const backfillMessagesWhere = (cursor: PersonalityBackfillCursor): SQL | undefined => {
  const cursorAt = toDate(cursor.cursorAt);
  if (!cursorAt) return undefined;
  if (cursor.cursorId) {
    return sql`(${messages.createdAt}, ${messages.id}) < (${cursorAt}, ${cursor.cursorId})`;
  }

  return lt(messages.createdAt, cursorAt);
};

const readStoredCursors = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<{
  backfill: PersonalityBackfillCursor;
  material: null | PersonalityMaterialWatermark;
}> => {
  const [profile] = await db
    .select({ metadata: userPersonalityProfiles.metadata })
    .from(userPersonalityProfiles)
    .where(eq(userPersonalityProfiles.userId, userId))
    .limit(1);

  const material = await resolveMaterialCursorAt(
    db,
    readPersonalityMaterialWatermark(profile?.metadata?.material),
  );
  const backfill = await resolveBackfillCursorAt(
    db,
    seedBackfillCursor(readPersonalityBackfillCursor(profile?.metadata?.backfillCursor), material),
  );

  return { backfill, material };
};

/**
 * Whether the user has any message the stored cursors have not consumed.
 *
 * Forward material is checked first; when the forward cursor already covers every message, a
 * pending reverse-history backfill still counts as work. This is the cheap gate in front of a
 * round: one `limit 1` read per cursor instead of the material query and a model call.
 */
export const hasUnprocessedPersonalityMessages = async (
  db: LobeChatDatabase,
  userId: string,
): Promise<boolean> => {
  const { backfill, material } = await readStoredCursors(db, userId);

  const [row] = await db
    .select({ id: messages.id })
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(and(personalityMessageScope(userId), unprocessedMessagesWhere(material)))
    .limit(1);

  if (row) return true;
  if (backfill.exhausted) return false;

  const before = backfillMessagesWhere(backfill);
  if (!before) return false;

  const [older] = await db
    .select({ id: messages.id })
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(and(personalityMessageScope(userId), before))
    .limit(1);

  return Boolean(older);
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
 * Joins the selected material sources of one round into the single material the extractor reads.
 *
 * `older` is a reverse-history batch (chronological oldest first) and `newer` the forward material
 * collected after the cursor; both come from a selection already trimmed once against the round's
 * shared token budget. Only one source returns it untouched, so cursor metadata added by the
 * collector survives. Both sources become one conversation in chronological order, letting one
 * extraction judge, account and persist them together.
 */
export const mergePersonalityExtractionMaterial = (
  older: null | PersonalityExtractionInput,
  newer: null | PersonalityExtractionInput,
): PersonalityExtractionInput | null => {
  const selected = [older, newer].filter((item): item is PersonalityExtractionInput =>
    Boolean(item),
  );
  if (selected.length === 0) return null;
  if (selected.length === 1) return selected[0];

  const sourceIds = Array.from(new Set(selected.flatMap((item) => item.sourceIds)));
  const allStructured = selected.every(
    (item) => (item.messages?.length ?? 0) === item.messageIds.length,
  );
  const messages = selected.flatMap((item) => item.messages ?? []);
  const recentMessages = allStructured
    ? formatRecentMessages(
        messages.map((message) => ({
          content: message.content,
          createdAt: message.createdAt,
          id: message.id,
          role: message.role,
          ...(message.sourceId ? { sourceId: message.sourceId } : {}),
        })),
      )
    : selected
        .map((item) => item.recentMessages?.trim())
        .filter((text): text is string => Boolean(text))
        .join('\n') || undefined;

  return {
    capturedAt: newer?.capturedAt ?? older?.capturedAt,
    collectedAt: newer?.collectedAt ?? older?.collectedAt,
    language: newer?.language ?? older?.language,
    messageIds: selected.flatMap((item) => item.messageIds),
    ...(messages.length > 0 ? { messages } : {}),
    recentMessages,
    retrievedContexts: newer?.retrievedContexts ?? older?.retrievedContexts,
    retrievedIdentitiesContext:
      newer?.retrievedIdentitiesContext ?? older?.retrievedIdentitiesContext,
    sessionDate: newer?.sessionDate ?? older?.sessionDate,
    sourceIds,
    topK: newer?.topK ?? older?.topK,
    userMessageCount: selected.reduce((total, item) => total + item.userMessageCount, 0),
    username: newer?.username ?? older?.username,
  };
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

/** Which collector selected a message; trimming keeps each source's cursor-contiguous prefix. */
type MaterialSource = 'backfill' | 'forward';

type MaterialEntry = PricedMessage & { source: MaterialSource };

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
  return { cursorAt: last.createdAt.toISOString(), cursorId: last.id, lastRunAt: null };
};

const countUserMessages = (rows: PersonalitySourceMessage[]) =>
  rows.filter((row) => row.role === 'user').length;

/** The block's own envelope: the opening and closing tags, with their line breaks. */
const materialEnvelope = (count: number) =>
  `<recent_messages count="${count}">\n</recent_messages>`;

/**
 * Takes the head of an ordered material list that fits one round's budget.
 *
 * Head, not tail: the cursor names the last message a round included and only ever moves forward,
 * so a budget that dropped the *oldest* rows of a batch would leave them behind the cursor for
 * good. Dropping the newest end instead means the next round starts exactly where this one stopped.
 * The same prefix rule applies to the reverse batch, whose list is newest-first, so the reverse
 * cursor can only cross rows that were actually included.
 *
 * `renderKeptTokens` lets a combined round measure the chronological block it will really render
 * rather than the order it priced the entries in. The default measures the kept rows in that order,
 * which is the single-source behaviour.
 *
 * A message larger than the whole budget cannot be read whole. That single row keeps its newest end
 * (cut at a sentence boundary) so the round can still quote it, and the cursor moves past it
 * deliberately: holding the cursor would re-read the same oversized row every round, and never
 * progress.
 */
const takeMaterialHead = async <T extends PricedMessage>(
  scanned: T[],
  tokenLimit: number,
  renderKeptTokens: (kept: T[]) => Promise<number> = async (kept) =>
    countMaterialTokens(kept.map((entry) => entry.message)),
): Promise<T[]> => {
  const kept: T[] = [];
  let remaining = tokenLimit - (await countTokens(materialEnvelope(scanned.length)));

  for (const entry of scanned) {
    if (entry.cost > remaining) break;
    kept.push(entry);
    remaining -= entry.cost;
  }

  // Per-element costs are not exactly additive once the rows are joined, so the rendered block has
  // the last word. The estimate is a few tokens optimistic at most, so this drops the straddling row
  // and nothing else. Popping the tail preserves each source's contiguous prefix.
  while (kept.length > 0 && (await renderKeptTokens(kept)) > tokenLimit) kept.pop();

  const first = scanned[0];
  if (kept.length === 0 && first) {
    const envelope = await countTokens(materialEnvelope(scanned.length));
    const wrapper = await countTokens(renderMessageItem({ ...first.message, content: '' }));
    const contentLimit = Math.max(1, tokenLimit - envelope - wrapper);

    // One message larger than the whole budget: truncate its content instead of dropping the row, so
    // the cursor can still move past material no budget can hold. `trimTextToTokenLimit` does the
    // truncation; it rebuilds punctuation-separated segments joined by spaces, so when that rewrite
    // would stop the kept text being a verbatim slice of the message, the cut moves to a sentence
    // boundary and the quote stays exactly what the user wrote.
    const plain = await trimTextToTokenLimit(first.message.content, contentLimit);
    const verbatim = Boolean(plain.trim()) && first.message.content.includes(plain);
    const trimmed = verbatim
      ? plain
      : await trimTextToTokenLimitAtSentenceBoundary(first.message.content, contentLimit);

    // The trimmer never returns nothing for a non-empty body; keeping the row either way is
    // what lets the cursor move past a message no budget can hold.
    kept.push({
      ...first,
      message: { ...first.message, content: trimmed || first.message.content },
    });
  }

  return kept;
};

/**
 * Selects the forward candidates one round can read, without spending the token budget yet.
 *
 * Reading stops at the same bounds as before: the User floor, a short page (history ran out), the
 * per-batch read cap or the total scan cap. Each iteration moves the boundary past the rows already
 * read, so a sparse conversation converges instead of pinning the round to one window. The token
 * trim happens later, once both sources have been selected and merged.
 */
const selectForwardCandidates = async (
  db: LobeChatDatabase,
  userId: string,
  cursor: null | PersonalityMaterialCursor,
): Promise<PricedMessage[]> => {
  const scanned: PricedMessage[] = [];
  let boundary = cursor;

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

    if (
      countUserMessages(scanned.map((entry) => entry.message)) >= MIN_USER_MESSAGES_FOR_EXTRACTION
    )
      break;
    if (batch.length < UNPROCESSED_MESSAGE_LIMIT) break;
    if (scanned.length >= MATERIAL_SCAN_MESSAGE_LIMIT) break;

    boundary = pageCursor(batch);
    if (!boundary) break;
  }

  return scanned;
};

type BackfillSelection = {
  /** Newest-first: the prefix a reverse cursor may advance across. */
  candidates: PricedMessage[];
  hasOlderBatch: boolean;
  pageSize: number;
};

/**
 * Selects one reverse-history page strictly older than the reverse cursor, newest-first, without
 * trimming it to the token budget. One extra row tells us whether the history is exhausted without
 * paying an extra empty round.
 */
const selectBackfillCandidates = async (
  db: LobeChatDatabase,
  userId: string,
  cursor: PersonalityBackfillCursor,
): Promise<BackfillSelection | null> => {
  if (cursor.exhausted) return null;

  const before = backfillMessagesWhere(cursor);
  if (!before) return null;

  const rowsDesc = await db
    .select(readMessageColumns)
    .from(messages)
    .innerJoin(topics, eq(messages.topicId, topics.id))
    .where(and(personalityMessageScope(userId), before))
    .orderBy(desc(messages.createdAt), desc(messages.id))
    .limit(UNPROCESSED_MESSAGE_LIMIT + 1);

  if (rowsDesc.length === 0) return null;

  const hasOlderBatch = rowsDesc.length > UNPROCESSED_MESSAGE_LIMIT;
  const page = rowsDesc.slice(0, UNPROCESSED_MESSAGE_LIMIT);
  const candidates = await priceMessages(toSourceMessages(page));

  return { candidates, hasOlderBatch, pageSize: page.length };
};

/** Renders a combined round's kept entries in the chronological order the extractor reads. */
const renderMergedKeptTokens = async (kept: MaterialEntry[]) => {
  const ordered = [
    ...kept
      .filter((entry) => entry.source === 'backfill')
      .reverse()
      .map((entry) => entry.message),
    ...kept.filter((entry) => entry.source === 'forward').map((entry) => entry.message),
  ];
  return countMaterialTokens(ordered);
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
    sessionDate: newest.createdAt.toISOString(),
    sourceIds,
    topK: TOP_K,
    // Counted from the trimmed rows rather than from the rendered block: the service applies the
    // minimum-material threshold, and only this layer still knows each row's role.
    userMessageCount: countUserMessages(rows),
    username: profile.username,
  });
};

const buildBackfillRound = (params: {
  collectedAt: Date;
  keptNewestFirst: PersonalitySourceMessage[];
  profile: Awaited<ReturnType<typeof readUserProfile>>;
  selection: BackfillSelection;
}): PersonalityBackfillRound | null => {
  const { collectedAt, keptNewestFirst, profile, selection } = params;
  if (keptNewestFirst.length === 0) return null;

  const hasOlder = selection.hasOlderBatch || keptNewestFirst.length < selection.pageSize;
  const oldest = keptNewestFirst.at(-1)!;
  // Windows judge in chronological order, so flip the newest-first kept rows back.
  const rows = [...keptNewestFirst].reverse();
  const newest = rows.at(-1)!;

  const sourceIds = Array.from(
    new Set(rows.map((message) => message.sourceId).filter((id): id is string => Boolean(id))),
  );

  return {
    cursor: {
      cursorAt: oldest.createdAt.toISOString(),
      cursorId: oldest.id,
      exhausted: !hasOlder,
    },
    input: buildPersonalityExtractorInput({
      capturedAt: collectedAt,
      collectedAt: collectedAt.toISOString(),
      language: profile.language,
      messageIds: rows.map((message) => message.id),
      messages: rows.map((message) => ({
        content: message.content,
        createdAt: message.createdAt,
        id: message.id,
        role: message.role === 'user' ? 'user' : 'assistant',
        ...(message.sourceId ? { sourceId: message.sourceId } : {}),
      })),
      recentMessages: formatRecentMessages(rows),
      sourceIds,
      topK: TOP_K,
      // The backfill is bounded by its message batch, not by the forward floor: a historical batch
      // with only assistant rows still advances (and yields no quotable hits) instead of looping.
      userMessageCount: countUserMessages(rows),
      sessionDate: newest.createdAt.toISOString(),
      username: profile.username,
    }),
  };
};

const readUserProfile = async (db: LobeChatDatabase, userId: string) => {
  // Read straight from the account row: a display name and a response language do not justify
  // decrypting the user's key vaults outside the runtime resolution. The personality row comes
  // along for its material cursor only, so a round starts from what the last one consumed.
  const [row] = await db
    .select({
      firstName: users.firstName,
      fullName: users.fullName,
      lastName: users.lastName,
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

  const materialCursor = await resolveMaterialCursorAt(
    db,
    readPersonalityMaterialWatermark(row?.profileMetadata?.material),
  );
  const backfillCursor = await resolveBackfillCursorAt(
    db,
    seedBackfillCursor(
      readPersonalityBackfillCursor(row?.profileMetadata?.backfillCursor),
      materialCursor,
    ),
  );

  return {
    backfillCursor,
    cursor: materialCursor,
    language: general?.responseLanguage,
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
  // The cursor is read first: the message query only returns what no round has read yet.
  const profile = await readUserProfile(db, userId);
  const tokenLimit = options.materialTokenLimit ?? MATERIAL_TOKEN_LIMIT;

  // Selection reads the candidates; trimming spends this round's budget once and keeps the head.
  const candidates = await selectForwardCandidates(db, userId, profile.cursor);
  if (candidates.length === 0) return null;
  const trimmed = await takeMaterialHead(candidates, tokenLimit);
  const rows = trimmed.map((entry) => entry.message);
  if (rows.length === 0) return null;

  // When this round starts collecting is stamped *after* its reads, never before them. A message
  // the queries returned is therefore at or before `lastRunAt`, so the next round's late branch
  // cannot deliver it a second time. A message written while the queries were running that their
  // snapshot did not see has `createdAt` past the cursor, and `(createdAt, id)` reads it next round.
  const collectedAt = (options.now ?? (() => new Date()))();

  return buildForwardInput({ collectedAt, db, profile, rows, userId });
};

/**
 * Collects one bounded reverse-history batch, older than `metadata.backfillCursor`, or `null`
 * when the backfill is exhausted / has nothing older to read.
 *
 * The cursor is seeded from the forward `metadata.material` position on first use: the moment the
 * v4 ledger is introduced, history older than what the forward pass already consumed becomes the
 * backfill range. A profile without a forward cursor has no older history (the forward scan starts
 * at the oldest message), so its backfill cursor is seeded exhausted.
 */
export const collectPersonalityBackfillMaterial = async (
  db: LobeChatDatabase,
  userId: string,
  options: ExtractionMaterialOptions = {},
): Promise<PersonalityBackfillRound | null> => {
  const profile = await readUserProfile(db, userId);
  const selection = await selectBackfillCandidates(db, userId, profile.backfillCursor);
  if (!selection) return null;

  const tokenLimit = options.materialTokenLimit ?? MATERIAL_TOKEN_LIMIT;
  // The reverse candidate list is newest-first; keeping its head keeps the rows nearest the cursor
  // and leaves older dropped rows for the next reverse round.
  const kept = await takeMaterialHead(selection.candidates, tokenLimit);
  const keptNewestFirst = kept.map((entry) => entry.message);
  if (keptNewestFirst.length === 0) return null;

  const collectedAt = (options.now ?? (() => new Date()))();
  return buildBackfillRound({ collectedAt, keptNewestFirst, profile, selection });
};

export type PersonalityRoundMaterial = {
  backfill: PersonalityBackfillRound | null;
  forward: PersonalityExtractionInput | null;
};

/**
 * Collects both material sources for one round and trims their union against a single token budget.
 *
 * Selection stays split by cursor: forward reads from the forward cursor, reverse from the reverse
 * cursor. The two candidate batches are then priced and trimmed once, so a combined round cannot
 * spend `MATERIAL_TOKEN_LIMIT` twice. Trim order puts the forward head first, then the reverse head
 * (newest historical rows first), preserving each cursor's contiguous-prefix guarantee: rows the
 * budget drops are the tail of one source and their cursor stays before them for the next round.
 *
 * If the kept forward head is below the User floor while a reverse batch is available, the forward
 * source is left unread and the reverse batch takes the whole budget, matching the service rule
 * that a thin forward batch falls through to history backfill instead of pinning the round.
 */
export const collectPersonalityRoundMaterial = async (
  db: LobeChatDatabase,
  userId: string,
  options: ExtractionMaterialOptions = {},
): Promise<PersonalityRoundMaterial> => {
  const profile = await readUserProfile(db, userId);
  const tokenLimit = options.materialTokenLimit ?? MATERIAL_TOKEN_LIMIT;
  const [forwardCandidates, backfillSelection] = await Promise.all([
    selectForwardCandidates(db, userId, profile.cursor),
    selectBackfillCandidates(db, userId, profile.backfillCursor),
  ]);

  if (forwardCandidates.length === 0 && !backfillSelection) {
    return { backfill: null, forward: null };
  }

  const collectedAt = (options.now ?? (() => new Date()))();
  const entries: MaterialEntry[] = [
    ...forwardCandidates.map((entry) => ({ ...entry, source: 'forward' as const })),
    ...(backfillSelection?.candidates ?? []).map((entry) => ({
      ...entry,
      source: 'backfill' as const,
    })),
  ];

  const kept = await takeMaterialHead(entries, tokenLimit, renderMergedKeptTokens);
  let forwardRows = kept
    .filter((entry) => entry.source === 'forward')
    .map((entry) => entry.message);
  let backfillRows = kept
    .filter((entry) => entry.source === 'backfill')
    .map((entry) => entry.message);

  if (
    forwardRows.length > 0 &&
    countUserMessages(forwardRows) < MIN_USER_MESSAGES_FOR_EXTRACTION &&
    backfillSelection
  ) {
    // A thin forward batch will be discarded by the service, so its budget share must not starve
    // the reverse history. Trim the reverse selection alone with the full round budget.
    const reverseEntries: MaterialEntry[] = backfillSelection.candidates.map((entry) => ({
      ...entry,
      source: 'backfill' as const,
    }));
    const reverseKept = await takeMaterialHead(reverseEntries, tokenLimit, renderMergedKeptTokens);
    forwardRows = [];
    backfillRows = reverseKept.map((entry) => entry.message);
  }

  const forward = await buildForwardInput({
    collectedAt,
    db,
    profile,
    rows: forwardRows,
    userId,
  });
  const backfill = backfillSelection
    ? buildBackfillRound({
        collectedAt,
        keptNewestFirst: backfillRows,
        profile,
        selection: backfillSelection,
      })
    : null;

  return { backfill, forward };
};
