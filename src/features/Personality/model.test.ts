import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityCognitiveFunction,
  type PersonalityMbtiType,
  type UserPersonalityDocument,
  type UserPersonalityEvidence,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  ASPECT_FACETS,
  getDomainFacets,
  getDomainLevel,
  getMbtiDimensions,
  getTraitEvidence,
} from './model';

/** Function strengths of the real `lobe429-llm-run` archive, strongest first. */
const REAL_FUNCTION_STRENGTHS: Array<[PersonalityCognitiveFunction, number]> = [
  ['Te', 4.2],
  ['Ne', 4.1],
  ['Ti', 3.8],
  ['Fe', 3.7],
  ['Fi', 3.5],
  ['Si', 3.5],
  ['Ni', 3.1],
  ['Se', 2.2],
];

const documentWith = (type: PersonalityMbtiType): UserPersonalityDocument => ({
  bigFive: { domains: [], facets: [] },
  conclusion: '',
  mbti: {
    cognitiveFunctions: REAL_FUNCTION_STRENGTHS.map(([fn, strength], index) => ({
      confidence: 0.8,
      evidence: [],
      function: fn,
      position: index + 1,
      strength,
    })),
    type,
  },
});

describe('getMbtiDimensions', () => {
  /**
   * The real archive sums extraverted functions to 14.2 and introverted to 13.9,
   * while the stored type is INTJ. The tile must follow the type, otherwise the
   * page prints `INTJ` next to `E 51%`.
   */
  it('takes the EI letter from the type when the function stack leans extraverted', () => {
    const dimensions = getMbtiDimensions(documentWith('INTJ'));

    expect(dimensions.EI).toEqual({ letter: 'I', percent: 49, poles: ['E', 'I'] });
  });

  it('keeps the other three dimensions at the values their letters already match', () => {
    const dimensions = getMbtiDimensions(documentWith('INTJ'));

    expect(dimensions.SN).toEqual({ letter: 'N', percent: 56, poles: ['N', 'S'] });
    expect(dimensions.TF).toEqual({ letter: 'T', percent: 53, poles: ['T', 'F'] });
    expect(dimensions.JP).toEqual({ letter: 'J', percent: 56, poles: ['J', 'P'] });
  });

  it('reports the share of the letter side, not of the stronger side', () => {
    // Same stack, opposite type letter: the extraverted side now owns EI.
    const dimensions = getMbtiDimensions(documentWith('ENTJ'));

    expect(dimensions.EI).toEqual({ letter: 'E', percent: 51, poles: ['E', 'I'] });
  });
});

type DomainEntry = UserPersonalityDocument['bigFive']['domains'][number];

const documentWithDomain = (domain: DomainEntry): UserPersonalityDocument => ({
  bigFive: { domains: [domain], facets: [] },
  conclusion: '',
  mbti: { cognitiveFunctions: [], type: 'ESTJ' },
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
        cognitiveFunctions: [
          {
            confidence: 0.85,
            evidence: [evidenceFor('mbti.cognitiveFunctions.Ni', 'Connects long-term patterns')],
            function: 'Ni',
            position: 1,
            strength: 4.5,
          },
          {
            confidence: 0.8,
            evidence: [evidenceFor('mbti.cognitiveFunctions.Te', 'Breaks goals into steps')],
            function: 'Te',
            position: 2,
            strength: 4.1,
          },
        ],
        type: 'INTJ',
      },
    };

    expect('evidence' in document).toBe(false);

    const fnEvidence = getTraitEvidence(document, { id: 'Ni', kind: 'function' });
    expect(fnEvidence.aggregatedFrom).toEqual([]);
    expect(fnEvidence.items.map((item) => item.quote)).toEqual(['Connects long-term patterns']);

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
