import { describe, expect, it } from 'vitest';

import {
  isMaterialCoveredByCursor,
  mergeCountedFingerprints,
  mergeFacetCountedFingerprints,
  normalizePersonalityQuote,
  personalityEvidenceFingerprint,
  personalityEvidenceFingerprints,
  readPersonalityBackfillCursor,
  readPersonalityConfirmation,
  readPersonalityFacetConfirmation,
  readPersonalityMaterialWatermark,
  toMaterialWatermark,
} from './personalityConfirmation';

describe('personality evidence fingerprints', () => {
  it('prefers the message id over the quotation text', () => {
    expect(
      personalityEvidenceFingerprint({ messageId: 'msg-1', quote: '我更喜欢先想清楚再动手。' }),
    ).toBe('m:msg-1');
    expect(personalityEvidenceFingerprint({ messageIds: ['msg-2'], quote: 'anything' })).toBe(
      'm:msg-2',
    );
  });

  it('hashes the normalized text when no message id is available', () => {
    const spaced = personalityEvidenceFingerprint({ quote: '  我更喜欢   先想清楚再动手。 ' });
    const normalized = personalityEvidenceFingerprint({ quote: '我更喜欢 先想清楚再动手。' });

    expect(spaced).toBe(normalized);
    expect(spaced).toMatch(/^q:[0-9a-f]{16}$/);
  });

  it('treats different sentences as different quotations', () => {
    const first = personalityEvidenceFingerprint({ quote: '我更喜欢先想清楚。' });
    const second = personalityEvidenceFingerprint({ quote: '我先做再说。' });

    expect(first).not.toBe(second);
  });

  it('ignores evidence it cannot identify', () => {
    expect(personalityEvidenceFingerprint({ quote: '   ' })).toBeNull();
    expect(personalityEvidenceFingerprints([{ quote: '' }, { messageId: 'msg-3' }])).toEqual([
      'm:msg-3',
    ]);
  });

  it('normalizes by trimming and folding whitespace only', () => {
    expect(normalizePersonalityQuote('  a \n\n b\tc  ')).toBe('a b c');
  });
});

describe('mergeCountedFingerprints', () => {
  it('appends only the fingerprints that were not counted yet', () => {
    expect(mergeCountedFingerprints(['m:a'], ['m:a', 'm:b', 'm:b'])).toEqual(['m:a', 'm:b']);
  });

  it('keeps the newest forty fingerprints', () => {
    const counted = Array.from({ length: 40 }, (_, index) => `m:${index}`);
    const merged = mergeCountedFingerprints(counted, ['m:40', 'm:41']);

    expect(merged).toHaveLength(40);
    expect(merged[0]).toBe('m:2');
    expect(merged.at(-1)).toBe('m:41');
  });
});

describe('readPersonalityConfirmation', () => {
  it('reads the stored shape', () => {
    expect(
      readPersonalityConfirmation({
        EI: { counted: ['m:a'] },
        JP: { counted: ['m:b'] },
        SN: { counted: ['m:c'] },
        TF: { counted: ['m:d'] },
      }),
    ).toEqual({
      EI: { counted: ['m:a'] },
      JP: { counted: ['m:b'] },
      SN: { counted: ['m:c'] },
      TF: { counted: ['m:d'] },
    });
  });

  it('drops unknown dimensions and malformed entries', () => {
    expect(
      readPersonalityConfirmation({
        EI: { counted: ['m:a', 42, ''] },
        XX: { counted: ['m:b'] },
        SN: 'not-an-object',
        TF: { counted: 'nope' },
        JP: { counted: ['m:c'] },
      }),
    ).toEqual({ EI: { counted: ['m:a'] }, JP: { counted: ['m:c'] } });
  });

  it('keeps a tracked dimension whose window is still empty', () => {
    // Presence is the signal that this build counts quotations for the dimension: an empty list
    // means "counted nothing yet", while a missing entry means "written before this window
    // existed". The resolution falls back to the document's evidence only for the missing one.
    expect(readPersonalityConfirmation({ EI: { counted: [] }, JP: { counted: ['m:c'] } })).toEqual({
      EI: { counted: [] },
      JP: { counted: ['m:c'] },
    });
  });

  it('returns an empty map for anything that is not an object', () => {
    expect(readPersonalityConfirmation(null)).toEqual({});
    expect(readPersonalityConfirmation(['EI'])).toEqual({});
    expect(readPersonalityConfirmation('EI')).toEqual({});
  });
});

describe('mergeFacetCountedFingerprints', () => {
  it('keeps the newest ten fingerprints per facet', () => {
    const counted = Array.from({ length: 10 }, (_, index) => `m:${index}`);
    const merged = mergeFacetCountedFingerprints(counted, ['m:10', 'm:11']);

    expect(merged).toHaveLength(10);
    expect(merged[0]).toBe('m:2');
    expect(merged.at(-1)).toBe('m:11');
  });
});

describe('readPersonalityFacetConfirmation', () => {
  it('reads the stored shape and drops unknown facets', () => {
    expect(
      readPersonalityFacetConfirmation({
        C1: { counted: ['m:a'] },
        O1: { counted: ['m:b'] },
        X9: { counted: ['m:c'] },
      }),
    ).toEqual({ C1: { counted: ['m:a'] }, O1: { counted: ['m:b'] } });
  });

  it('drops malformed entries but keeps a tracked facet with an empty window', () => {
    expect(
      readPersonalityFacetConfirmation({
        C1: 'not-an-object',
        N1: { counted: ['m:a', 42, ''] },
        O1: { counted: [] },
        O2: { counted: 'nope' },
      }),
    ).toEqual({ N1: { counted: ['m:a'] }, O1: { counted: [] } });
  });

  it('caps a stored window to the facet limit', () => {
    const counted = Array.from({ length: 15 }, (_, index) => `m:${index}`);
    const read = readPersonalityFacetConfirmation({ O1: { counted } });

    expect(read.O1?.counted).toHaveLength(10);
    expect(read.O1?.counted[0]).toBe('m:5');
  });

  it('returns an empty map for anything that is not an object', () => {
    expect(readPersonalityFacetConfirmation(null)).toEqual({});
    expect(readPersonalityFacetConfirmation(['O1'])).toEqual({});
    expect(readPersonalityFacetConfirmation('O1')).toEqual({});
  });
});

describe('material cursor', () => {
  const cursor = {
    cursorAt: '2026-01-15T08:00:00.000Z',
    cursorId: 'msg-5',
    lastRunAt: '2026-01-15T08:10:00.000Z',
  };

  it('reads a stored cursor and rejects rows without one', () => {
    expect(readPersonalityMaterialWatermark({ ...cursor, count: 5 })).toEqual({
      ...cursor,
      count: 5,
    });
    expect(readPersonalityMaterialWatermark({ count: 5 })).toBeNull();
    expect(readPersonalityMaterialWatermark(null)).toBeNull();
    expect(readPersonalityMaterialWatermark('msg-5')).toBeNull();
    // A cursor with an unparseable timestamp is not a cursor: reading it as one would skip rows.
    expect(readPersonalityMaterialWatermark({ count: 5, cursorAt: 'not-a-date' })).toBeNull();
  });

  it('reads a legacy window watermark as the cursor it implies', () => {
    // Rows written before the cursor existed only name their newest message. That message and
    // everything before it was consumed, so it is a cursor rather than a reason to replay history.
    expect(
      readPersonalityMaterialWatermark({
        count: 5,
        newestMessageAt: cursor.cursorAt,
        newestMessageId: cursor.cursorId,
      }),
    ).toEqual({ ...cursor, count: 5, lastRunAt: null });
  });

  it('reports material the cursor already covers as consumed', () => {
    const newest = { at: cursor.cursorAt, id: cursor.cursorId };

    expect(isMaterialCoveredByCursor(cursor, newest)).toBe(true);
    expect(isMaterialCoveredByCursor(cursor, { at: '2026-01-14T08:00:00.000Z', id: 'msg-1' })).toBe(
      true,
    );
    expect(isMaterialCoveredByCursor(cursor, { at: '2026-01-16T08:00:00.000Z', id: 'msg-9' })).toBe(
      false,
    );
    // Nothing to compare against runs the round instead of claiming the material is consumed.
    expect(isMaterialCoveredByCursor(null, newest)).toBe(false);
    expect(isMaterialCoveredByCursor(cursor, { at: null, id: cursor.cursorId })).toBe(false);
    expect(isMaterialCoveredByCursor({ ...cursor, cursorId: null }, newest)).toBe(false);
    // Two different messages in the same instant cannot be ordered here, so the round runs: a
    // redundant round only costs tokens, a wrong `true` drops a message.
    expect(isMaterialCoveredByCursor(cursor, { at: cursor.cursorAt, id: 'msg-6' })).toBe(false);
  });

  it('builds the cursor from the newest message the round included', () => {
    expect(
      toMaterialWatermark({
        count: 12,
        cursorAt: new Date('2026-01-15T09:00:00.000Z'),
        cursorId: 'msg-latest',
        lastRunAt: new Date('2026-01-15T09:00:01.000Z'),
      }),
    ).toEqual({
      count: 12,
      cursorAt: '2026-01-15T09:00:00.000Z',
      cursorId: 'msg-latest',
      lastRunAt: '2026-01-15T09:00:01.000Z',
    });

    // A round that could not read a timestamp still records the id it reached, so the next round
    // continues after it instead of starting over.
    expect(
      toMaterialWatermark({ count: 3, cursorAt: null, cursorId: 'msg-3', lastRunAt: null }),
    ).toEqual({ count: 3, cursorAt: null, cursorId: 'msg-3', lastRunAt: null });
  });
});

describe('backfill cursor', () => {
  it('reads a stored reverse cursor and rejects rows without one', () => {
    expect(
      readPersonalityBackfillCursor({
        cursorAt: '2026-01-15T08:00:00.000Z',
        cursorId: 'msg-1',
        exhausted: false,
      }),
    ).toEqual({
      cursorAt: '2026-01-15T08:00:00.000Z',
      cursorId: 'msg-1',
      exhausted: false,
    });

    // Exhausted is terminal even without a cursor position.
    expect(readPersonalityBackfillCursor({ exhausted: true })).toEqual({
      cursorAt: null,
      cursorId: null,
      exhausted: true,
    });
    expect(readPersonalityBackfillCursor(null)).toBeNull();
    expect(readPersonalityBackfillCursor('msg-1')).toBeNull();
    expect(readPersonalityBackfillCursor({})).toBeNull();
  });
});
