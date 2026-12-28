import { describe, expect, it } from 'vitest';

import type { UserPersonalityEvidence } from '../personality';
import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
} from '../personality';
import { personalityDocumentFixture, personalityProfileRowFixture } from './personality.fixture';

const evidenceSets: UserPersonalityEvidence[][] = [
  ...personalityDocumentFixture.mbti.dimensions.map((item) => item.evidence),
  ...personalityDocumentFixture.bigFive.facets.map((item) => item.evidence),
];

describe('personality storage golden fixture', () => {
  it('uses the full document shape without sampling or document state', () => {
    expect(personalityDocumentFixture.mbti.dimensions.map((item) => item.dimension)).toEqual([
      'EI',
      'SN',
      'TF',
      'JP',
    ]);
    expect(personalityDocumentFixture.bigFive.domains.map((item) => item.domain)).toEqual([
      ...PERSONALITY_BIG_FIVE_DOMAINS,
    ]);
    expect(personalityDocumentFixture.bigFive.facets.map((item) => item.facet)).toEqual([
      ...PERSONALITY_BIG_FIVE_FACETS,
    ]);
    expect(personalityDocumentFixture.bigFive.aspects?.map((item) => item.aspect)).toEqual([
      ...PERSONALITY_BIG_FIVE_ASPECTS,
    ]);
    expect(personalityDocumentFixture).not.toHaveProperty('sampling');
    expect(personalityDocumentFixture).not.toHaveProperty('state');
  });

  it('keeps the four letters consistent with the dimension judgements', () => {
    expect(personalityDocumentFixture.mbti.type).toBe(
      personalityDocumentFixture.mbti.dimensions.map((item) => item.lean).join(''),
    );
    expect(
      personalityDocumentFixture.mbti.dimensions.every((item) => item.clarity === 'clear'),
    ).toBe(true);
  });

  it('stores a level on every Big Five domain', () => {
    for (const domain of personalityDocumentFixture.bigFive.domains) {
      expect(domain.level).toMatch(/^(low|medium|high)$/);
      expect(domain.level).toBe(domain.score < 40 ? 'low' : domain.score < 60 ? 'medium' : 'high');
    }
  });

  it('fills a rationale on every evidence occurrence', () => {
    for (const evidenceList of evidenceSets) {
      for (const item of evidenceList) {
        expect(item.rationale.length).toBeGreaterThan(0);
      }
    }
  });

  it('puts state on the profile row and extraction provenance in metadata', () => {
    expect(personalityProfileRowFixture.state).toBe('persistent');
    expect(personalityProfileRowFixture.metadata).toMatchObject({
      model: expect.any(String),
      promptVersion: expect.any(String),
    });
  });
});
