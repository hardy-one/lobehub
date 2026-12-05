'use client';

import type { UserPersonalityDocument } from '@lobechat/types';
import dayjs from 'dayjs';
import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

import {
  ASPECT_KEYS,
  BIG_FIVE_FACET_KEYS,
  DIMENSION_KEYS,
  DOMAIN_KEYS,
  FUNCTION_LABEL_KEYS,
  POLE_KEYS,
  STEP_II_LABEL_KEYS,
} from './i18nKeys';
import { FUNCTION_POSITION_KEYS, type MbtiPole, STEP_II_POLES, type TraitSelection } from './model';

export interface TraitDescriptor {
  /** Secondary line: score, strength or the pole pair. */
  detail: string;
  title: string;
}

export const formatDateTime = (value: Date | number | string, format = 'YYYY-MM-DD HH:mm') =>
  dayjs(value).format(format);

export const formatStrength = (strength: number) => `${strength.toFixed(1)} / 5`;

export const formatScore = (score: number) => `${Math.round(score)} / 100`;

/**
 * Human label for a trait the user clicked. The heading is the noun the page
 * already shows next to the number, so the drawer reads as a drill-down of that
 * row rather than a new object.
 */
export const useTraitDescriptor = (document: UserPersonalityDocument | null) => {
  const { t } = useTranslation('memory');

  return useCallback(
    (selection: TraitSelection): TraitDescriptor => {
      const functions = document?.mbti.cognitiveFunctions ?? [];

      switch (selection.kind) {
        case 'function': {
          const assessment = functions.find((item) => item.function === selection.id);
          const position = assessment?.position ?? 1;
          return {
            detail: `${t(FUNCTION_LABEL_KEYS[selection.id])} · ${t(
              FUNCTION_POSITION_KEYS[position - 1],
            )} · ${formatStrength(assessment?.strength ?? 0)}`,
            title: selection.id,
          };
        }
        case 'stepII': {
          const assessment = document?.mbti.stepIIFacets.find((item) => item.pole === selection.id);
          return {
            detail: `${STEP_II_POLES[selection.id].join(' – ')} · ${formatStrength(
              assessment?.strength ?? 0,
            )}`,
            title: t(STEP_II_LABEL_KEYS[selection.id]),
          };
        }
        case 'facet': {
          const assessment = document?.bigFive.facets.find((item) => item.facet === selection.id);
          return {
            detail: `${selection.id} · ${formatScore(assessment?.score ?? 0)}`,
            title: t(BIG_FIVE_FACET_KEYS[selection.id]),
          };
        }
        case 'domain': {
          const assessment = document?.bigFive.domains.find((item) => item.domain === selection.id);
          return {
            detail: formatScore(assessment?.score ?? 0),
            title: t(DOMAIN_KEYS[selection.id]),
          };
        }
        case 'aspect': {
          const assessment = document?.bigFive.aspects?.find(
            (item) => item.aspect === selection.id,
          );
          return {
            detail: `${selection.id} · ${formatScore(assessment?.score ?? 0)}`,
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
    [document, t],
  );
};
