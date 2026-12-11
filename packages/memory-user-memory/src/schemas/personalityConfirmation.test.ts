import { describe, expect, it } from 'vitest';

import {
  isSameMaterialWindow,
  mergeCountedFingerprints,
  mergeFacetCountedFingerprints,
  normalizePersonalityQuote,
  personalityEvidenceFingerprint,
  personalityEvidenceFingerprints,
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

describe('material watermark', () => {
  const stored = {
    count: 5,
    newestMessageAt: '2026-01-15T08:00:00.000Z',
    newestMessageId: 'msg-5',
  };

  it('reads a stored watermark and rejects unusable ones', () => {
    expect(readPersonalityMaterialWatermark(stored)).toEqual(stored);
    expect(readPersonalityMaterialWatermark({ count: 5 })).toBeNull();
    expect(readPersonalityMaterialWatermark(null)).toBeNull();
    expect(readPersonalityMaterialWatermark('msg-5')).toBeNull();
  });

  it('treats a repeated newest message as the same window', () => {
    expect(isSameMaterialWindow(stored, 'msg-5')).toBe(true);
    expect(isSameMaterialWindow(stored, 'msg-6')).toBe(false);
    expect(isSameMaterialWindow(stored, null)).toBe(false);
    expect(isSameMaterialWindow(null, 'msg-5')).toBe(false);
    expect(isSameMaterialWindow({ ...stored, newestMessageId: null }, 'msg-5')).toBe(false);
  });

  it('builds the watermark from the newest message it could see, with a collector fallback', () => {
    expect(
      toMaterialWatermark({
        fallbackMessageId: 'msg-from-input',
        messageCount: 12,
        newestMessageAt: new Date('2026-01-15T09:00:00.000Z'),
        newestMessageId: 'msg-latest',
      }),
    ).toEqual({
      count: 12,
      newestMessageAt: '2026-01-15T09:00:00.000Z',
      newestMessageId: 'msg-latest',
    });

    // No message row could be read: the collector's own newest id is the best available proof.
    expect(
      toMaterialWatermark({
        fallbackMessageId: 'msg-from-input',
        messageCount: 3,
        newestMessageAt: null,
        newestMessageId: null,
      }),
    ).toEqual({ count: 3, newestMessageAt: null, newestMessageId: 'msg-from-input' });
  });
});
