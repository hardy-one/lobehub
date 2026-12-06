import type {
  PersonalityCognitiveFunction,
  PersonalityMbtiType,
  UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { getDomainLevel, getMbtiDimensions } from './model';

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
  evidence: [],
  mbti: {
    cognitiveFunctions: REAL_FUNCTION_STRENGTHS.map(([fn, strength], index) => ({
      confidence: 0.8,
      evidence: [],
      function: fn,
      position: index + 1,
      strength,
    })),
    stepIIFacets: [],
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
  evidence: [],
  mbti: { cognitiveFunctions: [], stepIIFacets: [], type: 'ESTJ' },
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
