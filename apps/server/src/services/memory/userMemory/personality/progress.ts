import { userPersonalityProfiles } from '@lobechat/database/schemas';
import { readPersonalityMaterialWatermark } from '@lobechat/memory-user-memory';
import type { PersonalityMaterialCursor, PersonalityMaterialWatermark } from '@lobechat/types';
import { sql } from 'drizzle-orm';

/**
 * Progress fields kept in `user_personality_profiles.metadata`.
 *
 * `revision` is an independent CAS counter: two rounds that started from the same profile revision
 * cannot both write metadata, even when neither advances `version` (a `no_change` round). `scan`
 * is the forward scanner's position, separate from `material` the consumption cursor, and
 * `stagedSamples` keeps User utterances already scanned but not yet consumed by a profile round.
 */
export const PERSONALITY_STAGED_SAMPLE_MAX_COUNT = 50;

export interface PersonalityStagedSample {
  content: string;
  /** Token cost of this rendered sample, stored so the metadata bound is explicit. */
  cost: number;
  createdAt: string;
  id: string;
  sourceId?: string;
}

const readRevision = (value: unknown): number => {
  if (typeof value === 'number' && Number.isInteger(value) && value >= 0) return value;
  if (typeof value === 'string' && /^\d+$/.test(value)) return Number(value);

  return 0;
};

/** Reads `metadata.revision`; a row written before the counter existed reads as revision 0. */
export const readPersonalityMetadataRevision = (metadata: unknown): number => {
  if (!metadata || typeof metadata !== 'object' || Array.isArray(metadata)) return 0;

  return readRevision((metadata as Record<string, unknown>).revision);
};

/** SQL guard for a metadata CAS update against `revision`. */
export const personalityMetadataRevisionMatches = (expectedRevision: number) =>
  sql`COALESCE((${userPersonalityProfiles.metadata}->>'revision')::int, 0) = ${expectedRevision}`;

/** Reads `metadata.scan`; missing or malformed values return `null` so callers fall back to material. */
export const readPersonalityScanCursor = (value: unknown): null | PersonalityMaterialWatermark => {
  const cursor = readPersonalityMaterialWatermark(value);
  if (!cursor) return null;

  return cursor;
};

/** Defensive read of `metadata.stagedSamples`: malformed entries are dropped and the list is bounded. */
export const readPersonalityStagedSamples = (value: unknown): PersonalityStagedSample[] => {
  if (!Array.isArray(value)) return [];

  const samples: PersonalityStagedSample[] = [];
  for (const item of value) {
    if (samples.length >= PERSONALITY_STAGED_SAMPLE_MAX_COUNT) break;
    if (!item || typeof item !== 'object' || Array.isArray(item)) continue;

    const record = item as Record<string, unknown>;
    const content = record.content;
    const createdAt = record.createdAt;
    const id = record.id;
    if (typeof content !== 'string' || typeof id !== 'string' || id.length === 0) continue;
    if (typeof createdAt !== 'string' || Number.isNaN(Date.parse(createdAt))) continue;

    const rawCost = record.cost;
    const cost =
      typeof rawCost === 'number' && Number.isFinite(rawCost) && rawCost >= 0 ? rawCost : 0;
    const sourceId =
      typeof record.sourceId === 'string' && record.sourceId.length > 0
        ? record.sourceId
        : undefined;

    samples.push({ content, cost, createdAt, id, ...(sourceId ? { sourceId } : {}) });
  }

  return samples;
};

const ISO_TIMESTAMP_RE =
  /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?(Z|[+-]\d{2}(?::?\d{2})?)$/i;

const toEpochMicroseconds = (value: string): bigint | null => {
  const match = ISO_TIMESTAMP_RE.exec(value.trim());
  if (!match) return null;

  const [, year, month, day, hour, minute, second, fraction = '', zone] = match;
  const date = new Date(0);
  date.setUTCFullYear(Number(year), Number(month) - 1, Number(day));
  date.setUTCHours(Number(hour), Number(minute), Number(second), 0);

  const zoneValue = zone.toUpperCase();
  const zoneDigits = zoneValue.slice(1).replace(':', '');
  const offsetSign = zoneValue.startsWith('-') ? -1 : 1;
  const offsetMinutes =
    zoneValue === 'Z'
      ? 0
      : offsetSign * (Number(zoneDigits.slice(0, 2)) * 60 + Number(zoneDigits.slice(2) || '0'));
  const epochMilliseconds = date.getTime() - offsetMinutes * 60_000;
  const microseconds = BigInt(fraction.padEnd(6, '0').slice(0, 6));

  return BigInt(epochMilliseconds) * 1000n + microseconds;
};

/** Lexicographic position check for two cursor-like objects, matching `(createdAt, id)` order. */
export const isCursorAfter = (
  a: null | PersonalityMaterialCursor | undefined,
  b: null | PersonalityMaterialCursor | undefined,
): boolean => {
  if (!a?.cursorAt) return false;
  if (!b?.cursorAt) return true;

  const aTime = toEpochMicroseconds(a.cursorAt);
  const bTime = toEpochMicroseconds(b.cursorAt);
  if (aTime === null) return false;
  if (bTime === null) return true;
  if (aTime !== bTime) return aTime > bTime;

  return (a.cursorId ?? '') > (b.cursorId ?? '');
};

/**
 * The scanner position after a successful round: the later of the previous scan position and the
 * new consumption cursor. Taking the later keeps both forward progress already made (scanned filler
 * discarded by an earlier progress round) and the head-trim invariant (rows beyond `material`
 * stay unread and are scanned again).
 */
export const buildNextScanCursor = (
  previousScan: null | PersonalityMaterialCursor | undefined,
  material: PersonalityMaterialWatermark,
): PersonalityMaterialCursor => {
  const materialCursor: PersonalityMaterialCursor = {
    cursorAt: material.cursorAt,
    cursorId: material.cursorId,
    lastRunAt: material.lastRunAt,
  };

  if (!previousScan || !isCursorAfter(previousScan, materialCursor)) return materialCursor;

  return {
    cursorAt: previousScan.cursorAt,
    cursorId: previousScan.cursorId,
    lastRunAt: material.lastRunAt,
  };
};
