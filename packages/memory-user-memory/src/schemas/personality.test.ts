import {
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityCognitiveFunction,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import {
  computeDerivedValues,
  describeDomainLevel,
  type PersonalityCognitiveFunctionMeasurement,
  personalitySynthesisDocumentSchema,
  UserPersonalityDocumentSchema,
} from './personality';

describe('describeDomainLevel', () => {
  it.each([
    [0, 'low'],
    [39, 'low'],
    [39.99, 'low'],
    [40, 'medium'],
    [59, 'medium'],
    [59.99, 'medium'],
    [60, 'high'],
    [100, 'high'],
  ] as const)('maps score %s to %s', (score, level) => {
    expect(describeDomainLevel(score)).toBe(level);
  });

  it('rejects non-finite scores', () => {
    expect(() => describeDomainLevel(Number.NaN)).toThrow(/finite/);
  });
});

describe('Big Five domain level schema', () => {
  it('accepts the stored document fixture', () => {
    expect(UserPersonalityDocumentSchema.safeParse(personalityDocumentFixture).success).toBe(true);
  });

  it('requires level on every domain', () => {
    const document = structuredClone(personalityDocumentFixture);
    const withoutLevel = {
      ...document,
      bigFive: {
        ...document.bigFive,
        domains: document.bigFive.domains.map(({ level: _level, ...domain }) => domain),
      },
    };

    expect(UserPersonalityDocumentSchema.safeParse(withoutLevel).success).toBe(false);
  });

  it('rejects a level that disagrees with the score', () => {
    const document = structuredClone(personalityDocumentFixture);
    document.bigFive.domains[0].score = 55;
    document.bigFive.domains[0].level = 'high';

    const result = UserPersonalityDocumentSchema.safeParse(document);
    expect(result.success).toBe(false);
    expect(
      result.error?.issues.some((issue) => issue.message.includes('does not match score')),
    ).toBe(true);
  });

  it('keeps level out of the Step 2 synthesis contract', () => {
    const domains = personalitySynthesisDocumentSchema.shape.bigFive.shape.domains.element.shape;
    expect(Object.keys(domains)).not.toContain('level');
  });
});

/** The v3 aspect split, restated here so the test fails if the constant drifts from the spec. */
const EXPECTED_ASPECT_FACETS: Record<string, PersonalityBigFiveFacet[]> = {
  'A-Compassion': ['A1', 'A2', 'A3'],
  'A-Politeness': ['A4', 'A5', 'A6'],
  'C-Orderliness': ['C1', 'C2', 'C3'],
  'C-Productivity': ['C4', 'C5', 'C6'],
  'E-Assertiveness': ['E1', 'E2', 'E3'],
  'E-Enthusiasm': ['E4', 'E5', 'E6'],
  'N-Emotionality': ['N1', 'N2', 'N3'],
  'N-Withdrawal': ['N4', 'N5', 'N6'],
  'O-Intellect': ['O1', 'O2', 'O5'],
  'O-OpennessToExperience': ['O3', 'O4', 'O6'],
};

const NEO_PI_R_ASPECTS = Object.keys(EXPECTED_ASPECT_FACETS);

const cognitiveFunctions: PersonalityCognitiveFunctionMeasurement[] = (
  [
    ['Ni', 5],
    ['Te', 4.5],
    ['Fi', 4],
    ['Se', 3.5],
    ['Ne', 3],
    ['Ti', 2.5],
    ['Fe', 2],
    ['Si', 1.5],
  ] as Array<[PersonalityCognitiveFunction, number]>
).map(([fn, strength]) => ({ confidence: 0.8, function: fn, strength }));

const facetsWithScores = (
  scoreOf: (facet: PersonalityBigFiveFacet) => number,
  confidenceOf: (facet: PersonalityBigFiveFacet) => number = () => 0.6,
) =>
  PERSONALITY_BIG_FIVE_FACETS.map((facet) => ({
    confidence: confidenceOf(facet),
    facet,
    score: scoreOf(facet),
  }));

const mean = (values: number[]) => values.reduce((sum, value) => sum + value, 0) / values.length;

describe('computeDerivedValues', () => {
  it('averages each domain over its six facets and each aspect over its three', () => {
    const scores = new Map<PersonalityBigFiveFacet, number>(
      PERSONALITY_BIG_FIVE_FACETS.map((facet, index) => [facet, 20 + ((index * 13) % 61)]),
    );
    const scoreOf = (facet: PersonalityBigFiveFacet) => scores.get(facet) ?? Number.NaN;

    const { aspects, domains } = computeDerivedValues(
      facetsWithScores(scoreOf),
      cognitiveFunctions,
    );

    expect(domains).toHaveLength(5);
    for (const { domain, score } of domains) {
      const group = PERSONALITY_BIG_FIVE_FACETS.filter((facet) => facet.startsWith(domain));
      expect(group).toHaveLength(6);
      expect(score).toBe(Math.round(mean(group.map(scoreOf))));
    }

    expect(aspects).toHaveLength(10);
    expect(aspects.map((item) => item.aspect).sort()).toEqual([...NEO_PI_R_ASPECTS].sort());
    for (const { aspect, score } of aspects) {
      const group = EXPECTED_ASPECT_FACETS[aspect] ?? [];
      expect(group).toHaveLength(3);
      expect(score).toBe(Math.round(mean(group.map(scoreOf))));
    }
  });

  it('rounds the average instead of truncating it', () => {
    // O-Intellect scores 10 / 11 / 14: mean 11.67 rounds to 12 while floor would keep 11.
    const openIntellect: Record<string, number> = { O1: 10, O2: 11, O5: 14 };
    const facets = facetsWithScores((facet) => openIntellect[facet] ?? 0);

    const { aspects, domains } = computeDerivedValues(facets, cognitiveFunctions);

    expect(aspects.find((item) => item.aspect === 'O-Intellect')?.score).toBe(12);
    // Domain O keeps the same 45 points over six facets: mean 5.83 rounds to 6, floor keeps 5.
    expect(domains.find((item) => item.domain === 'O')?.score).toBe(6);
  });

  it('maps the rounded domain score onto the low / medium / high bands', () => {
    const levelAt = (score: number) =>
      computeDerivedValues(
        facetsWithScores(() => score),
        cognitiveFunctions,
      ).domains[0]?.level;

    expect(levelAt(39)).toBe('low');
    expect(levelAt(40)).toBe('medium');
    expect(levelAt(59)).toBe('medium');
    expect(levelAt(60)).toBe('high');
    // 39.5 rounds to 40 before the band is read, so the band follows the stored score.
    expect(levelAt(39.5)).toBe('medium');
  });

  it('reports the arithmetic mean confidence of each group', () => {
    const facets = facetsWithScores(
      () => 50,
      (facet) => (facet.endsWith('1') ? 0.2 : 0.6),
    );

    const { aspects, domains } = computeDerivedValues(facets, cognitiveFunctions);

    for (const domain of domains) {
      const group = PERSONALITY_BIG_FIVE_FACETS.filter((facet) => facet.startsWith(domain.domain));
      const expected = mean(group.map((facet) => (facet.endsWith('1') ? 0.2 : 0.6)));
      expect(domain.confidence).toBeCloseTo(expected, 10);
    }

    for (const aspect of aspects) {
      const group = EXPECTED_ASPECT_FACETS[aspect.aspect] ?? [];
      const expected = mean(group.map((facet) => (facet.endsWith('1') ? 0.2 : 0.6)));
      expect(aspect.confidence).toBeCloseTo(expected, 10);
    }
  });

  it('reuses the function stack derivation for the MBTI type and positions', () => {
    const { positions, type } = computeDerivedValues(
      facetsWithScores(() => 50),
      cognitiveFunctions,
    );

    expect(type).toBe('INTJ');
    expect(positions).toEqual([
      { function: 'Ni', position: 1 },
      { function: 'Te', position: 2 },
      { function: 'Fi', position: 3 },
      { function: 'Se', position: 4 },
      { function: 'Ne', position: 5 },
      { function: 'Ti', position: 6 },
      { function: 'Fe', position: 7 },
      { function: 'Si', position: 8 },
    ]);
  });

  it('rejects an incomplete or duplicated facet set instead of averaging it', () => {
    const facets = facetsWithScores(() => 50);

    expect(() => computeDerivedValues(facets.slice(0, 29), cognitiveFunctions)).toThrow(/missing/i);
    expect(() => computeDerivedValues([...facets, facets[0]!], cognitiveFunctions)).toThrow(
      /duplicate/i,
    );
  });
});
