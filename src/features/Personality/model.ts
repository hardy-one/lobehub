import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_COGNITIVE_FUNCTIONS,
  PERSONALITY_STEP_II_FACETS,
  type PersonalityBigFiveAspect,
  type PersonalityBigFiveDomain,
  type PersonalityBigFiveDomainLevel,
  type PersonalityBigFiveFacet,
  type PersonalityCognitiveFunction,
  type PersonalityStepIIFacet,
  type UserPersonalityDocument,
  type UserPersonalityEvidence,
} from '@lobechat/types';

export const BIG_FIVE_DOMAIN_ORDER: PersonalityBigFiveDomain[] = ['O', 'C', 'E', 'A', 'N'];

/** Canonical IPIP-NEO facet order, already grouped by domain. */
export const BIG_FIVE_FACET_ORDER: PersonalityBigFiveFacet[] = [...PERSONALITY_BIG_FIVE_FACETS];

export const STEP_II_ORDER: PersonalityStepIIFacet[] = [...PERSONALITY_STEP_II_FACETS];

export const COGNITIVE_FUNCTION_ORDER: PersonalityCognitiveFunction[] = [
  ...PERSONALITY_COGNITIVE_FUNCTIONS,
];

export const BIG_FIVE_ASPECT_ORDER: PersonalityBigFiveAspect[] = [...PERSONALITY_BIG_FIVE_ASPECTS];

/**
 * The 20 Step II entries are stored as `<first pole>-<second pole>` slugs, and the
 * hyphen inside a pole (`change-excitement-seeking`) makes a split unreliable.
 * Keep the pair explicit instead.
 */
export type StepIIPole =
  | 'abstract'
  | 'accommodating'
  | 'act'
  | 'adhoc'
  | 'administrator'
  | 'aggressive'
  | 'assertive'
  | 'busy'
  | 'change'
  | 'compassionate'
  | 'compliant'
  | 'concrete'
  | 'considerate'
  | 'controlling'
  | 'dominant'
  | 'enjoy'
  | 'entrepreneur'
  | 'enthusiastic'
  | 'exhausting'
  | 'excitement-seeking'
  | 'forceful'
  | 'imagine'
  | 'inclusive'
  | 'informative'
  | 'intellectual'
  | 'judicial'
  | 'leisurely'
  | 'literary'
  | 'logical'
  | 'orderly'
  | 'peaceful'
  | 'quiet'
  | 'reactive'
  | 'reflective'
  | 'relaxed'
  | 'systematic'
  | 'technical'
  | 'unrestricted';

export const STEP_II_POLES: Record<PersonalityStepIIFacet, [StepIIPole, StepIIPole]> = {
  'abstract-concrete': ['abstract', 'concrete'],
  'accommodating-assertive': ['accommodating', 'assertive'],
  'act-imagine': ['act', 'imagine'],
  'adhoc-systematic': ['adhoc', 'systematic'],
  'administrator-entrepreneur': ['administrator', 'entrepreneur'],
  'aggressive-peaceful': ['aggressive', 'peaceful'],
  'change-excitement-seeking': ['change', 'excitement-seeking'],
  'compassionate-logical': ['compassionate', 'logical'],
  'compliant-dominant': ['compliant', 'dominant'],
  'considerate-forceful': ['considerate', 'forceful'],
  'controlling-informative': ['controlling', 'informative'],
  'enjoy-abstract': ['enjoy', 'abstract'],
  'enthusiastic-quiet': ['enthusiastic', 'quiet'],
  'exhausting-relaxed': ['exhausting', 'relaxed'],
  'inclusive-logical': ['inclusive', 'logical'],
  'judicial-intellectual': ['judicial', 'intellectual'],
  'leisurely-busy': ['leisurely', 'busy'],
  'literary-technical': ['literary', 'technical'],
  'orderly-unrestricted': ['orderly', 'unrestricted'],
  'reflective-reactive': ['reflective', 'reactive'],
};

/** DeYoung aspects cover three IPIP-NEO facets each; used to aggregate their evidence. */
export const ASPECT_FACETS: Record<PersonalityBigFiveAspect, PersonalityBigFiveFacet[]> = {
  'A-Compassion': ['A3', 'A4', 'A6'],
  'A-Politeness': ['A1', 'A2', 'A5'],
  'C-Orderliness': ['C1', 'C2', 'C6'],
  'C-Productivity': ['C3', 'C4', 'C5'],
  'E-Assertiveness': ['E1', 'E3', 'E5'],
  'E-Enthusiasm': ['E2', 'E4', 'E6'],
  'N-Emotionality': ['N1', 'N2', 'N6'],
  'N-Withdrawal': ['N3', 'N4', 'N5'],
  'O-Intellect': ['O1', 'O4', 'O5'],
  'O-OpennessToExperience': ['O2', 'O3', 'O6'],
};

export type MbtiDimensionKey = 'EI' | 'JP' | 'SN' | 'TF';

export type MbtiPole = 'E' | 'F' | 'I' | 'J' | 'N' | 'P' | 'S' | 'T';

export interface MbtiDimension {
  /** Letter from the four-letter type at this dimension's position, e.g. type[0] for EI. */
  letter: MbtiPole;
  /** 0–100 share of that letter's pole. */
  percent: number;
  /** The two pole letters, in display order. */
  poles: [MbtiPole, MbtiPole];
}

const EXTRAVERTED = new Set<PersonalityCognitiveFunction>(['Fe', 'Ne', 'Se', 'Te']);
const INTROVERTED = new Set<PersonalityCognitiveFunction>(['Fi', 'Ni', 'Si', 'Ti']);
const SENSING = new Set<PersonalityCognitiveFunction>(['Se', 'Si']);
const INTUITION = new Set<PersonalityCognitiveFunction>(['Ne', 'Ni']);
const THINKING = new Set<PersonalityCognitiveFunction>(['Te', 'Ti']);
const FEELING = new Set<PersonalityCognitiveFunction>(['Fe', 'Fi']);
const EXTRAVERTED_JUDGING = new Set<PersonalityCognitiveFunction>(['Te', 'Fe']);
const EXTRAVERTED_PERCEIVING = new Set<PersonalityCognitiveFunction>(['Ne', 'Se']);

const percentOf = (part: number, total: number) =>
  total <= 0 ? 50 : Math.round((part / total) * 100);

const stackShare = (
  functions: UserPersonalityDocument['mbti']['cognitiveFunctions'],
  first: Set<PersonalityCognitiveFunction>,
  second: Set<PersonalityCognitiveFunction>,
  poles: [MbtiPole, MbtiPole],
  /** Letter this dimension carries in `document.mbti.type`. */
  typeLetter: MbtiPole,
): MbtiDimension => {
  const firstTotal = functions
    .filter((item) => first.has(item.function))
    .reduce((sum, item) => sum + item.strength, 0);
  const secondTotal = functions
    .filter((item) => second.has(item.function))
    .reduce((sum, item) => sum + item.strength, 0);

  // The stored type owns the letter. The stack can lean the other way (the real
  // INTJ archive sums extraverted functions slightly higher), and a tile that
  // followed the stack would print `E` beneath an `INTJ` heading. The stack only
  // supplies that side's share, and stays the fallback for a malformed type.
  const letter =
    typeLetter === poles[0] || typeLetter === poles[1]
      ? typeLetter
      : firstTotal >= secondTotal
        ? poles[0]
        : poles[1];
  const letterTotal = letter === poles[0] ? firstTotal : secondTotal;

  return {
    letter,
    percent: percentOf(letterTotal, firstTotal + secondTotal),
    poles,
  };
};

/**
 * A well-formed type always holds one of the eight poles at each of its four
 * positions; TypeScript widens a template-literal index to `string`, hence the
 * cast. `stackShare` re-validates the letter against the dimension's own poles,
 * so a malformed persisted type falls back to the function stack.
 */
const typeLetterAt = (
  type: UserPersonalityDocument['mbti']['type'],
  index: 0 | 1 | 2 | 3,
): MbtiPole => type[index] as MbtiPole;

/**
 * Dimensions combine the two sources the document already carries: the letter of
 * each dichotomy comes from the four-letter type (the page's headline claim), and
 * the percentage is that letter's share of the two poles measured on the assessed
 * function strengths. Keeping the type authoritative means the tiles can never
 * contradict the type printed above them.
 */
export const getMbtiDimensions = (
  document: UserPersonalityDocument,
): Record<MbtiDimensionKey, MbtiDimension> => {
  const functions = document.mbti.cognitiveFunctions;
  const { type } = document.mbti;
  return {
    EI: stackShare(functions, EXTRAVERTED, INTROVERTED, ['E', 'I'], typeLetterAt(type, 0)),
    SN: stackShare(functions, INTUITION, SENSING, ['N', 'S'], typeLetterAt(type, 1)),
    TF: stackShare(functions, THINKING, FEELING, ['T', 'F'], typeLetterAt(type, 2)),
    JP: stackShare(
      functions,
      EXTRAVERTED_JUDGING,
      EXTRAVERTED_PERCEIVING,
      ['J', 'P'],
      typeLetterAt(type, 3),
    ),
  };
};

export const getDomainFacets = (
  document: UserPersonalityDocument,
  domain: PersonalityBigFiveDomain,
): PersonalityBigFiveFacet[] => BIG_FIVE_FACET_ORDER.filter((facet) => facet.startsWith(domain));

/** 0–5 function / Step II strength as a 0–100 bar. */
export const strengthToPercent = (strength: number) =>
  Math.max(0, Math.min(100, (strength / 5) * 100));

/** 0–100 Big Five score as a 0–100 bar. */
export const scoreToPercent = (score: number) => Math.max(0, Math.min(100, score));

/**
 * Band for one Big Five domain, read from the extraction layer's own `level`.
 * The page never derives it from `score`: a second banding rule here would drift
 * from the written one, and a reader could not tell which rule produced the tag.
 * Documents captured before the field existed carry no `level`, so the caller
 * gets `undefined` and shows the score on its own instead of inventing a band.
 */
export const getDomainLevel = (
  document: UserPersonalityDocument,
  domain: PersonalityBigFiveDomain,
): PersonalityBigFiveDomainLevel | undefined =>
  document.bigFive.domains.find((item) => item.domain === domain)?.level;

export const getStepIILean = (
  pole: PersonalityStepIIFacet,
  strength: number,
): { leaning: StepIIPole; pair: [StepIIPole, StepIIPole] } => {
  const pair = STEP_II_POLES[pole];
  return { leaning: strength >= 2.5 ? pair[0] : pair[1], pair };
};

export type TraitSelection =
  | { id: PersonalityCognitiveFunction; kind: 'function' }
  | { id: PersonalityStepIIFacet; kind: 'stepII' }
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
  const topLevel = (traitRef: string) =>
    document.evidence.filter((item) => item.traitRef === traitRef);

  const fromFacets = (facets: PersonalityBigFiveFacet[]) =>
    facets.flatMap((facet) => {
      const assessment = document.bigFive.facets.find((item) => item.facet === facet);
      return assessment ? assessment.evidence : [];
    });

  switch (selection.kind) {
    case 'function': {
      const assessment = document.mbti.cognitiveFunctions.find(
        (item) => item.function === selection.id,
      );
      return {
        aggregatedFrom: [],
        items: sortByTime(
          dedupe([
            ...(assessment?.evidence ?? []),
            ...topLevel(`mbti.cognitiveFunctions.${selection.id}`),
          ]),
        ),
      };
    }
    case 'stepII': {
      const assessment = document.mbti.stepIIFacets.find((item) => item.pole === selection.id);
      return {
        aggregatedFrom: [],
        items: sortByTime(
          dedupe([
            ...(assessment?.evidence ?? []),
            ...topLevel(`mbti.stepIIFacets.${selection.id}`),
          ]),
        ),
      };
    }
    case 'facet': {
      const assessment = document.bigFive.facets.find((item) => item.facet === selection.id);
      return {
        aggregatedFrom: [],
        items: sortByTime(
          dedupe([...(assessment?.evidence ?? []), ...topLevel(`bigFive.facets.${selection.id}`)]),
        ),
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
      const facets = ASPECT_FACETS[selection.id];
      return {
        aggregatedFrom: facets,
        items: sortByTime(dedupe(fromFacets(facets))),
      };
    }
    case 'dimension': {
      const [first, second] = dimensionPoles(selection.id);
      const functions = [...document.mbti.cognitiveFunctions]
        .filter((item) => first.has(item.function) || second.has(item.function))
        .sort((a, b) => b.strength - a.strength)
        .slice(0, 4);
      return {
        aggregatedFrom: functions.map((item) => item.function),
        items: sortByTime(dedupe(functions.flatMap((item) => item.evidence))),
      };
    }
  }
};

const dimensionPoles = (
  key: MbtiDimensionKey,
): [Set<PersonalityCognitiveFunction>, Set<PersonalityCognitiveFunction>] => {
  switch (key) {
    case 'EI': {
      return [EXTRAVERTED, INTROVERTED];
    }
    case 'JP': {
      return [EXTRAVERTED_JUDGING, EXTRAVERTED_PERCEIVING];
    }
    case 'SN': {
      return [INTUITION, SENSING];
    }
    case 'TF': {
      return [THINKING, FEELING];
    }
  }
};

export const FUNCTION_POSITION_KEYS = [
  'personality.position.dominant',
  'personality.position.auxiliary',
  'personality.position.tertiary',
  'personality.position.inferior',
  'personality.position.opposing',
  'personality.position.critical',
  'personality.position.trickster',
  'personality.position.demon',
] as const;
