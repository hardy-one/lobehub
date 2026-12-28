import {
  dimensionsFromLegacyType,
  type LocalizedText,
  PERSONALITY_ASPECT_FACETS,
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_FACET_DOMAINS,
  type PersonalityBigFiveAspect,
  type PersonalityBigFiveDomain,
  type PersonalityBigFiveFacet,
  type PersonalityDimensionClarity,
  type PersonalityDimensionStrength,
  type PersonalityFacetObservation,
  type PersonalityFacetTier,
  type UserPersonalityDocument,
  type UserPersonalityEvidence,
} from '@lobechat/types';

import type { PersonalityMetadataState } from './contract';

export const BIG_FIVE_DOMAIN_ORDER: PersonalityBigFiveDomain[] = ['O', 'C', 'E', 'A', 'N'];

/** Canonical IPIP-NEO facet order, already grouped by domain. */
export const BIG_FIVE_FACET_ORDER: PersonalityBigFiveFacet[] = [...PERSONALITY_BIG_FIVE_FACETS];

export const BIG_FIVE_ASPECT_ORDER: PersonalityBigFiveAspect[] = [...PERSONALITY_BIG_FIVE_ASPECTS];

export { PERSONALITY_ASPECT_FACETS as ASPECT_FACETS } from '@lobechat/types';

export type MbtiDimensionKey = 'EI' | 'JP' | 'SN' | 'TF';

export type MbtiPole = 'E' | 'F' | 'I' | 'J' | 'N' | 'P' | 'S' | 'T';

export interface MbtiDimension {
  /** How strongly this round's material supported the stored letter. */
  clarity: PersonalityDimensionClarity;
  /** Consecutive rounds that supported the stored pole in the same direction. */
  clearRounds: number;
  /** Letter the stored type carries here; `undefined` when the dimension is undetermined. */
  letter?: MbtiPole;
  /** The two pole letters, in display order. */
  poles: [MbtiPole, MbtiPole];
  /** Accumulated strength of the stored pole across rounds. */
  strength: PersonalityDimensionStrength;
}

/** Display order of each dichotomy's two poles. */
const DIMENSION_POLES: Record<MbtiDimensionKey, [MbtiPole, MbtiPole]> = {
  EI: ['E', 'I'],
  JP: ['J', 'P'],
  SN: ['N', 'S'],
  TF: ['T', 'F'],
};

const isPole = (key: MbtiDimensionKey, letter: string | undefined): letter is MbtiPole =>
  letter !== undefined && (DIMENSION_POLES[key] as string[]).includes(letter);

/**
 * The four dimension judgements a document actually carries. Documents captured before the
 * per-dimension contract have no `dimensions` array; their four-letter type is rebuilt through the
 * shared fallback so UI and extractor agree on what an old revision meant.
 */
export const getDimensionJudgements = (
  document: UserPersonalityDocument,
): UserPersonalityDocument['mbti']['dimensions'] =>
  document.mbti.dimensions && document.mbti.dimensions.length > 0
    ? document.mbti.dimensions
    : dimensionsFromLegacyType(document.mbti.type).map((judgement) => ({
        ...judgement,
        evidence: [],
      }));

/**
 * One tile per dichotomy: the letter the stored type carries and the clarity of the judgement
 * behind it. The letters come from the stored judgements, or the shared legacy fallback; the page
 * never re-derives a share or a percentage, since an extraction round reports a judgement.
 */
export const getMbtiDimensions = (
  document: UserPersonalityDocument,
): Record<MbtiDimensionKey, MbtiDimension> => {
  const judgements = new Map(
    getDimensionJudgements(document).map((judgement) => [judgement.dimension, judgement]),
  );

  const read = (key: MbtiDimensionKey): MbtiDimension => {
    const judgement = judgements.get(key);
    const letter = isPole(key, judgement?.lean) ? judgement?.lean : undefined;

    const fallbackStrength: PersonalityDimensionStrength =
      judgement?.clarity === 'clear'
        ? 'tentative'
        : judgement?.clarity === 'weak'
          ? 'weak'
          : 'unknown';

    return {
      clarity: letter ? (judgement?.clarity ?? 'undetermined') : 'undetermined',
      clearRounds: letter ? (judgement?.clearRounds ?? 0) : 0,
      letter,
      poles: DIMENSION_POLES[key],
      strength: letter ? (judgement?.strength ?? fallbackStrength) : 'unknown',
    };
  };

  return { EI: read('EI'), JP: read('JP'), SN: read('SN'), TF: read('TF') };
};

/**
 * Pending candidates are read from the server's normalized metadata view; a
 * missing field on old documents means there is nothing waiting to confirm.
 */
export const getPendingDimensions = (state?: PersonalityMetadataState): MbtiDimensionKey[] =>
  (['EI', 'JP', 'SN', 'TF'] as MbtiDimensionKey[]).filter((key) =>
    Object.hasOwn(state?.pending ?? {}, key),
  );

export const getFacetsOfDomain = (domain: PersonalityBigFiveDomain): PersonalityBigFiveFacet[] =>
  BIG_FIVE_FACET_ORDER.filter((facet) => PERSONALITY_FACET_DOMAINS[facet] === domain);

export const getDomainFacets = (
  _document: UserPersonalityDocument,
  domain: PersonalityBigFiveDomain,
): PersonalityBigFiveFacet[] => getFacetsOfDomain(domain);

/**
 * Description copy is stored in both interface languages next to the data it describes. Only
 * `zh-CN` has its own translation; every other language reads the English source rather than a
 * machine translation nobody reviewed.
 */
export const pickLocalizedText = (text: LocalizedText, language?: string): string =>
  language === 'zh-CN' ? text['zh-CN'] : text.en;

/** One facet's derived reading, or `undefined` when the row has no observation for it. */
export const getFacetObservation = (
  observations: readonly PersonalityFacetObservation[] | undefined,
  facet: PersonalityBigFiveFacet,
): PersonalityFacetObservation | undefined => observations?.find((item) => item.facet === facet);

/** Whether the row carries at least one decided opportunity; false means the page is empty. */
export const hasObservedFacet = (
  observations: readonly PersonalityFacetObservation[] | undefined,
): boolean => Boolean(observations?.some((item) => item.n > 0));

/**
 * Whether one domain may state a conclusion (§9.4): at least four of its six facets carry a usable
 * observation, at least two are finalised, and a finalised facet is not contradicted by a "few"
 * one. It returns a verdict, never a count — the page has no numbers to print.
 */
export const canConcludeDomain = (
  observations: readonly PersonalityFacetObservation[] | undefined,
  domain: PersonalityBigFiveDomain,
): boolean => {
  const facets = getFacetsOfDomain(domain).map((facet) => getFacetObservation(observations, facet));
  const covered = facets.filter(
    (item): item is PersonalityFacetObservation => item !== undefined && item.n > 0,
  );

  const strong = covered.filter((item) => item.tier === 'strong').length;
  const few = covered.filter((item) => item.tier === 'few').length;

  return covered.length >= 4 && strong >= 2 && !(strong > 0 && few > 0);
};

/** Tiers of one domain's facets in canonical order; used to render the per-facet words. */
export const getDomainTiers = (
  observations: readonly PersonalityFacetObservation[] | undefined,
  domain: PersonalityBigFiveDomain,
): Array<{ facet: PersonalityBigFiveFacet; tier: PersonalityFacetTier }> =>
  getFacetsOfDomain(domain).map((facet) => ({
    facet,
    tier: getFacetObservation(observations, facet)?.tier ?? 'none',
  }));

export type TraitSelection =
  | { id: PersonalityBigFiveFacet; kind: 'facet' }
  | { id: PersonalityBigFiveDomain; kind: 'domain' }
  | { id: PersonalityBigFiveAspect; kind: 'aspect' }
  | { id: MbtiDimensionKey; kind: 'dimension' };

export interface TraitEvidence {
  /** Aggregated evidence comes from the facets / functions under a summary trait. */
  aggregatedFrom: string[];
  items: UserPersonalityEvidence[];
}

const dedupe = (items: UserPersonalityEvidence[]): UserPersonalityEvidence[] => {
  const seen = new Set<string>();
  return items.filter((item) => {
    const key = `${item.traitRef}|${item.quote}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
};

const sortByTime = (items: UserPersonalityEvidence[]) =>
  [...items].sort((a, b) => new Date(b.capturedAt).getTime() - new Date(a.capturedAt).getTime());

/**
 * Evidence for one trait. Exact assessments carry their own array; summaries
 * (domain / aspect / MBTI dimension) aggregate the assessments beneath them and
 * report which trait refs they came from, so the drawer never claims a quote was
 * written about the summary itself.
 */
export const getTraitEvidence = (
  document: UserPersonalityDocument,
  selection: TraitSelection,
): TraitEvidence => {
  const fromFacets = (facets: readonly PersonalityBigFiveFacet[]) =>
    facets.flatMap((facet) => {
      const assessment = document.bigFive.facets.find((item) => item.facet === facet);
      return assessment ? assessment.evidence : [];
    });

  switch (selection.kind) {
    case 'facet': {
      const assessment = document.bigFive.facets.find((item) => item.facet === selection.id);
      return {
        aggregatedFrom: [],
        items: sortByTime(dedupe(assessment?.evidence ?? [])),
      };
    }
    case 'domain': {
      const facets = getDomainFacets(document, selection.id);
      return {
        aggregatedFrom: facets,
        items: sortByTime(dedupe(fromFacets(facets))),
      };
    }
    case 'aspect': {
      const facets = PERSONALITY_ASPECT_FACETS[selection.id];
      return {
        aggregatedFrom: [...facets],
        items: sortByTime(dedupe(fromFacets(facets))),
      };
    }
    case 'dimension': {
      const judgement = getDimensionJudgements(document).find(
        (item) => item.dimension === selection.id,
      );
      return {
        aggregatedFrom: [],
        items: sortByTime(dedupe(judgement?.evidence ?? [])),
      };
    }
  }
};
