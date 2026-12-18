import { PERSONALITY_BIG_FIVE_FACETS, PERSONALITY_FACET_DOMAINS } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  facetOfIndicator,
  indicatorsForFacet,
  PERSONALITY_INDICATOR_IDS,
  PERSONALITY_INDICATOR_IDS_BY_FACET,
  PERSONALITY_INDICATOR_SET,
  PERSONALITY_INDICATORS,
} from './index';

describe('behavioural indicator set', () => {
  it('holds the 100 indicators of the design, three to four per facet', () => {
    expect(PERSONALITY_INDICATORS).toHaveLength(100);

    const facets = new Set(PERSONALITY_INDICATORS.map((indicator) => indicator.facet));
    expect([...facets].sort()).toEqual([...PERSONALITY_BIG_FIVE_FACETS].sort());

    for (const facet of PERSONALITY_BIG_FIVE_FACETS) {
      const count = indicatorsForFacet(facet).length;
      expect(count, `${facet} needs at least three indicators`).toBeGreaterThanOrEqual(3);
      expect(count).toBeLessThanOrEqual(4);
    }
  });

  it('numbers one facet into the matching domain and never reuses an id', () => {
    const ids = new Set<string>();

    for (const indicator of PERSONALITY_INDICATORS) {
      expect(ids.has(indicator.id), `${indicator.id} appears twice`).toBe(false);
      ids.add(indicator.id);

      expect(indicator.id.startsWith(indicator.facet)).toBe(true);
      expect(facetOfIndicator(indicator.id)).toBe(indicator.facet);
      expect(PERSONALITY_FACET_DOMAINS[indicator.facet]).toBe(indicator.id[0]);
    }

    expect(PERSONALITY_INDICATOR_IDS).toHaveLength(PERSONALITY_INDICATORS.length);
  });

  it('keeps the four judging elements non-empty on every indicator', () => {
    for (const indicator of PERSONALITY_INDICATORS) {
      for (const field of [
        'name',
        'opportunity',
        'marker',
        'positiveExample',
        'negativeExample',
        'readingRules',
      ] as const) {
        expect(indicator[field].trim().length, `${indicator.id}.${field}`).toBeGreaterThan(0);
      }
    }
  });

  it('pins the set version and the per-facet grouping', () => {
    expect(PERSONALITY_INDICATOR_SET.version).toBe('bigfive-1');
    expect(PERSONALITY_INDICATOR_SET.indicators).toBe(PERSONALITY_INDICATORS);

    for (const facet of PERSONALITY_BIG_FIVE_FACETS) {
      expect(PERSONALITY_INDICATOR_IDS_BY_FACET[facet]).toEqual(indicatorsForFacet(facet));
    }
  });

  it('reports an unknown indicator id as outside the set', () => {
    expect(facetOfIndicator('C4-z')).toBeNull();
    expect(facetOfIndicator('')).toBeNull();
  });
});
