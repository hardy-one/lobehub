'use client';

import type { PersonalityFacetObservation } from '@lobechat/types';
import dayjs from 'dayjs';
import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

import {
  ASPECT_KEYS,
  BIG_FIVE_FACET_KEYS,
  COVERAGE_KEYS,
  DIMENSION_KEYS,
  DOMAIN_KEYS,
  POLE_KEYS,
  TIER_KEYS,
} from './i18nKeys';
import {
  canConcludeDomain,
  getFacetObservation,
  type MbtiPole,
  type TraitSelection,
} from './model';

export interface TraitDescriptor {
  /** Secondary line: level word and coverage, or the pole pair. Never a score. */
  detail: string;
  title: string;
}

export const formatDateTime = (value: Date | number | string, format = 'YYYY-MM-DD HH:mm') =>
  dayjs(value).format(format);

/**
 * Human label for a trait the user clicked. The heading is the noun the page
 * already shows next to the level word, so the drawer reads as a drill-down of
 * that row rather than a new object. Big Five entries never describe a score:
 * the detail line repeats the same four-level word and coverage band.
 */
export const useTraitDescriptor = (observations?: readonly PersonalityFacetObservation[]) => {
  const { t } = useTranslation('memory');

  return useCallback(
    (selection: TraitSelection): TraitDescriptor => {
      switch (selection.kind) {
        case 'facet': {
          const observation = getFacetObservation(observations, selection.id);
          const reading = observation
            ? t(TIER_KEYS[observation.tier]) + ' · ' + t(COVERAGE_KEYS[observation.coverage])
            : t(TIER_KEYS.none);

          return {
            detail: `${selection.id} · ${reading}`,
            title: t(BIG_FIVE_FACET_KEYS[selection.id]),
          };
        }
        case 'domain': {
          return {
            detail: t(
              canConcludeDomain(observations, selection.id)
                ? 'personality.bigFive.domain.observed'
                : 'personality.bigFive.domain.insufficient',
            ),
            title: t(DOMAIN_KEYS[selection.id]),
          };
        }
        case 'aspect': {
          return {
            detail: selection.id,
            title: t(ASPECT_KEYS[selection.id]),
          };
        }
        case 'dimension': {
          const [first, second]: [MbtiPole, MbtiPole] =
            selection.id === 'EI'
              ? ['E', 'I']
              : selection.id === 'SN'
                ? ['S', 'N']
                : selection.id === 'TF'
                  ? ['T', 'F']
                  : ['J', 'P'];
          return {
            detail: `${t(POLE_KEYS[first])} / ${t(POLE_KEYS[second])}`,
            title: t(DIMENSION_KEYS[selection.id]),
          };
        }
      }
    },
    [observations, t],
  );
};
