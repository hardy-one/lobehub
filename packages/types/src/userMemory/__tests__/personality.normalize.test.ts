import { describe, expect, it } from 'vitest';

import type { UserPersonalityDocument } from '../personality';
import { derivePersonalityDimensionStrength, normalizePersonalityDocument } from '../personality';
import { personalityDocumentFixture } from './personality.fixture';

/** A v2 stored document: no documentVersion, no strength fields on any dimension. */
const v2Document = (): UserPersonalityDocument =>
  structuredClone(personalityDocumentFixture) as UserPersonalityDocument;

describe('normalizePersonalityDocument', () => {
  it('derives v3 strength fields from clarity for a v2 document', () => {
    const document = v2Document();
    document.mbti.dimensions = [
      { clarity: 'clear', dimension: 'EI', evidence: [], lean: 'I' },
      { clarity: 'weak', dimension: 'SN', evidence: [], lean: 'N' },
      { clarity: 'undetermined', dimension: 'TF', evidence: [], lean: 'undetermined' },
      { clarity: 'clear', dimension: 'JP', evidence: [], lean: 'J' },
    ];
    document.mbti.type = 'INUJ' as never;
    delete (document as { documentVersion?: number }).documentVersion;

    const normalized = normalizePersonalityDocument(document);

    expect(normalized.documentVersion).toBe(3);
    expect(normalized.mbti.dimensions[0]).toMatchObject({
      clearRounds: 1,
      lastChangedVersion: null,
      strength: 'tentative',
    });
    expect(normalized.mbti.dimensions[1]).toMatchObject({
      clearRounds: 0,
      lastChangedVersion: null,
      strength: 'weak',
    });
    expect(normalized.mbti.dimensions[2]).toMatchObject({
      clearRounds: 0,
      lastChangedVersion: null,
      strength: 'unknown',
    });
    expect(normalized.mbti.dimensions[3]).toMatchObject({
      clearRounds: 1,
      lastChangedVersion: null,
      strength: 'tentative',
    });
    // lean / clarity are untouched, so downstream resolution sees the same input as before.
    expect(normalized.mbti.dimensions.map((item) => [item.lean, item.clarity])).toEqual([
      ['I', 'clear'],
      ['N', 'weak'],
      ['undetermined', 'undetermined'],
      ['J', 'clear'],
    ]);
  });

  it('rebuilds dimensions from the four-letter type when the array is missing', () => {
    const document = v2Document();
    document.mbti.dimensions = [] as never;
    document.mbti.type = 'INTJ';

    const normalized = normalizePersonalityDocument(document);

    expect(normalized.documentVersion).toBe(3);
    expect(normalized.mbti.dimensions).toHaveLength(4);
    expect(normalized.mbti.dimensions.every((item) => item.strength === 'weak')).toBe(true);
  });

  it('passes a v3 document through unchanged', () => {
    const document = normalizePersonalityDocument(v2Document());
    const again = normalizePersonalityDocument(document);

    expect(again).toEqual(document);
    expect(again.documentVersion).toBe(3);
    expect(again.mbti.dimensions.every((item) => item.strength !== undefined)).toBe(true);
  });

  it('preserves an explicit stable strength instead of downgrading it', () => {
    const document = v2Document();
    document.mbti.dimensions = [
      {
        clarity: 'clear',
        clearRounds: 5,
        dimension: 'EI',
        evidence: [],
        lastChangedVersion: 7,
        lean: 'I',
        strength: 'stable',
      },
      { clarity: 'clear', dimension: 'SN', evidence: [], lean: 'N' },
      { clarity: 'weak', dimension: 'TF', evidence: [], lean: 'T' },
      { clarity: 'undetermined', dimension: 'JP', evidence: [], lean: 'undetermined' },
    ];

    const normalized = normalizePersonalityDocument(document);

    expect(normalized.mbti.dimensions[0]).toMatchObject({
      clearRounds: 5,
      lastChangedVersion: 7,
      strength: 'stable',
    });
    expect(normalized.mbti.dimensions[1]?.strength).toBe('tentative');
  });
});

describe('derivePersonalityDimensionStrength', () => {
  it('maps each clarity to its v3 strength fields', () => {
    expect(derivePersonalityDimensionStrength('clear')).toEqual({
      clearRounds: 1,
      lastChangedVersion: null,
      strength: 'tentative',
    });
    expect(derivePersonalityDimensionStrength('weak')).toEqual({
      clearRounds: 0,
      lastChangedVersion: null,
      strength: 'weak',
    });
    expect(derivePersonalityDimensionStrength('undetermined')).toEqual({
      clearRounds: 0,
      lastChangedVersion: null,
      strength: 'unknown',
    });
  });
});
