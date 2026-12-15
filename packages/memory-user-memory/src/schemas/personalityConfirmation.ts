import type {
  PersonalityBackfillCursor,
  PersonalityConfirmation,
  PersonalityDimensionConfirmation,
  PersonalityFacetConfirmation,
  PersonalityFacetConfirmationState,
  PersonalityMaterialCursor,
  PersonalityMaterialWatermark,
} from '@lobechat/types';
import {
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_DIMENSION_CONFIRMATION_LIMIT,
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_FACET_CONFIRMATION_LIMIT,
} from '@lobechat/types';

/**
 * The shape a quotation can arrive in. Call B reports `messageId`, a stored document keeps
 * `messageIds`; either is enough to fingerprint the quotation, and a quotation with neither falls
 * back to its own normalized text.
 */
export interface PersonalityEvidenceFingerprintSource {
  messageId?: string;
  messageIds?: string[];
  quote?: string;
}

/**
 * Collapses a quotation to the text two rounds must agree on before they count as one observation:
 * trimming and folding whitespace keeps a re-rendered conversation from looking like new material.
 */
export const normalizePersonalityQuote = (quote: string): string =>
  quote.trim().replaceAll(/\s+/g, ' ');

/**
 * Hash of a normalized quotation, hex encoded.
 *
 * Two 32-bit FNV-1a passes over a different offset basis, so the fingerprint stays short enough for
 * a JSONB metadata array while a collision remains far less likely than a false match between two
 * real quotations. No crypto dependency: this package is imported by the client bundle too.
 */
const hashQuote = (quote: string): string => {
  let first = 0x81_1c_9d_c5;
  let second = 0x01_00_01_93;

  for (let index = 0; index < quote.length; index += 1) {
    const code = quote.charCodeAt(index);
    first = Math.imul(first ^ code, 0x01_00_01_93) >>> 0;
    second = Math.imul(second ^ code, 0x85_eb_ca_6b) >>> 0;
  }

  return `${first.toString(16).padStart(8, '0')}${second.toString(16).padStart(8, '0')}`;
};

/**
 * Fingerprint of one quotation. A message id is preferred because it names the utterance itself;
 * without one the normalized text is hashed, so the same sentence re-quoted in a later round still
 * matches.
 */
export const personalityEvidenceFingerprint = (
  evidence: PersonalityEvidenceFingerprintSource,
): string | null => {
  const messageIds = [evidence.messageId, ...(evidence.messageIds ?? [])].filter(
    (id): id is string => typeof id === 'string' && id.trim().length > 0,
  );
  if (messageIds.length > 0) return `m:${messageIds[0]}`;

  if (typeof evidence.quote !== 'string') return null;
  const normalized = normalizePersonalityQuote(evidence.quote);
  if (normalized.length === 0) return null;

  return `q:${hashQuote(normalized)}`;
};

/** Fingerprints of one item's quotations, in report order, without the ones it cannot identify. */
export const personalityEvidenceFingerprints = (
  evidence: readonly PersonalityEvidenceFingerprintSource[],
): string[] =>
  evidence
    .map((item) => personalityEvidenceFingerprint(item))
    .filter((fingerprint): fingerprint is string => fingerprint !== null);

/**
 * Appends the fingerprints that are not already counted and keeps the newest `limit` entries.
 * `counted` is treated as chronological, so trimming drops the oldest entries first.
 *
 * Eviction is a known trade-off of keeping these windows bounded: once a window is full, a dropped
 * fingerprint no longer matches the utterance it came from, so a much later round that quotes that
 * same original sentence again is counted as one more new confirmation. The windows are
 * deliberately not unbounded — `metadata.confirmation` and `metadata.facetConfirmation` are JSONB
 * re-read and re-written on every round — so the repeat has to outlive the whole window to be
 * inflated. Dimensions keep {@link PERSONALITY_DIMENSION_CONFIRMATION_LIMIT} entries, facets
 * {@link PERSONALITY_FACET_CONFIRMATION_LIMIT}.
 */
const mergeCounted = (
  counted: readonly string[],
  fresh: readonly string[],
  limit: number,
): string[] => {
  const merged = [...counted];
  for (const fingerprint of fresh) {
    if (!merged.includes(fingerprint)) merged.push(fingerprint);
  }

  return merged.slice(-limit);
};

/** Merges one dimension's counted quotation fingerprints, capped at the dimension window. */
export const mergeCountedFingerprints = (
  counted: readonly string[],
  fresh: readonly string[],
): string[] => mergeCounted(counted, fresh, PERSONALITY_DIMENSION_CONFIRMATION_LIMIT);

/** Merges one facet's counted quotation fingerprints, capped at the facet window. */
export const mergeFacetCountedFingerprints = (
  counted: readonly string[],
  fresh: readonly string[],
): string[] => mergeCounted(counted, fresh, PERSONALITY_FACET_CONFIRMATION_LIMIT);

const readCounted = (value: unknown): string[] => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return [];
  const { counted } = value as { counted?: unknown };
  if (!Array.isArray(counted)) return [];

  return counted.filter((item): item is string => typeof item === 'string' && item.length > 0);
};

/**
 * Reads `metadata.confirmation` defensively: it is a JSONB column, so a row written by another
 * build (or by hand) must never break a round. Unknown dimensions and malformed entries are
 * dropped, and every list is capped to the confirmation window.
 *
 * An entry whose window is still empty is kept. Its presence is what tells a round that this build
 * counts this dimension's quotations, so an empty list reads as "counted nothing yet" while a
 * missing entry reads as "written before this window existed". The resolution falls back to the
 * stored document's own evidence only for the missing kind.
 */
export const readPersonalityConfirmation = (value: unknown): PersonalityConfirmation => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
  const source = value as Record<string, unknown>;
  const confirmation: PersonalityConfirmation = {};

  for (const dimension of PERSONALITY_DIMENSION_KEYS) {
    const entry = source[dimension];
    if (!entry || typeof entry !== 'object' || Array.isArray(entry)) continue;
    // `counted` must be an array: anything else is a malformed entry, not a tracked dimension.
    if (!Array.isArray((entry as { counted?: unknown }).counted)) continue;

    confirmation[dimension] = {
      counted: readCounted(entry).slice(-PERSONALITY_DIMENSION_CONFIRMATION_LIMIT),
    } satisfies PersonalityDimensionConfirmation;
  }

  return confirmation;
};

/**
 * Reads `metadata.facetConfirmation` defensively, with the same rules as
 * `readPersonalityConfirmation`: malformed entries are dropped and every list is capped to the
 * facet window.
 *
 * An entry with an empty `counted` list is kept on purpose. Its presence means this build already
 * tracks the facet, so the baseline is "nothing spent yet"; only a facet without an entry — a row
 * written before this metadata existed — falls back to the previous document's own evidence. That
 * per-facet fallback is what keeps a legacy row's re-quoted material from being counted again, and
 * because it never runs for a tracked facet, an evicted fingerprint cannot return through it.
 */
export const readPersonalityFacetConfirmation = (
  value: unknown,
): PersonalityFacetConfirmationState => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
  const source = value as Record<string, unknown>;
  const confirmation: PersonalityFacetConfirmationState = {};

  for (const facet of PERSONALITY_BIG_FIVE_FACETS) {
    const entry = source[facet];
    if (!entry || typeof entry !== 'object' || Array.isArray(entry)) continue;
    if (!Array.isArray((entry as { counted?: unknown }).counted)) continue;

    confirmation[facet] = {
      counted: readCounted(entry).slice(-PERSONALITY_FACET_CONFIRMATION_LIMIT),
    } satisfies PersonalityFacetConfirmation;
  }

  return confirmation;
};

/** One non-empty string field of a JSONB record, or `null`. */
const readString = (value: unknown): null | string =>
  typeof value === 'string' && value.length > 0 ? value : null;

const readIsoString = (value: unknown): null | string => {
  const text = readString(value);
  if (!text) return null;

  return Number.isNaN(Date.parse(text)) ? null : text;
};

/**
 * Reads `metadata.material` defensively as the message cursor it is now.
 *
 * `null` means the profile has no usable cursor, which is the first-round signal: the collector
 * then takes the newest material instead of a range. A row written by an older build only carries
 * `newestMessageId`/`newestMessageAt`; that message and everything before it is already processed,
 * so the legacy pair is read as the cursor rather than replaying the whole history.
 */
export const readPersonalityMaterialWatermark = (
  value: unknown,
): null | PersonalityMaterialWatermark => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const source = value as Record<string, unknown>;

  const cursorId = readString(source.cursorId) ?? readString(source.newestMessageId);
  const cursorAt = readIsoString(source.cursorAt) ?? readIsoString(source.newestMessageAt);
  if (!cursorId && !cursorAt) return null;

  const count =
    typeof source.count === 'number' && Number.isFinite(source.count) && source.count >= 0
      ? source.count
      : 0;

  return { count, cursorAt, cursorId, lastRunAt: readIsoString(source.lastRunAt) };
};

/**
 * Reads `metadata.backfillCursor` defensively. `null` means this profile has never recorded a
 * reverse cursor (an old row or a first v4 round); the caller seeds it from the forward cursor
 * position, or marks it exhausted when the account has no forward cursor yet.
 */
export const readPersonalityBackfillCursor = (value: unknown): null | PersonalityBackfillCursor => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const source = value as Record<string, unknown>;
  const exhausted = source.exhausted === true;
  const cursorId = readString(source.cursorId) ?? readString(source.id);
  const cursorAt = readIsoString(source.cursorAt) ?? readIsoString(source.at);
  if (!exhausted && !cursorId && !cursorAt) return null;

  return { cursorAt, cursorId, exhausted };
};

/**
 * Whether the message a round collected is already behind the stored cursor.
 *
 * `true` means the material holds nothing this profile has not consumed, so the round has nothing
 * to do. The comparison is deliberately conservative: an unreadable cursor, a missing message
 * timestamp, or two different messages at the same instant all report `false`, because running a
 * redundant round only costs tokens while a wrong `true` would drop a message for good.
 */
export const isMaterialCoveredByCursor = (
  cursor: null | PersonalityMaterialCursor,
  newest: { at: null | string; id: null | string },
): boolean => {
  const cursorTime = cursor?.cursorAt ? Date.parse(cursor.cursorAt) : Number.NaN;
  const newestTime = newest.at ? Date.parse(newest.at) : Number.NaN;
  if (Number.isNaN(cursorTime) || Number.isNaN(newestTime)) return false;
  if (newestTime < cursorTime) return true;
  if (newestTime > cursorTime) return false;

  return Boolean(cursor?.cursorId) && Boolean(newest.id) && cursor?.cursorId === newest.id;
};

const toIsoString = (value: Date | null | undefined | string): null | string => {
  if (!value) return null;
  if (typeof value === 'string') return readIsoString(value);

  return Number.isNaN(value.getTime()) ? null : value.toISOString();
};

/**
 * Builds the cursor one round stores: the newest message it actually included, when it finished
 * reading, and how many messages it read. All three come from the material, never from a fresh read
 * of the newest row — a message written while this round was analysing must stay unprocessed instead
 * of being swallowed by the cursor the round is about to write.
 */
export const toMaterialWatermark = (params: {
  count: number;
  cursorAt: Date | null | undefined | string;
  cursorId: null | string | undefined;
  lastRunAt: Date | null | undefined | string;
}): PersonalityMaterialWatermark => ({
  count: params.count,
  cursorAt: toIsoString(params.cursorAt),
  cursorId: params.cursorId ?? null,
  lastRunAt: toIsoString(params.lastRunAt),
});
