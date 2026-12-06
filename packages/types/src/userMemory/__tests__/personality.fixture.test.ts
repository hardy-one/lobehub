import { describe, expect, it } from 'vitest';

import type { UserPersonalityEvidence } from '../personality';
import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_STEP_II_FACETS,
} from '../personality';
import { personalityDocumentFixture, personalityProfileRowFixture } from './personality.fixture';

const evidenceSets: UserPersonalityEvidence[][] = [
  personalityDocumentFixture.evidence,
  ...personalityDocumentFixture.mbti.cognitiveFunctions.map((item) => item.evidence),
  ...personalityDocumentFixture.mbti.stepIIFacets.map((item) => item.evidence),
  ...personalityDocumentFixture.bigFive.facets.map((item) => item.evidence),
];

describe('personality storage golden fixture', () => {
  it('uses the full document shape without sampling or document state', () => {
    expect(personalityDocumentFixture.mbti.cognitiveFunctions.map((item) => item.function)).toEqual(
      ['Ni', 'Te', 'Fi', 'Se', 'Ne', 'Ti', 'Fe', 'Si'],
    );
    expect(personalityDocumentFixture.mbti.stepIIFacets.map((item) => item.pole)).toEqual([
      ...PERSONALITY_STEP_II_FACETS,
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

  it('keeps type, positions and strengths mutually consistent', () => {
    expect(personalityDocumentFixture.mbti.type).toBe('INTJ');
    expect(
      personalityDocumentFixture.mbti.cognitiveFunctions
        .slice()
        .sort((left, right) => left.position - right.position)
        .map((item) => item.function),
    ).toEqual(['Ni', 'Te', 'Fi', 'Se', 'Ne', 'Ti', 'Fe', 'Si']);

    const strengths = Object.fromEntries(
      personalityDocumentFixture.mbti.cognitiveFunctions.map((item) => [
        item.function,
        item.strength,
      ]),
    );
    expect(strengths.Ni).toBeGreaterThan(strengths.Te);
    expect(strengths.Te).toBeGreaterThan(strengths.Fe);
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
