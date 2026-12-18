import type { PersonalityBigFiveFacet } from '@lobechat/types';
import { PERSONALITY_INDICATOR_SET_VERSION } from '@lobechat/types';

import { AGREEABLENESS_INDICATORS } from './agreeableness';
import { CONSCIENTIOUSNESS_INDICATORS } from './conscientiousness';
import { EXTRAVERSION_INDICATORS } from './extraversion';
import { NEUROTICISM_INDICATORS } from './neuroticism';
import { OPENNESS_INDICATORS } from './openness';
import type { PersonalityIndicator, PersonalityIndicatorSet } from './types';

export type { PersonalityIndicator, PersonalityIndicatorSet } from './types';

/**
 * The behavioural indicator set: the only measurement instrument of the Big Five half.
 *
 * The order is the reading order the prompt uses — facet by facet, O then C then E then A then N —
 * so a judgement array can be compared with it index by index while debugging. The version travels
 * with every judgement written from this set; bumping it means the ledger is no longer comparable
 * across the change, which is why it is a single constant rather than a per-file one.
 */
export const PERSONALITY_INDICATOR_SET: PersonalityIndicatorSet = {
  indicators: [
    ...OPENNESS_INDICATORS,
    ...CONSCIENTIOUSNESS_INDICATORS,
    ...EXTRAVERSION_INDICATORS,
    ...AGREEABLENESS_INDICATORS,
    ...NEUROTICISM_INDICATORS,
  ],
  version: PERSONALITY_INDICATOR_SET_VERSION,
};

/** Every indicator, in reading order. */
export const PERSONALITY_INDICATORS: readonly PersonalityIndicator[] =
  PERSONALITY_INDICATOR_SET.indicators;

/** Indicator ids in reading order; the strict key set one window's judgement must cover. */
export const PERSONALITY_INDICATOR_IDS: readonly string[] = PERSONALITY_INDICATORS.map(
  (indicator) => indicator.id,
);

/** Lookup by id. A judgement naming an id outside this map is dropped as dirty data on read. */
export const PERSONALITY_INDICATOR_BY_ID: ReadonlyMap<string, PersonalityIndicator> = new Map(
  PERSONALITY_INDICATORS.map((indicator) => [indicator.id, indicator]),
);

/**
 * The facet an indicator id names, or `null` for an id outside the set. Used to reject a dirty
 * ledger entry whose `facet` disagrees with its `indicatorId`.
 */
export const facetOfIndicator = (indicatorId: string): null | PersonalityBigFiveFacet =>
  PERSONALITY_INDICATOR_BY_ID.get(indicatorId)?.facet ?? null;

/** Indicator ids of one facet, in reading order. */
export const indicatorsForFacet = (facet: PersonalityBigFiveFacet): readonly string[] =>
  PERSONALITY_INDICATORS.filter((indicator) => indicator.facet === facet).map(
    (indicator) => indicator.id,
  );

/** Facet → its indicator ids. Built once: the derivation groups by facet on every read. */
export const PERSONALITY_INDICATOR_IDS_BY_FACET: Readonly<Record<string, readonly string[]>> =
  Object.fromEntries(
    PERSONALITY_INDICATORS.reduce<Array<[string, string[]]>>((groups, indicator) => {
      const existing = groups.find(([facet]) => facet === indicator.facet);
      if (existing) existing[1].push(indicator.id);
      else groups.push([indicator.facet, [indicator.id]]);

      return groups;
    }, []),
  );
