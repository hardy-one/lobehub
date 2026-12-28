import { PERSONALITY_BIG_FIVE_FACETS, type PersonalityBigFiveFacet } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import {
  computeDerivedValues,
  describeDomainLevel,
  dimensionsStepSchema,
  isPersonalityMbtiTypeWithUnknowns,
  parseUserPersonalityDocument,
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

    const { aspects, domains } = computeDerivedValues(facetsWithScores(scoreOf));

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

    const { aspects, domains } = computeDerivedValues(facets);

    expect(aspects.find((item) => item.aspect === 'O-Intellect')?.score).toBe(12);
    // Domain O keeps the same 45 points over six facets: mean 5.83 rounds to 6, floor keeps 5.
    expect(domains.find((item) => item.domain === 'O')?.score).toBe(6);
  });

  it('maps the rounded domain score onto the low / medium / high bands', () => {
    const levelAt = (score: number) =>
      computeDerivedValues(facetsWithScores(() => score)).domains[0]?.level;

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

    const { aspects, domains } = computeDerivedValues(facets);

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

  it('rejects an incomplete or duplicated facet set instead of averaging it', () => {
    const facets = facetsWithScores(() => 50);

    expect(() => computeDerivedValues(facets.slice(0, 29))).toThrow(/missing/i);
    expect(() => computeDerivedValues([...facets, facets[0]!])).toThrow(/duplicate/i);
  });
});

const stepEvidence = [
  { quote: '我更喜欢先想清楚再动手。', rationale: '用户说这句话表明判断优先。' },
];

const dimensionStep = (
  dimension: string,
  lean: string,
  clarity = 'clear',
  evidence = stepEvidence,
  trend = lean === 'undetermined' ? 'same' : 'stronger',
) => ({ clarity, dimension, evidence, lean, trend });

describe('dimensionsStepSchema', () => {
  const allFour = [
    dimensionStep('EI', 'I'),
    dimensionStep('SN', 'S'),
    dimensionStep('TF', 'T'),
    dimensionStep('JP', 'J'),
  ];

  it('accepts one judgement per dimension', () => {
    expect(dimensionsStepSchema.safeParse({ dimensions: allFour }).success).toBe(true);
  });

  it('accepts an undetermined lean for a dimension', () => {
    const dimensions = [
      dimensionStep('EI', 'undetermined', 'undetermined', []),
      dimensionStep('SN', 'S'),
      dimensionStep('TF', 'T'),
      dimensionStep('JP', 'J'),
    ];

    expect(dimensionsStepSchema.safeParse({ dimensions }).success).toBe(true);
  });

  it('accepts the four trends a dimension may state', () => {
    for (const trend of ['stronger', 'same', 'weaker', 'new'] as const) {
      expect(
        dimensionsStepSchema.safeParse({
          dimensions: [
            dimensionStep('EI', 'I', 'clear', trend === 'same' ? [] : stepEvidence, trend),
            dimensionStep('SN', 'S'),
            dimensionStep('TF', 'T'),
            dimensionStep('JP', 'J'),
          ],
        }).success,
      ).toBe(true);
    }
  });

  it('rejects a judgement without a trend', () => {
    const dimensions = [
      { clarity: 'clear', dimension: 'EI', evidence: stepEvidence, lean: 'I' },
      ...allFour.slice(1),
    ];
    const result = dimensionsStepSchema.safeParse({ dimensions });

    expect(result.success).toBe(false);
  });

  it('rejects an unknown trend', () => {
    const dimensions = [
      dimensionStep('EI', 'I', 'clear', stepEvidence, 'strong' as never),
      ...allFour.slice(1),
    ];

    expect(dimensionsStepSchema.safeParse({ dimensions }).success).toBe(false);
  });

  it.each(['stronger', 'weaker', 'new'] as const)(
    'rejects a %s trend without a quotation',
    (trend) => {
      const dimensions = [dimensionStep('EI', 'I', 'clear', [], trend), ...allFour.slice(1)];
      const result = dimensionsStepSchema.safeParse({ dimensions });

      expect(result.success).toBe(false);
      expect(
        result.error?.issues.some((issue) => issue.message.includes('without a quotation')),
      ).toBe(true);
    },
  );

  it.each(['stronger', 'weaker', 'new'] as const)(
    'rejects an undetermined dimension that states %s',
    (trend) => {
      const dimensions = [
        dimensionStep('EI', 'undetermined', 'undetermined', [], trend),
        ...allFour.slice(1),
      ];
      const result = dimensionsStepSchema.safeParse({ dimensions });

      expect(result.success).toBe(false);
      expect(
        result.error?.issues.some((issue) => issue.message.includes('trend must be same')),
      ).toBe(true);
    },
  );

  it('accepts a same trend with no quotation', () => {
    const dimensions = [dimensionStep('EI', 'I', 'weak', [], 'same'), ...allFour.slice(1)];

    expect(dimensionsStepSchema.safeParse({ dimensions }).success).toBe(true);
  });

  it('requires all four dimensions', () => {
    expect(dimensionsStepSchema.safeParse({ dimensions: allFour.slice(0, 3) }).success).toBe(false);
  });

  it('rejects a duplicated dimension', () => {
    const dimensions = [...allFour.slice(0, 3), dimensionStep('EI', 'E')];

    expect(dimensionsStepSchema.safeParse({ dimensions }).success).toBe(false);
  });

  it('rejects a lean that is not a pole of its own dimension', () => {
    const dimensions = [dimensionStep('EI', 'S'), ...allFour.slice(1)];
    const result = dimensionsStepSchema.safeParse({ dimensions });

    expect(result.success).toBe(false);
    expect(result.error?.issues.some((issue) => issue.message.includes('not a pole'))).toBe(true);
  });

  it('rejects an unknown clarity', () => {
    const dimensions = [dimensionStep('EI', 'I', 'strong'), ...allFour.slice(1)];

    expect(dimensionsStepSchema.safeParse({ dimensions }).success).toBe(false);
  });
});

describe('isPersonalityMbtiTypeWithUnknowns', () => {
  it.each([
    ['ISTJ', true],
    ['IXXJ', true],
    ['IXTJ', true],
    ['XXXJ', true],
    ['XXXX', false],
    ['IST', false],
    ['ISTJJ', false],
    ['AXTJ', false],
    ['ELTJ', false],
  ])('answers %s with %s', (type, expected) => {
    expect(isPersonalityMbtiTypeWithUnknowns(type)).toBe(expected);
  });
});

describe('the stored document contract', () => {
  it('accepts a document that carries dimensions and their four-letter type', () => {
    const parsed = UserPersonalityDocumentSchema.parse(personalityDocumentFixture);

    expect(parsed.mbti.type).toBe('INTJ');
    expect(parsed.mbti.dimensions.map((item) => item.dimension)).toEqual(['EI', 'SN', 'TF', 'JP']);
  });

  it('rejects a document with no dimension judgements', () => {
    const document = structuredClone(personalityDocumentFixture);
    // @ts-expect-error -- reproduces a legacy document that predates dimensions
    document.mbti.cognitiveFunctions = document.mbti.dimensions;
    // @ts-expect-error -- the legacy document has no dimensions field
    delete document.mbti.dimensions;

    expect(UserPersonalityDocumentSchema.safeParse(document).success).toBe(false);
  });

  it('rejects a type that disagrees with the dimension judgements', () => {
    const document = structuredClone(personalityDocumentFixture);
    document.mbti.type = 'ESTJ';

    expect(UserPersonalityDocumentSchema.safeParse(document).success).toBe(false);
  });

  it('accepts evidence whose traitRef points at a dimension', () => {
    const document = structuredClone(personalityDocumentFixture);
    document.mbti.dimensions[0]!.evidence[0]!.traitRef = 'mbti.dimensions.EI';

    expect(UserPersonalityDocumentSchema.safeParse(document).success).toBe(true);
  });

  it('rejects evidence whose traitRef names an unknown dimension', () => {
    const document = structuredClone(personalityDocumentFixture);
    document.mbti.dimensions[0]!.evidence[0]!.traitRef = 'mbti.dimensions.XY';

    expect(UserPersonalityDocumentSchema.safeParse(document).success).toBe(false);
  });

  it('rejects a cognitive-function traitRef now that MBTI has no function measurements', () => {
    const document = structuredClone(personalityDocumentFixture);
    document.mbti.dimensions[0]!.evidence[0]!.traitRef = 'mbti.cognitiveFunctions.Ne';

    expect(UserPersonalityDocumentSchema.safeParse(document).success).toBe(false);
  });

  it('drops the clear signal of a dimension whose only quotation fails user attribution', () => {
    const document = structuredClone(personalityDocumentFixture);
    const dimension = document.mbti.dimensions.find((item) => item.dimension === 'TF')!;
    dimension.evidence = [
      {
        ...dimension.evidence[0]!,
        quote: 'Assistant: Think about it this way.',
        rationale: 'Assistant says the reply describes a feeling-first approach.',
      },
    ];

    const parsed = parseUserPersonalityDocument(document, {
      messageIds: document.mbti.dimensions.flatMap((item) =>
        item.evidence.flatMap((entry) => entry.messageIds),
      ),
      sourceIds: document.mbti.dimensions.flatMap((item) =>
        item.evidence.flatMap((entry) => entry.sourceIds),
      ),
    });

    const attributed = parsed.mbti.dimensions.find((item) => item.dimension === 'TF')!;
    expect(attributed.evidence).toEqual([]);
    expect(attributed.clarity).toBe('undetermined');
  });
});
