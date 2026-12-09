import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityMbtiType,
  type UserPersonalityDocument,
  type UserPersonalityEvidence,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  ASPECT_FACETS,
  getDimensionJudgements,
  getDomainFacets,
  getDomainLevel,
  getMbtiDimensions,
  getTraitEvidence,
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
    const document = documentWith(type) as UserPersonalityDocument & {
      mbti: { dimensions?: unknown };
    };
    delete document.mbti.dimensions;

    return document;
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

type DomainEntry = UserPersonalityDocument['bigFive']['domains'][number];

const documentWithDomain = (domain: DomainEntry): UserPersonalityDocument => ({
  bigFive: { domains: [domain], facets: [] },
  conclusion: '',
  mbti: { dimensions: DIMENSIONS, type: 'INTJ' },
});

describe('getDomainLevel', () => {
  /**
   * The stored band is authoritative: this domain scores 92, which any local
   * 65/40 rule would call `high`, yet the extraction layer wrote `low`.
   */
  it('returns the level the document carries, not one derived from the score', () => {
    const document = documentWithDomain({ confidence: 0.5, domain: 'C', level: 'low', score: 92 });

    expect(getDomainLevel(document, 'C')).toBe('low');
  });

  it('passes the contract middle band through unchanged', () => {
    const document = documentWithDomain({
      confidence: 0.5,
      domain: 'E',
      level: 'medium',
      score: 47,
    });

    expect(getDomainLevel(document, 'E')).toBe('medium');
  });

  it('reports no level for a document written before the field existed', () => {
    // A stored row from before `level` was added: the property is simply absent.
    const legacyDomain = {
      confidence: 0.5,
      domain: 'C',
      score: 92,
    } as unknown as DomainEntry;

    expect(getDomainLevel(documentWithDomain(legacyDomain), 'C')).toBeUndefined();
  });

  it('reports no level for a domain the document does not carry', () => {
    const document = documentWithDomain({
      confidence: 0.5,
      domain: 'C',
      level: 'high',
      score: 83,
    });

    expect(getDomainLevel(document, 'O')).toBeUndefined();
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
