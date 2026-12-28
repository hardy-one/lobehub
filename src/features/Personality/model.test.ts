import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityFacetObservation,
  type PersonalityMbtiType,
  type UserPersonalityDocument,
  type UserPersonalityEvidence,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  ASPECT_FACETS,
  canConcludeDomain,
  getDimensionJudgements,
  getDomainFacets,
  getDomainTiers,
  getFacetObservation,
  getFacetsOfDomain,
  getMbtiDimensions,
  getTraitEvidence,
  hasObservedFacet,
} from './model';

/** One round's four dimension judgements, in canonical order. */
const DIMENSIONS: UserPersonalityDocument['mbti']['dimensions'] = [
  { clarity: 'clear', dimension: 'EI', evidence: [], lean: 'I' },
  { clarity: 'clear', dimension: 'SN', evidence: [], lean: 'N' },
  { clarity: 'clear', dimension: 'TF', evidence: [], lean: 'T' },
  { clarity: 'clear', dimension: 'JP', evidence: [], lean: 'J' },
];

const documentWith = (type: PersonalityMbtiType): UserPersonalityDocument => ({
  bigFive: { domains: [], facets: [] },
  conclusion: '',
  mbti: { dimensions: DIMENSIONS, type },
});

describe('getMbtiDimensions', () => {
  it('reads the letter and clarity from the dimension judgement', () => {
    const dimensions = getMbtiDimensions(documentWith('INTJ'));

    expect(dimensions.EI).toEqual({
      clarity: 'clear',
      clearRounds: 0,
      letter: 'I',
      poles: ['E', 'I'],
      strength: 'tentative',
    });
    expect(dimensions.SN).toEqual({
      clarity: 'clear',
      clearRounds: 0,
      letter: 'N',
      poles: ['N', 'S'],
      strength: 'tentative',
    });
    expect(dimensions.TF).toEqual({
      clarity: 'clear',
      clearRounds: 0,
      letter: 'T',
      poles: ['T', 'F'],
      strength: 'tentative',
    });
    expect(dimensions.JP).toEqual({
      clarity: 'clear',
      clearRounds: 0,
      letter: 'J',
      poles: ['J', 'P'],
      strength: 'tentative',
    });
  });

  it('reports an undetermined dimension without a letter', () => {
    const document = documentWith('IXTJ');
    document.mbti.dimensions[1] = {
      clarity: 'undetermined',
      dimension: 'SN',
      evidence: [],
      lean: 'undetermined',
    };

    expect(getMbtiDimensions(document).SN).toEqual({
      clarity: 'undetermined',
      clearRounds: 0,
      letter: undefined,
      poles: ['N', 'S'],
      strength: 'unknown',
    });
  });
});

describe('legacy document without dimensions', () => {
  const legacy = (type: PersonalityMbtiType): UserPersonalityDocument => {
    const document = documentWith(type);
    const { dimensions: _dimensions, ...mbti } = document.mbti;

    return { ...document, mbti: mbti as UserPersonalityDocument['mbti'] };
  };

  it('rebuilds the four judgements from the stored type', () => {
    const document = legacy('INTJ');

    expect(getDimensionJudgements(document)).toEqual([
      { clarity: 'weak', dimension: 'EI', evidence: [], lean: 'I' },
      { clarity: 'weak', dimension: 'SN', evidence: [], lean: 'N' },
      { clarity: 'weak', dimension: 'TF', evidence: [], lean: 'T' },
      { clarity: 'weak', dimension: 'JP', evidence: [], lean: 'J' },
    ]);
    expect(getMbtiDimensions(document).EI).toEqual({
      clarity: 'weak',
      clearRounds: 0,
      letter: 'I',
      poles: ['E', 'I'],
      strength: 'weak',
    });
  });

  it('keeps X undetermined instead of explaining a letter', () => {
    expect(getMbtiDimensions(legacy('IXTJ')).SN).toEqual({
      clarity: 'undetermined',
      clearRounds: 0,
      letter: undefined,
      poles: ['N', 'S'],
      strength: 'unknown',
    });
  });
});

const observation = (
  facet: PersonalityBigFiveFacet,
  tier: PersonalityFacetObservation['tier'],
  overrides: Partial<PersonalityFacetObservation> = {},
): PersonalityFacetObservation => ({
  answeredIndicators: tier === 'none' ? 0 : 3,
  coverage: tier === 'none' ? 'none' : 'most',
  facet,
  hit: tier === 'none' ? 0 : 5,
  miss: 0,
  n: tier === 'none' ? 0 : 5,
  nA: 0,
  pending: 0,
  tier,
  totalIndicators: 4,
  ...overrides,
});

describe('Big Five observations', () => {
  it('reads one facet observation by facet id', () => {
    const observations = [observation('C4', 'strong'), observation('E5', 'none')];

    expect(getFacetObservation(observations, 'C4')?.tier).toBe('strong');
    expect(getFacetObservation(observations, 'E5')?.tier).toBe('none');
    expect(getFacetObservation(observations, 'O1')).toBeUndefined();
  });

  it('treats only a decided opportunity as data', () => {
    expect(hasObservedFacet(undefined)).toBe(false);
    expect(hasObservedFacet([])).toBe(false);
    expect(hasObservedFacet([observation('C4', 'none')])).toBe(false);
    // `n/a` alone is not a decided opportunity: the facet still reads as no data.
    expect(hasObservedFacet([observation('C4', 'none', { n: 0, nA: 12 })])).toBe(false);
    expect(hasObservedFacet([observation('C4', 'moderate')])).toBe(true);
  });

  it('lets a domain conclude when four facets are covered and two are finalised', () => {
    const observations = [
      observation('E1', 'strong'),
      observation('E2', 'strong'),
      observation('E3', 'moderate'),
      observation('E4', 'moderate'),
      observation('E5', 'none'),
      observation('E6', 'none'),
    ];

    expect(canConcludeDomain(observations, 'E')).toBe(true);
  });

  it('withholds a domain conclusion when a finalised facet is contradicted', () => {
    const observations = [
      observation('E1', 'strong'),
      observation('E2', 'strong'),
      observation('E3', 'few'),
      observation('E4', 'moderate'),
      observation('E5', 'none'),
      observation('E6', 'none'),
    ];

    expect(canConcludeDomain(observations, 'E')).toBe(false);
  });

  it('withholds a domain conclusion below four covered facets', () => {
    const observations = [
      observation('E1', 'strong'),
      observation('E2', 'strong'),
      observation('E3', 'moderate'),
      observation('E4', 'none'),
      observation('E5', 'none'),
      observation('E6', 'none'),
    ];

    expect(canConcludeDomain(observations, 'E')).toBe(false);
  });

  it('returns every facet of one domain in canonical order with its tier', () => {
    const observations = [observation('E3', 'moderate'), observation('E1', 'strong')];

    expect(getFacetsOfDomain('E')).toEqual(['E1', 'E2', 'E3', 'E4', 'E5', 'E6']);
    expect(getDomainTiers(observations, 'E')).toEqual([
      { facet: 'E1', tier: 'strong' },
      { facet: 'E2', tier: 'none' },
      { facet: 'E3', tier: 'moderate' },
      { facet: 'E4', tier: 'none' },
      { facet: 'E5', tier: 'none' },
      { facet: 'E6', tier: 'none' },
    ]);
  });
});

const evidenceFor = (
  traitRef: string,
  quote: string,
  time = '2026-12-01T00:00:00Z',
): UserPersonalityEvidence => ({
  capturedAt: new Date(time),
  messageIds: ['msg-1'],
  quote,
  rationale: `Supports ${traitRef}`,
  sourceIds: ['src-1'],
  traitRef,
  weight: 0.8,
});

describe('getDomainFacets and ASPECT_FACETS', () => {
  it('groups all 30 Big Five facets into 5 domains of 6 facets each', () => {
    const emptyDoc = documentWith('INTJ');
    const grouped = PERSONALITY_BIG_FIVE_DOMAINS.flatMap((domain) =>
      getDomainFacets(emptyDoc, domain),
    );

    for (const domain of PERSONALITY_BIG_FIVE_DOMAINS) {
      const facets = getDomainFacets(emptyDoc, domain);
      expect(facets).toHaveLength(6);
      expect(facets.every((facet) => facet.startsWith(domain))).toBe(true);
    }

    expect(grouped).toEqual([...PERSONALITY_BIG_FIVE_FACETS]);
  });

  it('covers all 30 facets once across the 10 aspects', () => {
    const covered: PersonalityBigFiveFacet[] = [];
    for (const aspect of PERSONALITY_BIG_FIVE_ASPECTS) {
      expect(ASPECT_FACETS[aspect]).toHaveLength(3);
      covered.push(...ASPECT_FACETS[aspect]);
    }
    expect([...covered].sort()).toEqual([...PERSONALITY_BIG_FIVE_FACETS].sort());
  });
});

describe('getTraitEvidence', () => {
  it('reads evidence directly from trait entries without a top-level document.evidence field', () => {
    const document: UserPersonalityDocument = {
      bigFive: {
        domains: [{ confidence: 0.8, domain: 'O', level: 'high', score: 80 }],
        facets: [
          {
            confidence: 0.9,
            evidence: [evidenceFor('bigFive.facets.O1', 'Always sketching wild ideas')],
            facet: 'O1',
            score: 85,
          },
          {
            confidence: 0.7,
            evidence: [evidenceFor('bigFive.facets.O3', 'Attentive to emotional nuance')],
            facet: 'O3',
            score: 75,
          },
        ],
      },
      conclusion: 'Analytical and curious.',
      mbti: {
        dimensions: [
          {
            clarity: 'clear',
            dimension: 'EI',
            evidence: [evidenceFor('mbti.dimensions.EI', 'Connects long-term patterns')],
            lean: 'I',
          },
          ...DIMENSIONS.slice(1),
        ],
        type: 'INTJ',
      },
    };

    expect('evidence' in document).toBe(false);

    const dimensionEvidence = getTraitEvidence(document, { id: 'EI', kind: 'dimension' });
    expect(dimensionEvidence.aggregatedFrom).toEqual([]);
    expect(dimensionEvidence.items.map((item) => item.quote)).toEqual([
      'Connects long-term patterns',
    ]);

    const facetEvidence = getTraitEvidence(document, { id: 'O1', kind: 'facet' });
    expect(facetEvidence.aggregatedFrom).toEqual([]);
    expect(facetEvidence.items.map((item) => item.quote)).toEqual(['Always sketching wild ideas']);

    const domainEvidence = getTraitEvidence(document, { id: 'O', kind: 'domain' });
    expect(domainEvidence.aggregatedFrom).toEqual(['O1', 'O2', 'O3', 'O4', 'O5', 'O6']);
    expect(domainEvidence.items.map((item) => item.quote)).toEqual([
      'Always sketching wild ideas',
      'Attentive to emotional nuance',
    ]);

    const aspectEvidence = getTraitEvidence(document, { id: 'O-Intellect', kind: 'aspect' });
    expect(aspectEvidence.aggregatedFrom).toEqual(['O1', 'O2', 'O5']);
    expect(aspectEvidence.items.map((item) => item.quote)).toEqual(['Always sketching wild ideas']);
  });
});
