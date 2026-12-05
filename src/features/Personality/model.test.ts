import type {
  PersonalityCognitiveFunction,
  PersonalityMbtiType,
  UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { getMbtiDimensions } from './model';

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
