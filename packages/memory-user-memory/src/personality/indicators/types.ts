import type { PersonalityBigFiveFacet } from '@lobechat/types';

/**
 * One behavioural indicator: the unit of the Big Five measurement.
 *
 * An indicator is not an adjective in a prompt. It is a judgement table row with four elements that
 * the model answers per window, and the reason a judgement can be reviewed afterwards:
 *
 * - `opportunity` (机会条件): the text surface that makes the indicator judgeable in this window.
 *   It must be recognisable from wording alone — a sentence shape or a word list — never from an
 *   inference about the user's state. `n/a` must be explainable as "the window contained none of
 *   these cues".
 * - `marker` (命中规则): the behaviour that counts as a hit once the opportunity holds. A behaviour,
 *   never a self-description or a value statement.
 * - `positiveExample` / `negativeExample`: the nearest shapes, one that is a hit and one that only
 *   looks like it. The negative example is what keeps a plausible sentence from becoming a hit.
 * - `readingRules` (判读边界): where `hit`, `miss`, `n/a` and `pending` meet, in particular when not
 *   to judge at all.
 *
 * Every indicator points at the high end of its facet. The low end is carried by misses on the same
 * indicators, so no window can be counted twice by two opposite indicators.
 */
export interface PersonalityIndicator {
  facet: PersonalityBigFiveFacet;
  /** Indicator id, `<facet>-<letter>`; letters are never reused inside a facet. */
  id: string;
  marker: string;
  /** The behaviour family, named once so a ledger entry reads without the whole row. */
  name: string;
  negativeExample: string;
  opportunity: string;
  positiveExample: string;
  readingRules: string;
}

/** A versioned indicator set. The version travels with every judgement written from it. */
export interface PersonalityIndicatorSet {
  indicators: readonly PersonalityIndicator[];
  /** `bigfive-<n>`; bumped whenever an opportunity condition or reading boundary changes. */
  version: string;
}
