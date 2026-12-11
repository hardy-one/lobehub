import type { UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import { comparePersonalityRounds, isUnchangedPersonalityRound } from './personalityRoundChange';

const document = (): UserPersonalityDocument => structuredClone(personalityDocumentFixture);

const withFacet = (
  source: UserPersonalityDocument,
  facet: string,
  patch: Record<string, unknown>,
): UserPersonalityDocument => ({
  ...source,
  bigFive: {
    ...source.bigFive,
    facets: source.bigFive.facets.map((item) =>
      item.facet === facet
        ? ({ ...item, ...patch } as (typeof source.bigFive.facets)[number])
        : item,
    ),
  },
});

const withDimension = (
  source: UserPersonalityDocument,
  dimension: string,
  patch: Record<string, unknown>,
): UserPersonalityDocument => ({
  ...source,
  mbti: {
    ...source.mbti,
    dimensions: source.mbti.dimensions.map((item) =>
      item.dimension === dimension
        ? ({ ...item, ...patch } as (typeof source.mbti.dimensions)[number])
        : item,
    ),
  },
});

describe('comparePersonalityRounds', () => {
  it('reports an identical round as unchanged', () => {
    const comparison = comparePersonalityRounds(document(), document());

    expect(comparison).toEqual({ changes: [], unchanged: true });
    expect(isUnchangedPersonalityRound(document(), document())).toBe(true);
  });

  it('does not treat a rewritten conclusion, rationale or confidence as a change', () => {
    const next = document();
    next.conclusion = 'A completely different conclusion, same measurement.';
    next.bigFive.facets = next.bigFive.facets.map((facet) => ({
      ...facet,
      confidence: 0.1,
      evidence: facet.evidence.map((item) => ({ ...item, rationale: 'User says something else.' })),
    }));

    expect(isUnchangedPersonalityRound(document(), next)).toBe(true);
  });

  it('detects a moved dimension strength or clear round', () => {
    const next = withDimension(document(), 'EI', { clearRounds: 3, strength: 'stable' });
    const comparison = comparePersonalityRounds(document(), next);

    expect(comparison.unchanged).toBe(false);
    expect(comparison.changes.map((change) => change.item)).toEqual([
      'dimension:EI.strength',
      'dimension:EI.clearRounds',
    ]);
  });

  it('detects a moved dimension letter', () => {
    const next = withDimension(document(), 'EI', { lean: 'E' });
    const comparison = comparePersonalityRounds(document(), next);

    expect(comparison.changes).toEqual([{ item: 'dimension:EI.lean', next: 'E', previous: 'I' }]);
  });

  it('detects a changed facet score', () => {
    const next = withFacet(document(), 'O1', { score: 71 });
    const comparison = comparePersonalityRounds(document(), next);

    expect(comparison.changes.map((change) => change.item)).toEqual(['bigFive.facets.O1.score']);
  });

  it('detects a facet whose quotations changed', () => {
    const next = withFacet(document(), 'O1', {
      evidence: [
        {
          capturedAt: new Date('2026-01-15T08:00:00.000Z'),
          messageIds: ['msg-new'],
          quote: 'User says a different sentence now.',
          rationale: 'User says this shows the same facet from new material.',
          sourceIds: ['topic-1'],
          traitRef: 'bigFive.facets.O1',
          weight: 1,
        },
      ],
    });
    const comparison = comparePersonalityRounds(document(), next);

    expect(comparison.changes.map((change) => change.item)).toEqual(['bigFive.facets.O1.evidence']);
  });
});
